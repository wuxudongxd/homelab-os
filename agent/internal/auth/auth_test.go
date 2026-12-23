package auth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
)

func testSiteConfig() *config.SiteConfig {
	s := config.Default()
	s.LANSubnet = "192.0.2.0/24"
	s.GatewayIP = "192.0.2.1"
	s.SpeedHosts = []string{"speed.example"}
	s.Normalize()
	return s
}

func newTestAuthHandler(t *testing.T, writeConfig bool) (*Manager, http.Handler, string, string) {
	t.Helper()
	dir := t.TempDir()
	authPath := filepath.Join(dir, "auth.json")
	proxySecret := ""
	if writeConfig {
		cfg, err := BuildConfig("TestSecret!2026", []WhitelistEntry{
			{MAC: "02:00:00:00:01:10", Label: "Test Phone"},
			{MAC: "02:00:00:00:01:11", Label: "Test Mac 2.5G"},
		})
		if err != nil {
			t.Fatal(err)
		}
		proxySecret = cfg.ProxySecretHex
		raw, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(authPath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ipToMac := map[string]string{
		"192.0.2.130": "02:00:00:00:01:10",
		"192.0.2.119": "02:00:00:00:01:11",
		"192.0.2.188": "02:00:00:00:01:12",
	}
	site := testSiteConfig()
	mgr := NewManager(dir)
	deps := Deps{
		SiteConfig: func() *config.SiteConfig { return site },
		LookupMAC:  func(ip string) string { return ipToMac[ip] },
	}
	mux := http.NewServeMux()
	mgr.RegisterRoutes(mux, deps)
	mux.HandleFunc("/api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/v1/protected", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, map[string]any{"ok": true, "secret": "router-data"})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<!doctype html><html><body>HomeLab</body></html>"))
	})
	return mgr, mgr.Middleware(mux, deps), authPath, proxySecret
}

func makeProxiedReq(method, target, clientIP, proxySecret string, body []byte, proto string) *http.Request {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:51234"
	if clientIP != "" {
		req.Header.Set("X-Forwarded-For", clientIP)
	}
	if proxySecret != "" {
		req.Header.Set(ProxyHeaderName, proxySecret)
	}
	if proto != "" {
		req.Header.Set("X-Forwarded-Proto", proto)
	}
	return req
}

func (m *Manager) InvalidateCache() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.lastChecked = time.Time{}
	m.mu.Unlock()
}

// A half-installed console must never be open to the LAN, on the first request or later.
func TestAuthLockedUntilInitialized(t *testing.T) {
	for name, content := range map[string]string{"missing": "", "empty object": "{}", "no enabled": `{"iterations":1}`, "corrupt": "{x"} {
		mgr, h, authPath, _ := newTestAuthHandler(t, false)
		if content != "" {
			if err := os.WriteFile(authPath, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		mgr.InvalidateCache()
		for i := range 3 { // the 2nd and 3rd are answered from the cached config
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "192.0.2.188", "", nil, "https"))
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("%s: request %d got %d, want 401", name, i+1, rec.Code)
			}
		}
	}
}

// Damage while running must not keep a deliberately open console open.
func TestAuthLocksWhenDisabledConfigIsDamaged(t *testing.T) {
	mgr, h, authPath, _ := newTestAuthHandler(t, false)
	for _, step := range []struct {
		content string
		want    int
	}{{`{"enabled":false}`, http.StatusOK}, {`{"enabled":fal`, http.StatusUnauthorized}} {
		if err := os.WriteFile(authPath, []byte(step.content), 0o600); err != nil {
			t.Fatal(err)
		}
		mgr.InvalidateCache()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "192.0.2.188", "", nil, "https"))
		if rec.Code != step.want {
			t.Fatalf("%s: got %d, want %d", step.content, rec.Code, step.want)
		}
	}
}

// Trusting a MAC must follow the live neighbour table only.
func TestResolveClientMACIgnoresUnknownNeighbour(t *testing.T) {
	deps := Deps{
		SiteConfig: func() *config.SiteConfig { return &config.SiteConfig{LANSubnet: "192.0.2.0/24"} },
		LookupMAC:  func(string) string { return "" },
	}
	if got := resolveClientMAC("192.0.2.10", deps); got != "" {
		t.Fatalf("resolved %q without a neighbour entry", got)
	}
}

