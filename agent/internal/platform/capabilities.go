package platform

import (
	"os"
	"os/exec"
	"strings"

	"homelab-agent/internal/config"
)

// PlatformCapabilities is the exact 53-field backend -> frontend capabilities contract.
// Unsupported features are reported honestly as false so the UI hides controls instead of
// fabricating zeros or dead buttons.
type PlatformCapabilities struct {
	// Core (5)
	PlatformMode   string `json:"platformMode"`   // "openwrt" | "fnos-linux"
	ChassisProfile string `json:"chassisProfile"` // "n150-6port" | "beelink-eq13"
	TopologyMode   string `json:"topologyMode"`   // "all-in-one" | "dual-node"
	AuthMode       string `json:"authMode"`       // "local" | "authelia" | "hybrid"
	ConntrackScope string `json:"conntrackScope"` // "gateway" | "host" | "none"

	// Router & Network (25)
	GatewayRouter       bool `json:"gatewayRouter"`
	DevicePause         bool `json:"devicePause"`
	DeviceQoS           bool `json:"deviceQos"`
	DeviceSchedules     bool `json:"deviceSchedules"`
	DeviceQuotas        bool `json:"deviceQuotas"`
	ZoneFirewall        bool `json:"zoneFirewall"`
	SQM                 bool `json:"sqm"`
	WANReconnect        bool `json:"wanReconnect"`
	WANAddressHistory   bool `json:"wanAddressHistory"`
	StaticDHCPRead      bool `json:"staticDhcpRead"`
	StaticDHCPWrite     bool `json:"staticDhcpWrite"`
	PortForwardsRead    bool `json:"portForwardsRead"`
	PortForwardsWrite   bool `json:"portForwardsWrite"`
	UPnPRead            bool `json:"upnpRead"`
	UPnPRevoke          bool `json:"upnpRevoke"`
	GatewayExposure     bool `json:"gatewayExposure"`
	DNSQueryStream      bool `json:"dnsQueryStream"`
	DNSRewrites         bool `json:"dnsRewrites"`
	MihomoDNSSync       bool `json:"mihomoDnsSync"`
	MihomoRuleProviders bool `json:"mihomoRuleProviders"`
	NikkiRules          bool `json:"nikkiRules"`
	NikkiAction         bool `json:"nikkiAction"`
	RescueEndpoint      bool `json:"rescueEndpoint"`
	SafeOpsRecovery     bool `json:"safeOpsRecovery"`
	OTACheck            bool `json:"otaCheck"`

	// Wireless & RF (4)
	RadioTelemetry     bool `json:"radioTelemetry"`
	RadioNeighborScan  bool `json:"radioNeighborScan"`
	RadioPerClientRssi bool `json:"radioPerClientRssi"`
	WiFiWalkTest       bool `json:"wifiWalkTest"`

	// Host & Storage (11)
	FanControl       bool `json:"fanControl"`
	CPUFreqControl   bool `json:"cpuFreqControl"`
	HDIdle           bool `json:"hdIdle"`
	DiskWakeTrace    bool `json:"diskWakeTrace"`
	SambaSharesRead  bool `json:"sambaSharesRead"`
	SambaSharesWrite bool `json:"sambaSharesWrite"`
	SambaSessions    bool `json:"sambaSessions"`
	CrontabRead      bool `json:"crontabRead"`
	CrontabWrite     bool `json:"crontabWrite"`
	SystemBackup     bool `json:"systemBackup"`
	HostReboot       bool `json:"hostReboot"`

	// Diagnostics & Services (8)
	PacketCapture    bool `json:"packetCapture"`
	Traceroute       bool `json:"traceroute"`
	MDNS             bool `json:"mdns"`
	BluetoothGateway bool `json:"bluetoothGateway"`
	BluetoothRssi    bool `json:"bluetoothRssi"`
	CaddyRoutes      bool `json:"caddyRoutes"`
	Docker           bool `json:"docker"`
	Tailscale        bool `json:"tailscale"`
}

// CapabilitySignals carries dynamic runtime observations folded into PlatformCapabilities.
type CapabilitySignals struct {
	MiWiFiAuthOK        bool
	FanAvailable        bool
	HasRotationalDisk   bool
	MihomoRuleProviders bool
	CPUFreqWritable     bool
	HasSambaStatus      bool
	HasSystemdReboot    bool
	HasTcpdump          bool
	HasTraceroute       bool
	HasAvahiBrowse      bool
	HasHABluetooth      bool
	HasBluetoothRSSI    bool
	TailscaleConfigured bool
	CaddyConfigured     bool
	DockerAvailable     bool
}

