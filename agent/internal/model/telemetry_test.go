package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestWANAddressSummaryCurrentAndJSON(t *testing.T) {
	now := time.Now()
	s := &WANAddressSummary{
		Prefix:   "2001:db8:1:20::/60",
		Since:    now.Unix(),
		IP:       "203.0.113.1",
		Observed: now,
	}
	if s.Current("203.0.113.1", now) == nil {
		t.Fatal("expected current summary for matching IP")
	}
	if s.Current("", now) != nil || s.Current("203.0.113.2", now) != nil {
		t.Fatal("expected nil for empty or mismatched IP")
	}
	if s.Current("203.0.113.1", now.Add(66*time.Second)) != nil {
		t.Fatal("expected nil for stale summary")
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "203.0.113.1") || strings.Contains(strings.ToLower(string(raw)), "observed") {
		t.Fatalf("unexpected private fields in JSON: %s", string(raw))
	}
}

func TestSpeedSamplesValid(t *testing.T) {
	if !(SpeedSamples{{Ms: 100, Mbps: 50}, {Ms: 300, Mbps: 75}}).Valid() {
		t.Fatal("expected valid ascending samples")
	}
	if (SpeedSamples{{Ms: 300, Mbps: 50}, {Ms: 300, Mbps: 75}}).Valid() {
		t.Fatal("expected non-monotonic samples to be invalid")
	}
	if (SpeedSamples{{Ms: -1, Mbps: 50}}).Valid() {
		t.Fatal("expected negative timestamp to be invalid")
	}
}

func TestGatewayRouterAndAdditiveContracts(t *testing.T) {
	if got := reflect.TypeOf(GatewayRouterPort{}).NumField(); got != 7 {
		t.Fatalf("GatewayRouterPort field count = %d, want 7", got)
	}
	if got := reflect.TypeOf(GatewayRouterTelemetry{}).NumField(); got != 46 {
		t.Fatalf("GatewayRouterTelemetry field count = %d, want 46", got)
	}
	if got := reflect.TypeOf(PlatformCapabilities{}).NumField(); got != 53 {
		t.Fatalf("PlatformCapabilities field count = %d, want 53", got)
	}

	speed := 2500
	scanAvail := false
	dmzOff := false
	wanPriv := true
	snap := TelemetrySnapshot{
		PlatformMode: "fnos-linux",
		GatewayRouter: &GatewayRouterTelemetry{
			Provider:      "miwifi",
			Model:         "Test Router 2.5G",
			IP:            "192.0.2.1",
			Online:        true,
			Authenticated: true,
			AuthState:     "ok",
			DMZEnabled:    &dmzOff,
			WanIsPrivate:  &wanPriv,
			Ports: []GatewayRouterPort{
				{Index: 4, Label: "4(2.5G)", Role: "lan", MaxSpeedMbps: 2500, SpeedMbps: &speed, LinkUp: true, PeerName: "EQ13"},
			},
		},
		System: SystemTelemetry{
			Host:       "Test-Host",
			Model:      "EQ13",
			CPUModel:   "Intel N100",
			LanIP:      "192.0.2.1",
			HostIP:     "192.0.2.201",
			WanProto:   "dhcp",
			WanGateway: "198.51.100.1",
			ThermalSensors: []ThermalSensor{
				{ID: "cpu-pkg", Label: "CPU", Driver: "coretemp", TempC: 48.0, SubTemps: []float64{46, 47, 48, 49}},
			},
			HardwareIO: &HardwareIOTelemetry{
				HDMI:  "disconnected",
				HDMI2: "disconnected",
				USBSlots: []USBSlot{
					{PortLabel: "USB-C 10G", State: "empty"},
				},
				Bluetooth:   &BluetoothAdapterTelemetry{Present: true, HCI: "hci0", Powered: true},
				WiFiAdapter: &WiFiAdapterTelemetry{Iface: "wlo1", Driver: "iwlwifi", OperState: "down"},
			},
		},
		Ports: []PortTelemetry{
			{ID: "enp2s0", Label: "LAN 2 (2.5G)", Role: "UPLINK", ConnectedTo: "Test Router 2.5G", Status: "up-2.5g"},
		},
		Disks: []DiskTelemetry{
			{ID: "vol1", SmartID: "vol1", PhysicalDev: "nvme0n1", DriveBus: "nvme", BackingChain: []string{"dm-0", "md0", "nvme0n1p3", "nvme0n1"}, SensorTemps: []float64{41, 43}},
		},
		Docker: []DockerTelemetry{
			{ID: "abc", Name: "gateway-caddy", Protection: "locked"},
		},
		Clients: []ClientTelemetry{
			{MAC: "02:00:00:00:00:11", IP: "192.0.2.50", InternetPaused: true, FamilyProtected: false, HAName: "Desk Lamp", HARoom: "Studio"},
		},
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal TelemetrySnapshot: %v", err)
	}
	body := string(raw)
	for _, want := range []string{
		`"platformMode":"fnos-linux"`,
		`"gatewayRouter":{`,
		`"hostIp":"192.0.2.201"`,
		`"wanProto":"dhcp"`,
		`"thermalSensors":[`,
		`"hdmi2":"disconnected"`,
		`"usbSlots":[`,
		`"driveBus":"nvme"`,
		`"sensorTemps":[41,43]`,
		`"protection":"locked"`,
		`"internetPaused":true`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected JSON to contain %s, got %s", want, body)
		}
	}

	radioRaw, err := json.Marshal(RadioTelemetry{
		Iface:         "wl0",
		TxPowerMode:   "max",
		ScanAvailable: &scanAvail,
	})
	if err != nil {
		t.Fatalf("marshal RadioTelemetry: %v", err)
	}
	if !strings.Contains(string(radioRaw), `"txPowerMode":"max"`) || !strings.Contains(string(radioRaw), `"scanAvailable":false`) {
		t.Fatalf("unexpected RadioTelemetry JSON: %s", string(radioRaw))
	}
}
