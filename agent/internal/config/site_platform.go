package config

import (
	"net"
	"strings"
)

const (
	// DefaultAuthMode is the neutral fallback authentication mode.
	DefaultAuthMode = "local"
	// DefaultAuthProxySecretEnv is the default environment variable holding the reverse-proxy shared secret.
	DefaultAuthProxySecretEnv = "HOMELAB_PROXY_SECRET"
	// DefaultMiWiFiUsername is the default router admin username.
	DefaultMiWiFiUsername = "admin"
	// DefaultMiWiFiPasswordEnv is the default environment variable holding the companion router password.
	DefaultMiWiFiPasswordEnv = "MIWIFI_PASSWORD"
	// DefaultMiWiFiPollIntervalSec is the default medium-tier client poll interval when UI is active.
	DefaultMiWiFiPollIntervalSec = 4
	// DefaultMiWiFiWanRatePollSec is the default fast-tier WAN rate poll interval when UI is active.
	DefaultMiWiFiWanRatePollSec = 2
)

// PhysicalPortConfig describes one physical host network interface on non-OpenWrt Linux hosts.
type PhysicalPortConfig struct {
	ID          string `json:"id"`
	Label       string `json:"label,omitempty"`
	Role        string `json:"role,omitempty"` // "LAN" | "UPLINK" | "WAN1" | "MGMT"
	ConnectedTo string `json:"connectedTo,omitempty"`
}

// AuthSiteConfig configures external SSO / reverse-proxy authentication behavior.
type AuthSiteConfig struct {
	Mode              string   `json:"mode,omitempty"`              // "" | "local" | "authelia" | "hybrid"
	AutheliaLogoutURL string   `json:"autheliaLogoutUrl,omitempty"` // e.g. "https://auth.example/logout"
	RequiredGroups    []string `json:"requiredGroups,omitempty"`    // e.g. ["admins"]
	ProxySecretEnv    string   `json:"proxySecretEnv,omitempty"`    // env var holding proxy secret
}

// MiWiFiConfig configures polling and control for an upstream companion router HTTP API.
type MiWiFiConfig struct {
	Enabled         bool   `json:"enabled,omitempty"`
	BaseURL         string `json:"baseUrl,omitempty"`         // e.g. "http://192.0.2.1"
	Username        string `json:"username,omitempty"`        // default "admin"
	RouterName      string `json:"routerName,omitempty"`      // display name for topology/overview
	RouterModel     string `json:"routerModel,omitempty"`     // display model name
	PasswordEnv     string `json:"passwordEnv,omitempty"`     // env var holding router password
	PollIntervalSec int    `json:"pollIntervalSec,omitempty"` // medium poll interval (seconds)
	WanRatePollSec  int    `json:"wanRatePollSec,omitempty"`  // fast WAN rate poll interval (seconds)
}

// MihomoSiteConfig configures a Docker/host Mihomo proxy instance on non-OpenWrt hosts.
type MihomoSiteConfig struct {
	BaseURL       string `json:"baseUrl,omitempty"`       // e.g. "http://127.0.0.1:9090"
	ConfigPath    string `json:"configPath,omitempty"`    // e.g. "/srv/mihomo/config.yaml"
	MixedProxyURL string `json:"mixedProxyUrl,omitempty"` // e.g. "http://127.0.0.1:7890"
	ContainerName string `json:"containerName,omitempty"` // e.g. "mihomo"
}

// DockerProtectionCfg specifies container lifecycle protection overrides.
type DockerProtectionCfg struct {
	Locked  []string `json:"locked,omitempty"`
	Guarded []string `json:"guarded,omitempty"`
}

// StorageVolumeCfg describes one mounted storage volume for generalized multi-drive hosts.
type StorageVolumeCfg struct {
	ID         string `json:"id"`
	SmartID    string `json:"smartId,omitempty"`
	Label      string `json:"label"`
	Mount      string `json:"mount"`
	BlockDev   string `json:"blockDev,omitempty"`
	Filesystem string `json:"filesystem,omitempty"`
	Role       string `json:"role,omitempty"`
	System     bool   `json:"system,omitempty"`
}

