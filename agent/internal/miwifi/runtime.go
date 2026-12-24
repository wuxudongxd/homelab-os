package miwifi

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/insights"
	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
)

// Runtime owns the process-wide MiWiFi HTTP client, tiered poller, and control backend.
type Runtime struct {
	mu          sync.RWMutex
	site        *config.SiteConfig
	client      *HTTPClient
	poller      *Poller
	backend     *ControlBackend
	rateSink    func(at time.Time, upBytesSec, downBytesSec int64)
	cancel      context.CancelFunc
	haLabels    map[string]insights.HADeviceLabel
	haLabelsAt  time.Time
	haLabelsDir string
}

// Start initializes and launches the MiWiFi poller when site enables companion router mode.
func (r *Runtime) Start(site *config.SiteConfig, dataDir string) {
	r.Stop()
	if site == nil || !site.IsFNOS() || !site.MiWiFi.Enabled || strings.TrimSpace(site.MiWiFi.BaseURL) == "" {
		return
	}
	password := os.Getenv(site.MiWiFiPasswordEnv())
	client := NewClient(Config{
		BaseURL:  site.MiWiFi.BaseURL,
		Username: site.MiWiFiUsername(),
		Password: password,
	})
	ringPath := ""
	if dataDir != "" {
		ringPath = filepath.Join(dataDir, "wan-traffic-24h.json")
	}
	poller := NewPoller(client, PollerConfig{
		FastActiveInterval:   time.Duration(site.MiWiFiWanRatePollSec()) * time.Second,
		MediumActiveInterval: time.Duration(site.MiWiFiPollIntervalSec()) * time.Second,
		WANRingPath:          ringPath,
		OnWANRate:            r.dispatchWANRate,
	})
	immune := collectRuntimeImmuneMACs(site)
	backend := NewControlBackend(client, immune, r.isDynamicImmune)

	ctx, cancel := context.WithCancel(context.Background())
	r.mu.Lock()
	r.site = site
	r.client = client
	r.poller = poller
	r.backend = backend
	r.cancel = cancel
	r.mu.Unlock()

	poller.Start(ctx)
}

// Stop cancels and tears down any running MiWiFi poller.
func (r *Runtime) Stop() {
	r.mu.Lock()
	cancel := r.cancel
	poller := r.poller
	r.cancel = nil
	r.poller = nil
	r.client = nil
	r.backend = nil
	r.site = nil
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if poller != nil {
		poller.Stop()
	}
}

// Poller returns the active Poller or nil when MiWiFi mode is inactive.
func (r *Runtime) Poller() *Poller {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.poller
}

// Snapshot returns the latest router Snapshot and true when MiWiFi is active.
func (r *Runtime) Snapshot() (Snapshot, bool) {
	p := r.Poller()
	if p == nil {
		return Snapshot{}, false
	}
	return p.Snapshot(), true
}

// SetUIActive switches the active poller between active and idle cadences.
func (r *Runtime) SetUIActive(active bool) {
	if p := r.Poller(); p != nil {
		p.SetUIActive(active)
	}
}

// SetRateSink registers a callback that receives live WAN byte/s rate samples.
func (r *Runtime) SetRateSink(fn func(at time.Time, upBytesSec, downBytesSec int64)) {
	r.mu.Lock()
	r.rateSink = fn
	r.mu.Unlock()
}

func (r *Runtime) dispatchWANRate(at time.Time, upBytesSec, downBytesSec int64) {
	r.mu.RLock()
	sink := r.rateSink
	r.mu.RUnlock()
	if sink != nil {
		sink(at, upBytesSec, downBytesSec)
	}
}

// RouterMACs returns any currently known LAN/WAN MACs of the companion router.
func (r *Runtime) RouterMACs() []string {
	snap, ok := r.Snapshot()
	if !ok {
		return nil
	}
	var out []string
	if m := strings.ToUpper(sysx.NormalizeMAC(snap.LANMAC)); m != "" {
		out = append(out, m)
	}
	if snap.WAN != nil {
		if m := strings.ToUpper(sysx.NormalizeMAC(snap.WAN.MAC)); m != "" {
			out = append(out, m)
		}
	}
	if snap.Status != nil {
		if m := strings.ToUpper(sysx.NormalizeMAC(snap.Status.HardwareMAC)); m != "" {
			out = append(out, m)
		}
	}
	return out
}

