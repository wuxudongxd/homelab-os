package config

import (
	"net"
	"net/url"
	"path/filepath"
	"strings"
)

const (
	DefaultLowBatteryPct = 20
	DefaultDiskWarnPct   = 80
	DefaultCertWarnDays  = 21
)

// SpatialDeviceConfig describes one read-only Home Assistant entity group plotted on the floorplan.
type SpatialDeviceConfig struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Kind           string  `json:"kind"` // "door" | "light" | "climate" | "power-plug" | "appliance" | "speaker" | "router-led"
	RoomID         string  `json:"roomId,omitempty"`
	XMm            int     `json:"xMm,omitempty"`
	YMm            int     `json:"yMm,omitempty"`
	StateEntity    string  `json:"stateEntity"`
	PowerEntity    string  `json:"powerEntity,omitempty"`
	EnergyEntity   string  `json:"energyEntity,omitempty"`
	TempEntity     string  `json:"tempEntity,omitempty"`
	BatteryEntity  string  `json:"batteryEntity,omitempty"`
	LuxEntity      string  `json:"luxEntity,omitempty"`
	LeftTimeEntity string  `json:"leftTimeEntity,omitempty"`
	WarnPowerW     float64 `json:"warnPowerW,omitempty"`
	WarnTempC      float64 `json:"warnTempC,omitempty"`
}

// SpecialTopoNodeConfig describes an auxiliary LAN device surfaced as a dedicated topology branch node.
type SpecialTopoNodeConfig struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Role  string `json:"role"` // "game-accelerator" | "bridge" | "nas"
	Label string `json:"label,omitempty"`
	IP    string `json:"ip"`
	MAC   string `json:"mac,omitempty"`
	Port  int    `json:"port,omitempty"` // optional TCP probe port (default 80)
}

// GatewaySecurityConfig configures read-only gateway TLS, SSO, Split DNS, and alert thresholds.
type GatewaySecurityConfig struct {
	CaddyCertDir           string            `json:"caddyCertDir,omitempty"`
	CaddyfilePath          string            `json:"caddyfilePath,omitempty"`
	AutheliaContainer      string            `json:"autheliaContainer,omitempty"`
	AutheliaDBPath         string            `json:"autheliaDbPath,omitempty"`
	DNSContainer           string            `json:"dnsContainer,omitempty"`
	CorefilePath           string            `json:"corefilePath,omitempty"`
	SplitDNSDomain         string            `json:"splitDnsDomain,omitempty"`
	SplitDNSTarget         string            `json:"splitDnsTarget,omitempty"`
	PublicDNSProvider      string            `json:"publicDnsProvider,omitempty"`
	PublicDNSDomain        string            `json:"publicDnsDomain,omitempty"`
	PublicDNSTarget        string            `json:"publicDnsTarget,omitempty"`
	RelayContainer         string            `json:"relayContainer,omitempty"`
	InboundRelayConfigPath string            `json:"inboundRelayConfigPath,omitempty"`
	RouteLabels            map[string]string `json:"routeLabels,omitempty"`
	DerpRegionNames        map[string]string `json:"derpRegionNames,omitempty"`
	DerpPeerNames          []string          `json:"derpPeerNames,omitempty"`
	SubnetRouting          bool              `json:"subnetRouting,omitempty"`
	PublicExposedPorts     int               `json:"publicExposedPorts,omitempty"`
	TailnetLock            bool              `json:"tailnetLock,omitempty"`
	GatewayModeLabel       string            `json:"gatewayModeLabel,omitempty"`
	CronicleDataDir        string            `json:"cronicleDataDir,omitempty"`
	HAWebURL               string            `json:"haWebUrl,omitempty"`
	LowBatteryPct          int               `json:"lowBatteryPct,omitempty"` // default 20
	DiskWarnPct            int               `json:"diskWarnPct,omitempty"`   // default 80
	CertWarnDays           int               `json:"certWarnDays,omitempty"`  // default 21
}

var validSpatialKinds = map[string]bool{
	"door":       true,
	"light":      true,
	"climate":    true,
	"power-plug": true,
	"appliance":  true,
	"speaker":    true,
	"router-led": true,
}

var validSpecialNodeRoles = map[string]bool{
	"game-accelerator": true,
	"bridge":           true,
	"nas":              true,
}

func sanitizeWebURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return ""
	}
	return u.String()
}

