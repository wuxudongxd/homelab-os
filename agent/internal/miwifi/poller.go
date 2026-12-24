package miwifi

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"homelab-agent/internal/sysx"
)

// PollerConfig tunes tiered background polling intervals.
type PollerConfig struct {
	FastActiveInterval   time.Duration // default 2s (status / WAN rates)
	FastIdleInterval     time.Duration // default 15s
	MediumActiveInterval time.Duration // default 4s (clients / macbind)
	MediumIdleInterval   time.Duration // default 15s
	SlowActiveInterval   time.Duration // default 30s (ports / radios / WAN / forwards)
	SlowIdleInterval     time.Duration // default 60s
	WANRingPath          string        // optional path for wan-traffic-24h.json persistence
	OnWANRate            func(at time.Time, upBytesSec, downBytesSec int64)
}

// Poller runs tiered background polling against a Client and caches an immutable Snapshot.
type Poller struct {
	client Client
	cfg    PollerConfig
	ring   *WANTrafficRing

	uiActive atomic.Bool
	cancel   context.CancelFunc
	wg       sync.WaitGroup

	mu         sync.RWMutex
	snap       Snapshot
	lastFast   time.Time
	lastMedium time.Time
	lastSlow   time.Time
	lastSave   time.Time
}

// NewPoller constructs a tiered MiWiFi background poller.
func NewPoller(client Client, cfg PollerConfig) *Poller {
	if cfg.FastActiveInterval <= 0 {
		cfg.FastActiveInterval = 2 * time.Second
	}
	if cfg.FastIdleInterval <= 0 {
		cfg.FastIdleInterval = 15 * time.Second
	}
	if cfg.MediumActiveInterval <= 0 {
		cfg.MediumActiveInterval = 4 * time.Second
	}
	if cfg.MediumIdleInterval <= 0 {
		cfg.MediumIdleInterval = 15 * time.Second
	}
	if cfg.SlowActiveInterval <= 0 {
		cfg.SlowActiveInterval = 30 * time.Second
	}
	if cfg.SlowIdleInterval <= 0 {
		cfg.SlowIdleInterval = 60 * time.Second
	}
	ring := NewWANTrafficRing()
	if cfg.WANRingPath != "" {
		_ = ring.Load(cfg.WANRingPath, time.Now())
	}
	return &Poller{client: client, cfg: cfg, ring: ring}
}

// SetUIActive switches polling between active (2s/4s/30s) and idle (15s/15s/60s) cadences.
func (p *Poller) SetUIActive(active bool) {
	p.uiActive.Store(active)
}

// WANRing returns the 1440-minute household WAN traffic delta ring.
func (p *Poller) WANRing() *WANTrafficRing {
	return p.ring
}

// Snapshot returns a shallow copy of the latest cached router Snapshot.
func (p *Poller) Snapshot() Snapshot {
	p.mu.RLock()
	cp := p.snap
	p.mu.RUnlock()
	if p.client != nil {
		cp.Health = p.client.Health()
	}
	return cp
}

// Start launches the panic-recovered background poll loop.
func (p *Poller) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	p.cancel = cancel
	p.wg.Add(1)
	go p.loop(ctx)
}

// Stop cancels polling, waits for exit, and flushes the 24h WAN ring if configured.
func (p *Poller) Stop() {
	if p.cancel != nil {
		p.cancel()
	}
	p.wg.Wait()
	if p.cfg.WANRingPath != "" {
		_ = p.ring.Save(p.cfg.WANRingPath)
	}
}

// RefreshNow executes one full fast+medium+slow refresh synchronously.
func (p *Poller) RefreshNow(ctx context.Context) Snapshot {
	p.pollInit(ctx)
	p.pollFast(ctx)
	p.pollMedium(ctx)
	p.pollSlow(ctx)
	return p.Snapshot()
}

func (p *Poller) loop(ctx context.Context) {
	defer sysx.RecoverTask("miwifi.poller")
	defer p.wg.Done()

	p.pollInit(ctx)
	p.pollFast(ctx)
	p.pollMedium(ctx)
	p.pollSlow(ctx)

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			p.step(ctx, now)
		}
	}
}

