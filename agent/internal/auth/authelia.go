package auth

import (
	"crypto/subtle"
	"encoding/hex"
	"log"
	"net/http"
	"os"
	"strings"
	"unicode/utf8"

	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
)

const (
	HeaderRemoteUser   = "Remote-User"
	HeaderRemoteGroups = "Remote-Groups"
	HeaderRemoteName   = "Remote-Name"
	HeaderRemoteEmail  = "Remote-Email"

	maxRemoteHeaderRunes = 128
	errProxySecretMsg    = "代理鉴权密钥未配置，已拒绝访问"
	errGroupForbiddenMsg = "Authelia 用户组无访问权限"
)

func resolveAutheliaProxySecret(site *config.SiteConfig) ([]byte, bool) {
	envName := config.DefaultAuthProxySecretEnv
	if site != nil {
		envName = site.AuthProxySecretEnv()
	}
	raw := strings.TrimSpace(os.Getenv(envName))
	if raw == "" {
		return nil, false
	}
	secret, err := hex.DecodeString(raw)
	if err != nil || len(secret) < 16 {
		return nil, false
	}
	return secret, true
}

func sanitizeIdentityHeader(raw string, maxRunes int) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", true
	}
	if utf8.RuneCountInString(s) > maxRunes {
		return "", false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", false
		}
	}
	return s, true
}

func parseRemoteGroups(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, p := range parts {
		g, ok := sanitizeIdentityHeader(p, maxRemoteHeaderRunes)
		if !ok || g == "" {
			continue
		}
		key := strings.ToLower(g)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, g)
	}
	return out
}

func matchesRequiredGroups(userGroups, required []string) bool {
	if len(required) == 0 {
		return true
	}
	have := make(map[string]bool, len(userGroups))
	for _, g := range userGroups {
		have[strings.ToLower(g)] = true
	}
	for _, req := range required {
		if have[strings.ToLower(strings.TrimSpace(req))] {
			return true
		}
	}
	return false
}

func (m *Manager) warnAutheliaSecretMissingOnce(site *config.SiteConfig) {
	envName := config.DefaultAuthProxySecretEnv
	if site != nil {
		envName = site.AuthProxySecretEnv()
	}
	if m == nil {
		log.Printf("WARN: authelia mode proxy secret env %s missing or invalid (<16 bytes hex); failing closed", envName)
		return
	}
	m.mu.Lock()
	already := m.proxySecretMissingReported
	m.proxySecretMissingReported = true
	m.mu.Unlock()
	if !already {
		log.Printf("WARN: authelia mode proxy secret env %s missing or invalid (<16 bytes hex); failing closed", envName)
	}
}

func (m *Manager) clearAutheliaSecretWarning() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.proxySecretMissingReported = false
	m.mu.Unlock()
}

