package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/platform"
)

func newTestFNOSAgent(t *testing.T) (*Agent, *http.ServeMux, func()) {
	t.Helper()
	dir := t.TempDir()
	site := config.Default()
	site.PlatformMode = platform.ModeFNOSLinux
	site.HostName = "EQ13 Test Host"
	site.HostIP = "192.0.2.10"
	site.GatewayIP = "192.0.2.1"
	site.LANSubnet = "192.0.2.0/24"
	site.CaddyfilePath = filepath.Join(dir, "Caddyfile")
	site.TailscaleContainer = "tailscale"
	site.HAStorage = filepath.Join(dir, "ha")
	site.Auth = config.AuthSiteConfig{Mode: "authelia"}
	site.MiWiFi = config.MiWiFiConfig{Enabled: true, BaseURL: "http://192.0.2.1", RouterName: "Gateway Test"}
	site.Mihomo = config.MihomoSiteConfig{ContainerName: "mihomo", BaseURL: "http://127.0.0.1:9090"}
	site.DockerProtection = config.DockerProtectionCfg{Locked: []string{"caddy", "mihomo"}, Guarded: []string{"tailscale"}}
	site.SystemdServices = []config.SystemdServiceCfg{
		{ID: "docker", Unit: "docker.service", Name: "Docker", AllowRestart: false, AllowStop: false},
		{ID: "smbd", Unit: "smbd.service", Name: "Samba", AllowRestart: true, AllowStop: false},
	}
	site.Normalize()

	prevSite := activeSite()
	prevRT := activePlatformVal.Load()
	setActiveSite(site)
	setActivePlatformRuntime(platform.Runtime{
		Mode:           platform.ModeFNOSLinux,
		ChassisProfile: platform.ChassisBeelinkEQ13,
		TopologyMode:   platform.TopologyDualNode,
		InstalledHost:  true,
		OpenWrtRouter:  false,
		OSVersion:      "fnOS 0.9 Test",
	})

	ctx, cancel := context.WithCancel(context.Background())
	a := &Agent{
		life: agentLifecycle{
			cfg:       Config{DataDir: dir, MihomoURL: "http://127.0.0.1:9090"},
			site:      site,
			ctx:       ctx,
			cancel:    cancel,
			osVersion: "fnOS 0.9 Test",
		},
		sub: agentSubsystems{
			notify: newNotifier(""),
		},
	}
	a.sub.ctl = newControlPlane(a)
	a.sub.policy6 = newPolicy6State(a)

	mux := http.NewServeMux()
	a.registerRoutes(mux)

	cleanup := func() {
		cancel()
		a.life.workers.Wait()
		setActiveSite(prevSite)
		activePlatformVal.Store(prevRT)
	}
	return a, mux, cleanup
}

