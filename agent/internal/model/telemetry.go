// Package model defines shared telemetry data-transfer structures.
package model

import (
	"encoding/json"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/platform"
)

// PlatformCapabilities aliases the canonical 53-field capabilities contract.
type PlatformCapabilities = platform.PlatformCapabilities

type FanTelemetry struct {
	Available    bool    `json:"available"`
	Chip         string  `json:"chip"`
	HwmonName    string  `json:"hwmonName"`
	RPM          int     `json:"rpm"`
	Mode         string  `json:"mode"` // "auto" | "manual" | "full"
	DutyPct      int     `json:"dutyPct"`
	PWM          int     `json:"pwm"`
	CPUPeciC     float64 `json:"cpuPeciC"`
	BoardTempC   float64 `json:"boardTempC"`
	VrmTempC     float64 `json:"vrmTempC"`
	AutoStartC   int     `json:"autoStartC"`
	AutoStopC    int     `json:"autoStopC"`
	AutoRampC    int     `json:"autoRampC"`
	AutoFullC    int     `json:"autoFullC"`
	AutoStartPct int     `json:"autoStartPct"`
	ThermalGuard bool    `json:"thermalGuard,omitempty"`
}

type USBDevice struct {
	Bus         int      `json:"bus"`
	DevPath     string   `json:"devPath"`
	PortLabel   string   `json:"portLabel,omitempty"`
	Name        string   `json:"name"`
	VendorID    string   `json:"vendorId"`
	ProductID   string   `json:"productId"`
	SpeedMbps   float64  `json:"speedMbps,omitempty"`
	MaxPowerMa  *int     `json:"maxPowerMa,omitempty"`
	DeviceClass string   `json:"deviceClass"`
	BlockDevice string   `json:"blockDevice,omitempty"`
	ReadMBs     *float64 `json:"readMBs,omitempty"`
	WriteMBs    *float64 `json:"writeMBs,omitempty"`
}

type USBSlot struct {
	PortLabel string `json:"portLabel"`
	State     string `json:"state"`
}

type BluetoothAdapterTelemetry struct {
	Present   bool   `json:"present"`
	HCI       string `json:"hci,omitempty"`
	VendorID  string `json:"vendorId,omitempty"`
	ProductID string `json:"productId,omitempty"`
	Name      string `json:"name,omitempty"`
	Powered   bool   `json:"powered"`
}

type WiFiAdapterTelemetry struct {
	Iface     string   `json:"iface"`
	Driver    string   `json:"driver,omitempty"`
	OperState string   `json:"operstate,omitempty"`
	TempC     *float64 `json:"tempC,omitempty"`
}

type ThermalSensor struct {
	ID       string    `json:"id"`
	Label    string    `json:"label"`
	Driver   string    `json:"driver"`
	TempC    float64   `json:"tempC"`
	MaxC     *float64  `json:"maxC,omitempty"`
	CritC    *float64  `json:"critC,omitempty"`
	SubTemps []float64 `json:"subTemps,omitempty"`
}

type GatewayRouterPort struct {
	Index        int    `json:"index"`
	Label        string `json:"label"`
	Role         string `json:"role"` // "wan" | "lan"
	MaxSpeedMbps int    `json:"maxSpeedMbps"`
	SpeedMbps    *int   `json:"speedMbps,omitempty"`
	LinkUp       bool   `json:"linkUp"`
	PeerName     string `json:"peerName,omitempty"`
}

