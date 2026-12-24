package dockerctl

import (
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"homelab-agent/internal/httpx"
	"homelab-agent/internal/model"
)

// CaddyRoute describes one site block parsed from a read-only Caddyfile.
type CaddyRoute struct {
	Hosts     []string `json:"hosts"`
	Upstreams []string `json:"upstreams"`
	Imports   []string `json:"imports,omitempty"`
	Kind      string   `json:"kind"` // proxy | static | redirect | other
	Streaming bool     `json:"streaming,omitempty"`
}

// ReadFixedFile reads a regular non-symlink file at path up to limit bytes.
func ReadFixedFile(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("not a regular file within the size limit")
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("not a regular file within the size limit")
	}
	return b, nil
}

func isWildcardHosts(hosts []string) bool {
	for _, h := range hosts {
		trimmed := strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
		if strings.HasPrefix(trimmed, "*.") || trimmed == "*" {
			return true
		}
	}
	return false
}

func appendUniqueStr(dst []string, val string) []string {
	if val == "" {
		return dst
	}
	for _, cur := range dst {
		if cur == val {
			return dst
		}
	}
	return append(dst, val)
}

func applyCaddyRouteDirective(rt *CaddyRoute, f []string, allowImport bool) {
	if rt == nil || len(f) == 0 {
		return
	}
	switch f[0] {
	case "reverse_proxy":
		rt.Kind = "proxy"
		for _, up := range f[1:] {
			if strings.HasPrefix(up, "/") || strings.HasPrefix(up, "@") || strings.HasPrefix(up, "-") ||
				strings.Contains(up, "{") || up == "*" {
				continue
			}
			rt.Upstreams = appendUniqueStr(rt.Upstreams, up)
		}
	case "import":
		if allowImport && len(f) > 1 {
			rt.Imports = appendUniqueStr(rt.Imports, f[1])
		}
	case "file_server", "root":
		if rt.Kind == "other" {
			rt.Kind = "static"
		}
	case "redir":
		if rt.Kind == "other" {
			rt.Kind = "redirect"
		}
	case "flush_interval":
		if len(f) > 1 && f[1] == "-1" {
			rt.Streaming = true
		}
	}
}

