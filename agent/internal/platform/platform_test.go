package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"homelab-agent/internal/config"
)

func TestPlatformCapabilitiesFieldCountAndJSONKeys(t *testing.T) {
	caps := OpenWrtDefaults("local")
	typ := reflect.TypeOf(caps)
	if typ.NumField() != 53 {
		t.Fatalf("PlatformCapabilities field count = %d, want 53", typ.NumField())
	}

	raw, err := json.Marshal(caps)
	if err != nil {
		t.Fatalf("marshal PlatformCapabilities: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal PlatformCapabilities: %v", err)
	}
	if len(decoded) != 53 {
		t.Fatalf("serialized JSON keys = %d, want 53", len(decoded))
	}

	wantKeys := []string{
		"platformMode", "chassisProfile", "topologyMode", "authMode", "conntrackScope",
		"gatewayRouter", "devicePause", "deviceQos", "deviceSchedules", "deviceQuotas",
		"zoneFirewall", "sqm", "wanReconnect", "wanAddressHistory", "staticDhcpRead",
		"staticDhcpWrite", "portForwardsRead", "portForwardsWrite", "upnpRead", "upnpRevoke",
		"gatewayExposure", "dnsQueryStream", "dnsRewrites", "mihomoDnsSync", "mihomoRuleProviders",
		"nikkiRules", "nikkiAction", "rescueEndpoint", "safeOpsRecovery", "otaCheck",
		"radioTelemetry", "radioNeighborScan", "radioPerClientRssi", "wifiWalkTest",
		"fanControl", "cpuFreqControl", "hdIdle", "diskWakeTrace", "sambaSharesRead",
		"sambaSharesWrite", "sambaSessions", "crontabRead", "crontabWrite", "systemBackup",
		"hostReboot", "packetCapture", "traceroute", "mdns", "bluetoothGateway",
		"bluetoothRssi", "caddyRoutes", "docker", "tailscale",
	}
	for _, key := range wantKeys {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("missing canonical PlatformCapabilities JSON key %q", key)
		}
	}
}