// OpenWrtDefaults returns the canonical OpenWrt gateway capability set.
func OpenWrtDefaults(authMode string) PlatformCapabilities {
	if authMode == "" {
		authMode = config.DefaultAuthMode
	}
	return PlatformCapabilities{
		PlatformMode:        ModeOpenWrt,
		ChassisProfile:      ChassisN150SixPort,
		TopologyMode:        TopologyAllInOne,
		AuthMode:            authMode,
		ConntrackScope:      "gateway",
		GatewayRouter:       false,
		DevicePause:         true,
		DeviceQoS:           true,
		DeviceSchedules:     true,
		DeviceQuotas:        true,
		ZoneFirewall:        true,
		SQM:                 true,
		WANReconnect:        true,
		WANAddressHistory:   true,
		StaticDHCPRead:      true,
		StaticDHCPWrite:     true,
		PortForwardsRead:    true,
		PortForwardsWrite:   true,
		UPnPRead:            true,
		UPnPRevoke:          true,
		GatewayExposure:     true,
		DNSQueryStream:      true,
		DNSRewrites:         true,
		MihomoDNSSync:       true,
		MihomoRuleProviders: true,
		NikkiRules:          true,
		NikkiAction:         true,
		RescueEndpoint:      true,
		SafeOpsRecovery:     true,
		OTACheck:            true,
		RadioTelemetry:      true,
		RadioNeighborScan:   true,
		RadioPerClientRssi:  true,
		WiFiWalkTest:        true,
		FanControl:          true,
		CPUFreqControl:      true,
		HDIdle:              true,
		DiskWakeTrace:       true,
		SambaSharesRead:     true,
		SambaSharesWrite:    true,
		SambaSessions:       true,
		CrontabRead:         true,
		CrontabWrite:        true,
		SystemBackup:        true,
		HostReboot:          true,
		PacketCapture:       true,
		Traceroute:          true,
		MDNS:                true,
		BluetoothGateway:    true,
		BluetoothRssi:       true,
		CaddyRoutes:         true,
		Docker:              true,
		Tailscale:           true,
	}
}

// BuildCapabilities computes the canonical 53-field PlatformCapabilities for the active runtime.
func BuildCapabilities(rt Runtime, site *config.SiteConfig, sig CapabilitySignals) PlatformCapabilities {
	authMode := config.DefaultAuthMode
	if site != nil {
		authMode = site.EffectiveAuthMode()
	}
	if !rt.IsFNOS() {
		caps := OpenWrtDefaults(authMode)
		if rt.ChassisProfile != "" {
			caps.ChassisProfile = rt.ChassisProfile
		}
		if rt.TopologyMode != "" {
			caps.TopologyMode = rt.TopologyMode
		}
		return caps
	}

	miwifiEnabled := site != nil && site.MiWiFi.Enabled
	miwifiReady := miwifiEnabled && sig.MiWiFiAuthOK
	chassis := rt.ChassisProfile
	if chassis == "" {
		chassis = ChassisBeelinkEQ13
	}
	topology := rt.TopologyMode
	if topology == "" {
		topology = TopologyDualNode
	}

	return PlatformCapabilities{
		PlatformMode:        ModeFNOSLinux,
		ChassisProfile:      chassis,
		TopologyMode:        topology,
		AuthMode:            authMode,
		ConntrackScope:      "none",
		GatewayRouter:       miwifiEnabled,
		DevicePause:         miwifiReady,
		DeviceQoS:           false,
		DeviceSchedules:     false,
		DeviceQuotas:        false,
		ZoneFirewall:        false,
		SQM:                 false,
		WANReconnect:        false,
		WANAddressHistory:   false,
		StaticDHCPRead:      miwifiReady,
		StaticDHCPWrite:     false,
		PortForwardsRead:    miwifiReady,
		PortForwardsWrite:   false,
		UPnPRead:            miwifiReady,
		UPnPRevoke:          false,
		GatewayExposure:     miwifiReady,
		DNSQueryStream:      false,
		DNSRewrites:         false,
		MihomoDNSSync:       false,
		MihomoRuleProviders: sig.MihomoRuleProviders,
		NikkiRules:          false,
		NikkiAction:         true,
		RescueEndpoint:      false,
		SafeOpsRecovery:     false,
		OTACheck:            false,
		RadioTelemetry:      miwifiReady,
		RadioNeighborScan:   false,
		RadioPerClientRssi:  false,
		WiFiWalkTest:        false,
		FanControl:          sig.FanAvailable,
		CPUFreqControl:      sig.CPUFreqWritable,
		HDIdle:              sig.HasRotationalDisk,
		DiskWakeTrace:       sig.HasRotationalDisk,
		SambaSharesRead:     true,
		SambaSharesWrite:    false,
		SambaSessions:       sig.HasSambaStatus,
		CrontabRead:         true,
		CrontabWrite:        false,
		SystemBackup:        true,
		HostReboot:          sig.HasSystemdReboot,
		PacketCapture:       sig.HasTcpdump,
		Traceroute:          sig.HasTraceroute,
		MDNS:                sig.HasAvahiBrowse,
		BluetoothGateway:    sig.HasHABluetooth,
		BluetoothRssi:       sig.HasBluetoothRSSI,
		CaddyRoutes:         sig.CaddyConfigured,
		Docker:              sig.DockerAvailable,
		Tailscale:           sig.TailscaleConfigured,
	}
}

// ProbeHostSignals inspects local diagnostic binary availability and site config paths once at startup.
func ProbeHostSignals(site *config.SiteConfig) CapabilitySignals {
	sig := CapabilitySignals{
		CPUFreqWritable:  fileWritable("/sys/devices/system/cpu/cpu0/cpufreq/scaling_governor"),
		HasSambaStatus:   hasBinary("smbstatus"),
		HasSystemdReboot: hasBinary("systemctl") && dirExists("/run/systemd/system"),
		HasTcpdump:       hasBinary("tcpdump"),
		HasTraceroute:    hasBinary("traceroute"),
		HasAvahiBrowse:   hasBinary("avahi-browse"),
	}
	if site != nil {
		sig.CaddyConfigured = strings.TrimSpace(site.CaddyfilePath) != ""
		sig.TailscaleConfigured = strings.TrimSpace(site.TailscaleContainer) != "" || hasBinary("tailscale")
		sig.HasHABluetooth = strings.TrimSpace(site.HAStorageDir()) != ""
	} else {
		sig.TailscaleConfigured = hasBinary("tailscale")
	}
	return sig
}

func hasBinary(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func fileWritable(path string) bool {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}