func (p *Poller) step(ctx context.Context, now time.Time) {
	active := p.uiActive.Load()
	fastInt := p.cfg.FastIdleInterval
	medInt := p.cfg.MediumIdleInterval
	slowInt := p.cfg.SlowIdleInterval
	if active {
		fastInt = p.cfg.FastActiveInterval
		medInt = p.cfg.MediumActiveInterval
		slowInt = p.cfg.SlowActiveInterval
	}

	p.mu.RLock()
	needFast := p.lastFast.IsZero() || now.Sub(p.lastFast) >= fastInt
	needMed := p.lastMedium.IsZero() || now.Sub(p.lastMedium) >= medInt
	needSlow := p.lastSlow.IsZero() || now.Sub(p.lastSlow) >= slowInt
	needSave := p.cfg.WANRingPath != "" && (p.lastSave.IsZero() || now.Sub(p.lastSave) >= 60*time.Second)
	p.mu.RUnlock()

	if needFast {
		p.pollFast(ctx)
	}
	if needMed {
		p.pollMedium(ctx)
	}
	if needSlow {
		p.pollSlow(ctx)
	}
	if needSave {
		if err := p.ring.Save(p.cfg.WANRingPath); err == nil {
			p.mu.Lock()
			p.lastSave = now
			p.mu.Unlock()
		}
	}
}

func (p *Poller) pollInit(ctx context.Context) {
	if p.client == nil {
		return
	}
	initInfo, err := p.client.FetchInitInfo(ctx)
	if err != nil || initInfo == nil {
		return
	}
	p.mu.Lock()
	p.snap.Init = initInfo
	p.snap.Health = p.client.Health()
	if p.snap.RouterName == "" {
		p.snap.RouterName = initInfo.RouterName
	}
	p.mu.Unlock()
}

func (p *Poller) pollFast(ctx context.Context) {
	now := time.Now()
	p.mu.Lock()
	p.lastFast = now
	p.mu.Unlock()
	if p.client == nil {
		return
	}
	st, err := p.client.FetchStatus(ctx)
	if err != nil || st == nil {
		p.mu.Lock()
		p.snap.Health = p.client.Health()
		p.mu.Unlock()
		return
	}
	p.ring.Observe(st.SampledAt, st.WANDownTotal, st.WANUpTotal)
	if p.cfg.OnWANRate != nil {
		p.cfg.OnWANRate(st.SampledAt, st.WANUpBytesSec, st.WANDownBytesSec)
	}
	p.mu.Lock()
	p.snap.Status = st
	p.snap.Health = p.client.Health()
	p.snap.UpdatedAt = st.SampledAt
	p.mu.Unlock()
}

func (p *Poller) pollMedium(ctx context.Context) {
	now := time.Now()
	p.mu.Lock()
	p.lastMedium = now
	p.mu.Unlock()
	if p.client == nil {
		return
	}
	clients, bindings, err := p.client.FetchClients(ctx)
	if err != nil {
		return
	}
	p.mu.Lock()
	p.snap.Clients = clients
	p.snap.DHCPBindings = bindings
	p.snap.Health = p.client.Health()
	p.snap.UpdatedAt = now
	p.mu.Unlock()
}

func (p *Poller) pollSlow(ctx context.Context) {
	now := time.Now()
	p.mu.Lock()
	p.lastSlow = now
	p.mu.Unlock()
	if p.client == nil {
		return
	}

	wan, wanErr := p.client.FetchWAN(ctx)
	ports, lanIP, lanMAC, portsErr := p.client.FetchPorts(ctx)
	radios, mloSup, mloEn, radiosErr := p.client.FetchRadios(ctx)
	pool, poolErr := p.client.FetchDHCPPool(ctx)
	pfs, dmzOn, pfErr := p.client.FetchPortForwards(ctx)
	upnp, upnpErr := p.client.FetchUPnP(ctx)
	qos, qosErr := p.client.FetchQoS(ctx)
	topo, topoErr := p.client.FetchTopo(ctx)

	p.mu.Lock()
	defer p.mu.Unlock()
	if wanErr == nil && wan != nil {
		p.snap.WAN = wan
	}
	if portsErr == nil {
		p.snap.Ports = ports
		if lanIP != "" {
			p.snap.LANIP = lanIP
		}
		if lanMAC != "" {
			p.snap.LANMAC = lanMAC
		}
	}
	if radiosErr == nil {
		p.snap.Radios = radios
		p.snap.MLOSupport = mloSup
		p.snap.MLOEnabled = mloEn
	}
	if poolErr == nil && pool != nil {
		p.snap.DHCPPool = pool
	}
	if pfErr == nil {
		p.snap.PortForwards = pfs
		if dmzOn != nil {
			p.snap.DMZKnown = true
			p.snap.DMZEnabled = *dmzOn
		}
	}
	if upnpErr == nil {
		p.snap.UPnP = upnp
	}
	if qosErr == nil {
		p.snap.QoS = qos
	}
	if topoErr == nil && topo != nil {
		p.snap.Topo = topo
		if topo.Name != "" {
			p.snap.RouterName = topo.Name
		}
		if topo.Locale != "" {
			p.snap.Locale = topo.Locale
		}
	}
	p.snap.Health = p.client.Health()
	p.snap.UpdatedAt = now
}