func (r *Runtime) isDynamicImmune(mac string) bool {
	norm := strings.ToUpper(sysx.NormalizeMAC(mac))
	if norm == "" {
		return true
	}
	r.mu.RLock()
	site := r.site
	r.mu.RUnlock()
	if site != nil && site.IsInfraMAC(norm) {
		return true
	}
	for _, rm := range r.RouterMACs() {
		if rm == norm {
			return true
		}
	}
	return false
}

// BuildGatewayRouterTelemetry constructs canonical telemetry from the active poller snapshot.
func (r *Runtime) BuildGatewayRouterTelemetry(site *config.SiteConfig) *model.GatewayRouterTelemetry {
	if site == nil || !site.MiWiFi.Enabled {
		return nil
	}
	snap, ok := r.Snapshot()
	if !ok {
		hasPW := strings.TrimSpace(os.Getenv(site.MiWiFiPasswordEnv())) != ""
		state := AuthUnconfigured
		if hasPW {
			state = AuthUnreachable
		}
		snap = Snapshot{Health: HealthStatus{Configured: hasPW, AuthState: state}}
	}
	speed := ResolveHostUplinkSpeedMbps(site)
	return BuildGatewayRouterTelemetry(snap, site, speed)
}

// CapabilitySignals reports configured, authenticated, and per-device pause readiness.
func (r *Runtime) CapabilitySignals(site *config.SiteConfig) (configured bool, authenticated bool, hasPause bool) {
	if site == nil || !site.MiWiFi.Enabled {
		return false, false, false
	}
	if snap, ok := r.Snapshot(); ok {
		configured = snap.Health.Configured
		authenticated = configured && snap.Health.AuthState == AuthOK
		return configured, authenticated, authenticated
	}
	configured = strings.TrimSpace(os.Getenv(site.MiWiFiPasswordEnv())) != ""
	return configured, false, false
}

// Traffic24hTotal returns rolling 24h household WAN down/up bytes from the poller ring.
func (r *Runtime) Traffic24hTotal(now time.Time) (down uint64, up uint64, ok bool) {
	p := r.Poller()
	if p == nil || p.WANRing() == nil {
		return 0, 0, false
	}
	return p.WANRing().Total24h(now)
}

// HALabels returns cached Home Assistant device labels refreshed at most once per minute.
func (r *Runtime) HALabels(storageDir string) map[string]insights.HADeviceLabel {
	storageDir = strings.TrimSpace(storageDir)
	if storageDir == "" {
		return nil
	}
	now := time.Now()
	r.mu.RLock()
	if r.haLabelsDir == storageDir && !r.haLabelsAt.IsZero() && now.Sub(r.haLabelsAt) < time.Minute {
		cached := r.haLabels
		r.mu.RUnlock()
		return cached
	}
	r.mu.RUnlock()

	loaded := insights.LoadHADeviceLabels(storageDir)
	r.mu.Lock()
	r.haLabels = loaded
	r.haLabelsDir = storageDir
	r.haLabelsAt = now
	r.mu.Unlock()
	return loaded
}

// ControlBackend returns a dynamic proxy that satisfies policy.DeviceControlBackend
// regardless of Runtime.Start / ControlPlane initialization ordering.
func (r *Runtime) ControlBackend() *RuntimeControlBackend {
	return &RuntimeControlBackend{rt: r}
}

// RuntimeControlBackend forwards DeviceControlBackend methods to the active Runtime backend.
type RuntimeControlBackend struct {
	rt *Runtime
}

func (b *RuntimeControlBackend) current() *ControlBackend {
	if b == nil || b.rt == nil {
		return nil
	}
	b.rt.mu.RLock()
	defer b.rt.mu.RUnlock()
	return b.rt.backend
}

func (b *RuntimeControlBackend) Name() string { return "miwifi-mac-filter" }