type GatewayRouterTelemetry struct {
	Provider      string              `json:"provider"`
	Model         string              `json:"model"`
	Hardware      string              `json:"hardware,omitempty"`
	ROMVersion    string              `json:"romVersion,omitempty"`
	Name          string              `json:"name,omitempty"`
	Locale        string              `json:"locale,omitempty"`
	IP            string              `json:"ip"`
	MAC           string              `json:"mac,omitempty"`
	WANMAC        string              `json:"wanMac,omitempty"`
	Online        bool                `json:"online"`
	Authenticated bool                `json:"authenticated"`
	AuthState     string              `json:"authState"` // "ok" | "unconfigured" | "auth_failed" | "unreachable"
	Degraded      bool                `json:"degraded,omitempty"`
	LastError     string              `json:"lastError,omitempty"`
	UptimeSec     *int64              `json:"uptimeSec,omitempty"`
	CPUCores      int                 `json:"cpuCores,omitempty"`
	CPUHz         string              `json:"cpuHz,omitempty"`
	CPULoadPct    *float64            `json:"cpuLoadPct,omitempty"`
	MemUsedPct    *float64            `json:"memUsedPct,omitempty"`
	MemTotalMB    int                 `json:"memTotalMb,omitempty"`
	TempC         *float64            `json:"tempC,omitempty"`
	OnlineClients int                 `json:"onlineClients,omitempty"`
	TotalClients  int                 `json:"totalClients,omitempty"`
	WiFiClients   int                 `json:"wifiClients,omitempty"`
	WiredClients  int                 `json:"wiredClients,omitempty"`
	WANProto      string              `json:"wanProto,omitempty"`
	WANIP         string              `json:"wanIp,omitempty"`
	WANGateway    string              `json:"wanGateway,omitempty"`
	WANIPv6       string              `json:"wanIpv6,omitempty"`
	WANUptimeSec  *int64              `json:"wanUptimeSec,omitempty"`
	WANDownMbps   *float64            `json:"wanDownMbps,omitempty"`
	WANUpMbps     *float64            `json:"wanUpMbps,omitempty"`
	WANDownTotalB *uint64             `json:"wanDownTotalBytes,omitempty"`
	WANUpTotalB   *uint64             `json:"wanUpTotalBytes,omitempty"`
	IPv6Enabled   bool                `json:"ipv6Enabled"`
	MLOSupport    bool                `json:"mloSupport,omitempty"`
	MLOEnabled    bool                `json:"mloEnabled,omitempty"`
	Ports            []GatewayRouterPort `json:"ports,omitempty"`
	PortForwards     int                 `json:"portForwards,omitempty"`
	DMZEnabled       *bool               `json:"dmzEnabled,omitempty"`
	UPnPEnabled      *bool               `json:"upnpEnabled,omitempty"`
	QoSEnabled       *bool               `json:"qosEnabled,omitempty"`
	WanIsPrivate     *bool               `json:"wanIsPrivate,omitempty"`
	LedOn            *bool               `json:"ledOn,omitempty"`
	GuestWifiEnabled *bool               `json:"guestWifiEnabled,omitempty"`
	GuestWifiSsid    string              `json:"guestWifiSsid,omitempty"`
}

type HardwareIOTelemetry struct {
	USB2Slots     [2]USBSlot                 `json:"usb2Slots"`
	USB3Slots     [2]USBSlot                 `json:"usb3Slots"`
	USBSlots      []USBSlot                  `json:"usbSlots,omitempty"`
	USBDevices    []USBDevice                `json:"usbDevices"`
	HDMI          string                     `json:"hdmi"`
	HDMI2         string                     `json:"hdmi2,omitempty"`
	DP            string                     `json:"dp"`
	Console       string                     `json:"console"`
	ConsoleActive *bool                      `json:"consoleActive,omitempty"`
	DiskActiveMBs *float64                   `json:"diskActiveMBs,omitempty"`
	LANPorts      map[string]string          `json:"lanPorts,omitempty"`
	Bluetooth     *BluetoothAdapterTelemetry `json:"bluetooth,omitempty"`
	WiFiAdapter   *WiFiAdapterTelemetry      `json:"wifiAdapter,omitempty"`
}

// Only the current prefix and counts leave the router. Keep earlier assignments
// and the PPP session key on the local data volume.
type WANAddressSummary struct {
	Prefix        string    `json:"ipv6Prefix,omitempty"`
	Since         int64     `json:"since"`
	Redials       int       `json:"redials"`
	IPv4Changes   int       `json:"ipv4Changes"`
	PrefixChanges int       `json:"prefixChanges"`
	IP            string    `json:"-"`
	Observed      time.Time `json:"-"`
}

func (s *WANAddressSummary) Current(ip string, now time.Time) *WANAddressSummary {
	if s == nil || ip == "" || ip != s.IP || now.Sub(s.Observed) > 65*time.Second {
		return nil
	}
	return s
}