// ParseCaddyfile extracts site route summaries and named snippets without exposing secrets.
// Supports both legacy top-level site blocks and wildcard site blocks containing nested
// `@matcher host <fqdn>` + `handle @matcher { ... }` routes (never capturing headers or env secrets).
func ParseCaddyfile(src []byte) (routes []CaddyRoute, snippets []string) {
	depth := 0
	var cur *CaddyRoute
	inWildcard := false
	wildcardHasChildren := false
	matchers := map[string][]string{}
	var child *CaddyRoute
	childDepth := 0
	pendingMatcher := ""
	pendingMatcherDepth := 0

	for _, raw := range strings.Split(string(src), "\n") {
		line := strings.TrimSpace(raw)
		if i := strings.Index(line, "#"); i == 0 || i > 0 && (line[i-1] == ' ' || line[i-1] == '\t') {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		// Handle single-line blocks such as `handle @svc { reverse_proxy app:8080 }` or `handle { abort }`.
		if !strings.HasSuffix(line, "{") && strings.Contains(line, "{") && strings.HasSuffix(line, "}") {
			openIdx := strings.IndexByte(line, '{')
			head := strings.TrimSpace(line[:openIdx])
			inner := strings.TrimSpace(strings.TrimSuffix(line[openIdx+1:], "}"))
			if inWildcard && depth == 1 && child == nil {
				hf := strings.Fields(head)
				if len(hf) >= 2 && hf[0] == "handle" && strings.HasPrefix(hf[1], "@") {
					if hosts := matchers[hf[1]]; len(hosts) > 0 {
						rt := CaddyRoute{Hosts: append([]string(nil), hosts...), Upstreams: []string{}, Kind: "other"}
						applyCaddyRouteDirective(&rt, strings.Fields(inner), true)
						if len(routes) < 200 {
							routes = append(routes, rt)
						}
						wildcardHasChildren = true
					}
				}
			} else if child != nil {
				applyCaddyRouteDirective(child, strings.Fields(inner), true)
			}
			continue
		}

		opens := strings.HasSuffix(line, "{")
		head := strings.TrimSpace(strings.TrimSuffix(line, "{"))
		if depth == 0 && opens {
			switch {
			case head == "": // global options
			case strings.HasPrefix(head, "(") && strings.HasSuffix(head, ")"):
				snippets = append(snippets, strings.Trim(head, "()"))
			default:
				cur = &CaddyRoute{Hosts: []string{}, Upstreams: []string{}, Kind: "other"}
				cur.Hosts = append(cur.Hosts, strings.FieldsFunc(head, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })...)
				inWildcard = isWildcardHosts(cur.Hosts)
				wildcardHasChildren = false
				matchers = map[string][]string{}
			}
		} else if cur != nil && depth >= 1 {
			f := strings.Fields(head)
			switch {
			case pendingMatcher != "" && depth > pendingMatcherDepth:
				if len(f) >= 2 && f[0] == "host" {
					matchers[pendingMatcher] = append(matchers[pendingMatcher], f[1:]...)
				}
			case inWildcard && depth == 1 && child == nil:
				if len(f) >= 3 && strings.HasPrefix(f[0], "@") && f[1] == "host" {
					matchers[f[0]] = append([]string(nil), f[2:]...)
				} else if opens && len(f) == 1 && strings.HasPrefix(f[0], "@") {
					pendingMatcher = f[0]
					pendingMatcherDepth = depth
				} else if opens && len(f) >= 2 && f[0] == "handle" && strings.HasPrefix(f[1], "@") {
					if hosts := matchers[f[1]]; len(hosts) > 0 {
						child = &CaddyRoute{Hosts: append([]string(nil), hosts...), Upstreams: []string{}, Kind: "other"}
						childDepth = depth
					}
				} else if !opens {
					applyCaddyRouteDirective(cur, f, true)
				}
			case child != nil && depth > childDepth:
				applyCaddyRouteDirective(child, f, true)
			case !inWildcard:
				applyCaddyRouteDirective(cur, f, depth == 1)
			}
		}
		if opens {
			depth++
		}
		if line == "}" && depth > 0 {
			depth--
			if pendingMatcher != "" && depth == pendingMatcherDepth {
				pendingMatcher = ""
			}
			if child != nil && depth == childDepth {
				if len(routes) < 200 {
					routes = append(routes, *child)
				}
				child = nil
				wildcardHasChildren = true
			}
			if depth == 0 && cur != nil {
				if (!inWildcard || !wildcardHasChildren) && len(routes) < 200 {
					routes = append(routes, *cur)
				}
				cur = nil
				inWildcard = false
				wildcardHasChildren = false
				matchers = nil
			}
		}
	}
	return routes, snippets
}

