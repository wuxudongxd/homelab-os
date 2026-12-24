package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab-agent/internal/config"
)

type accessRoundTripFunc func(*http.Request) (*http.Response, error)

func (f accessRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func muxStdoutPayload(body string) []byte {
	var buf bytes.Buffer
	b := []byte(body)
	var hdr [8]byte
	hdr[0] = 1
	binary.BigEndian.PutUint32(hdr[4:8], uint32(len(b)))
	buf.Write(hdr[:])
	buf.Write(b)
	return buf.Bytes()
}

func TestNetworkAccessVisitorDetection(t *testing.T) {
	site := config.Default()
	site.LANSubnet = "192.0.2.0/24"
	site.TrustedProxyIPs = []string{"192.0.2.2/32"}
	site.Normalize()

	// 1. Tailscale visitor through trusted proxy
	reqTS := httptest.NewRequest(http.MethodGet, "https://console.lab.example.com/api/v1/network/access", nil)
	reqTS.RemoteAddr = "192.0.2.2:54321"
	reqTS.Header.Set("X-Forwarded-For", "100.64.0.88")
	reqTS.Header.Set("X-Forwarded-Host", "console.lab.example.com")
	reqTS.Header.Set("Remote-User", "alice")
	vTS := detectNetworkAccessVisitor(reqTS, site)
	if vTS.Via != "tailscale" || vTS.ClientIP != "100.64.0.88" || vTS.TargetHost != "console.lab.example.com" || vTS.User != "alice" {
		t.Fatalf("unexpected tailscale visitor: %+v", vTS)
	}

	// 2. LAN visitor through trusted proxy
	reqLAN := httptest.NewRequest(http.MethodGet, "https://console.lab.example.com/api/v1/network/access", nil)
	reqLAN.RemoteAddr = "192.0.2.2:54322"
	reqLAN.Header.Set("X-Forwarded-For", "192.0.2.55")
	vLAN := detectNetworkAccessVisitor(reqLAN, site)
	if vLAN.Via != "lan" || vLAN.ClientIP != "192.0.2.55" {
		t.Fatalf("unexpected lan visitor: %+v", vLAN)
	}

	// 3. Direct loopback visitor
	reqLocal := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4180/api/v1/network/access", nil)
	reqLocal.RemoteAddr = "127.0.0.1:50000"
	vLocal := detectNetworkAccessVisitor(reqLocal, site)
	if vLocal.Via != "local" || vLocal.ClientIP != "127.0.0.1" {
		t.Fatalf("unexpected local visitor: %+v", vLocal)
	}

	// 4. Untrusted peer spoofing X-Forwarded-For & Remote-User must be ignored
	reqSpoof := httptest.NewRequest(http.MethodGet, "http://198.51.100.9/api/v1/network/access", nil)
	reqSpoof.RemoteAddr = "198.51.100.9:51111"
	reqSpoof.Header.Set("X-Forwarded-For", "100.64.0.1")
	reqSpoof.Header.Set("Remote-User", "spoofed-admin")
	vSpoof := detectNetworkAccessVisitor(reqSpoof, site)
	if vSpoof.Via != "unknown" || vSpoof.ClientIP != "198.51.100.9" || vSpoof.User != "" {
		t.Fatalf("untrusted spoofed headers must be ignored, got %+v", vSpoof)
	}
}

func TestNetworkAccessEndpointFullAndDegraded(t *testing.T) {
	a, mux, cleanup := newTestFNOSAgent(t)
	defer cleanup()

	// Method gate: non-GET -> 405
	postRec := httptest.NewRecorder()
	mux.ServeHTTP(postRec, httptest.NewRequest(http.MethodPost, "/api/v1/network/access", nil))
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/v1/network/access status = %d, want 405", postRec.Code)
	}

	// Degraded mode (no docker client, missing Caddyfile): returns 200 with safe empty arrays
	degRec := httptest.NewRecorder()
	mux.ServeHTTP(degRec, httptest.NewRequest(http.MethodGet, "/api/v1/network/access", nil))
	if degRec.Code != http.StatusOK {
		t.Fatalf("degraded GET /api/v1/network/access status = %d", degRec.Code)
	}
	var deg NetworkAccessPayload
	if err := json.Unmarshal(degRec.Body.Bytes(), &deg); err != nil {
		t.Fatalf("decode degraded payload: %v", err)
	}
	if !deg.OK || deg.Netcheck.Available || deg.Netcheck.NATType != "unknown" || deg.Tailscale.Peers == nil || deg.Tailscale.Serves == nil || deg.Caddy.Routes == nil || deg.Certs == nil {
		t.Fatalf("unexpected degraded payload: %+v", deg)
	}

	// Configure Caddyfile + Corefile + inbound relay config + site metadata + mock Docker Engine socket.
	caddyPath := filepath.Join(a.life.cfg.DataDir, "Caddyfile")
	caddySrc := `*.lab.example.com {
	@dash host dash.lab.example.com
	handle @dash {
		import authelia
		reverse_proxy homepage:3000
	}
	@files host files.lab.example.com
	handle @files {
		route {
			@dl path /d/*
			reverse_proxy @dl openlist:5244
			import authelia
			reverse_proxy openlist:5244
		}
	}
	@accel host accel.lab.example.com
	handle @accel {
		import authelia
		reverse_proxy 192.0.2.50:80
	}
}`
	if err := os.WriteFile(caddyPath, []byte(caddySrc), 0o600); err != nil {
		t.Fatal(err)
	}
	corefilePath := filepath.Join(a.life.cfg.DataDir, "Corefile")
	if err := os.WriteFile(corefilePath, []byte("lab.example.com {\n  template IN A {\n    answer \"{{ .Name }} 10 IN A 100.64.0.99\"\n  }\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	relayCfgPath := filepath.Join(a.life.cfg.DataDir, "relay.json")
	if err := os.WriteFile(relayCfgPath, []byte(`{"inbounds":[{"type":"vless","listen_port":2443,"tls":{"enabled":true,"reality":{"enabled":true}}}],"outbounds":[{"type":"direct","tag":"to-caddy"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	site := a.siteConfig()
	site.CaddyfilePath = caddyPath
	site.TrustedProxyIPs = []string{"192.0.2.2/32"}
	site.Containers = map[string]config.ContainerInfo{
		"homepage": {Role: "导航首页", WebURL: "https://dash.lab.example.com"},
	}
	site.SpecialNodes = []config.SpecialTopoNodeConfig{
		{ID: "accel-box", Name: "加速旁路由", Role: "game-accelerator", IP: "192.0.2.50", Port: 80},
	}
	site.GatewaySecurity = config.GatewaySecurityConfig{
		CaddyfilePath:          caddyPath,
		AutheliaContainer:      "gateway-authelia",
		DNSContainer:           "gateway-dns",
		CorefilePath:           corefilePath,
		SplitDNSDomain:         "*.stale.example.com",
		SplitDNSTarget:         "100.64.0.1",
		PublicDNSProvider:      "Cloudflare",
		PublicDNSDomain:        "*.lab.example.com",
		PublicDNSTarget:        "192.0.2.10",
		RelayContainer:         "gateway-relay",
		InboundRelayConfigPath: relayCfgPath,
		DerpRegionNames:        map[string]string{"901": "自建节点 A"},
		DerpPeerNames:          []string{"relay-peer"},
		SubnetRouting:          true, // live debug prefs returns false and must override static true
		PublicExposedPorts:     0,
		TailnetLock:            false, // live lock status returns true and must override static false
		GatewayModeLabel:       "仅网关接入",
	}
	site.Normalize()

	// Reset caches for full test
	a.sub.phase2.access = networkAccessCache{}
	a.sub.phase2.sec = gatewaySecurityCache{}
	a.cache.mu.Lock()
	a.cache.cachedDocker = []DockerTelemetry{
		{ID: "111111111111", Name: "gateway-caddy", Status: "running"},
		{ID: "222222222222", Name: "gateway-relay", Status: "running"},
	}
	a.cache.tailscale = TailscaleTelemetry{
		Online:         true,
		IP:             "100.64.0.10",
		IPv6:           "fd7a:115c:a1e0::10",
		Version:        "1.82.0",
		SelfHostName:   "nas-gateway",
		SelfRelay:      "custom",
		MagicDNSSuffix: "example.ts.net",
		DirectPeers:    1,
		RelayPeers:     1,
	}
	a.cache.mu.Unlock()

	execMap := map[string]string{}
	a.life.dockerClient = &http.Client{
		Transport: accessRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/containers/tailscale/exec":
				bodyBytes, _ := io.ReadAll(r.Body)
				body := string(bodyBytes)
				id := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
				if strings.Contains(body, "netcheck") {
					id = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
					execMap[id] = `{"UDP":true,"IPv4":true,"IPv6":false,"MappingVariesByDestIP":false,"PreferredDERP":901,"GlobalV4":"198.51.100.2:3755","RegionLatency":{"901":17200000,"26":44000000}}`
				} else if strings.Contains(body, "derp-map") {
					id = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
					execMap[id] = `{"Regions":{"26":{"RegionID":26,"RegionCode":"nue","RegionName":"Nuremberg"},"901":{"RegionID":901,"RegionCode":"custom","RegionName":"Custom Edge"}}}`
				} else if strings.Contains(body, "lock") {
					id = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
					execMap[id] = `{"Enabled":true,"NodeKeySigned":true,"TrustedKeys":[{},{}],"FilteredPeers":[]}`
				} else if strings.Contains(body, "prefs") {
					id = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
					execMap[id] = `{"AdvertiseRoutes":null,"RouteAll":false}`
				} else if strings.Contains(body, "serve") {
					id = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
					execMap[id] = `{"TCP":{"8022":{"TCPForward":"192.0.2.10:8022"}}}`
				}
				return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"Id":"` + id + `"}`))}, nil
			case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/exec/"):
				parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/exec/"), "/")
				payload := execMap[parts[0]]
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(muxStdoutPayload(payload)))}, nil
			case r.URL.Path == "/containers/gateway-authelia/json" || r.URL.Path == "/containers/gateway-dns/json":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"State":{"Running":true,"Health":{"Status":"healthy"}}}`))}, nil
			case r.URL.Path == "/containers/gateway-authelia/logs":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(muxStdoutPayload("")))}, nil
			default:
				return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			}
		}),
	}

	req := httptest.NewRequest(http.MethodGet, "https://dash.lab.example.com/api/v1/network/access", nil)
	req.RemoteAddr = "192.0.2.2:54321"
	req.Header.Set("X-Forwarded-For", "100.64.0.77")
	req.Header.Set("Remote-User", "admin")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/network/access status = %d body = %s", rec.Code, rec.Body.String())
	}
	var body NetworkAccessPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode full payload: %v", err)
	}
	if body.Visitor.Via != "tailscale" || body.Visitor.User != "admin" {
		t.Fatalf("unexpected visitor: %+v", body.Visitor)
	}
	if body.Architecture.RelayRunning == nil || !*body.Architecture.RelayRunning || body.Architecture.PublicDNSProvider != "Cloudflare" || body.Architecture.SubnetRouting || !body.Architecture.TailnetLock {
		t.Fatalf("unexpected architecture: %+v", body.Architecture)
	}
	if body.Architecture.TailnetLockSigned == nil || !*body.Architecture.TailnetLockSigned || body.Architecture.TailnetLockTrustedKeys == nil || *body.Architecture.TailnetLockTrustedKeys != 2 {
		t.Fatalf("unexpected live tailnet lock fields: %+v", body.Architecture)
	}
	if body.Architecture.InboundRelayContainer != "gateway-relay" || body.Architecture.InboundRelayProto != "VLESS-Reality :2443 → Caddy" || body.Architecture.MihomoScope != "explicit-proxy" {
		t.Fatalf("unexpected inbound relay / mihomo scope: %+v", body.Architecture)
	}
	if body.DNS.Domain != "*.lab.example.com" || body.DNS.TargetIP != "100.64.0.99" {
		t.Fatalf("expected live Corefile split DNS override, got %+v", body.DNS)
	}
	if !body.Netcheck.Available || body.Netcheck.NATType != "cone" || body.Netcheck.PreferredDERP != 901 || body.Netcheck.PreferredDERPName != "自建节点 A" {
		t.Fatalf("unexpected netcheck: %+v", body.Netcheck)
	}
	if len(body.Netcheck.Regions) != 2 || body.Netcheck.Regions[1].Name != "纽伦堡" {
		t.Fatalf("expected live derp-map region 26 -> 纽伦堡, got %+v", body.Netcheck.Regions)
	}
	if len(body.Tailscale.Serves) != 1 || body.Tailscale.Serves[0].ListenPort != 8022 || body.Tailscale.Serves[0].Label != "远程 SSH" {
		t.Fatalf("unexpected serves: %+v", body.Tailscale.Serves)
	}
	if !body.Caddy.Configured || !body.Caddy.Running || body.Caddy.TotalRoutes != 3 {
		t.Fatalf("unexpected caddy summary: %+v", body.Caddy)
	}
	if body.Caddy.Routes[0].Label != "导航首页" || body.Caddy.Routes[0].Auth != "sso" {
		t.Fatalf("expected enriched label & sso auth on route[0], got %+v", body.Caddy.Routes[0])
	}
	if body.Caddy.Routes[1].Auth != "mixed" || body.Caddy.Routes[1].Scope != "/d/*" {
		t.Fatalf("expected mixed auth + /d/* scope on route[1], got %+v", body.Caddy.Routes[1])
	}
	if body.Caddy.Routes[2].Label != "加速旁路由" {
		t.Fatalf("expected specialNodes IP enrichment on route[2], got %+v", body.Caddy.Routes[2])
	}
}