// Rates are bytes/second. Keep the original sampling clock across tabs and
// clients: a telemetry refresh or a missed poll must not invent a sample.
type RateSample struct {
	At   int64 `json:"at"`
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

// Only count hours actually observed by this agent. Missing probes stay unknown.
type WANHour struct {
	Hour       int64   `json:"hour"`
	Samples    int     `json:"samples"`
	Online     int     `json:"online"`
	MaxLatency float64 `json:"maxLatency"`
}

type ActiveApp struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Color string `json:"color"`
	Conns int    `json:"conns"`
}

type ActiveAppsSummary struct {
	Ts   int64       `json:"ts"`
	Apps []ActiveApp `json:"apps"`
}

type TrafficTotals struct {
	Total uint64 `json:"total"`
	Proxy uint64 `json:"proxy"`
}

type SystemTelemetry struct {
	Host           string               `json:"host"`
	Model          string               `json:"model,omitempty"`
	CPUModel       string               `json:"cpuModel,omitempty"`
	OSVersion      string               `json:"osVersion"`
	KernelVersion  string               `json:"kernelVersion"`
	CPUPct         *float64             `json:"cpuPct"`
	CPUCores       [4]*float64          `json:"cpuCores"`
	MemUsedGB      *float64             `json:"memUsedGb"`
	MemTotalGB     *float64             `json:"memTotalGb"`
	UptimeSec      int64                `json:"uptimeSec"`
	TempC          *float64             `json:"tempC"`
	CPUPowerW      *float64             `json:"cpuPowerW,omitempty"`
	Load1          *float64             `json:"load1"`
	LanIP          string               `json:"lanIp,omitempty"`
	HostIP         string               `json:"hostIp,omitempty"`
	WanIP          string               `json:"wanIp"`
	WanProto       string               `json:"wanProto,omitempty"`
	WanGateway     string               `json:"wanGateway,omitempty"`
	ModemLabel     string               `json:"modemLabel,omitempty"`
	WanDownMbps    *float64             `json:"wanDownMbps,omitempty"`
	WanUpMbps      *float64             `json:"wanUpMbps,omitempty"`
	WanAddress     *WANAddressSummary   `json:"wanAddress,omitempty"`
	WanISP         string               `json:"wanIsp,omitempty"`
	WanASN         string               `json:"wanAsn,omitempty"`
	WanCarrierID   string               `json:"wanCarrierId,omitempty"`
	WanOnline      bool                 `json:"wanOnline"`
	WanLatencyMs   *float64             `json:"wanLatencyMs"`       // to a public host
	WanHopMs       *float64             `json:"wanHopMs,omitempty"` // to the carrier gateway
	ConntrackCount *int                 `json:"conntrackCount"`
	FanRPM         *int                 `json:"fanRpm"`
	Fan            *FanTelemetry        `json:"fan,omitempty"`
	HardwareIO     *HardwareIOTelemetry `json:"hardwareIo,omitempty"`
	ThermalSensors []ThermalSensor      `json:"thermalSensors,omitempty"`
}

type PortTelemetry struct {
	ID          string   `json:"id"`
	Label       string   `json:"label,omitempty"`
	Role        string   `json:"role,omitempty"`
	ConnectedTo string   `json:"connectedTo,omitempty"`
	Status      string   `json:"status"`
	SpeedMbps   *int     `json:"speedMbps"`
	Duplex      string   `json:"duplex"`
	RxMbps      *float64 `json:"rxMbps"`
	TxMbps      *float64 `json:"txMbps"`
	CRCErrors   uint64   `json:"crcErrors"`
	RatesValid  bool     `json:"ratesValid"`
}