func (s *SiteConfig) normalizePhase2() {
	if len(s.SpatialDevices) > 0 {
		cleaned := make([]SpatialDeviceConfig, 0, len(s.SpatialDevices))
		for _, d := range s.SpatialDevices {
			d.ID = strings.TrimSpace(d.ID)
			d.Name = strings.TrimSpace(d.Name)
			d.Kind = strings.ToLower(strings.TrimSpace(d.Kind))
			d.RoomID = strings.TrimSpace(d.RoomID)
			d.StateEntity = strings.TrimSpace(d.StateEntity)
			d.PowerEntity = strings.TrimSpace(d.PowerEntity)
			d.EnergyEntity = strings.TrimSpace(d.EnergyEntity)
			d.TempEntity = strings.TrimSpace(d.TempEntity)
			d.BatteryEntity = strings.TrimSpace(d.BatteryEntity)
			d.LuxEntity = strings.TrimSpace(d.LuxEntity)
			d.LeftTimeEntity = strings.TrimSpace(d.LeftTimeEntity)
			if d.ID == "" || d.StateEntity == "" || !validSpatialKinds[d.Kind] {
				continue
			}
			if d.Name == "" {
				d.Name = d.ID
			}
			if d.WarnPowerW < 0 {
				d.WarnPowerW = 0
			}
			if d.WarnTempC < 0 {
				d.WarnTempC = 0
			}
			cleaned = append(cleaned, d)
		}
		s.SpatialDevices = cleaned
	}

	if len(s.SpecialNodes) > 0 {
		cleaned := make([]SpecialTopoNodeConfig, 0, len(s.SpecialNodes))
		for _, n := range s.SpecialNodes {
			n.ID = strings.TrimSpace(n.ID)
			n.Name = strings.TrimSpace(n.Name)
			n.Role = strings.ToLower(strings.TrimSpace(n.Role))
			n.Label = strings.TrimSpace(n.Label)
			n.IP = strings.TrimSpace(n.IP)
			n.MAC = normalizeMAC(n.MAC)
			if n.ID == "" || net.ParseIP(n.IP) == nil {
				continue
			}
			if !validSpecialNodeRoles[n.Role] {
				n.Role = "bridge"
			}
			if n.Name == "" {
				n.Name = n.ID
			}
			if n.Port <= 0 || n.Port > 65535 {
				n.Port = 80
			}
			cleaned = append(cleaned, n)
		}
		s.SpecialNodes = cleaned
	}

	gs := &s.GatewaySecurity
	gs.CaddyCertDir = strings.TrimSpace(gs.CaddyCertDir)
	gs.CaddyfilePath = strings.TrimSpace(gs.CaddyfilePath)
	gs.AutheliaContainer = strings.TrimSpace(gs.AutheliaContainer)
	gs.AutheliaDBPath = strings.TrimSpace(gs.AutheliaDBPath)
	gs.DNSContainer = strings.TrimSpace(gs.DNSContainer)
	gs.CorefilePath = strings.TrimSpace(gs.CorefilePath)
	gs.SplitDNSDomain = strings.TrimSpace(gs.SplitDNSDomain)
	gs.SplitDNSTarget = strings.TrimSpace(gs.SplitDNSTarget)
	gs.PublicDNSProvider = strings.TrimSpace(gs.PublicDNSProvider)
	gs.PublicDNSDomain = strings.TrimSpace(gs.PublicDNSDomain)
	gs.PublicDNSTarget = strings.TrimSpace(gs.PublicDNSTarget)
	gs.RelayContainer = strings.TrimSpace(gs.RelayContainer)
	gs.InboundRelayConfigPath = strings.TrimSpace(gs.InboundRelayConfigPath)
	gs.GatewayModeLabel = strings.TrimSpace(gs.GatewayModeLabel)
	gs.CronicleDataDir = strings.TrimSpace(gs.CronicleDataDir)
	gs.HAWebURL = sanitizeWebURL(gs.HAWebURL)
	if len(gs.RouteLabels) > 0 {
		cleaned := make(map[string]string, len(gs.RouteLabels))
		for k, v := range gs.RouteLabels {
			kk := strings.ToLower(strings.TrimSpace(k))
			vv := strings.TrimSpace(v)
			if kk != "" && vv != "" {
				cleaned[kk] = vv
			}
		}
		if len(cleaned) > 0 {
			gs.RouteLabels = cleaned
		} else {
			gs.RouteLabels = nil
		}
	}
	if gs.PublicExposedPorts < 0 {
		gs.PublicExposedPorts = 0
	}
	if len(gs.DerpRegionNames) > 0 {
		cleaned := make(map[string]string, len(gs.DerpRegionNames))
		for k, v := range gs.DerpRegionNames {
			kk := strings.TrimSpace(k)
			vv := strings.TrimSpace(v)
			if kk != "" && vv != "" {
				cleaned[kk] = vv
			}
		}
		if len(cleaned) > 0 {
			gs.DerpRegionNames = cleaned
		} else {
			gs.DerpRegionNames = nil
		}
	}
	if len(gs.DerpPeerNames) > 0 {
		seen := make(map[string]bool, len(gs.DerpPeerNames))
		cleaned := make([]string, 0, len(gs.DerpPeerNames))
		for _, p := range gs.DerpPeerNames {
			t := strings.TrimSpace(p)
			low := strings.ToLower(t)
			if t == "" || seen[low] {
				continue
			}
			seen[low] = true
			cleaned = append(cleaned, t)
		}
		gs.DerpPeerNames = cleaned
	}
	if gs.LowBatteryPct < 0 || gs.LowBatteryPct > 99 {
		gs.LowBatteryPct = 0
	}
	if gs.DiskWarnPct < 0 || gs.DiskWarnPct > 99 {
		gs.DiskWarnPct = 0
	}
	if gs.CertWarnDays < 0 || gs.CertWarnDays > 365 {
		gs.CertWarnDays = 0
	}
}