func TestAuthExplicitlyDisabled(t *testing.T) {
	mgr, h, authPath, _ := newTestAuthHandler(t, false)
	if err := os.WriteFile(authPath, []byte(`{"enabled":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mgr.InvalidateCache()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "192.0.2.188", "", nil, "https"))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 when explicitly disabled, got %d", rec.Code)
	}
}

func TestAuthFailClosedOnCorruptedFile(t *testing.T) {
	mgr, h, authPath, proxySecret := newTestAuthHandler(t, false)
	if err := os.WriteFile(authPath, []byte("{corrupted json"), 0o600); err != nil {
		t.Fatal(err)
	}
	mgr.InvalidateCache()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "192.0.2.130", proxySecret, nil, "https"))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected fail-closed 401 on corrupted auth.json, got %d", rec.Code)
	}
}

func TestAuthWhitelistProxyHeaderAndLoopbackIsolation(t *testing.T) {
	mgr, h, authPath, proxySecret := newTestAuthHandler(t, true)

	// 1. Direct loopback MUST be rejected on protected APIs while /api/v1/health stays readable.
	loopReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/protected", nil)
	loopReq.RemoteAddr = "127.0.0.1:44444"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, loopReq)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected direct loopback to be blocked with 401, got %d", rec.Code)
	}
	healthReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/health", nil)
	healthReq.RemoteAddr = "127.0.0.1:44444"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, healthReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected /api/v1/health to remain 200 on loopback, got %d", rec.Code)
	}

	// 2. Spoofed XFF without X-HL-Proxy MUST NOT bypass via whitelist.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "192.0.2.130", "", nil, "https"))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected spoofed XFF without X-HL-Proxy to fail with 401, got %d", rec.Code)
	}

	// 3. Valid X-HL-Proxy + whitelisted MAC bypasses login.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/auth/status", "192.0.2.130", proxySecret, nil, "https"))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 status, got %d", rec.Code)
	}
	var st map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st["authenticated"] != true || st["method"] != "whitelist" {
		t.Fatalf("expected whitelist auth, got %+v", st)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "192.0.2.119", proxySecret, nil, "https"))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected whitelisted Mac to access protected API, got %d", rec.Code)
	}

	// 4. Non-whitelisted LAN device is blocked on API but still gets SPA HTML + speed host.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "192.0.2.188", proxySecret, nil, "https"))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for non-whitelisted LAN device, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/", "192.0.2.188", proxySecret, nil, "https"))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for static index.html, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://speed.example/api/v1/health", "192.0.2.188", proxySecret, nil, "https"))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected speed.example health to remain accessible, got %d", rec.Code)
	}

	// 5. Wrong password rejected with 401.
	badLogin := makeProxiedReq(http.MethodPost, "https://console.example/api/v1/auth/login", "192.0.2.188", proxySecret, []byte(`{"password":"wrong"}`), "https")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, badLogin)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong password, got %d", rec.Code)
	}

	// 6. Correct password issues signed HttpOnly Secure cookie and unlocks API.
	okLogin := makeProxiedReq(http.MethodPost, "https://console.example/api/v1/auth/login", "192.0.2.188", proxySecret, []byte(`{"password":"TestSecret!2026"}`), "https")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, okLogin)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on correct password, got %d: %s", rec.Code, rec.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || !sessionCookie.Secure {
		t.Fatalf("expected HttpOnly+Secure session cookie, got %+v", sessionCookie)
	}

	authedReq := makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "192.0.2.188", proxySecret, nil, "https")
	authedReq.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, authedReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid cookie, got %d", rec.Code)
	}

	// Tampered cookie rejected.
	tampered := *sessionCookie
	tampered.Value = sessionCookie.Value[:len(sessionCookie.Value)-1] + "0"
	if tampered.Value == sessionCookie.Value {
		tampered.Value = sessionCookie.Value[:len(sessionCookie.Value)-1] + "1"
	}
	tamperedReq := makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "192.0.2.188", proxySecret, nil, "https")
	tamperedReq.AddCookie(&tampered)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, tamperedReq)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with tampered cookie, got %d", rec.Code)
	}

	// Logout bumps sessionVersion and invalidates old cookie.
	logoutReq := makeProxiedReq(http.MethodPost, "https://console.example/api/v1/auth/logout", "192.0.2.188", proxySecret, nil, "https")
	logoutReq.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, logoutReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d", rec.Code)
	}
	authedReq2 := makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "192.0.2.188", proxySecret, nil, "https")
	authedReq2.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, authedReq2)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout invalidated session version, got %d", rec.Code)
	}

	// 7. Deleting auth.json locks the console instead of opening it.
	if err := os.Remove(authPath); err != nil {
		t.Fatal(err)
	}
	mgr.InvalidateCache()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "192.0.2.188", proxySecret, nil, "https"))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after deleting auth.json, got %d", rec.Code)
	}
}

func TestAuthRateLimit(t *testing.T) {
	_, h, _, proxySecret := newTestAuthHandler(t, true)
	for i := 0; i < RateLimitMaxFails; i++ {
		req := makeProxiedReq(http.MethodPost, "http://192.0.2.1/api/v1/auth/login", "192.0.2.222", proxySecret, []byte(`{"password":"nope"}`), "http")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, rec.Code)
		}
	}
	req := makeProxiedReq(http.MethodPost, "http://192.0.2.1/api/v1/auth/login", "192.0.2.222", proxySecret, []byte(`{"password":"TestSecret!2026"}`), "http")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after %d failures, got %d", RateLimitMaxFails, rec.Code)
	}
}

func TestAuthEmptyProxySecretFailClosedAndSpoofedXFFRateLimit(t *testing.T) {
	mgr, h, authPath, _ := newTestAuthHandler(t, true)
	raw, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg.ProxySecretHex = ""
	raw2, _ := json.Marshal(cfg)
	if err := os.WriteFile(authPath, raw2, 0o600); err != nil {
		t.Fatal(err)
	}
	mgr.InvalidateCache()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "192.0.2.130", "", nil, "https"))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when proxySecretHex is empty, got %d", rec.Code)
	}

	for i := 0; i < RateLimitMaxFails; i++ {
		spoofIP := fmt.Sprintf("192.0.2.%d", 10+i)
		req := makeProxiedReq(http.MethodPost, "http://192.0.2.1/api/v1/auth/login", spoofIP, "", []byte(`{"password":"nope"}`), "http")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("spoofed attempt %d: expected 401, got %d", i+1, rec.Code)
		}
	}
	req := makeProxiedReq(http.MethodPost, "http://192.0.2.1/api/v1/auth/login", "192.0.2.250", "", []byte(`{"password":"TestSecret!2026"}`), "http")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on rotating spoofed XFF without X-HL-Proxy, got %d", rec.Code)
	}
}

func TestAuthChangePasswordAndInitCLI(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "auth.json")
	if err := RunInitFromReader(strings.NewReader("InitialPass!2026\n"), outPath, "02:00:00:00:01:20=Lab Box"); err != nil {
		t.Fatalf("RunInitFromReader: %v", err)
	}
	mgr := NewManager(filepath.Dir(outPath))
	if err := mgr.ChangePassword("wrong", "NewPass!2026"); err != ErrWrongPassword {
		t.Fatalf("expected ErrWrongPassword, got %v", err)
	}
	if err := mgr.ChangePassword("InitialPass!2026", "NewPass!2026"); err != nil {
		t.Fatalf("ChangePassword failed: %v", err)
	}
	// Re-running init CLI increments SessionVersion.
	if err := RunInitFromReader(strings.NewReader("RotatedPass!2026\n"), outPath, ""); err != nil {
		t.Fatalf("second RunInitFromReader: %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.SessionVersion != 3 {
		t.Fatalf("expected SessionVersion=3, got %d", cfg.SessionVersion)
	}
}

func TestHandlePasswordRateLimitMinLengthAndSessionRevocation(t *testing.T) {
	mgr, h, _, proxySecret := newTestAuthHandler(t, true)

	// Log in first to obtain a valid session cookie.
	loginReq := makeProxiedReq(http.MethodPost, "https://console.example/api/v1/auth/login", "192.0.2.188", proxySecret, []byte(`{"password":"TestSecret!2026"}`), "https")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, loginReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", rec.Code, rec.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("missing session cookie")
	}

	// Method not allowed and bad JSON.
	getPw := makeProxiedReq(http.MethodGet, "https://console.example/api/v1/auth/password", "192.0.2.188", proxySecret, nil, "https")
	getPw.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, getPw)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/v1/auth/password want 405, got %d", rec.Code)
	}

	badJSON := makeProxiedReq(http.MethodPost, "https://console.example/api/v1/auth/password", "192.0.2.188", proxySecret, []byte(`{bad`), "https")
	badJSON.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, badJSON)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json password change want 400, got %d", rec.Code)
	}

	// Short new password (< 8 chars) rejected with 400 bad_request.
	shortReq := makeProxiedReq(http.MethodPost, "https://console.example/api/v1/auth/password", "192.0.2.188", proxySecret, []byte(`{"currentPassword":"TestSecret!2026","newPassword":"short77"}`), "https")
	shortReq.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, shortReq)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("short password want 400, got %d: %s", rec.Code, rec.Body.String())
	}
	var shortResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &shortResp)
	if shortResp["code"] != httpx.CodeBadRequest || shortResp["error"] != "新密码长度至少 8 位" {
		t.Fatalf("unexpected short password response: %+v", shortResp)
	}

	// Empty new password rejected with 400 bad_request.
	emptyReq := makeProxiedReq(http.MethodPost, "https://console.example/api/v1/auth/password", "192.0.2.188", proxySecret, []byte(`{"currentPassword":"TestSecret!2026","newPassword":"   "}`), "https")
	emptyReq.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, emptyReq)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty password want 400, got %d", rec.Code)
	}

	// Wrong current password RateLimitMaxFails times triggers 429 rate_limited lockout for another IP.
	for i := 0; i < RateLimitMaxFails; i++ {
		wrongReq := makeProxiedReq(http.MethodPost, "https://console.example/api/v1/auth/password", "192.0.2.201", proxySecret, []byte(`{"currentPassword":"wrong-pass","newPassword":"ValidNewPass!2026"}`), "https")
		wrongReq.AddCookie(sessionCookie)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, wrongReq)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("attempt %d: want 400, got %d: %s", i+1, rec.Code, rec.Body.String())
		}
	}
	lockedReq := makeProxiedReq(http.MethodPost, "https://console.example/api/v1/auth/password", "192.0.2.201", proxySecret, []byte(`{"currentPassword":"TestSecret!2026","newPassword":"ValidNewPass!2026"}`), "https")
	lockedReq.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, lockedReq)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 lockout after %d wrong password changes, got %d: %s", RateLimitMaxFails, rec.Code, rec.Body.String())
	}
	var lockResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &lockResp)
	if lockResp["code"] != httpx.CodeRateLimited || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("unexpected 429 payload/headers: %+v Retry-After=%q", lockResp, rec.Header().Get("Retry-After"))
	}

	// Valid password change (>= 8 chars) succeeds, bumps SessionVersion, and revokes old cookie.
	var audited bool
	auditDeps := Deps{
		SiteConfig: func() *config.SiteConfig { return testSiteConfig() },
		RecordAudit: func(category, level, summary string, fields map[string]string) {
			if category == "security" && strings.Contains(summary, "已修改管理密码") {
				audited = true
			}
		},
	}
	okReq := makeProxiedReq(http.MethodPost, "https://console.example/api/v1/auth/password", "192.0.2.188", proxySecret, []byte(`{"currentPassword":"TestSecret!2026","newPassword":"ValidNewPass!2026"}`), "https")
	okReq.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	mgr.HandlePassword(rec, okReq, auditDeps)
	if rec.Code != http.StatusOK || !audited {
		t.Fatalf("valid password change failed: code=%d audited=%v body=%s", rec.Code, audited, rec.Body.String())
	}

	// Old session cookie MUST now be rejected (SessionVersion bumped).
	staleReq := makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "192.0.2.188", proxySecret, nil, "https")
	staleReq.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, staleReq)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old cookie to be revoked (401), got %d", rec.Code)
	}

	// Logging in with the new password succeeds.
	reloginReq := makeProxiedReq(http.MethodPost, "https://console.example/api/v1/auth/login", "192.0.2.188", proxySecret, []byte(`{"password":"ValidNewPass!2026"}`), "https")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, reloginReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("login with new password failed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAuthConfigParseAndEdgeCases(t *testing.T) {
	// ParseConfigBytes validation branches.
	badInputs := []string{
		`{invalid`,
		`{"enabled":true,"passwordAlgo":"md5"}`,
		`{"enabled":true,"saltHex":"00"}`,
		`{"enabled":true,"saltHex":"0011223344556677","hashHex":"00"}`,
		`{"enabled":true,"saltHex":"0011223344556677","hashHex":"` + strings.Repeat("aa", 32) + `","sessionSecretHex":"00"}`,
		`{"enabled":true,"saltHex":"0011223344556677","hashHex":"` + strings.Repeat("aa", 32) + `","sessionSecretHex":"` + strings.Repeat("bb", 16) + `","proxySecretHex":"00"}`,
	}
	for i, raw := range badInputs {
		if _, err := ParseConfigBytes([]byte(raw)); err == nil {
			t.Fatalf("case %d: expected ParseConfigBytes error for %s", i, raw)
		}
	}
	disabledCfg, err := ParseConfigBytes([]byte(`{"enabled":false}`))
	if err != nil || disabledCfg.enabled {
		t.Fatalf("disabled config parse: cfg=%+v err=%v", disabledCfg, err)
	}

	// NormalizeMAC edge cases.
	if NormalizeMAC("aa-bb-cc-dd-ee-ff") != "AA:BB:CC:DD:EE:FF" {
		t.Fatal("NormalizeMAC dash format failed")
	}
	if NormalizeMAC("bad") != "" || NormalizeMAC("zz:zz:zz:zz:zz:zz") != "" {
		t.Fatal("NormalizeMAC should reject invalid MACs")
	}

	// Nil manager edge cases.
	var nilMgr *Manager
	nilMgr.SetOnAuthMissing(func(string) {})
	if nilMgr.CurrentConfig(time.Now()) != nil {
		t.Fatal("nil manager CurrentConfig must be nil")
	}
	if err := nilMgr.BumpSessionVersion(); err != nil {
		t.Fatalf("nil manager BumpSessionVersion: %v", err)
	}
	if err := nilMgr.ChangePassword("a", "longpassword"); err != ErrUnavailable {
		t.Fatalf("nil manager ChangePassword: %v", err)
	}
	if dec := nilMgr.Evaluate(httptest.NewRequest(http.MethodGet, "/", nil), Deps{}); !dec.Authenticated || dec.Method != "disabled" {
		t.Fatalf("nil manager Evaluate: %+v", dec)
	}
	rec := httptest.NewRecorder()
	nilMgr.HandleLogin(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil), Deps{})
	if rec.Code != http.StatusOK {
		t.Fatalf("nil manager HandleLogin: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	nilMgr.HandlePassword(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/password", nil), Deps{})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil manager HandlePassword: %d", rec.Code)
	}

	// SetOnAuthMissing notification when auth.json is absent.
	dir := t.TempDir()
	mgr := NewManager(dir)
	var notifiedPath string
	mgr.SetOnAuthMissing(func(p string) { notifiedPath = p })
	if cfg := mgr.CurrentConfig(time.Now()); cfg == nil || !cfg.failClosed || !cfg.needsSetup {
		t.Fatalf("a missing auth.json must lock management, got %+v", cfg)
	}
	if notifiedPath != filepath.Join(dir, "auth.json") {
		t.Fatalf("expected onAuthMissing for auth.json, got %q", notifiedPath)
	}

	// VerifySessionToken malformed tokens & expired token.
	validCfg, err := BuildConfig("LongSecret!2026", nil)
	if err != nil {
		t.Fatal(err)
	}
	rawCfg, _ := json.Marshal(validCfg)
	parsed, err := ParseConfigBytes(rawCfg)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if mgr.VerifySessionToken(parsed, "bad", now) ||
		mgr.VerifySessionToken(parsed, "x1.1.2.3.4", now) ||
		mgr.VerifySessionToken(parsed, "v99.1.2."+strings.Repeat("a", 32)+"."+strings.Repeat("b", 64), now) {
		t.Fatal("malformed token must fail VerifySessionToken")
	}
	tok, err := mgr.SignSessionToken(parsed, now.Add(-SessionTTL-time.Hour), SessionTTL)
	if err != nil {
		t.Fatal(err)
	}
	if mgr.VerifySessionToken(parsed, tok, now) {
		t.Fatal("expired token must fail VerifySessionToken")
	}

	// Handler method checks & disabled login/logout.
	rec = httptest.NewRecorder()
	mgr.HandleStatus(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/status", nil), Deps{})
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("HandleStatus POST want 405, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	mgr.HandleLogin(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/login", nil), Deps{})
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("HandleLogin GET want 405, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	mgr.HandleLogin(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil), Deps{})
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "--init-auth") {
		t.Fatalf("HandleLogin before setup want 503 with a hint, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	mgr.HandleLogout(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/logout", nil), Deps{})
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("HandleLogout GET want 405, got %d", rec.Code)
	}
	// Disabled password change returns 400.
	_ = os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"enabled":false}`), 0o600)
	mgr.InvalidateCache()
	rec = httptest.NewRecorder()
	mgr.HandlePassword(rec, makeProxiedReq(http.MethodPost, "http://192.0.2.1/api/v1/auth/password", "192.0.2.5", "", []byte(`{"currentPassword":"x","newPassword":"ValidNewPass!2026"}`), "http"), Deps{})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("HandlePassword disabled want 400, got %d", rec.Code)
	}
	// Corrupted auth.json on a fresh manager triggers fail-closed 503 on HandleLogin.
	corruptDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(corruptDir, "auth.json"), []byte(`{corrupt`), 0o600)
	corruptMgr := NewManager(corruptDir)
	rec = httptest.NewRecorder()
	corruptMgr.HandleLogin(rec, makeProxiedReq(http.MethodPost, "http://192.0.2.1/api/v1/auth/login", "192.0.2.5", "", []byte(`{"password":"x"}`), "http"), Deps{})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("HandleLogin fail-closed want 503, got %d", rec.Code)
	}
	// BuildConfig rejects empty password.
	if _, err := BuildConfig("   ", nil); err == nil {
		t.Fatal("BuildConfig should reject empty password")
	}
}