type DiskTelemetry struct {
	ID           string    `json:"id"`
	SmartID      string    `json:"smartId,omitempty"`
	Name         string    `json:"name"`
	Model        string    `json:"model"`
	Mount        string    `json:"mount"`
	Device       string    `json:"device"`
	PhysicalDev  string    `json:"physicalDev,omitempty"`
	DriveBus     string    `json:"driveBus,omitempty"` // "nvme" | "sata" | "usb"
	BackingChain []string  `json:"backingChain,omitempty"`
	System       bool      `json:"system,omitempty"`
	Filesystem   string    `json:"filesystem"`
	Role         string    `json:"role"`
	UsedGB       float64   `json:"usedGb"`
	TotalGB      float64   `json:"totalGb"`
	TempC        float64   `json:"tempC"`
	SensorTemps  []float64 `json:"sensorTemps,omitempty"`
	ReadMBs      *float64  `json:"readMBs,omitempty"` // nil until measured
	WriteMBs     *float64  `json:"writeMBs,omitempty"`
	State        string    `json:"state"`
}

type ClientTelemetry struct {
	MAC             string    `json:"mac"`
	IP              string    `json:"ip"`
	Hostname        string    `json:"hostname"`
	Alias           string    `json:"alias,omitempty"`
	Model           string    `json:"model,omitempty"`
	FixedIP         bool      `json:"fixedIp"`
	Online          bool      `json:"online"`
	Interface       string    `json:"iface"`
	Band            string    `json:"band"`
	SSID            string    `json:"ssid,omitempty"`
	UplinkNode      string    `json:"uplinkNode"`
	SignalDbm       int       `json:"signalDbm,omitempty"`
	SNR             int       `json:"snr,omitempty"`
	LinkSpeedMbps   int       `json:"linkSpeedMbps,omitempty"`
	RxMbps          float64   `json:"rxMbps"`
	TxMbps          float64   `json:"txMbps"`
	TotalRxGB       float64   `json:"totalRxGb"`
	TotalTxGB       float64   `json:"totalTxGb"`
	UptimeSec       int64     `json:"uptimeSec"`
	Conns           int       `json:"conns"`
	InternetPaused  bool      `json:"internetPaused,omitempty"`
	FamilyProtected bool      `json:"familyProtected,omitempty"`
	HAName          string    `json:"haName,omitempty"`
	HARoom          string    `json:"haRoom,omitempty"`
	HistoryRx       []float64 `json:"historyRx,omitempty"`
	HistoryTx       []float64 `json:"historyTx,omitempty"`
}

type DockerTelemetry struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Image      string   `json:"image"`
	Stack      string   `json:"stack"`
	Status     string   `json:"status"`
	Uptime     string   `json:"uptime"`
	Ports      string   `json:"ports"`
	Network    string   `json:"network"`
	Volumes    []string `json:"volumes"`
	CPUPct     float64  `json:"cpuPct"`
	MemMB      float64  `json:"memMb"`
	MemLimitMB float64  `json:"memLimitMb"`
	Role       string   `json:"role,omitempty"`
	WebURL     string   `json:"webUrl,omitempty"`
	Protection string   `json:"protection,omitempty"` // "" | "locked" | "guarded"
}

type MihomoFlow struct {
	Source       string  `json:"source,omitempty"`
	Controllable bool    `json:"controllable"`
	ID           string  `json:"id"`
	Time         string  `json:"time"`
	SourceIP     string  `json:"sourceIp"`
	Host         string  `json:"host"`
	Port         int     `json:"port"`
	Network      string  `json:"network"`
	Rule         string  `json:"rule"`
	RulePayload  string  `json:"rulePayload"`
	Egress       string  `json:"egress"`
	IsProxy      bool    `json:"isProxy"`
	DownloadMB   float64 `json:"downloadMb"`
	UploadMB     float64 `json:"uploadMb"`
}

type MihomoDomainStat struct {
	Domain      string  `json:"domain"`
	Rule        string  `json:"rule"`
	Egress      string  `json:"egress"`
	IsProxy     bool    `json:"isProxy"`
	DownGB      float64 `json:"downGb"`
	UpGB        float64 `json:"upGb"`
	Connections int     `json:"connections"`
}

type MihomoRuleProvider struct {
	Name      string `json:"name"`
	Behavior  string `json:"behavior"`
	RuleCount int    `json:"ruleCount"`
	UpdatedAt string `json:"updatedAt"`
}

