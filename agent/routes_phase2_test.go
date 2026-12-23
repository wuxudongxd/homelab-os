package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"homelab-agent/internal/model"
)

func TestPhase2RoutesReadOnlyContracts(t *testing.T) {
	a, mux, cleanup := newTestFNOSAgent(t)
	defer cleanup()

	a.sub.hwHistory = NewHardwareHistoryStore()
	temp := 47.5
	cpu := 21.0
	used := 4.0
	total := 16.0
	a.cache.mu.Lock()
	a.cache.cachedSystem = SystemTelemetry{TempC: &temp, CPUPct: &cpu, MemUsedGB: &used, MemTotalGB: &total}
	a.cache.cachedDisks = []DiskTelemetry{
		{ID: "vol1", Name: "NVMe1", PhysicalDev: "nvme0n1", DriveBus: "nvme", TempC: 40.0, UsedGB: 200, TotalGB: 1000},
	}
	a.cache.tailscale = TailscaleTelemetry{
		Online:       true,
		IP:           "100.64.0.10",
		Version:      "1.82.0",
		SelfHostName: "nas-host",
		SelfRelay:    "hkg",
		DirectPeers:  1,
		Peers:        []model.TailscalePeerInfo{{HostName: "laptop-1", OS: "macOS", IP: "100.64.0.11", Online: true, Direct: true}},
	}
	a.cache.mu.Unlock()
	a.sub.phase2.special.mu.Lock()
	lat := 1.2
	a.sub.phase2.special.cached = []model.SpecialNodeTelemetry{
		{ID: "accel", Name: "Game Box", Role: "game-accelerator", IP: "192.0.2.50", Online: true, LatencyMs: &lat},
	}
	a.sub.phase2.special.fetched = time.Now()
	a.sub.phase2.special.mu.Unlock()
	ledOn := true
	a.sub.spatial.mu.Lock()
	a.sub.spatial.routerLedOn = &ledOn
	a.sub.spatial.mu.Unlock()

	a.publishTelemetryOnce()

	// All 4 Phase 2 routes reject POST with 405.
	for _, path := range []string{
		"/api/v1/floorplan/spatial",
		"/api/v1/alerts",
		"/api/v1/gateway/security",
		"/api/v1/hardware/history",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s status = %d, want 405", path, rec.Code)
		}
	}

	// 1. GET /api/v1/floorplan/spatial (graceful when HA DB absent)
	spRec := httptest.NewRecorder()
	mux.ServeHTTP(spRec, httptest.NewRequest(http.MethodGet, "/api/v1/floorplan/spatial", nil))
	if spRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/floorplan/spatial status = %d", spRec.Code)
	}
	var spBody struct {
		OK        bool   `json:"ok"`
		Source    string `json:"source"`
		Devices   []any  `json:"devices"`
		Batteries []any  `json:"batteries"`
	}
	if err := json.Unmarshal(spRec.Body.Bytes(), &spBody); err != nil {
		t.Fatalf("decode spatial: %v", err)
	}
	if spBody.Devices == nil || spBody.Batteries == nil {
		t.Fatalf("spatial arrays must be non-nil JSON arrays: %s", spRec.Body.String())
	}

	// 2. GET /api/v1/alerts (healthy => empty array [])
	alRec := httptest.NewRecorder()
	mux.ServeHTTP(alRec, httptest.NewRequest(http.MethodGet, "/api/v1/alerts", nil))
	if alRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/alerts status = %d", alRec.Code)
	}
	var alBody AttentionAlertsPayload
	if err := json.Unmarshal(alRec.Body.Bytes(), &alBody); err != nil {
		t.Fatalf("decode alerts: %v", err)
	}
	if !alBody.OK || alBody.Items == nil || len(alBody.Items) != 0 {
		t.Fatalf("expected healthy empty alerts, got %+v", alBody)
	}

	// 3. GET /api/v1/gateway/security
	gsRec := httptest.NewRecorder()
	mux.ServeHTTP(gsRec, httptest.NewRequest(http.MethodGet, "/api/v1/gateway/security", nil))
	if gsRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/gateway/security status = %d", gsRec.Code)
	}
	var gsBody GatewaySecurityPayload
	if err := json.Unmarshal(gsRec.Body.Bytes(), &gsBody); err != nil {
		t.Fatalf("decode gateway security: %v", err)
	}
	if !gsBody.OK || !gsBody.Tailscale.Online || gsBody.Tailscale.SelfHostName != "nas-host" || len(gsBody.Tailscale.Peers) != 1 {
		t.Fatalf("unexpected gateway security body: %+v", gsBody)
	}

	// 4. GET /api/v1/hardware/history (seeded by publishTelemetryOnce)
	hhRec := httptest.NewRecorder()
	mux.ServeHTTP(hhRec, httptest.NewRequest(http.MethodGet, "/api/v1/hardware/history", nil))
	if hhRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/hardware/history status = %d", hhRec.Code)
	}
	var hhBody model.HardwareHistoryResponse
	if err := json.Unmarshal(hhRec.Body.Bytes(), &hhBody); err != nil {
		t.Fatalf("decode hardware history: %v", err)
	}
	if !hhBody.OK || hhBody.StepSec != hwHistoryStepSec || len(hhBody.Points) != 1 {
		t.Fatalf("unexpected hardware history: %+v", hhBody)
	}

	// 5. /api/v1/telemetry includes specialNodes and gatewayRouter.ledOn
	tRec := httptest.NewRecorder()
	mux.ServeHTTP(tRec, httptest.NewRequest(http.MethodGet, "/api/v1/telemetry", nil))
	if tRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/telemetry status = %d", tRec.Code)
	}
	var snap TelemetrySnapshot
	if err := json.Unmarshal(tRec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode telemetry: %v", err)
	}
	if len(snap.SpecialNodes) != 1 || snap.SpecialNodes[0].ID != "accel" || !snap.SpecialNodes[0].Online {
		t.Fatalf("telemetry missing specialNodes: %+v", snap.SpecialNodes)
	}
	if snap.GatewayRouter == nil || snap.GatewayRouter.LedOn == nil || !*snap.GatewayRouter.LedOn {
		t.Fatalf("telemetry missing gatewayRouter.ledOn=true: %+v", snap.GatewayRouter)
	}
}