func TestNormalizeTailscaleIP(t *testing.T) {
	valid := []struct{ in, want string }{
		{"100.64.0.1", "100.64.0.1"},
		{"  100.100.200.5  ", "100.100.200.5"},
		{"100.127.255.254", "100.127.255.254"},
	}
	for _, tc := range valid {
		if got := NormalizeTailscaleIP(tc.in); got != tc.want {
			t.Fatalf("NormalizeTailscaleIP(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	invalid := []string{
		"",
		"not-an-ip",
		"127.0.0.1",
		"192.0.2.1",
		"100.63.255.255",
		"100.128.0.1",
		"::1",
		"fd7a:115c:a1e0::1",
	}
	for _, in := range invalid {
		if got := NormalizeTailscaleIP(in); got != "" {
			t.Fatalf("NormalizeTailscaleIP(%q) = %q, want empty", in, got)
		}
	}
}

func TestTailscaleWhitelistAndSplitSessionTTL(t *testing.T) {
	mgr, h, authPath, proxySecret := newTestAuthHandler(t, true)

	// Add Tailscale whitelist entries and explicit TTL settings to auth.json.
	raw, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg.WhitelistTailscaleIPs = []WhitelistTailscaleEntry{
		{IP: "100.64.0.10", Label: "Test Phone TS"},
		{IP: "100.64.0.11", Label: "Test Laptop TS"},
		{IP: "192.0.2.99", Label: "Non-TS Ignored"},
	}
	cfg.SessionTTLHours = 24
	cfg.WhitelistSessionTTLHours = 360
	updated, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, updated, 0o600); err != nil {
		t.Fatal(err)
	}
	mgr.InvalidateCache()

	// 1. Whitelisted Tailscale IP with valid X-HL-Proxy auto-authenticates.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/auth/status", "100.64.0.10", proxySecret, nil, "https"))
	if rec.Code != http.StatusOK {
		t.Fatalf("Tailscale whitelist status want 200, got %d", rec.Code)
	}
	var st map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st["authenticated"] != true || st["method"] != "whitelist_tailscale" || st["label"] != "Test Phone TS" {
		t.Fatalf("unexpected Tailscale whitelist status: %+v", st)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "100.64.0.11", proxySecret, nil, "https"))
	if rec.Code != http.StatusOK {
		t.Fatalf("Tailscale whitelisted laptop want 200, got %d", rec.Code)
	}

	// 2. Spoofed Tailscale XFF without valid X-HL-Proxy MUST be rejected.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "100.64.0.10", "", nil, "https"))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("spoofed Tailscale XFF without proxy secret want 401, got %d", rec.Code)
	}

	// 3. Non-whitelisted Tailscale IP (e.g. non-whitelisted laptop) MUST be rejected.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodGet, "https://console.example/api/v1/protected", "100.64.0.99", proxySecret, nil, "https"))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("non-whitelisted Tailscale IP want 401, got %d", rec.Code)
	}

	// 4. Non-whitelisted device login receives 24h cookie + token TTL.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, makeProxiedReq(http.MethodPost, "https://console.example/api/v1/auth/login", "100.64.0.99", proxySecret, []byte(`{"password":"TestSecret!2026"}`), "https"))
	if rec.Code != http.StatusOK {
		t.Fatalf("non-whitelist login want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var nonWLResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &nonWLResp)
	if int(nonWLResp["sessionTtlSec"].(float64)) != int(SessionTTL.Seconds()) {
		t.Fatalf("non-whitelist sessionTtlSec = %v, want %d", nonWLResp["sessionTtlSec"], int(SessionTTL.Seconds()))
	}
	var nonWLCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookieName {
			nonWLCookie = c
		}
	}
	if nonWLCookie == nil || nonWLCookie.MaxAge != int(SessionTTL.Seconds()) {
		t.Fatalf("non-whitelist cookie MaxAge = %+v, want %d", nonWLCookie, int(SessionTTL.Seconds()))
	}
	parsed := mgr.CurrentConfig(time.Now())
	if !mgr.VerifySessionToken(parsed, nonWLCookie.Value, time.Now().Add(23*time.Hour)) {
		t.Fatal("non-whitelist token should still be valid at 23h")
	}
	if mgr.VerifySessionToken(parsed, nonWLCookie.Value, time.Now().Add(24*time.Hour+time.Minute)) {
		t.Fatal("non-whitelist token must expire after 24h")
	}

	// 5. Whitelisted device (Tailscale or LAN MAC) login receives 15-day cookie + token TTL.
	for _, clientIP := range []string{"100.64.0.10", "192.0.2.130"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, makeProxiedReq(http.MethodPost, "https://console.example/api/v1/auth/login", clientIP, proxySecret, []byte(`{"password":"TestSecret!2026"}`), "https"))
		if rec.Code != http.StatusOK {
			t.Fatalf("whitelist login (%s) want 200, got %d", clientIP, rec.Code)
		}
		var wlCookie *http.Cookie
		for _, c := range rec.Result().Cookies() {
			if c.Name == SessionCookieName {
				wlCookie = c
			}
		}
		if wlCookie == nil || wlCookie.MaxAge != int(WhitelistSessionTTL.Seconds()) {
			t.Fatalf("whitelist (%s) cookie MaxAge = %+v, want %d", clientIP, wlCookie, int(WhitelistSessionTTL.Seconds()))
		}
		if !mgr.VerifySessionToken(parsed, wlCookie.Value, time.Now().Add(14*24*time.Hour)) {
			t.Fatalf("whitelist (%s) token should still be valid at 14d", clientIP)
		}
		if mgr.VerifySessionToken(parsed, wlCookie.Value, time.Now().Add(15*24*time.Hour+time.Minute)) {
			t.Fatalf("whitelist (%s) token must expire after 15d", clientIP)
		}
	}

	// 6. Custom TTL clamping and preservation across BumpSessionVersion / ChangePassword.
	nonWLClamped, wlClamped := resolveSessionTTLs(72, 1000)
	if nonWLClamped != SessionTTL || wlClamped != MaxSessionTTL {
		t.Fatalf("resolveSessionTTLs(72, 1000) = (%v, %v), want (%v, %v)", nonWLClamped, wlClamped, SessionTTL, MaxSessionTTL)
	}
	nonWL12, wlFloor := resolveSessionTTLs(12, 4)
	if nonWL12 != 12*time.Hour || wlFloor != 12*time.Hour {
		t.Fatalf("resolveSessionTTLs(12, 4) = (%v, %v), want (12h, 12h)", nonWL12, wlFloor)
	}
	if err := mgr.BumpSessionVersion(); err != nil {
		t.Fatalf("BumpSessionVersion: %v", err)
	}
	if err := mgr.ChangePassword("TestSecret!2026", "NewSecret!2026"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	afterRaw, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	var afterCfg Config
	if err := json.Unmarshal(afterRaw, &afterCfg); err != nil {
		t.Fatal(err)
	}
	if len(afterCfg.WhitelistTailscaleIPs) != 3 || afterCfg.SessionTTLHours != 24 || afterCfg.WhitelistSessionTTLHours != 360 {
		t.Fatalf("new auth.json fields were not preserved: %+v", afterCfg)
	}
}