func TestFnOSCapabilitiesHealthAndTelemetry(t *testing.T) {
	a, mux, cleanup := newTestFNOSAgent(t)
	defer cleanup()

	// 1. /api/v1/capabilities
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/capabilities status = %d, want 200", rec.Code)
	}
	var caps platform.PlatformCapabilities
	if err := json.Unmarshal(rec.Body.Bytes(), &caps); err != nil {
		t.Fatalf("decode capabilities: %v", err)
	}
	if caps.PlatformMode != platform.ModeFNOSLinux || caps.ChassisProfile != platform.ChassisBeelinkEQ13 || caps.TopologyMode != platform.TopologyDualNode {
		t.Fatalf("unexpected core caps: %+v", caps)
	}
	if caps.AuthMode != "authelia" || caps.ConntrackScope != "none" || !caps.GatewayRouter {
		t.Fatalf("unexpected auth/conntrack/gateway caps: %+v", caps)
	}
	if caps.SQM || caps.ZoneFirewall || caps.DeviceQoS || caps.NikkiRules || caps.DNSQueryStream || caps.DNSRewrites || caps.OTACheck || caps.WiFiWalkTest {
		t.Fatalf("OpenWrt-only capability unexpectedly true: %+v", caps)
	}
	if !caps.SambaSharesRead || caps.SambaSharesWrite || !caps.CrontabRead || caps.CrontabWrite || !caps.SystemBackup || !caps.HostReboot || !caps.CaddyRoutes || !caps.Tailscale || !caps.BluetoothGateway || caps.BluetoothRssi {
		t.Fatalf("unexpected fnOS host/service caps: %+v", caps)
	}

	// Non-GET rejected with 405
	postCap := httptest.NewRecorder()
	mux.ServeHTTP(postCap, httptest.NewRequest(http.MethodPost, "/api/v1/capabilities", nil))
	if postCap.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/v1/capabilities status = %d, want 405", postCap.Code)
	}

	// 2. /api/v1/health includes platformMode & authMode
	hRec := httptest.NewRecorder()
	mux.ServeHTTP(hRec, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if hRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/health status = %d, want 200", hRec.Code)
	}
	var health map[string]any
	if err := json.Unmarshal(hRec.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if health["platformMode"] != platform.ModeFNOSLinux || health["authMode"] != "authelia" {
		t.Fatalf("unexpected health response: %+v", health)
	}

	// 3. /api/v1/telemetry snapshot carries platformMode, capabilities, null conntrackCount & fanRpm, container protection
	a.cache.mu.Lock()
	a.cache.cachedDocker = []DockerTelemetry{{ID: "0123456789ab", Name: "caddy", Status: "running"}}
	a.cache.mu.Unlock()
	a.publishTelemetryOnce()

	tRec := httptest.NewRecorder()
	mux.ServeHTTP(tRec, httptest.NewRequest(http.MethodGet, "/api/v1/telemetry", nil))
	if tRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/telemetry status = %d, want 200", tRec.Code)
	}
	var rawSnap map[string]json.RawMessage
	if err := json.Unmarshal(tRec.Body.Bytes(), &rawSnap); err != nil {
		t.Fatal(err)
	}
	if string(rawSnap["platformMode"]) != `"fnos-linux"` {
		t.Fatalf("telemetry platformMode = %s, want fnos-linux", string(rawSnap["platformMode"]))
	}
	if len(rawSnap["capabilities"]) == 0 {
		t.Fatal("telemetry missing capabilities block")
	}
	var sysMap map[string]json.RawMessage
	if err := json.Unmarshal(rawSnap["system"], &sysMap); err != nil {
		t.Fatal(err)
	}
	if string(sysMap["conntrackCount"]) != "null" || string(sysMap["fanRpm"]) != "null" {
		t.Fatalf("expected null conntrackCount/fanRpm on fnOS, got ct=%s fan=%s", string(sysMap["conntrackCount"]), string(sysMap["fanRpm"]))
	}
	var dockers []DockerTelemetry
	if err := json.Unmarshal(rawSnap["docker"], &dockers); err != nil {
		t.Fatal(err)
	}
	if len(dockers) != 1 || dockers[0].Protection != "locked" {
		t.Fatalf("expected locked protection on caddy container, got %+v", dockers)
	}
}