// SystemdServiceCfg describes one host systemd service exposed to the console.
type SystemdServiceCfg struct {
	Unit         string `json:"unit"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	AllowRestart bool   `json:"allowRestart,omitempty"`
	AllowStop    bool   `json:"allowStop,omitempty"`
}

func (s *SiteConfig) normalizePlatform() {
	s.PlatformMode = strings.ToLower(strings.TrimSpace(s.PlatformMode))
	s.HostIP = strings.TrimSpace(s.HostIP)
	s.LANInterface = strings.TrimSpace(s.LANInterface)
	s.CaddyfilePath = strings.TrimSpace(s.CaddyfilePath)
	s.TailscaleContainer = strings.TrimSpace(s.TailscaleContainer)

	s.Auth.Mode = strings.ToLower(strings.TrimSpace(s.Auth.Mode))
	s.Auth.AutheliaLogoutURL = strings.TrimSpace(s.Auth.AutheliaLogoutURL)
	s.Auth.ProxySecretEnv = strings.TrimSpace(s.Auth.ProxySecretEnv)
	if len(s.Auth.RequiredGroups) > 0 {
		cleaned := make([]string, 0, len(s.Auth.RequiredGroups))
		for _, g := range s.Auth.RequiredGroups {
			if t := strings.TrimSpace(g); t != "" {
				cleaned = append(cleaned, t)
			}
		}
		s.Auth.RequiredGroups = cleaned
	}

	s.MiWiFi.BaseURL = strings.TrimRight(strings.TrimSpace(s.MiWiFi.BaseURL), "/")
	s.MiWiFi.Username = strings.TrimSpace(s.MiWiFi.Username)
	s.MiWiFi.RouterName = strings.TrimSpace(s.MiWiFi.RouterName)
	s.MiWiFi.RouterModel = strings.TrimSpace(s.MiWiFi.RouterModel)
	s.MiWiFi.PasswordEnv = strings.TrimSpace(s.MiWiFi.PasswordEnv)

	s.Mihomo.BaseURL = strings.TrimRight(strings.TrimSpace(s.Mihomo.BaseURL), "/")
	s.Mihomo.ConfigPath = strings.TrimSpace(s.Mihomo.ConfigPath)
	s.Mihomo.MixedProxyURL = strings.TrimSpace(s.Mihomo.MixedProxyURL)
	s.Mihomo.ContainerName = strings.TrimSpace(s.Mihomo.ContainerName)

	s.trustedProxyNets = nil
	for _, raw := range s.TrustedProxyIPs {
		if ipNet := parseIPOrCIDR(raw); ipNet != nil {
			s.trustedProxyNets = append(s.trustedProxyNets, ipNet)
		}
	}

	s.dockerLockedSet = make(map[string]bool, len(s.DockerProtection.Locked))
	for _, name := range s.DockerProtection.Locked {
		if t := strings.ToLower(strings.TrimSpace(name)); t != "" {
			s.dockerLockedSet[t] = true
		}
	}
	s.dockerGuardedSet = make(map[string]bool, len(s.DockerProtection.Guarded))
	for _, name := range s.DockerProtection.Guarded {
		if t := strings.ToLower(strings.TrimSpace(name)); t != "" {
			s.dockerGuardedSet[t] = true
		}
	}

	for i := range s.PhysicalPorts {
		p := &s.PhysicalPorts[i]
		p.ID = strings.TrimSpace(p.ID)
		p.Label = strings.TrimSpace(p.Label)
		p.Role = strings.ToUpper(strings.TrimSpace(p.Role))
		p.ConnectedTo = strings.TrimSpace(p.ConnectedTo)
	}
	for i := range s.StorageVolumes {
		v := &s.StorageVolumes[i]
		v.ID = strings.TrimSpace(v.ID)
		v.SmartID = strings.TrimSpace(v.SmartID)
		if v.SmartID == "" {
			v.SmartID = v.ID
		}
		v.Label = strings.TrimSpace(v.Label)
		v.Mount = strings.TrimSpace(v.Mount)
		v.BlockDev = strings.TrimSpace(v.BlockDev)
		v.Filesystem = strings.TrimSpace(v.Filesystem)
		v.Role = strings.TrimSpace(v.Role)
	}
	for i := range s.SystemdServices {
		svc := &s.SystemdServices[i]
		svc.Unit = strings.TrimSpace(svc.Unit)
		svc.ID = strings.TrimSpace(svc.ID)
		svc.Name = strings.TrimSpace(svc.Name)
	}
}

func parseIPOrCIDR(raw string) *net.IPNet {
	trimmed := strings.Trim(strings.TrimSpace(raw), "[]")
	if trimmed == "" {
		return nil
	}
	if strings.Contains(trimmed, "/") {
		_, ipNet, err := net.ParseCIDR(trimmed)
		if err != nil {
			return nil
		}
		return ipNet
	}
	ip := net.ParseIP(trimmed)
	if ip == nil {
		return nil
	}
	if ip4 := ip.To4(); ip4 != nil {
		return &net.IPNet{IP: ip4, Mask: net.CIDRMask(32, 32)}
	}
	return &net.IPNet{IP: ip.To16(), Mask: net.CIDRMask(128, 128)}
}

// EffectivePlatformMode returns the explicit configured platform mode ("openwrt" or "fnos-linux"),
// or "" when unset (deferring to runtime platform detection).
func (s *SiteConfig) EffectivePlatformMode() string {
	if s == nil {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(s.PlatformMode)) {
	case "openwrt":
		return "openwrt"
	case "fnos-linux":
		return "fnos-linux"
	default:
		return ""
	}
}

// IsFNOS reports whether site.json explicitly selects fnOS/Linux host mode.
func (s *SiteConfig) IsFNOS() bool {
	return s.EffectivePlatformMode() == "fnos-linux"
}

// EffectiveAuthMode returns the normalized auth mode ("local", "authelia", or "hybrid").
func (s *SiteConfig) EffectiveAuthMode() string {
	if s == nil {
		return DefaultAuthMode
	}
	switch strings.ToLower(strings.TrimSpace(s.Auth.Mode)) {
	case "authelia":
		return "authelia"
	case "hybrid":
		return "hybrid"
	default:
		return DefaultAuthMode
	}
}

// AuthProxySecretEnv returns the configured env var name for the reverse-proxy shared secret.
func (s *SiteConfig) AuthProxySecretEnv() string {
	if s != nil && strings.TrimSpace(s.Auth.ProxySecretEnv) != "" {
		return strings.TrimSpace(s.Auth.ProxySecretEnv)
	}
	return DefaultAuthProxySecretEnv
}

// LANInterfaceName returns the configured LAN interface name, defaulting to "br-lan".
func (s *SiteConfig) LANInterfaceName() string {
	if s != nil && s.LANInterface != "" {
		return s.LANInterface
	}
	return "br-lan"
}

// HostLANIP returns the host's own LAN IP when distinct from GatewayIP, falling back to GatewayIP.
func (s *SiteConfig) HostLANIP() string {
	if s == nil {
		return ""
	}
	if s.HostIP != "" {
		return s.HostIP
	}
	return s.GatewayIP
}

// IsTrustedProxyIP reports whether ip is permitted to supply X-Forwarded-* and proxy SSO headers.
// Loopback addresses are always trusted; additional proxy peers require explicit TrustedProxyIPs.
// Corrupt site configs fail closed (returning false for non-loopback peers).
func (s *SiteConfig) IsTrustedProxyIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	if s == nil || s.Corrupt || len(s.trustedProxyNets) == 0 {
		return false
	}
	for _, n := range s.trustedProxyNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// DockerContainerProtection returns "locked", "guarded", or "" for a container name.
// Merges explicit DockerProtection lists with legacy defaults for backwards compatibility.
func (s *SiteConfig) DockerContainerProtection(name string) string {
	key := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "/"))
	if key == "" {
		return ""
	}
	if s != nil {
		if s.dockerLockedSet[key] {
			return "locked"
		}
		if s.dockerGuardedSet[key] {
			return "guarded"
		}
	}
	switch key {
	case "caddy-tls":
		return "locked"
	case "home-assistant", "go2rtc":
		return "guarded"
	default:
		return ""
	}
}

// SystemdServiceByID looks up a configured systemd service by short ID or unit name.
func (s *SiteConfig) SystemdServiceByID(id string) (SystemdServiceCfg, bool) {
	if s == nil {
		return SystemdServiceCfg{}, false
	}
	key := strings.TrimSpace(id)
	if key == "" {
		return SystemdServiceCfg{}, false
	}
	for _, svc := range s.SystemdServices {
		if svc.ID == key || svc.Unit == key {
			return svc, true
		}
	}
	return SystemdServiceCfg{}, false
}

// MiWiFiUsername returns the configured companion router username, defaulting to "admin".
func (s *SiteConfig) MiWiFiUsername() string {
	if s != nil && s.MiWiFi.Username != "" {
		return s.MiWiFi.Username
	}
	return DefaultMiWiFiUsername
}

// MiWiFiPasswordEnv returns the env var name storing the companion router password.
func (s *SiteConfig) MiWiFiPasswordEnv() string {
	if s != nil && s.MiWiFi.PasswordEnv != "" {
		return s.MiWiFi.PasswordEnv
	}
	return DefaultMiWiFiPasswordEnv
}

// MiWiFiPollIntervalSec returns the medium-tier router poll interval in seconds.
func (s *SiteConfig) MiWiFiPollIntervalSec() int {
	if s != nil && s.MiWiFi.PollIntervalSec > 0 {
		return s.MiWiFi.PollIntervalSec
	}
	return DefaultMiWiFiPollIntervalSec
}

// MiWiFiWanRatePollSec returns the fast-tier WAN rate poll interval in seconds.
func (s *SiteConfig) MiWiFiWanRatePollSec() int {
	if s != nil && s.MiWiFi.WanRatePollSec > 0 {
		return s.MiWiFi.WanRatePollSec
	}
	return DefaultMiWiFiWanRatePollSec
}
