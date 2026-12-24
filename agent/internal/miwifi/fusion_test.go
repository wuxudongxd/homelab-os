package miwifi

import (
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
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
		DMZKnown:     true,
		DMZEnabled:   false,
		UPnP:         UPnPInfo{Known: true, Enabled: true},
		QoS:          QoSInfo{Known: true, Enabled: false},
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
	if got.WiFiClients != 2 || got.WiredClients != 1 || got.PortForwards != 1 || !got.MLOSupport {
		t.Fatalf("unexpected counts/flags: %+v", got)
	}
	if got.DMZEnabled == nil || *got.DMZEnabled {
		t.Fatalf("expected known DMZEnabled=false, got %v", got.DMZEnabled)
	}
	if got.UPnPEnabled == nil || !*got.UPnPEnabled {
		t.Fatalf("expected known UPnPEnabled=true, got %v", got.UPnPEnabled)
	}
	if got.QoSEnabled == nil || *got.QoSEnabled {
		t.Fatalf("expected known QoSEnabled=false, got %v", got.QoSEnabled)
	}
	if got.WanIsPrivate == nil || *got.WanIsPrivate {
		t.Fatalf("expected WanIsPrivate=false for public RFC5737 test IP, got %v", got.WanIsPrivate)
	}
	rawJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal GatewayRouterTelemetry: %v", err)
	}
	js := string(rawJSON)
	for _, wantKey := range []string{`"dmzEnabled":false`, `"upnpEnabled":true`, `"qosEnabled":false`, `"wanIsPrivate":false`} {
		if !strings.Contains(js, wantKey) {
			t.Fatalf("expected %s in serialized JSON, got %s", wantKey, js)
		}
	}
	// RFC1918 and RFC6598 CGNAT WAN IPs must set WanIsPrivate=true.
	for _, octets := range [][4]byte{{10, 0, 0, 2}, {172, 16, 0, 2}, {192, 168, 1, 2}, {100, 64, 0, 2}} {
		privIP := netip.AddrFrom4(octets).String()
		snapPriv := snap
		wCopy := *snap.WAN
		wCopy.IPv4 = privIP
		snapPriv.WAN = &wCopy
		gotPriv := BuildGatewayRouterTelemetry(snapPriv, site, 2500)
		if gotPriv.WanIsPrivate == nil || !*gotPriv.WanIsPrivate {
			t.Fatalf("expected WanIsPrivate=true for %s, got %v", privIP, gotPriv.WanIsPrivate)
		}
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
	if degraded.DMZEnabled != nil || degraded.UPnPEnabled != nil || degraded.QoSEnabled != nil || degraded.WanIsPrivate != nil {
		t.Fatalf("unknown flags must stay nil in degraded telemetry: %+v", degraded)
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

func TestResolveHostUplinkSpeedBehindOVSAndHAAndOfflineClients(t *testing.T) {
	// 1. OVS bridge has no readable speed while physical UPLINK port reports 2500.
	sysDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(sysDir, "enp2s0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sysDir, "enp2s0", "speed"), []byte("2500\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sysDir, "enp1s0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sysDir, "enp1s0", "speed"), []byte("-1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	siteOVS := &config.SiteConfig{
		PlatformMode: "fnos-linux",
		LANInterface: "enp2s0-ovs",
		PhysicalPorts: []config.PhysicalPortConfig{
			{ID: "enp1s0", Role: "LAN"},
			{ID: "enp2s0", Role: "UPLINK"},
		},
	}
	if got := resolveHostUplinkSpeedFrom(sysDir, siteOVS); got != 2500 {
		t.Fatalf("expected 2500 via UPLINK physical NIC, got %d", got)
	}
	// Even without PhysicalPorts, -ovs suffix fallback must find enp2s0.
	siteSuffixOnly := &config.SiteConfig{
		PlatformMode: "fnos-linux",
		LANInterface: "enp2s0-ovs",
	}
	if got := resolveHostUplinkSpeedFrom(sysDir, siteSuffixOnly); got != 2500 {
		t.Fatalf("expected 2500 via -ovs suffix strip fallback, got %d", got)
	}

	// 2. HA _miap suffix matching, guest SSID non-overwrite, online 2.4g -> wl1 fallback, offline iface omitted.
	site := &config.SiteConfig{
		PlatformMode: "fnos-linux",
		LANInterface: "enp2s0-ovs",
		APNodes:      []config.APNode{{ID: "router-main", Name: "Main Router"}},
	}
	site.Normalize()
	snap := Snapshot{
		Radios: []RouterRadio{
			{Iface: "wl1", SSID: "Lab24", Band: "2.4 GHz", Enabled: true, Channel: 6, WidthMHz: 20},
			{Iface: "wl0", SSID: "Lab5G", Band: "5 GHz", Enabled: true, Channel: 40, WidthMHz: 80},
			{Iface: "wl14", SSID: "LabGuest", Band: "2.4 GHz", Enabled: false, IsGuest: true},
		},
		Clients: []RouterClient{
			{
				MAC:        "02:00:00:00:03:01",
				IP:         "192.0.2.60",
				Name:       "lumi-acpartner-mcn02_miapA1B2",
				OriginName: "lumi-acpartner-mcn02_miapA1B2",
				Online:     true,
				Band:       "2.4g",
				WANAllowed: true,
			},
			{
				MAC:        "02:00:00:00:03:02",
				IP:         "",
				Name:       "OfflineWatch",
				Online:     false,
				Band:       "",
				WANAllowed: true,
			},
		},
	}
	haLabels := map[string]insights.HADeviceLabel{
		"900010": {Name: "AC Companion", Room: "Zone-C", Model: "lumi.acpartner.mcn02"},
	}
	clients := BuildClientTelemetries(snap, site, haLabels)
	if len(clients) != 2 {
		t.Fatalf("expected 2 clients, got %d", len(clients))
	}
	ac := clients[0]
	if ac.HAName != "AC Companion" || ac.HARoom != "Zone-C" {
		t.Fatalf("expected _miap suffix HA match, got %+v", ac)
	}
	if ac.Interface != "wl1" || ac.SSID != "Lab24" {
		t.Fatalf("expected 2.4g fallback iface=wl1 and non-guest SSID=Lab24, got iface=%q ssid=%q", ac.Interface, ac.SSID)
	}
	off := clients[1]
	if off.Online || off.Interface != "" || off.Band != "" || off.SSID != "" {
		t.Fatalf("offline client must not fabricate iface/band/ssid, got %+v", off)
	}
}