func TestFnOSUnsupportedPlatformGates(t *testing.T) {
	_, mux, cleanup := newTestFNOSAgent(t)
	defer cleanup()

	cases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/system/sqm", ""},
		{http.MethodPost, "/api/v1/system/sqm", `{"enabled":true,"downKbps":100000,"upKbps":50000}`},
		{http.MethodGet, "/api/v1/system/sqm-mode", ""},
		{http.MethodPost, "/api/v1/system/wan-reconnect", `{}`},
		{http.MethodGet, "/api/v1/nikki/rules", ""},
		{http.MethodPost, "/api/v1/nikki/rules", `{"rules":[]}`},
		{http.MethodGet, "/api/v1/observe/dns/queries", ""},
		{http.MethodGet, "/api/v1/system/dns-rewrites", ""},
		{http.MethodPost, "/api/v1/system/dns-rewrites", `{"action":"set","domain":"app.example.com","ipv4":"192.0.2.10"}`},
		{http.MethodPost, "/api/v1/nikki/dns-rewrites", `{}`},
		{http.MethodPost, "/api/v1/dhcp/static", `{"mac":"02:00:00:00:00:01","ip":"192.0.2.20","pin":true}`},
		{http.MethodGet, "/api/v1/policy/device-control", ""},
		{http.MethodPost, "/api/v1/policy/device-control", `{"action":"upsert"}`},
		{http.MethodGet, "/api/v1/policy/zones", ""},
		{http.MethodPost, "/api/v1/policy/zones", `{"action":"toggle","id":"zbf-1"}`},
		{http.MethodPost, "/api/v1/system/port-forwards", `{"action":"create"}`},
		{http.MethodPost, "/api/v1/system/ota", `{}`},
		{http.MethodPost, "/api/v1/system/hd-idle", `{"enabled":true,"idleMinutes":10}`},
		{http.MethodPost, "/api/v1/system/samba-shares", `{"action":"create"}`},
		{http.MethodPost, "/api/v1/system/crontab", `{"action":"create"}`},
		{http.MethodPost, "/api/v1/system/config-restore", `{}`},
		{http.MethodPost, "/api/v1/floorplan/surveys/capture", `{"x":1000,"y":1000}`},
		{http.MethodPost, "/api/v1/control/upnp/revoke", `{"proto":"TCP","extPort":8080}`},
		{http.MethodPost, "/api/v1/control/device", `{"action":"` + ctlModeLAN + `","mac":"02:00:00:00:00:01","duration":"15m"}`},
		{http.MethodPost, "/api/v1/control/prepare", `{"action":"` + ctlModeLAN + `","mac":"02:00:00:00:00:01","duration":"15m"}`},
	}

	for _, tc := range cases {
		var bodyReader io.Reader
		if tc.body != "" {
			bodyReader = strings.NewReader(tc.body)
		}
		req := httptest.NewRequest(tc.method, tc.path, bodyReader)
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotImplemented {
			t.Errorf("%s %s status = %d, want 501 (body=%s)", tc.method, tc.path, rec.Code, rec.Body.String())
			continue
		}
		if !bytes.Contains(rec.Body.Bytes(), []byte(httpx.CodeUnsupportedPlatform)) {
			t.Errorf("%s %s missing %q code in body: %s", tc.method, tc.path, httpx.CodeUnsupportedPlatform, rec.Body.String())
		}
	}
}

