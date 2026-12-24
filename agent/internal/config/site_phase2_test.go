package config

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestPhase2SiteConfigDefaultsAndValidation(t *testing.T) {
	def := Default()
	if def.EffectiveLowBatteryPct() != 20 || def.EffectiveDiskWarnPct() != 80 || def.EffectiveCertWarnDays() != 21 {
		t.Fatalf("unexpected default thresholds: bat=%d disk=%d cert=%d",
			def.EffectiveLowBatteryPct(), def.EffectiveDiskWarnPct(), def.EffectiveCertWarnDays())
	}
	if len(def.SpatialDevices) != 0 || len(def.SpecialNodes) != 0 {
		t.Fatalf("neutral defaults must have zero spatial devices and special nodes")
	}

	raw := `{
		"haStorageDir": "/srv/ha/.storage",
		"spatialDevices": [
			{"id":"door-1","name":"Entry Door","kind":"DOOR","stateEntity":"binary_sensor.door_1","warnPowerW":-5},
			{"id":"bad-kind","name":"Bad","kind":"invalid","stateEntity":"sensor.x"},
			{"id":"missing-entity","name":"NoEntity","kind":"light"}
		],
		"specialNodes": [
			{"id":"accel-1","name":"Game Box","role":"game-accelerator","ip":"192.0.2.50","mac":"02-00-00-00-00-50"},
			{"id":"bad-ip","name":"BadIP","role":"bridge","ip":"not-an-ip"},
			{"id":"fallback-role","name":"Bridge","role":"weird","ip":"192.0.2.51","port":99999}
		],
		"gatewaySecurity": {
			"caddyCertDir": "/srv/caddy/certs",
			"autheliaContainer": "authelia",
			"dnsContainer": "coredns",
			"splitDnsDomain": "lab.example.com",
			"splitDnsTarget": "192.0.2.10",
			"haWebUrl": "javascript:alert(1)",
			"lowBatteryPct": 15,
			"diskWarnPct": 85,
			"certWarnDays": 14
		}
	}`
	site := Default()
	if err := json.Unmarshal([]byte(raw), site); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	site.Normalize()

	if len(site.SpatialDevices) != 1 || site.SpatialDevices[0].Kind != "door" || site.SpatialDevices[0].WarnPowerW != 0 {
		t.Fatalf("unexpected spatial devices: %+v", site.SpatialDevices)
	}
	if len(site.SpecialNodes) != 2 {
		t.Fatalf("expected 2 valid special nodes, got %+v", site.SpecialNodes)
	}
	if site.SpecialNodes[0].MAC != "02:00:00:00:00:50" || site.SpecialNodes[0].Port != 80 {
		t.Fatalf("unexpected special node[0]: %+v", site.SpecialNodes[0])
	}
	if site.SpecialNodes[1].Role != "bridge" || site.SpecialNodes[1].Port != 80 {
		t.Fatalf("unexpected special node[1]: %+v", site.SpecialNodes[1])
	}
	if site.GatewaySecurity.HAWebURL != "" {
		t.Fatalf("unsafe HAWebURL must fail closed, got %q", site.GatewaySecurity.HAWebURL)
	}
	if site.EffectiveLowBatteryPct() != 15 || site.EffectiveDiskWarnPct() != 85 || site.EffectiveCertWarnDays() != 14 {
		t.Fatalf("unexpected custom thresholds: bat=%d disk=%d cert=%d",
			site.EffectiveLowBatteryPct(), site.EffectiveDiskWarnPct(), site.EffectiveCertWarnDays())
	}
	wantDB := filepath.Join("/srv/ha", "home-assistant_v2.db")
	if got := site.EffectiveHARecorderDBPath(); got != wantDB {
		t.Fatalf("EffectiveHARecorderDBPath() = %q, want %q", got, wantDB)
	}

	site.GatewaySecurity.HAWebURL = "https://ha.example.com"
	site.GatewaySecurity.CaddyfilePath = "/srv/gateway/Caddyfile"
	site.GatewaySecurity.DerpRegionNames = map[string]string{" 901 ": " Custom Region "}
	site.GatewaySecurity.DerpPeerNames = []string{" relay-box ", "RELAY-BOX", ""}
	site.GatewaySecurity.PublicExposedPorts = -3
	site.Normalize()
	if site.GatewaySecurity.HAWebURL != "https://ha.example.com" {
		t.Fatalf("valid HTTPS HAWebURL rejected: %q", site.GatewaySecurity.HAWebURL)
	}
	if site.EffectiveCaddyfilePath() != "/srv/gateway/Caddyfile" {
		t.Fatalf("EffectiveCaddyfilePath = %q", site.EffectiveCaddyfilePath())
	}
	if site.GatewaySecurity.PublicExposedPorts != 0 {
		t.Fatalf("negative PublicExposedPorts must clamp to 0, got %d", site.GatewaySecurity.PublicExposedPorts)
	}
	if site.GatewaySecurity.DerpRegionNames["901"] != "Custom Region" {
		t.Fatalf("unexpected DerpRegionNames: %+v", site.GatewaySecurity.DerpRegionNames)
	}
	if !site.IsDerpPeerName("relay-box") || !site.IsDerpPeerName("RELAY-BOX") || site.IsDerpPeerName("other") {
		t.Fatalf("unexpected IsDerpPeerName results: %+v", site.GatewaySecurity.DerpPeerNames)
	}
}