type MihomoTelemetry struct {
	ProxyRatePending bool                       `json:"proxyRatePending,omitempty"`
	ProxyRates       []RateSample               `json:"proxyRates"`
	Rates            []RateSample               `json:"rates"`
	Selections       map[string]string          `json:"selections,omitempty"`
	MemorySource     string                     `json:"memorySource,omitempty"`
	Online           bool                       `json:"online"`
	Version          string                     `json:"version"`
	Mode             string                     `json:"mode"`
	MemoryMB         float64                    `json:"memoryMb"`
	Connections      int                        `json:"connections"`
	ProxyTrafficGB   float64                    `json:"proxyTrafficGb"`
	DirectTrafficGB  float64                    `json:"directTrafficGb"`
	ProxyRateMbps    float64                    `json:"proxyRateMbps"`
	DirectRateMbps   float64                    `json:"directRateMbps"`
	Proxies          map[string]json.RawMessage `json:"proxies,omitempty"`
	Flows            []MihomoFlow               `json:"flows,omitempty"`
	DomainStats      []MihomoDomainStat         `json:"domainStats,omitempty"`
	RuleProviders    []MihomoRuleProvider       `json:"ruleProviders,omitempty"`
}

type TailscalePeerInfo struct {
	HostName   string `json:"hostName"`
	OS         string `json:"os,omitempty"`
	IP         string `json:"ip,omitempty"`
	Online     bool   `json:"online"`
	Active     bool   `json:"active,omitempty"`
	Direct     bool   `json:"direct"`
	Relay      string `json:"relay,omitempty"`
	HomeRelay  string `json:"homeRelay,omitempty"`
	CurAddr    string `json:"curAddr,omitempty"`
	LinkType   string `json:"linkType,omitempty"` // "lan-direct" | "wan-direct" | "derp" | "offline"
	IsDerpNode bool   `json:"isDerpNode,omitempty"`
	RxBytes    int64  `json:"rxBytes,omitempty"`
	TxBytes    int64  `json:"txBytes,omitempty"`
	LastSeen   string `json:"lastSeen,omitempty"`
}

type TailscaleTelemetry struct {
	Online         bool                `json:"online"`
	IP             string              `json:"ip"`
	IPv6           string              `json:"ipv6,omitempty"`
	Version        string              `json:"version"`
	SelfHostName   string              `json:"selfHostName,omitempty"`
	SelfRelay      string              `json:"selfRelay,omitempty"`
	MagicDNSSuffix string              `json:"magicDnsSuffix,omitempty"`
	DirectPeers    int                 `json:"directPeers"`
	RelayPeers     int                 `json:"relayPeers"`
	Peers          []TailscalePeerInfo `json:"peers,omitempty"`
}

type TailscaleServeEntry struct {
	Proto       string `json:"proto"` // "tcp" | "https" | "http"
	ListenPort  int    `json:"listenPort"`
	Target      string `json:"target"`
	TailnetOnly bool   `json:"tailnetOnly"`
	Label       string `json:"label,omitempty"`
}

type DerpRegionLatency struct {
	ID        int     `json:"id"`
	Name      string  `json:"name"`
	LatencyMs float64 `json:"latencyMs"`
	Preferred bool    `json:"preferred,omitempty"`
	Custom    bool    `json:"custom,omitempty"`
}

type TailscaleNetcheck struct {
	Available             bool                `json:"available"`
	UDP                   bool                `json:"udp"`
	IPv4                  bool                `json:"ipv4"`
	IPv6                  bool                `json:"ipv6"`
	MappingVariesByDestIP *bool               `json:"mappingVariesByDestIp,omitempty"`
	NATType               string              `json:"natType"` // "cone" | "symmetric" | "unknown"
	PreferredDERP         int                 `json:"preferredDerp,omitempty"`
	PreferredDERPName     string              `json:"preferredDerpName,omitempty"`
	PreferredLatencyMs    *float64            `json:"preferredLatencyMs,omitempty"`
	PublicEndpointMasked  string              `json:"publicEndpointMasked,omitempty"`
	PublicEndpoint        string              `json:"publicEndpoint,omitempty"`
	Regions               []DerpRegionLatency `json:"regions"`
	UpdatedAt             int64               `json:"updatedAt,omitempty"`
}