func TestAutheliaSSOFailClosedAndRoutes(t *testing.T) {
	// No auth.json created at all; onAuthMissing must NEVER fire in authelia mode.
	dir := t.TempDir()
	mgr := NewManager(dir)
	authMissingCalled := false
	mgr.SetOnAuthMissing(func(string) { authMissingCalled = true })

	site := &config.SiteConfig{
		PlatformMode:    "fnos-linux",
		LANSubnet:       "192.0.2.0/24",
		AllowedHosts:    []string{"homelab.example"},
		SpeedHosts:      []string{"speed.example"},
		TrustedProxyIPs: []string{"198.51.100.2/32"},
		Auth: config.AuthSiteConfig{
			Mode:              "authelia",
			AutheliaLogoutURL: "https://auth.example/logout",
			RequiredGroups:    []string{"admins"},
			ProxySecretEnv:    "TEST_AUTHELIA_PROXY_SECRET",
		},
	}
	site.Normalize()
	httpx.SetTrustedProxyMatcher(site.IsTrustedProxyIP)
	t.Cleanup(func() { httpx.SetTrustedProxyMatcher(nil) })

	var audited []string
	deps := Deps{
		SiteConfig: func() *config.SiteConfig { return site },
		RecordAudit: func(category, level, summary string, fields map[string]string) {
			audited = append(audited, summary+":"+fields["user"])
		},
	}

	mux := http.NewServeMux()
	mgr.RegisterRoutes(mux, deps)
	mux.HandleFunc("/api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/v1/protected", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, map[string]any{"ok": true, "secret": "nas-data"})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("SPA"))
	})
	h := mgr.Middleware(mux, deps)

	// 1. Missing HOMELAB_PROXY_SECRET -> fail-closed HTTP 503 on both Middleware and HandleStatus.
	t.Setenv("TEST_AUTHELIA_PROXY_SECRET", "")
	for _, path := range []string{"/api/v1/protected", "/api/v1/auth/status", "/"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = "198.51.100.2:41234"
		req.Host = "homelab.example"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("missing secret on %s: got %d, want 503 (%s)", path, rec.Code, rec.Body.String())
		}
	}
	// /api/v1/health stays accessible for systemd healthchecks even when secret is missing.
	reqHealth := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	reqHealth.RemoteAddr = "127.0.0.1:41234"
	recHealth := httptest.NewRecorder()
	h.ServeHTTP(recHealth, reqHealth)
	if recHealth.Code != http.StatusOK {
		t.Fatalf("/api/v1/health got %d, want 200", recHealth.Code)
	}

	// Set valid 32-byte hex proxy secret.
	secretHex := strings.Repeat("ab", 32)
	t.Setenv("TEST_AUTHELIA_PROXY_SECRET", secretHex)

	makeSSO := func(method, path, host, peer, secret, user, name, email, groups string) *http.Request {
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = peer
		req.Host = host
		req.Header.Set("X-Forwarded-For", "192.0.2.50")
		req.Header.Set("X-Forwarded-Proto", "https")
		if secret != "" {
			req.Header.Set(ProxyHeaderName, secret)
		}
		if user != "" {
			req.Header.Set(HeaderRemoteUser, user)
		}
		if name != "" {
			req.Header.Set(HeaderRemoteName, name)
		}
		if email != "" {
			req.Header.Set(HeaderRemoteEmail, email)
		}
		if groups != "" {
			req.Header.Set(HeaderRemoteGroups, groups)
		}
		return req
	}

	// 2. Valid trusted proxy + X-HL-Proxy + Remote-User + admins group -> 200 on status, API, and static SPA.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, makeSSO(http.MethodGet, "/api/v1/auth/status", "homelab.example", "198.51.100.2:41234", secretHex, "alice", "Alice Admin", "alice@example", "users, admins"))
	if rec.Code != http.StatusOK {
		t.Fatalf("valid auth/status got %d (%s)", rec.Code, rec.Body.String())
	}
	var st map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st["authenticated"] != true || st["authMode"] != "authelia" || st["method"] != "authelia" ||
		st["user"] != "alice" || st["displayName"] != "Alice Admin" || st["email"] != "alice@example" ||
		st["logoutUrl"] != "https://auth.example/logout" || st["passwordChangeSupported"] != false {
		t.Fatalf("unexpected auth/status payload: %+v", st)
	}
	recAPI := httptest.NewRecorder()
	h.ServeHTTP(recAPI, makeSSO(http.MethodGet, "/api/v1/protected", "homelab.example", "198.51.100.2:41234", secretHex, "alice", "Alice Admin", "alice@example", "admins"))
	if recAPI.Code != http.StatusOK {
		t.Fatalf("valid protected API got %d (%s)", recAPI.Code, recAPI.Body.String())
	}

	// 3. Untrusted peer or bad X-HL-Proxy -> 401 on protected API AND static SPA; 200 authenticated:false on status.
	for _, tc := range []struct {
		name, peer, sec, user string
	}{
		{"untrusted peer", "198.51.100.9:51234", secretHex, "alice"},
		{"wrong secret", "198.51.100.2:41234", strings.Repeat("cd", 32), "alice"},
		{"missing secret header", "127.0.0.1:41234", "", "alice"},
		{"missing Remote-User", "198.51.100.2:41234", secretHex, ""},
	} {
		for _, p := range []string{"/api/v1/protected", "/"} {
			r := httptest.NewRecorder()
			h.ServeHTTP(r, makeSSO(http.MethodGet, p, "homelab.example", tc.peer, tc.sec, tc.user, "", "", "admins"))
			if r.Code != http.StatusUnauthorized {
				t.Fatalf("%s on %s: got %d, want 401 (%s)", tc.name, p, r.Code, r.Body.String())
			}
		}
	}

	// 4. IsSpeedHost MUST NOT bypass Authelia check!
	recSpeed := httptest.NewRecorder()
	h.ServeHTTP(recSpeed, makeSSO(http.MethodGet, "/api/v1/protected", "speed.example", "198.51.100.2:41234", "", "", "", "", ""))
	if recSpeed.Code != http.StatusUnauthorized {
		t.Fatalf("IsSpeedHost bypass in authelia mode: got %d, want 401", recSpeed.Code)
	}

	// 5. Valid X-HL-Proxy + Remote-User failing requiredGroups:
	//    - GET/HEAD on static SPA ("/") returns 200 so React mounts and displays <SsoForbiddenGate />.
	//    - /api/v1/auth/status, /api/v1/protected, and non-GET/HEAD "/" return 403 JSON with forbidden=true.
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		rSPA := httptest.NewRecorder()
		h.ServeHTTP(rSPA, makeSSO(method, "/", "homelab.example", "198.51.100.2:41234", secretHex, "bob", "Bob Guest", "bob@example", "guests"))
		if rSPA.Code != http.StatusOK {
			t.Fatalf("group mismatch %s /: got %d, want 200 so SPA mounts SsoForbiddenGate", method, rSPA.Code)
		}
	}
	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodGet, "/api/v1/auth/status"},
		{http.MethodGet, "/api/v1/protected"},
		{http.MethodPost, "/"},
	} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, makeSSO(tc.method, tc.path, "homelab.example", "198.51.100.2:41234", secretHex, "bob", "Bob Guest", "bob@example", "guests"))
		if r.Code != http.StatusForbidden {
			t.Fatalf("group mismatch on %s %s: got %d, want 403 (%s)", tc.method, tc.path, r.Code, r.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["ok"] != false || body["authenticated"] != false || body["forbidden"] != true ||
			body["authMode"] != "authelia" || body["user"] != "bob" || body["displayName"] != "Bob Guest" ||
			body["logoutUrl"] != "https://auth.example/logout" {
			t.Fatalf("unexpected 403 group-mismatch payload on %s %s: %+v", tc.method, tc.path, body)
		}
	}

	// 6. Login & Password return 403; Logout returns 200 with redirectUrl and records audit (zero auth.json touched).
	for _, p := range []string{"/api/v1/auth/login", "/api/v1/auth/password"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, makeSSO(http.MethodPost, p, "homelab.example", "198.51.100.2:41234", secretHex, "alice", "Alice", "", "admins"))
		if r.Code != http.StatusForbidden {
			t.Fatalf("POST %s in authelia mode: got %d, want 403", p, r.Code)
		}
	}
	recLogout := httptest.NewRecorder()
	h.ServeHTTP(recLogout, makeSSO(http.MethodPost, "/api/v1/auth/logout", "homelab.example", "198.51.100.2:41234", secretHex, "alice", "Alice", "", "admins"))
	if recLogout.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/auth/logout got %d (%s)", recLogout.Code, recLogout.Body.String())
	}
	var lo map[string]any
	if err := json.Unmarshal(recLogout.Body.Bytes(), &lo); err != nil {
		t.Fatal(err)
	}
	if lo["ok"] != true || lo["redirectUrl"] != "https://auth.example/logout" {
		t.Fatalf("unexpected logout payload: %+v", lo)
	}
	if len(audited) != 1 || audited[0] != "Authelia 会话登出:alice" {
		t.Fatalf("expected authelia logout audit, got %v", audited)
	}
	if authMissingCalled {
		t.Fatal("authelia mode must NEVER invoke onAuthMissing or require auth.json")
	}
}
