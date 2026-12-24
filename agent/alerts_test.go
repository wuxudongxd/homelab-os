package main

import (
	"testing"
	"time"

	"homelab-agent/internal/config"
	dc "homelab-agent/internal/dockerctl"
	"homelab-agent/internal/insights"
)

func TestBuildAttentionAlertsHealthyEmpty(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	items := buildAttentionAlerts(alertsInput{
		Site:   config.Default(),
		System: SystemTelemetry{TempC: f(48.0)},
		Disks: []DiskTelemetry{
			{ID: "vol1", Name: "Vol1", PhysicalDev: "nvme0n1", DriveBus: "nvme", TempC: 42.0, UsedGB: 200, TotalGB: 1000},
		},
		Dockers: []DockerTelemetry{
			{Name: "caddy", Status: "running", Uptime: "Up 3 days (healthy)"},
			{Name: "oneshot", Status: "stopped", Uptime: "Exited (0) 2 hours ago"},
		},
		Spatial: insights.FloorplanSpatialPayload{
			Batteries: []insights.SpatialBatteryItem{{ID: "lock", Name: "Door Lock", BatteryPct: 65, Low: false}},
		},
		Certs: []dc.TLSCertInfo{{Domain: "*.lab.example.com", DaysLeft: 60, Status: "ok"}},
		Now:   time.Now(),
	})
	if items == nil || len(items) != 0 {
		t.Fatalf("expected non-nil empty alerts when healthy, got %+v", items)
	}
}

func TestBuildAttentionAlertsAllSevenCategories(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	site := config.Default()
	site.SpatialDevices = []config.SpatialDeviceConfig{
		{ID: "plug-1", Name: "Heater Plug", Kind: "power-plug", StateEntity: "switch.plug_1", WarnPowerW: 1500, WarnTempC: 55},
	}
	site.Normalize()

	items := buildAttentionAlerts(alertsInput{
		Site:   site,
		System: SystemTelemetry{TempC: f(91.5)}, // thermal bad
		Disks: []DiskTelemetry{
			{ID: "vol1", Name: "NVMe-1", PhysicalDev: "nvme0n1", DriveBus: "nvme", TempC: 71.0, UsedGB: 860, TotalGB: 1000}, // thermal warn + storage warn
		},
		Dockers: []DockerTelemetry{
			{Name: "app-bad", Status: "running", Uptime: "Up 5 minutes (unhealthy)"},
			{Name: "app-crash", Status: "running", Uptime: "Up 2 hours"},
		},
		Restarted24h: map[string]int{"app-crash": 3},
		Spatial: insights.FloorplanSpatialPayload{
			Devices: []insights.SpatialDeviceStatus{
				{ID: "plug-1", Name: "Heater Plug", Kind: "power-plug", PowerW: f(1900), TempC: f(66), WarnPower: true, WarnTemp: true},
			},
			Batteries: []insights.SpatialBatteryItem{
				{ID: "bat-1", Name: "Sensor A", BatteryPct: 8, Low: true},
			},
		},
		Certs: []dc.TLSCertInfo{
			{Domain: "app.example.com", DaysLeft: 5, Status: "warn"},
			{Domain: "old-removed.example.com", DaysLeft: 0, Status: "expired", Orphaned: true},
		},
		CronFailures: []dc.CronicleFailure{
			{JobID: "job-1", Title: "Backup", Code: 1, Description: "exit 1"},
		},
		Now: time.Now(),
	})

	cats := map[string]string{}
	for _, it := range items {
		cats[it.Category] = it.Severity
	}
	for _, wantCat := range []string{"battery", "power", "thermal", "storage", "container", "cert", "cron"} {
		if _, ok := cats[wantCat]; !ok {
			t.Fatalf("missing alert category %q in %+v", wantCat, items)
		}
	}
	// Verify orphaned certs are skipped and active cert alert targets topology/access.
	for _, it := range items {
		if it.ID == "cert:old-removed.example.com" {
			t.Fatalf("orphaned cert must not trigger alert: %+v", it)
		}
		if it.Category == "cert" && (it.TargetTab != "topology" || it.TargetSubTab != "access") {
			t.Fatalf("cert alert must target topology/access, got %+v", it)
		}
	}
	// Severity ordering: "bad" alerts must precede "warn" alerts.
	seenWarn := false
	for _, it := range items {
		if it.Severity == "warn" {
			seenWarn = true
		} else if seenWarn && it.Severity == "bad" {
			t.Fatalf("bad alert appeared after warn alert: %+v", items)
		}
	}
}
