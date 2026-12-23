package miwifi

import (
	"testing"

	"homelab-agent/internal/config"
	"homelab-agent/internal/insights"
)

func TestBuildGatewayRouterTelemetryHonestyAndPortCorrelation(t *testing.T) {
	site := &config.SiteConfig{
		PlatformMode: "fnos-linux",
		HostName:     "Lab-Host-NAS",
		GatewayIP:    "192.0.2.1",
		MiWiFi: config.MiWiFiConfig{
			Enabled:     true,
			BaseURL:     "http://192.0.2.1",
			RouterName:  "MainRouter",
			RouterModel: "Router-2.5G",
		},
	}
	site.Normalize()

	cpuLoad := 0.254
	memUse := 0.625
	snap := Snapshot{
		Health: HealthStatus{
			Configured: true,
			Reachable:  true,
			AuthState:  AuthOK,
		},
		Init: &InitInfo{
			Hardware:   "TESTHW",
			ROMVersion: "1.0.87",
		},
		Status: &RouterStatus{
			CPUCore:         4,
			CPUHz:           "1100MHz",
			CPULoadRatio:    &cpuLoad,
			MemUsageRatio:   &memUse,
			MemTotalMB:      512,
			TempC:           nil, // router reports 0 -> must stay nil
			UptimeSec:       12345,
			OnlineCount:     3,
			TotalCount:      4,
			WANDownBytesSec: 1250000, // 10 Mbps
			WANUpBytesSec:   250000,  // 2 Mbps
			WANDownTotal:    500000,
			WANUpTotal:      100000,
		},
		WAN: &RouterWAN{
			LinkUp:      true,
			Proto:       "dhcp",
			IPv4:        "198.51.100.2",
			Gateway:     "198.51.100.1",
			UptimeSec:   12300,
			MAC:         "02:00:00:00:00:BB",
			IPv6Enabled: false,
		},
		LANIP:  "192.0.2.1",
		LANMAC: "02:00:00:00:00:AA",
		Ports: []RouterPort{
			{Index: 1, Label: "1", Role: "wan", MaxSpeedMbps: 1000, LinkUp: true},
			{Index: 2, Label: "2", Role: "lan", MaxSpeedMbps: 1000, LinkUp: false},
			{Index: 3, Label: "3", Role: "lan", MaxSpeedMbps: 1000, LinkUp: false},
			{Index: 4, Label: "4(2.5G)", Role: "lan", MaxSpeedMbps: 2500, LinkUp: true},
		},
		Clients: []RouterClient{
			{MAC: "02:00:00:00:01:01", Online: true, Band: "wired"},
			{MAC: "02:00:00:00:01:02", Online: true, Band: "5g"},
			{MAC: "02:00:00:00:01:03", Online: true, Band: "2.4g"},
			{MAC: "02:00:00:00:01:04", Online: false, Band: "2.4g"},
		},
		PortForwards: []PortForwardRule{{Name: "Rule1"}},
		UPnP:         UPnPInfo{Known: true, Enabled: true},
		QoS:          QoSInfo{Enabled: false},
		MLOSupport:   true,
	}

	got := BuildGatewayRouterTelemetry(snap, site, 2500)
	if got == nil {
		t.Fatal("expected non-nil GatewayRouterTelemetry")
	}
	if !got.Online || !got.Authenticated || got.Degraded || got.AuthState != "ok" {
		t.Fatalf("unexpected auth/online state: %+v", got)
	}
	if got.TempC != nil {
		t.Fatalf("expected TempC nil when unmeasured, got %v", *got.TempC)
	}
	if got.CPULoadPct == nil || *got.CPULoadPct != 25.4 || got.MemUsedPct == nil || *got.MemUsedPct != 62.5 {
		t.Fatalf("unexpected CPU/Mem pct: cpu=%v mem=%v", got.CPULoadPct, got.MemUsedPct)
	}
	if got.WANDownMbps == nil || *got.WANDownMbps != 10 || got.WANUpMbps == nil || *got.WANUpMbps != 2 {
		t.Fatalf("unexpected WAN rates: down=%v up=%v", got.WANDownMbps, got.WANUpMbps)
	}
	if got.WiFiClients != 2 || got.WiredClients != 1 || got.PortForwards != 1 || !got.UPnPEnabled || !got.MLOSupport {
		t.Fatalf("unexpected counts/flags: %+v", got)
	}
	if len(got.Ports) != 4 {
		t.Fatalf("expected 4 ports, got %d", len(got.Ports))
	}
	if got.Ports[3].SpeedMbps == nil || *got.Ports[3].SpeedMbps != 2500 || got.Ports[3].PeerName != "Lab-Host-NAS" {
		t.Fatalf("expected 2.5G LAN port correlated with host uplink, got %+v", got.Ports[3])
	}
	if got.Ports[1].SpeedMbps != nil || got.Ports[1].PeerName != "" {
		t.Fatalf("down LAN port must not fabricate speed/peer: %+v", got.Ports[1])
	}

	// Degraded/unconfigured mode must still return structured status with Degraded=true.
	degraded := BuildGatewayRouterTelemetry(Snapshot{
		Health: HealthStatus{Configured: false, Reachable: true, AuthState: AuthUnconfigured},
		Init:   &InitInfo{Hardware: "TESTHW", ROMVersion: "1.0.87"},
	}, site, 0)
	if degraded == nil || !degraded.Degraded || degraded.Authenticated || degraded.AuthState != "unconfigured" {
		t.Fatalf("unexpected degraded telemetry: %+v", degraded)
	}
}