func TestFnOSReadOnlyEndpointsBackupAndSystemdAllowlist(t *testing.T) {
	a, mux, cleanup := newTestFNOSAgent(t)
	defer cleanup()

	// Read-only endpoints return 200 without invoking OpenWrt UCI.
	otaRec := httptest.NewRecorder()
	mux.ServeHTTP(otaRec, httptest.NewRequest(http.MethodGet, "/api/v1/system/ota", nil))
	if otaRec.Code != http.StatusOK || !bytes.Contains(otaRec.Body.Bytes(), []byte(`"unsupported"`)) {
		t.Fatalf("GET /api/v1/system/ota unexpected: %d %s", otaRec.Code, otaRec.Body.String())
	}

	hdRec := httptest.NewRecorder()
	mux.ServeHTTP(hdRec, httptest.NewRequest(http.MethodGet, "/api/v1/system/hd-idle", nil))
	if hdRec.Code != http.StatusOK || !bytes.Contains(hdRec.Body.Bytes(), []byte(`"available":false`)) {
		t.Fatalf("GET /api/v1/system/hd-idle unexpected: %d %s", hdRec.Code, hdRec.Body.String())
	}

	smbRec := httptest.NewRecorder()
	mux.ServeHTTP(smbRec, httptest.NewRequest(http.MethodGet, "/api/v1/system/samba-shares", nil))
	if smbRec.Code != http.StatusOK || !bytes.Contains(smbRec.Body.Bytes(), []byte(`"readOnlyConfig":true`)) {
		t.Fatalf("GET /api/v1/system/samba-shares unexpected: %d %s", smbRec.Code, smbRec.Body.String())
	}

	pfRec := httptest.NewRecorder()
	mux.ServeHTTP(pfRec, httptest.NewRequest(http.MethodGet, "/api/v1/system/port-forwards", nil))
	if pfRec.Code != http.StatusOK || !bytes.Contains(pfRec.Body.Bytes(), []byte(`"readOnly":true`)) {
		t.Fatalf("GET /api/v1/system/port-forwards unexpected: %d %s", pfRec.Code, pfRec.Body.String())
	}

	cronRec := httptest.NewRecorder()
	mux.ServeHTTP(cronRec, httptest.NewRequest(http.MethodGet, "/api/v1/system/crontab", nil))
	if cronRec.Code != http.StatusOK || !bytes.Contains(cronRec.Body.Bytes(), []byte(`"readOnly":true`)) {
		t.Fatalf("GET /api/v1/system/crontab unexpected: %d %s", cronRec.Code, cronRec.Body.String())
	}

	// Backup archive excludes secrets.
	_ = os.WriteFile(filepath.Join(a.life.cfg.DataDir, "site.json"), []byte(`{"platformMode":"fnos-linux"}`), 0o600)
	_ = os.WriteFile(filepath.Join(a.life.cfg.DataDir, "agent.env"), []byte("SECRET=1"), 0o600)
	bakRec := httptest.NewRecorder()
	mux.ServeHTTP(bakRec, httptest.NewRequest(http.MethodGet, "/api/v1/system/backup", nil))
	if bakRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/system/backup status = %d", bakRec.Code)
	}
	gz, err := gzip.NewReader(bytes.NewReader(bakRec.Body.Bytes()))
	if err != nil {
		t.Fatalf("backup not valid gzip: %v", err)
	}
	tr := tar.NewReader(gz)
	seen := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		seen[hdr.Name] = true
	}
	_ = gz.Close()
	if !seen["site.json"] || seen["agent.env"] {
		t.Fatalf("unexpected backup entries: %+v", seen)
	}

	// Systemd allowlist enforcement on /api/v1/service
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"name":"ssh","action":"restart"}`, http.StatusForbidden},
		{`{"name":"docker","action":"restart"}`, http.StatusForbidden},
		{`{"name":"smbd","action":"stop"}`, http.StatusForbidden},
		{`{"name":"smbd","action":"restart"}`, http.StatusPreconditionRequired},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/service", strings.NewReader(tc.body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("POST /api/v1/service %s status = %d, want %d (body=%s)", tc.body, rec.Code, tc.want, rec.Body.String())
		}
	}

	// Confirmed smbd restart executes systemctl restart smbd.service
	prevExec := systemExecCombined
	var gotCmd string
	var gotArgs []string
	systemExecCombined = func(_ context.Context, name string, args ...string) ([]byte, error) {
		gotCmd = name
		gotArgs = append([]string(nil), args...)
		return []byte("ok"), nil
	}
	defer func() { systemExecCombined = prevExec }()

	tok, ok := a.toolbox().confirm.issue("service-stop", "smbd:restart", "192.0.2.50", time.Now().Add(-5*time.Second))
	if !ok {
		t.Fatal("failed to issue confirm token")
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/service", strings.NewReader(`{"name":"smbd","action":"restart"}`))
	req.RemoteAddr = "192.0.2.50:12345"
	req.Header.Set("X-HL-Confirm", tok)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirmed smbd restart status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if gotCmd != "systemctl" || strings.Join(gotArgs, " ") != "restart smbd.service" {
		t.Fatalf("expected systemctl restart smbd.service, got %s %v", gotCmd, gotArgs)
	}

	// Locked Mihomo container stop rejected on /api/v1/nikki/action
	ntok, ok := a.toolbox().confirm.issue("nikki-op", "stop", "192.0.2.50", time.Now().Add(-5*time.Second))
	if !ok {
		t.Fatal("failed to issue nikki-op token")
	}
	nreq := httptest.NewRequest(http.MethodPost, "/api/v1/nikki/action", strings.NewReader(`{"action":"stop"}`))
	nreq.RemoteAddr = "192.0.2.50:12345"
	nreq.Header.Set("X-HL-Confirm", ntok)
	nrec := httptest.NewRecorder()
	mux.ServeHTTP(nrec, nreq)
	if nrec.Code != http.StatusForbidden {
		t.Fatalf("locked mihomo stop status = %d, want 403 (body=%s)", nrec.Code, nrec.Body.String())
	}
}

func TestFnOSCPUFreqReadOnlySysfs(t *testing.T) {
	_, mux, cleanup := newTestFNOSAgent(t)
	defer cleanup()

	cpuBase := t.TempDir()
	cpufreqDir := filepath.Join(cpuBase, "cpu0", "cpufreq")
	if err := os.MkdirAll(cpufreqDir, 0o755); err != nil {
		t.Fatalf("mkdir cpufreq: %v", err)
	}
	_ = os.WriteFile(filepath.Join(cpufreqDir, "scaling_governor"), []byte("powersave\n"), 0o644)
	_ = os.WriteFile(filepath.Join(cpufreqDir, "scaling_available_governors"), []byte("performance powersave\n"), 0o644)
	_ = os.WriteFile(filepath.Join(cpufreqDir, "scaling_cur_freq"), []byte("800000\n"), 0o644)
	_ = os.WriteFile(filepath.Join(cpufreqDir, "cpuinfo_min_freq"), []byte("700000\n"), 0o644)
	_ = os.WriteFile(filepath.Join(cpufreqDir, "cpuinfo_max_freq"), []byte("3400000\n"), 0o644)

	origBase := sysfsCPUBase
	origProbe := cpuFreqProbeWritable
	sysfsCPUBase = cpuBase
	t.Cleanup(func() {
		sysfsCPUBase = origBase
		cpuFreqProbeWritable = origProbe
	})

	// 1. Writable sysfs -> writable: true
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/system/cpufreq", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET cpufreq writable status = %d", rec.Code)
	}
	var st cpuFreqStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode cpufreq: %v", err)
	}
	if !st.Available || !st.Writable || st.Governor != "powersave" {
		t.Fatalf("expected available=true writable=true governor=powersave, got %+v", st)
	}

	// 2. Read-only sysfs -> writable: false, POST -> 403 forbidden
	cpuFreqProbeWritable = func(string) bool { return false }
	recRO := httptest.NewRecorder()
	mux.ServeHTTP(recRO, httptest.NewRequest(http.MethodGet, "/api/v1/system/cpufreq", nil))
	if recRO.Code != http.StatusOK {
		t.Fatalf("GET cpufreq ro status = %d", recRO.Code)
	}
	var stRO cpuFreqStatus
	if err := json.Unmarshal(recRO.Body.Bytes(), &stRO); err != nil {
		t.Fatalf("decode cpufreq ro: %v", err)
	}
	if !stRO.Available || stRO.Writable {
		t.Fatalf("expected available=true writable=false, got %+v", stRO)
	}

	postRec := httptest.NewRecorder()
	mux.ServeHTTP(postRec, httptest.NewRequest(http.MethodPost, "/api/v1/system/cpufreq", strings.NewReader(`{"governor":"performance"}`)))
	if postRec.Code != http.StatusForbidden {
		t.Fatalf("POST cpufreq ro status = %d, want 403 (body=%s)", postRec.Code, postRec.Body.String())
	}
	var errBody map[string]any
	if err := json.Unmarshal(postRec.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("decode ro error: %v", err)
	}
	if errBody["code"] != httpx.CodeForbidden {
		t.Fatalf("POST cpufreq ro code = %v, want %q", errBody["code"], httpx.CodeForbidden)
	}
}