func TestDetectPrecedenceAndInstalledSplit(t *testing.T) {
	dir := t.TempDir()
	openwrtFile := filepath.Join(dir, "openwrt_release")
	trimFile := filepath.Join(dir, "trim_version")
	osRelFile := filepath.Join(dir, "os-release")
	dmiFile := filepath.Join(dir, "product_name")

	if err := os.WriteFile(openwrtFile, []byte("DISTRIB_DESCRIPTION='OpenWrt 24.10.0'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trimFile, []byte("1.2.1202\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(osRelFile, []byte("PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dmiFile, []byte("EQ13\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	siteFNOS := &config.SiteConfig{
		PlatformMode:  "fnos-linux",
		StorageMounts: config.StorageMountsConfig{RouterDataDir: "/srv/homelab"},
		MiWiFi:        config.MiWiFiConfig{Enabled: true},
	}
	siteFNOS.Normalize()

	// 1. site.json platformMode overrides openwrt_release and separates InstalledHost vs OpenWrtRouter.
	rt := Detect(siteFNOS, DetectOptions{
		GOOS:           "linux",
		ExecutablePath: DefaultInstalledBinary,
		DataDir:        "/srv/homelab",
		OpenWrtRelease: openwrtFile,
		TrimVersion:    trimFile,
		OSRelease:      osRelFile,
		DMIProductName: dmiFile,
	})
	if rt.Mode != ModeFNOSLinux || !rt.IsFNOS() || rt.IsOpenWrt() {
		t.Fatalf("expected fnos-linux runtime, got %+v", rt)
	}
	if rt.ChassisProfile != ChassisBeelinkEQ13 || rt.TopologyMode != TopologyDualNode {
		t.Fatalf("unexpected chassis/topology: %+v", rt)
	}
	if !rt.InstalledHost || rt.OpenWrtRouter {
		t.Fatalf("fnOS installed host must set InstalledHost=true and OpenWrtRouter=false, got %+v", rt)
	}
	if rt.OSVersion != "fnOS 1.2.1202 (Debian GNU/Linux 12 (bookworm))" {
		t.Fatalf("unexpected fnOS OSVersion: %q", rt.OSVersion)
	}

	// 2. Env mode applies when site.json omits platformMode.
	rtEnv := Detect(config.Default(), DetectOptions{
		GOOS:           "linux",
		EnvMode:        "fnos-linux",
		OpenWrtRelease: openwrtFile,
		TrimVersion:    trimFile,
		OSRelease:      osRelFile,
		DMIProductName: dmiFile,
	})
	if rtEnv.Mode != ModeFNOSLinux {
		t.Fatalf("expected env mode fnos-linux, got %+v", rtEnv)
	}

	// 3. /etc/openwrt_release selects OpenWrt and sets OpenWrtRouter=true when installed.
	siteOW := &config.SiteConfig{
		StorageMounts: config.StorageMountsConfig{RouterDataDir: "/srv/router"},
	}
	siteOW.Normalize()
	rtOW := Detect(siteOW, DetectOptions{
		GOOS:           "linux",
		ExecutablePath: DefaultInstalledBinary,
		DataDir:        "/srv/router",
		OpenWrtRelease: openwrtFile,
		TrimVersion:    trimFile,
		OSRelease:      osRelFile,
	})
	if rtOW.Mode != ModeOpenWrt || !rtOW.InstalledHost || !rtOW.OpenWrtRouter {
		t.Fatalf("expected installed OpenWrt router, got %+v", rtOW)
	}
	if rtOW.OSVersion != "OpenWrt 24.10.0" {
		t.Fatalf("unexpected OpenWrt OSVersion: %q", rtOW.OSVersion)
	}

	// 4. /etc/trim_version alone auto-detects fnos-linux when openwrt_release is absent.
	rtTrim := Detect(config.Default(), DetectOptions{
		GOOS:           "linux",
		OpenWrtRelease: filepath.Join(dir, "missing"),
		TrimVersion:    trimFile,
		OSRelease:      osRelFile,
		DMIProductName: dmiFile,
	})
	if rtTrim.Mode != ModeFNOSLinux {
		t.Fatalf("expected trim_version auto-detection to choose fnos-linux, got %+v", rtTrim)
	}
}

func TestBuildCapabilitiesFNOSAuthOKAndDegraded(t *testing.T) {
	site := &config.SiteConfig{
		PlatformMode: "fnos-linux",
		Auth:         config.AuthSiteConfig{Mode: "authelia"},
		MiWiFi:       config.MiWiFiConfig{Enabled: true},
	}
	site.Normalize()

	rt := Runtime{
		Mode:           ModeFNOSLinux,
		ChassisProfile: ChassisBeelinkEQ13,
		TopologyMode:   TopologyDualNode,
		InstalledHost:  true,
		OpenWrtRouter:  false,
	}

	sigOK := CapabilitySignals{
		MiWiFiAuthOK:        true,
		FanAvailable:        false,
		HasRotationalDisk:   false,
		MihomoRuleProviders: false,
		CPUFreqWritable:     true,
		HasSambaStatus:      true,
		HasSystemdReboot:    true,
		HasTcpdump:          false,
		HasTraceroute:       true,
		HasAvahiBrowse:      true,
		HasHABluetooth:      true,
		HasBluetoothRSSI:    false,
		TailscaleConfigured: true,
		CaddyConfigured:     true,
		DockerAvailable:     true,
	}
	caps := BuildCapabilities(rt, site, sigOK)
	if caps.PlatformMode != ModeFNOSLinux || caps.ChassisProfile != ChassisBeelinkEQ13 || caps.TopologyMode != TopologyDualNode {
		t.Fatalf("unexpected core caps: %+v", caps)
	}
	if caps.AuthMode != "authelia" || caps.ConntrackScope != "none" {
		t.Fatalf("unexpected auth/conntrack caps: %+v", caps)
	}
	if !caps.GatewayRouter || !caps.DevicePause || !caps.StaticDHCPRead || !caps.PortForwardsRead || !caps.UPnPRead || !caps.GatewayExposure || !caps.RadioTelemetry {
		t.Fatalf("expected BE3600 auth-ok capabilities true, got %+v", caps)
	}
	if caps.DeviceQoS || caps.DeviceSchedules || caps.DeviceQuotas || caps.ZoneFirewall || caps.SQM ||
		caps.WANReconnect || caps.WANAddressHistory || caps.StaticDHCPWrite || caps.PortForwardsWrite ||
		caps.UPnPRevoke || caps.DNSQueryStream || caps.DNSRewrites || caps.MihomoDNSSync ||
		caps.MihomoRuleProviders || caps.NikkiRules || caps.RescueEndpoint || caps.SafeOpsRecovery ||
		caps.OTACheck || caps.RadioNeighborScan || caps.RadioPerClientRssi || caps.WiFiWalkTest ||
		caps.FanControl || caps.HDIdle || caps.DiskWakeTrace || caps.SambaSharesWrite ||
		caps.CrontabWrite || caps.PacketCapture || caps.BluetoothRssi {
		t.Fatalf("unexpected unsupported capability enabled on EQ13/fnOS: %+v", caps)
	}
	if !caps.NikkiAction || !caps.CPUFreqControl || !caps.SambaSharesRead || !caps.SambaSessions ||
		!caps.CrontabRead || !caps.SystemBackup || !caps.HostReboot || !caps.Traceroute ||
		!caps.MDNS || !caps.BluetoothGateway || !caps.CaddyRoutes || !caps.Docker || !caps.Tailscale {
		t.Fatalf("expected EQ13/fnOS supported capabilities true, got %+v", caps)
	}

	// Degraded companion router disables router-auth-backed controls while keeping host capabilities active.
	sigDegraded := sigOK
	sigDegraded.MiWiFiAuthOK = false
	capsDeg := BuildCapabilities(rt, site, sigDegraded)
	if !capsDeg.GatewayRouter {
		t.Fatal("gatewayRouter should remain true (degraded) when miwifi is enabled")
	}
	if capsDeg.DevicePause || capsDeg.StaticDHCPRead || capsDeg.PortForwardsRead || capsDeg.UPnPRead || capsDeg.GatewayExposure || capsDeg.RadioTelemetry {
		t.Fatalf("router-backed capabilities must be false when BE3600 auth is degraded: %+v", capsDeg)
	}
	if !capsDeg.Docker || !capsDeg.Tailscale || !capsDeg.CPUFreqControl {
		t.Fatalf("host capabilities must remain active when BE3600 is degraded: %+v", capsDeg)
	}

	// Containerized fnOS host without /sys rw, smbstatus, or systemd must report those 3 caps honestly as false.
	sigContainer := sigOK
	sigContainer.CPUFreqWritable = false
	sigContainer.HasSambaStatus = false
	sigContainer.HasSystemdReboot = false
	capsC := BuildCapabilities(rt, site, sigContainer)
	if capsC.CPUFreqControl || capsC.SambaSessions || capsC.HostReboot {
		t.Fatalf("containerized host must report false for unwritable cpufreq / missing smbstatus / missing systemd: %+v", capsC)
	}
}