var (
	caddyHostName     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
	caddyUpstreamName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

// ValidCaddyUpstream validates that s is a loopback/private IP or container name with port.
func ValidCaddyUpstream(s string) bool {
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return false
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return caddyUpstreamName.MatchString(host)
}

// CaddySnippet renders a pasteable Caddyfile reverse_proxy block.
func CaddySnippet(host, upstream string, streaming, useTLSImport bool) string {
	var b strings.Builder
	b.WriteString(host + " {\n")
	if useTLSImport {
		b.WriteString("\timport cf_tls\n")
	}
	if streaming {
		b.WriteString("\treverse_proxy " + upstream + " {\n\t\tflush_interval -1\n\t}\n")
	} else {
		b.WriteString("\treverse_proxy " + upstream + "\n")
	}
	b.WriteString("}\n")
	return b.String()
}

// HandleCaddyRoutes serves read-only Caddyfile routes or generates a validated route snippet.
func HandleCaddyRoutes(w http.ResponseWriter, r *http.Request, caddyPath string) {
	if r.Method != http.MethodGet {
		httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	src, err := ReadFixedFile(caddyPath, 256<<10)
	if err != nil {
		httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "无法读取 Caddy 配置")
		return
	}
	routes, snippets := ParseCaddyfile(src)
	q := r.URL.Query()
	host, upstream := strings.ToLower(strings.TrimSpace(q.Get("host"))), strings.ToLower(strings.TrimSpace(q.Get("upstream")))
	if host == "" && upstream == "" {
		httpx.WriteJSON(w, map[string]any{"routes": routes})
		return
	}
	if !caddyHostName.MatchString(host) || len(host) > 253 {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "域名格式无效")
		return
	}
	if !ValidCaddyUpstream(upstream) {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "上游需为内网地址或容器名加端口")
		return
	}
	for _, rt := range routes {
		for _, h := range rt.Hosts {
			if strings.EqualFold(strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://"), host) {
				httpx.WriteAPIError(w, http.StatusConflict, httpx.CodeConflict, "该域名已有路由")
				return
			}
		}
	}
	hasTLS := false
	for _, s := range snippets {
		hasTLS = hasTLS || s == "cf_tls"
	}
	httpx.WriteJSON(w, map[string]any{"snippet": CaddySnippet(host, upstream, q.Get("streaming") == "1", hasTLS), "file": "deploy/Caddyfile"})
}

type caddyAccessAcc struct {
	hosts               []string
	mainUpstream        string
	fallbackUpstream    string
	hasAuth             bool
	hasBypassBeforeAuth bool
	hasTailnetOnly      bool
	pathMatchers        map[string][]string
	bypassScopes        []string
	handlePathDepth     int
}

func (a *caddyAccessAcc) applyFields(f []string, depth int, opens bool) {
	if len(f) == 0 {
		return
	}
	switch f[0] {
	case "import":
		if len(f) > 1 && strings.Contains(strings.ToLower(f[1]), "auth") {
			a.hasAuth = true
		}
	case "forward_auth":
		a.hasAuth = true
	case "remote_ip":
		for _, tok := range f[1:] {
			if strings.Contains(tok, "100.64.0.0/10") || strings.HasPrefix(tok, "100.64.") {
				a.hasTailnetOnly = true
			}
		}
	case "handle_path":
		if opens && a.handlePathDepth == 0 {
			a.handlePathDepth = depth
		}
	case "reverse_proxy":
		var matcherRef string
		var upstream string
		for _, tok := range f[1:] {
			if strings.HasPrefix(tok, "@") && matcherRef == "" {
				matcherRef = tok
				continue
			}
			if strings.HasPrefix(tok, "/") || strings.HasPrefix(tok, "-") || strings.Contains(tok, "{") || tok == "*" {
				continue
			}
			if upstream == "" {
				upstream = tok
			}
		}
		if upstream != "" {
			if a.fallbackUpstream == "" {
				a.fallbackUpstream = upstream
			}
			if matcherRef == "" && a.handlePathDepth == 0 {
				a.mainUpstream = upstream
			}
		}
		if !a.hasAuth && (matcherRef != "" || a.handlePathDepth > 0) {
			a.hasBypassBeforeAuth = true
			if paths := a.pathMatchers[matcherRef]; len(paths) > 0 {
				for _, p := range paths {
					a.bypassScopes = appendUniqueStr(a.bypassScopes, p)
				}
			}
		}
	default:
		// Capture safe path or tailnet remote_ip matcher tokens only (never headers, cookies, or secrets).
		if len(f) >= 3 && strings.HasPrefix(f[0], "@") && f[1] == "remote_ip" {
			for _, tok := range f[2:] {
				if strings.Contains(tok, "100.64.0.0/10") || strings.HasPrefix(tok, "100.64.") {
					a.hasTailnetOnly = true
				}
			}
		} else if len(f) >= 3 && strings.HasPrefix(f[0], "@") && f[1] == "path" {
			if a.pathMatchers == nil {
				a.pathMatchers = make(map[string][]string)
			}
			for _, p := range f[2:] {
				if strings.HasPrefix(p, "/") {
					a.pathMatchers[f[0]] = appendUniqueStr(a.pathMatchers[f[0]], p)
				}
			}
		}
	}
}