type CaddyAccessRoute struct {
	Host     string `json:"host"`
	Label    string `json:"label,omitempty"`
	Upstream string `json:"upstream"`
	Auth     string `json:"auth"` // "sso" | "mixed" | "public" | "tailnet" | "sso-portal" | "app-auth"
	Scope    string `json:"scope,omitempty"`
}

type NetworkAccessVisitor struct {
	Via        string `json:"via"` // "lan" | "tailscale" | "local" | "unknown"
	ClientIP   string `json:"clientIp,omitempty"`
	TargetHost string `json:"targetHost,omitempty"`
	User       string `json:"user,omitempty"`
}

type NetworkAccessArchitecture struct {
	SubnetRouting          bool     `json:"subnetRouting"`
	PublicExposedPorts     int      `json:"publicExposedPorts"`
	TailnetLock            bool     `json:"tailnetLock"`
	TailnetLockSigned      *bool    `json:"tailnetLockSigned,omitempty"`
	TailnetLockTrustedKeys *int     `json:"tailnetLockTrustedKeys,omitempty"`
	WanIsPrivate           *bool    `json:"wanIsPrivate,omitempty"`
	RouterPortForwards     *int     `json:"routerPortForwards,omitempty"`
	GatewayModeLabel       string   `json:"gatewayModeLabel,omitempty"`
	PublicDNSProvider      string   `json:"publicDnsProvider,omitempty"`
	PublicDNSDomain        string   `json:"publicDnsDomain,omitempty"`
	PublicDNSTarget        string   `json:"publicDnsTarget,omitempty"`
	RelayContainer         string   `json:"relayContainer,omitempty"`
	RelayRunning           *bool    `json:"relayRunning,omitempty"`
	InboundRelayContainer  string   `json:"inboundRelayContainer,omitempty"`
	InboundRelayRunning    *bool    `json:"inboundRelayRunning,omitempty"`
	InboundRelayProto      string   `json:"inboundRelayProto,omitempty"`
	MihomoScope            string   `json:"mihomoScope,omitempty"` // "explicit-proxy" | "gateway-transparent"
	MihomoProxy24hGB       *float64 `json:"mihomoProxy24hGb,omitempty"`
	MihomoDirect24hGB      *float64 `json:"mihomoDirect24hGb,omitempty"`
}

type SpecialNodeTelemetry struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Role      string   `json:"role"` // "game-accelerator" | "bridge" | "nas"
	Label     string   `json:"label,omitempty"`
	IP        string   `json:"ip"`
	MAC       string   `json:"mac,omitempty"`
	Online    bool     `json:"online"`
	LatencyMs *float64 `json:"latencyMs,omitempty"`
}

type HardwareHistoryPoint struct {
	Ts           int64    `json:"ts"`
	CPUTempC     *float64 `json:"cpuTempC,omitempty"`
	NVMe1TempC   *float64 `json:"nvme1TempC,omitempty"`
	NVMe2TempC   *float64 `json:"nvme2TempC,omitempty"`
	CPUPct       *float64 `json:"cpuPct,omitempty"`
	MemPct       *float64 `json:"memPct,omitempty"`
	DiskReadMBs  *float64 `json:"diskReadMBs,omitempty"`
	DiskWriteMBs *float64 `json:"diskWriteMBs,omitempty"`
}

type HardwareHistoryResponse struct {
	OK      bool                   `json:"ok"`
	StepSec int                    `json:"stepSec"`
	Points  []HardwareHistoryPoint `json:"points"`
}

type HostServiceTelemetry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Running bool   `json:"running"`
	Enabled bool   `json:"enabled"`
}

type SQMTelemetry struct {
	Enabled  bool   `json:"enabled"`
	Iface    string `json:"iface"`
	DownKbps int    `json:"downKbps"`
	UpKbps   int    `json:"upKbps"`
	Qdisc    string `json:"qdisc"`
}