// EffectiveLowBatteryPct returns the configured low-battery threshold, defaulting to 20%.
func (s *SiteConfig) EffectiveLowBatteryPct() int {
	if s != nil && s.GatewaySecurity.LowBatteryPct >= 1 && s.GatewaySecurity.LowBatteryPct <= 99 {
		return s.GatewaySecurity.LowBatteryPct
	}
	return DefaultLowBatteryPct
}

// EffectiveDiskWarnPct returns the configured disk usage warning threshold, defaulting to 80%.
func (s *SiteConfig) EffectiveDiskWarnPct() int {
	if s != nil && s.GatewaySecurity.DiskWarnPct >= 50 && s.GatewaySecurity.DiskWarnPct <= 99 {
		return s.GatewaySecurity.DiskWarnPct
	}
	return DefaultDiskWarnPct
}

// EffectiveCertWarnDays returns the configured TLS certificate warning window in days, defaulting to 21.
func (s *SiteConfig) EffectiveCertWarnDays() int {
	if s != nil && s.GatewaySecurity.CertWarnDays >= 1 && s.GatewaySecurity.CertWarnDays <= 365 {
		return s.GatewaySecurity.CertWarnDays
	}
	return DefaultCertWarnDays
}

// EffectiveCaddyfilePath returns gatewaySecurity.caddyfilePath if configured,
// falling back to the top-level site.caddyfilePath.
func (s *SiteConfig) EffectiveCaddyfilePath() string {
	if s == nil {
		return ""
	}
	if p := strings.TrimSpace(s.GatewaySecurity.CaddyfilePath); p != "" {
		return p
	}
	return strings.TrimSpace(s.CaddyfilePath)
}

// IsDerpPeerName reports whether host matches a configured DERP relay peer name (case-insensitive).
func (s *SiteConfig) IsDerpPeerName(host string) bool {
	if s == nil || len(s.GatewaySecurity.DerpPeerNames) == 0 {
		return false
	}
	h := strings.TrimSpace(host)
	if h == "" {
		return false
	}
	for _, p := range s.GatewaySecurity.DerpPeerNames {
		if strings.EqualFold(p, h) {
			return true
		}
	}
	return false
}

// EffectiveHARecorderDBPath resolves the read-only Home Assistant SQLite recorder DB path from site config,
// falling back to <parent(haStorageDir)>/home-assistant_v2.db when haRecorderDb is omitted.
func (s *SiteConfig) EffectiveHARecorderDBPath() string {
	if s == nil {
		return ""
	}
	if p := strings.TrimSpace(s.HARecorderDB); p != "" {
		return p
	}
	if dir := strings.TrimSpace(s.HAStorageDir()); dir != "" {
		return filepath.Join(filepath.Dir(dir), "home-assistant_v2.db")
	}
	return ""
}