func isAutheliaUpstream(upstream, autheliaContainer string) bool {
	upHost := strings.TrimSpace(upstream)
	if h, _, err := net.SplitHostPort(upHost); err == nil {
		upHost = h
	}
	upHost = strings.ToLower(strings.Trim(upHost, "[]"))
	if upHost == "" {
		return false
	}
	if upHost == "authelia" || strings.Contains(upHost, "authelia") {
		return true
	}
	if ac := strings.ToLower(strings.TrimSpace(autheliaContainer)); ac != "" && upHost == ac {
		return true
	}
	return false
}

func (a *caddyAccessAcc) build(autheliaContainer string) []model.CaddyAccessRoute {
	upstream := a.mainUpstream
	if upstream == "" {
		upstream = a.fallbackUpstream
	}
	if upstream == "" || len(a.hosts) == 0 {
		return nil
	}
	auth := "public"
	switch {
	case a.hasAuth && a.hasBypassBeforeAuth:
		auth = "mixed"
	case a.hasAuth:
		auth = "sso"
	case isAutheliaUpstream(upstream, autheliaContainer):
		auth = "sso-portal"
	case a.hasTailnetOnly:
		auth = "tailnet"
	}
	scope := ""
	if auth == "mixed" && len(a.bypassScopes) > 0 {
		scope = strings.Join(a.bypassScopes, " ")
		if len(scope) > 64 {
			scope = scope[:61] + "..."
		}
	}
	out := make([]model.CaddyAccessRoute, 0, len(a.hosts))
	for _, rawHost := range a.hosts {
		host := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(rawHost), "https://"), "http://")
		if host == "" || net.ParseIP(strings.Trim(host, "[]")) != nil {
			continue
		}
		out = append(out, model.CaddyAccessRoute{
			Host:     host,
			Upstream: upstream,
			Auth:     auth,
			Scope:    scope,
		})
	}
	return out
}

// ParseCaddyfileAccessRoutes extracts secret-free HTTPS route and auth-policy metadata from a Caddyfile.
// Classifies each route as "sso", "mixed", "sso-portal", "app-auth", "tailnet", or "public".
func ParseCaddyfileAccessRoutes(raw string) []model.CaddyAccessRoute {
	return ParseCaddyfileAccessRoutesFor(raw, "")
}