type RadioTelemetry struct {
	Iface             string  `json:"iface"`
	SSID              string  `json:"ssid"`
	Band              string  `json:"band"`
	Channel           int     `json:"channel"`
	FreqGHz           string  `json:"freqGhz"`
	WidthMHz          int     `json:"widthMhz,omitempty"`
	TxPowerDbm        int     `json:"txPowerDbm"`
	TxPowerMode       string  `json:"txPowerMode,omitempty"`
	NoiseFloorDbm     int     `json:"noiseFloorDbm"`
	MaxRateMbps       float64 `json:"maxRateMbps"`
	CoChannelExternal int     `json:"coChannelExternal"`
	StrongNeighbors   int     `json:"strongNeighbors"`
	StrongestDbm      int     `json:"strongestDbm"`
	ClientsCount      int     `json:"clientsCount"`
	ScanAvailable     *bool   `json:"scanAvailable,omitempty"`
}

type APNodeTelemetry struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Model             string `json:"model,omitempty"`
	Location          string `json:"location,omitempty"`
	IP                string `json:"ip,omitempty"`
	MAC               string `json:"mac,omitempty"`
	Backhaul          string `json:"backhaul,omitempty"`
	BackhaulSpeedMbps int    `json:"backhaulSpeedMbps,omitempty"`
	BackhaulSignalDbm int    `json:"backhaulSignalDbm,omitempty"`
	Channel5g         string `json:"channel5g,omitempty"`
	Channel24g        string `json:"channel24g,omitempty"`
	Clients5g         int    `json:"clients5g"`
	Clients24g        int    `json:"clients24g"`
	ClientsIot        int    `json:"clientsIot"`
	ClientsWired      int    `json:"clientsWired"`
	Online            bool   `json:"online"`
}

type TelemetrySnapshot struct {
	PlatformMode  string                  `json:"platformMode,omitempty"`
	Capabilities  *PlatformCapabilities   `json:"capabilities,omitempty"`
	GatewayRouter *GatewayRouterTelemetry `json:"gatewayRouter,omitempty"`
	ActiveApps    *ActiveAppsSummary      `json:"activeApps,omitempty"`
	Traffic24h *TrafficTotals     `json:"traffic24h,omitempty"`
	WANRates   []RateSample       `json:"wanRates"`
	WANHours     []WANHour              `json:"wanHours"`
	APNodes      []APNodeTelemetry      `json:"apNodes,omitempty"`
	SpecialNodes []SpecialNodeTelemetry `json:"specialNodes,omitempty"`
	Mode       string             `json:"mode"`
	Compact    bool               `json:"compact,omitempty"`
	Timestamp  int64              `json:"timestamp"`
	System     SystemTelemetry    `json:"system"`
	Ports      []PortTelemetry    `json:"ports"`
	Disks      []DiskTelemetry    `json:"disks"`
	Clients    []ClientTelemetry  `json:"clients"`
	Docker     []DockerTelemetry  `json:"docker"`
	// PrivateDomains lets the console label the site's own domains.
	PrivateDomains []string `json:"privateDomains,omitempty"`
	// ProxyView carries the site's display preferences for proxy groups.
	ProxyView *config.ProxyViewConfig `json:"proxyView,omitempty"`
	Mihomo    MihomoTelemetry         `json:"mihomo"`
	Tailscale TailscaleTelemetry      `json:"tailscale"`
	Services  []HostServiceTelemetry  `json:"services"`
	SQM       SQMTelemetry            `json:"sqm"`
}

type SpeedTestResult struct {
	HasResult bool    `json:"hasResult"`
	DownMbps  float64 `json:"downMbps"`
	UpMbps    float64 `json:"upMbps"`
	LatencyMs float64 `json:"latencyMs"`
	JitterMs  float64 `json:"jitterMs"`
	DownBytes int64   `json:"downBytes,omitempty"`
	UpBytes   int64   `json:"upBytes,omitempty"`
	Server    string  `json:"server"`
	ISP       string  `json:"isp"`
	Timestamp string  `json:"timestamp"`
}

type SpeedSample struct {
	Ms   int64   `json:"ms"`
	Mbps float64 `json:"mbps"`
}

// Samples use elapsed time so skipped intervals do not compress a run.
type SpeedSamples []SpeedSample

func (samples SpeedSamples) Valid() bool {
	if len(samples) > 180 {
		return false
	}
	for i, p := range samples {
		if p.Ms < 0 || p.Ms > 180000 || p.Mbps < 0 || p.Mbps > 100000 || (i > 0 && p.Ms <= samples[i-1].Ms) {
			return false
		}
	}
	return true
}