func TestBuildClientsAndRadiosFusion(t *testing.T) {
	site := &config.SiteConfig{
		PlatformMode: "fnos-linux",
		LANInterface: "enp2s0",
		APNodes:      []config.APNode{{ID: "router-main", Name: "Main Router"}},
	}
	site.Normalize()

	noise := -95
	snap := Snapshot{
		Radios: []RouterRadio{
			{Iface: "wl1", SSID: "Lab24", Band: "2.4 GHz", Enabled: true, Channel: 6, WidthMHz: 20, TxPowerMode: "max", NoiseFloorDbm: &noise, ClientsCount: 1},
			{Iface: "wl0", SSID: "Lab5G", Band: "5 GHz", Enabled: true, Channel: 40, WidthMHz: 80, TxPowerMode: "max", ClientsCount: 1},
		},
		Clients: []RouterClient{
			{
				MAC:             "02:00:00:00:02:01",
				IP:              "192.0.2.50",
				Name:            "Smart Plug",
				OriginName:      "lumi-plug-test01_miio900001",
				Online:          true,
				FixedIP:         true,
				Band:            "2.4g",
				Iface:           "wl1",
				WANAllowed:      false,
				FamilyProtected: false,
				DownBytesSec:    125000,
				UpBytesSec:      62500,
				TotalDownBytes:  1024 * 1024 * 1024,
				TotalUpBytes:    512 * 1024 * 1024,
				HasCumulative:   true,
				UptimeSec:       3600,
			},
			{
				MAC:             "02:00:00:00:02:02",
				IP:              "192.0.2.51",
				Name:            "Lamp",
				OriginName:      "yeelink-lamp-unique",
				Online:          true,
				Band:            "5g",
				Iface:           "wl0",
				WANAllowed:      true,
				FamilyProtected: true,
			},
		},
	}

	haLabels := map[string]insights.HADeviceLabel{
		"900001": {Name: "Desk Plug", Room: "Zone-A", Model: "lumi.plug.test01"},
		"900002": {Name: "Desk Lamp", Room: "Zone-B", Model: "yeelink.lamp.unique"},
	}

	clients := BuildClientTelemetries(snap, site, haLabels)
	if len(clients) != 2 {
		t.Fatalf("expected 2 clients, got %d", len(clients))
	}
	c0 := clients[0]
	if c0.MAC != "02:00:00:00:02:01" || !c0.InternetPaused || c0.SSID != "Lab24" || c0.UplinkNode != "router-main" {
		t.Fatalf("unexpected client 0: %+v", c0)
	}
	if c0.HAName != "Desk Plug" || c0.HARoom != "Zone-A" || c0.TotalRxGB != 1 || c0.TotalTxGB != 0.5 {
		t.Fatalf("unexpected HA/traffic fields on client 0: %+v", c0)
	}
	if c0.SignalDbm != 0 || c0.SNR != 0 || c0.LinkSpeedMbps != 0 {
		t.Fatalf("unmeasured Wi-Fi PHY fields must stay 0: %+v", c0)
	}
	c1 := clients[1]
	if !c1.FamilyProtected || c1.InternetPaused || c1.HAName != "Desk Lamp" || c1.HARoom != "Zone-B" || c1.SSID != "Lab5G" {
		t.Fatalf("unexpected client 1: %+v", c1)
	}

	radios := BuildRadioTelemetries(snap)
	if len(radios) != 2 {
		t.Fatalf("expected 2 radios, got %d", len(radios))
	}
	if radios[0].FreqGHz != "2.437 GHz" || radios[0].NoiseFloorDbm != -95 || radios[0].ScanAvailable == nil || *radios[0].ScanAvailable {
		t.Fatalf("unexpected 2.4G radio: %+v", radios[0])
	}
	if radios[1].FreqGHz != "5.200 GHz" || radios[1].TxPowerMode != "max" || radios[1].TxPowerDbm != 0 {
		t.Fatalf("unexpected 5G radio: %+v", radios[1])
	}
}