// ParseCaddyfileAccessRoutesFor parses Caddyfile routes with an optional configured Authelia container name.
func ParseCaddyfileAccessRoutesFor(raw, autheliaContainer string) []model.CaddyAccessRoute {
	out := make([]model.CaddyAccessRoute, 0)
	depth := 0
	inWildcard := false
	wildcardHasChildren := false
	wildcardStartIdx := 0
	matchers := map[string][]string{}
	pendingMatcher := ""
	pendingMatcherDepth := 0
	var top *caddyAccessAcc
	var child *caddyAccessAcc
	childDepth := 0

	appendAcc := func(acc *caddyAccessAcc) {
		if acc == nil || len(out) >= 200 {
			return
		}
		for _, r := range acc.build(autheliaContainer) {
			if len(out) < 200 {
				out = append(out, r)
			}
		}
	}

	finalizeWildcardAuth := func(startIdx int) {
		if startIdx < 0 || startIdx >= len(out) {
			return
		}
		hasSSO := false
		for i := startIdx; i < len(out); i++ {
			if out[i].Auth == "sso" || out[i].Auth == "mixed" || out[i].Auth == "sso-portal" {
				hasSSO = true
				break
			}
		}
		if !hasSSO {
			return
		}
		for i := startIdx; i < len(out); i++ {
			if out[i].Auth == "public" {
				out[i].Auth = "app-auth"
			}
		}
	}

	for _, lineRaw := range strings.Split(raw, "\n") {
		line := strings.TrimSpace(lineRaw)
		if i := strings.Index(line, "#"); i == 0 || i > 0 && (line[i-1] == ' ' || line[i-1] == '\t') {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		if !strings.HasSuffix(line, "{") && strings.Contains(line, "{") && strings.HasSuffix(line, "}") {
			openIdx := strings.IndexByte(line, '{')
			head := strings.TrimSpace(line[:openIdx])
			inner := strings.TrimSpace(strings.TrimSuffix(line[openIdx+1:], "}"))
			if inWildcard && depth == 1 && child == nil {
				hf := strings.Fields(head)
				if len(hf) >= 2 && hf[0] == "handle" && strings.HasPrefix(hf[1], "@") {
					if hosts := matchers[hf[1]]; len(hosts) > 0 {
						acc := &caddyAccessAcc{hosts: append([]string(nil), hosts...)}
						acc.applyFields(strings.Fields(inner), depth+1, false)
						appendAcc(acc)
						wildcardHasChildren = true
					}
				}
			} else if child != nil {
				child.applyFields(strings.Fields(inner), depth, false)
			} else if top != nil && !inWildcard {
				top.applyFields(strings.Fields(inner), depth, false)
			}
			continue
		}

		opens := strings.HasSuffix(line, "{")
		head := strings.TrimSpace(strings.TrimSuffix(line, "{"))
		if depth == 0 && opens {
			if head != "" && !(strings.HasPrefix(head, "(") && strings.HasSuffix(head, ")")) {
				hosts := strings.FieldsFunc(head, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
				top = &caddyAccessAcc{hosts: hosts}
				inWildcard = isWildcardHosts(hosts)
				wildcardHasChildren = false
				wildcardStartIdx = len(out)
				matchers = map[string][]string{}
			}
		} else if top != nil && depth >= 1 {
			f := strings.Fields(head)
			switch {
			case pendingMatcher != "" && depth > pendingMatcherDepth:
				if len(f) >= 2 && f[0] == "host" {
					matchers[pendingMatcher] = append(matchers[pendingMatcher], f[1:]...)
				}
			case inWildcard && depth == 1 && child == nil:
				if len(f) >= 3 && strings.HasPrefix(f[0], "@") && f[1] == "host" {
					matchers[f[0]] = append([]string(nil), f[2:]...)
				} else if opens && len(f) == 1 && strings.HasPrefix(f[0], "@") {
					pendingMatcher = f[0]
					pendingMatcherDepth = depth
				} else if opens && len(f) >= 2 && f[0] == "handle" && strings.HasPrefix(f[1], "@") {
					if hosts := matchers[f[1]]; len(hosts) > 0 {
						child = &caddyAccessAcc{hosts: append([]string(nil), hosts...)}
						childDepth = depth
					}
				}
			case child != nil && depth > childDepth:
				child.applyFields(f, depth, opens)
			case !inWildcard:
				top.applyFields(f, depth, opens)
			}
		}

		if opens {
			depth++
		}
		if line == "}" && depth > 0 {
			depth--
			if pendingMatcher != "" && depth == pendingMatcherDepth {
				pendingMatcher = ""
			}
			if child != nil && child.handlePathDepth > 0 && depth <= child.handlePathDepth {
				child.handlePathDepth = 0
			}
			if child != nil && depth == childDepth {
				appendAcc(child)
				child = nil
				wildcardHasChildren = true
			}
			if depth == 0 && top != nil {
				if !inWildcard || !wildcardHasChildren {
					appendAcc(top)
				}
				if inWildcard && wildcardHasChildren {
					finalizeWildcardAuth(wildcardStartIdx)
				}
				top = nil
				inWildcard = false
				wildcardHasChildren = false
				matchers = nil
			}
		}
	}
	return out
}