// evaluateAuthelia validates trusted reverse-proxy SSO headers fail-closed without touching auth.json.
func (m *Manager) evaluateAuthelia(r *http.Request, site *config.SiteConfig) Decision {
	authMode := "authelia"
	if site != nil {
		authMode = site.EffectiveAuthMode()
	}
	secret, ok := resolveAutheliaProxySecret(site)
	if !ok {
		m.warnAutheliaSecretMissingOnce(site)
		return Decision{
			Authenticated: false,
			ProxyMissing:  true,
			AuthEnabled:   true,
			AuthMode:      authMode,
			Method:        "none",
			Error:         errProxySecretMsg,
		}
	}
	m.clearAutheliaSecretWarning()

	// 1. Direct TCP peer must satisfy site.IsTrustedProxyIP (loopback or explicit trustedProxyIps).
	_, peerIP := httpx.DirectPeerIP(r)
	if peerIP == nil || !site.IsTrustedProxyIP(peerIP) {
		return Decision{Authenticated: false, AuthEnabled: true, AuthMode: authMode, Method: "none"}
	}

	// 2. Constant-time match of X-HL-Proxy shared secret (prevents sibling/host container spoofing).
	gotHex := strings.TrimSpace(r.Header.Get(ProxyHeaderName))
	gotSecret, err := hex.DecodeString(gotHex)
	if err != nil || len(gotSecret) != len(secret) || subtle.ConstantTimeCompare(gotSecret, secret) != 1 {
		return Decision{Authenticated: false, AuthEnabled: true, AuthMode: authMode, Method: "none"}
	}

	// 3. Validate Remote-User identity header.
	user, userOK := sanitizeIdentityHeader(r.Header.Get(HeaderRemoteUser), maxRemoteHeaderRunes)
	if !userOK || user == "" {
		return Decision{Authenticated: false, AuthEnabled: true, AuthMode: authMode, Method: "none"}
	}
	displayName, _ := sanitizeIdentityHeader(r.Header.Get(HeaderRemoteName), maxRemoteHeaderRunes)
	email, _ := sanitizeIdentityHeader(r.Header.Get(HeaderRemoteEmail), maxRemoteHeaderRunes)
	groups := parseRemoteGroups(r.Header.Get(HeaderRemoteGroups))

	// 4. Enforce requiredGroups when configured; return Forbidden (HTTP 403) to prevent 401 redirect loops.
	if site != nil && !matchesRequiredGroups(groups, site.Auth.RequiredGroups) {
		return Decision{
			Authenticated: false,
			Forbidden:     true,
			AuthEnabled:   true,
			AuthMode:      authMode,
			Method:        "authelia",
			User:          user,
			DisplayName:   displayName,
			Email:         email,
			Groups:        groups,
			Error:         errGroupForbiddenMsg,
		}
	}

	label := displayName
	if label == "" {
		label = user
	}
	return Decision{
		Authenticated: true,
		AuthEnabled:   true,
		AuthMode:      authMode,
		Method:        "authelia",
		Label:         label,
		User:          user,
		DisplayName:   displayName,
		Email:         email,
		Groups:        groups,
	}
}

func isAutheliaExemptPath(p string) bool {
	switch p {
	case "/api/v1/health", "/api/v1/auth/status", "/api/v1/auth/login", "/api/v1/auth/logout":
		return true
	}
	return false
}

func autheliaLogoutURL(site *config.SiteConfig) string {
	if site == nil {
		return ""
	}
	return site.Auth.AutheliaLogoutURL
}

func autheliaForbiddenPayload(dec Decision, site *config.SiteConfig) map[string]any {
	errMsg := dec.Error
	if errMsg == "" {
		errMsg = errGroupForbiddenMsg
	}
	resp := map[string]any{
		"ok":            false,
		"code":          httpx.CodeForbidden,
		"authenticated": false,
		"forbidden":     true,
		"authEnabled":   true,
		"authMode":      dec.AuthMode,
		"method":        "authelia",
		"error":         errMsg,
	}
	if dec.User != "" {
		resp["user"] = dec.User
	}
	if dec.DisplayName != "" {
		resp["displayName"] = dec.DisplayName
	}
	if logoutURL := autheliaLogoutURL(site); logoutURL != "" {
		resp["logoutUrl"] = logoutURL
	}
	return resp
}

func autheliaStatusPayload(dec Decision, site *config.SiteConfig) map[string]any {
	resp := map[string]any{
		"ok":                      true,
		"authenticated":           dec.Authenticated,
		"authEnabled":             true,
		"authMode":                dec.AuthMode,
		"method":                  dec.Method,
		"passwordChangeSupported": false,
	}
	if logoutURL := autheliaLogoutURL(site); logoutURL != "" {
		resp["logoutUrl"] = logoutURL
	}
	if dec.Authenticated {
		if dec.Label != "" {
			resp["label"] = dec.Label
		}
		if dec.User != "" {
			resp["user"] = dec.User
		}
		if dec.DisplayName != "" {
			resp["displayName"] = dec.DisplayName
		}
		if dec.Email != "" {
			resp["email"] = dec.Email
		}
		if len(dec.Groups) > 0 {
			resp["groups"] = dec.Groups
		}
	}
	return resp
}
