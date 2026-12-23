// Package platform detects host runtime mode (OpenWrt gateway vs fnOS/Linux host)
// and computes the canonical PlatformCapabilities contract exposed to the console.
package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"homelab-agent/internal/config"
)

const (
	ModeOpenWrt   = "openwrt"
	ModeFNOSLinux = "fnos-linux"

	ChassisN150SixPort = "n150-6port"
	ChassisBeelinkEQ13 = "beelink-eq13"

	TopologyAllInOne = "all-in-one"
	TopologyDualNode = "dual-node"

	DefaultInstalledBinary = "/usr/local/bin/homelab-agent"
	DefaultOpenWrtRelease  = "/etc/openwrt_release"
	DefaultTrimVersion     = "/etc/trim_version"
	DefaultOSRelease       = "/etc/os-release"
	DefaultDMIProductName  = "/sys/class/dmi/id/product_name"
)

// Runtime captures immutable host-platform detection results computed at startup.
type Runtime struct {
	Mode           string // "openwrt" | "fnos-linux"
	ChassisProfile string // "n150-6port" | "beelink-eq13"
	TopologyMode   string // "all-in-one" | "dual-node"
	InstalledHost  bool   // true when running as the installed service on the target host
	OpenWrtRouter  bool   // true ONLY when Mode == "openwrt" && InstalledHost
	OSVersion      string // human-readable OS description
}

// IsFNOS reports whether the runtime mode is fnOS/Linux host mode.
func (r Runtime) IsFNOS() bool {
	return r.Mode == ModeFNOSLinux
}

// IsOpenWrt reports whether the runtime mode is OpenWrt gateway mode.
func (r Runtime) IsOpenWrt() bool {
	return r.Mode != ModeFNOSLinux
}

// DetectOptions supplies host environment inputs and testable file paths for Detect.
type DetectOptions struct {
	GOOS           string
	EnvMode        string
	EnvRouterMode  string
	ExecutablePath string
	DataDir        string
	OpenWrtRelease string
	TrimVersion    string
	OSRelease      string
	DMIProductName string
}

// DefaultDetectOptions builds DetectOptions from the current process environment.
func DefaultDetectOptions(dataDir string) DetectOptions {
	exe, _ := os.Executable()
	return DetectOptions{
		GOOS:           runtime.GOOS,
		EnvMode:        os.Getenv("HOMELAB_PLATFORM_MODE"),
		EnvRouterMode:  os.Getenv("HOMELAB_ROUTER_MODE"),
		ExecutablePath: exe,
		DataDir:        dataDir,
		OpenWrtRelease: DefaultOpenWrtRelease,
		TrimVersion:    DefaultTrimVersion,
		OSRelease:      DefaultOSRelease,
		DMIProductName: DefaultDMIProductName,
	}
}

// Detect resolves the active platform mode, chassis profile, topology mode, installed
// host/router flags, and OS version string.
// Precedence for Mode:
//  1. site.json platformMode ("openwrt" | "fnos-linux")
//  2. HOMELAB_PLATFORM_MODE env ("openwrt" | "fnos-linux")
//  3. /etc/openwrt_release present -> "openwrt"
//  4. /etc/trim_version present -> "fnos-linux"
//  5. fallback -> "openwrt" (preserving legacy neutral defaults)
func Detect(site *config.SiteConfig, opts DetectOptions) Runtime {
	openwrtPath := opts.OpenWrtRelease
	if openwrtPath == "" {
		openwrtPath = DefaultOpenWrtRelease
	}
	trimPath := opts.TrimVersion
	if trimPath == "" {
		trimPath = DefaultTrimVersion
	}
	osRelPath := opts.OSRelease
	if osRelPath == "" {
		osRelPath = DefaultOSRelease
	}
	dmiPath := opts.DMIProductName
	if dmiPath == "" {
		dmiPath = DefaultDMIProductName
	}

	mode := resolveMode(site, opts.EnvMode, openwrtPath, trimPath)
	chassis := ChassisN150SixPort
	topology := TopologyAllInOne
	if mode == ModeFNOSLinux {
		chassis = detectChassisProfile(dmiPath)
		topology = TopologyDualNode
	} else if site != nil && site.MiWiFi.Enabled {
		topology = TopologyDualNode
	}

	installedHost := isInstalledHost(site, opts)
	openwrtRouter := installedHost && mode == ModeOpenWrt

	return Runtime{
		Mode:           mode,
		ChassisProfile: chassis,
		TopologyMode:   topology,
		InstalledHost:  installedHost,
		OpenWrtRouter:  openwrtRouter,
		OSVersion:      readOSVersion(mode, openwrtPath, trimPath, osRelPath),
	}
}

func resolveMode(site *config.SiteConfig, envMode, openwrtPath, trimPath string) string {
	if site != nil {
		if m := site.EffectivePlatformMode(); m != "" {
			return m
		}
	}
	switch strings.ToLower(strings.TrimSpace(envMode)) {
	case ModeOpenWrt:
		return ModeOpenWrt
	case ModeFNOSLinux:
		return ModeFNOSLinux
	}
	if fileExists(openwrtPath) {
		return ModeOpenWrt
	}
	if fileExists(trimPath) {
		return ModeFNOSLinux
	}
	return ModeOpenWrt
}

func detectChassisProfile(dmiPath string) string {
	raw, err := os.ReadFile(dmiPath)
	if err == nil {
		if strings.Contains(strings.ToUpper(strings.TrimSpace(string(raw))), "EQ13") {
			return ChassisBeelinkEQ13
		}
	}
	return ChassisBeelinkEQ13
}

func isInstalledHost(site *config.SiteConfig, opts DetectOptions) bool {
	if opts.GOOS != "linux" {
		return false
	}
	if strings.TrimSpace(opts.EnvRouterMode) == "1" {
		return true
	}
	if filepath.Clean(strings.TrimSpace(opts.ExecutablePath)) != DefaultInstalledBinary {
		return false
	}
	if site == nil {
		return false
	}
	expected := strings.TrimSpace(site.RouterDataDirPath())
	actual := strings.TrimSpace(opts.DataDir)
	if expected == "" || actual == "" {
		return false
	}
	return filepath.Clean(expected) == filepath.Clean(actual)
}

func readOSVersion(mode, openwrtPath, trimPath, osRelPath string) string {
	if mode == ModeOpenWrt {
		if raw, err := os.ReadFile(openwrtPath); err == nil {
			if desc := parseKVValue(string(raw), "DISTRIB_DESCRIPTION"); desc != "" {
				return desc
			}
		}
		return ""
	}
	trimVer := ""
	if raw, err := os.ReadFile(trimPath); err == nil {
		trimVer = strings.TrimSpace(string(raw))
	}
	pretty := ""
	if raw, err := os.ReadFile(osRelPath); err == nil {
		pretty = parseKVValue(string(raw), "PRETTY_NAME")
	}
	if trimVer != "" && pretty != "" {
		return "fnOS " + trimVer + " (" + pretty + ")"
	}
	if trimVer != "" {
		return "fnOS " + trimVer
	}
	return pretty
}

func parseKVValue(content, key string) string {
	prefix := key + "="
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		val := strings.TrimSpace(strings.TrimPrefix(line, prefix))
		return strings.Trim(val, `"'`)
	}
	return ""
}

func fileExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