func (b *RuntimeControlBackend) Available() bool {
	if cur := b.current(); cur != nil {
		return cur.Available()
	}
	return false
}

func (b *RuntimeControlBackend) IsImmune(mac string) bool {
	if cur := b.current(); cur != nil {
		return cur.IsImmune(mac)
	}
	return true
}

func (b *RuntimeControlBackend) PauseWAN(ctx context.Context, mac string) error {
	if cur := b.current(); cur != nil {
		return cur.PauseWAN(ctx, mac)
	}
	return ErrUnconfigured
}

func (b *RuntimeControlBackend) ResumeWAN(ctx context.Context, mac string) error {
	if cur := b.current(); cur != nil {
		return cur.ResumeWAN(ctx, mac)
	}
	return ErrUnconfigured
}

func (b *RuntimeControlBackend) VerifyPaused(ctx context.Context, mac string) (bool, error) {
	if cur := b.current(); cur != nil {
		return cur.VerifyPaused(ctx, mac)
	}
	return false, ErrUnconfigured
}

func (b *RuntimeControlBackend) ListExternallyPaused(ctx context.Context) ([]string, error) {
	if cur := b.current(); cur != nil {
		return cur.ListExternallyPaused(ctx)
	}
	return nil, ErrUnconfigured
}

// ResolveHostUplinkSpeedMbps resolves the negotiated link speed (Mbps) of the
// host's physical LAN uplink NIC. Virtual bridges such as OVS (e.g. enp2s0-ovs)
// return EINVAL for sysfs speed, so configured physical UPLINK ports and the
// underlying physical NIC name are probed first.
func ResolveHostUplinkSpeedMbps(site *config.SiteConfig) int {
	return resolveHostUplinkSpeedFrom("/sys/class/net", site)
}

func resolveHostUplinkSpeedFrom(sysClassNetDir string, site *config.SiteConfig) int {
	if site == nil {
		return 0
	}
	seen := make(map[string]bool)
	tryIface := func(iface string) int {
		iface = strings.TrimSpace(iface)
		if iface == "" || seen[iface] {
			return 0
		}
		seen[iface] = true
		return readHostLANSpeedFrom(sysClassNetDir, iface)
	}
	for _, p := range site.PhysicalPorts {
		if strings.EqualFold(strings.TrimSpace(p.Role), "UPLINK") {
			if spd := tryIface(p.ID); spd > 0 {
				return spd
			}
		}
	}
	lanIface := strings.TrimSpace(site.LANInterfaceName())
	if base, ok := strings.CutSuffix(lanIface, "-ovs"); ok && base != "" {
		if spd := tryIface(base); spd > 0 {
			return spd
		}
	}
	if spd := tryIface(lanIface); spd > 0 {
		return spd
	}
	for _, p := range site.PhysicalPorts {
		if strings.EqualFold(strings.TrimSpace(p.Role), "LAN") {
			if spd := tryIface(p.ID); spd > 0 {
				return spd
			}
		}
	}
	return 0
}

// ReadHostLANSpeedMbps reads the negotiated link speed (Mbps) of iface from sysfs.
func ReadHostLANSpeedMbps(iface string) int {
	return readHostLANSpeedFrom("/sys/class/net", iface)
}

func readHostLANSpeedFrom(sysClassNetDir, iface string) int {
	iface = strings.TrimSpace(iface)
	if iface == "" || strings.ContainsAny(iface, "/\\.") {
		return 0
	}
	raw, err := os.ReadFile(filepath.Join(sysClassNetDir, iface, "speed"))
	if err != nil {
		return 0
	}
	spd, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || spd <= 0 {
		return 0
	}
	return spd
}

func collectRuntimeImmuneMACs(site *config.SiteConfig) []string {
	var out []string
	if site != nil {
		out = append(out, site.AllInfraMACs()...)
	}
	if ifaces, err := net.Interfaces(); err == nil {
		for _, it := range ifaces {
			if len(it.HardwareAddr) == 6 {
				out = append(out, it.HardwareAddr.String())
			}
		}
	}
	return out
}
