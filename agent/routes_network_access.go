package main

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
	dc "homelab-agent/internal/dockerctl"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/model"
)

const (
	netcheckCacheTTL   = 5 * time.Minute
	serveCacheTTL      = 60 * time.Second
	caddyAccessTTL     = 30 * time.Second
	maxCaddyAccessSize = 256 << 10
)

var (
	tailscaleCGNATPrefix = mustParseCIDR("100.64.0.0/10")
	tailscaleULA6Prefix  = mustParseCIDR("fd7a:115c:a1e0::/48")
)

func mustParseCIDR(cidr string) *net.IPNet {
	_, ipNet, err := net.ParseCIDR(cidr)
	if err != nil {
		panic(err)
	}
	return ipNet
}

type networkAccessCache struct {
	netcheckMu sync.Mutex
	netcheckAt time.Time
	netcheck   model.TailscaleNetcheck

	serveMu sync.Mutex
	serveAt time.Time
	serves  []model.TailscaleServeEntry

	caddyMu      sync.Mutex
	caddyAt      time.Time
	caddyRoutes  []model.CaddyAccessRoute
	caddyRunning bool
	relayChecked bool
	relayRunning bool
}

type networkAccessTailscale struct {
	Online         bool                        `json:"online"`
	IP             string                      `json:"ip,omitempty"`
	IPv6           string                      `json:"ipv6,omitempty"`
	Version        string                      `json:"version,omitempty"`
	SelfHostName   string                      `json:"selfHostName,omitempty"`
	SelfRelay      string                      `json:"selfRelay,omitempty"`
	MagicDNSSuffix string                      `json:"magicDnsSuffix,omitempty"`
	DirectPeers    int                         `json:"directPeers"`
	RelayPeers     int                         `json:"relayPeers"`
	Peers          []model.TailscalePeerInfo   `json:"peers"`
	Serves         []model.TailscaleServeEntry `json:"serves"`
}

type networkAccessCaddy struct {
	Configured  bool                     `json:"configured"`
	Running     bool                     `json:"running"`
	TotalRoutes int                      `json:"totalRoutes"`
	Routes      []model.CaddyAccessRoute `json:"routes"`
}

// NetworkAccessPayload is returned by GET /api/v1/network/access.
type NetworkAccessPayload struct {
	OK           bool                            `json:"ok"`
	UpdatedAt    int64                           `json:"updatedAt"`
	Visitor      model.NetworkAccessVisitor      `json:"visitor"`
	Architecture model.NetworkAccessArchitecture `json:"architecture"`
	Tailscale    networkAccessTailscale          `json:"tailscale"`
	Netcheck     model.TailscaleNetcheck         `json:"netcheck"`
	Caddy        networkAccessCaddy              `json:"caddy"`
	Certs        []dc.TLSCertInfo                `json:"certs"`
	Authelia     dc.Authelia24hSummary           `json:"authelia"`
	DNS          dc.SplitDNSSummary              `json:"dns"`
}

func isTailscaleAddr(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		return tailscaleCGNATPrefix.Contains(v4)
	}
	return tailscaleULA6Prefix.Contains(ip)
}

func detectNetworkAccessVisitor(r *http.Request, site *config.SiteConfig) model.NetworkAccessVisitor {
	trusted := httpx.IsTrustedProxyPeerWith(r, func(ip net.IP) bool {
		return site != nil && site.IsTrustedProxyIP(ip)
	})

	clientIPStr := ""
	if trusted {
		clientIPStr, _ = httpx.ClientIPHopTrusted(r, func(ip net.IP) bool {
			return site != nil && site.IsTrustedProxyIP(ip)
		})
		if xri := strings.Trim(strings.TrimSpace(r.Header.Get("X-Real-IP")), "[]"); xri != "" {
			if ip := net.ParseIP(xri); ip != nil && (clientIPStr == "" || clientIPStr == "127.0.0.1" || clientIPStr == "::1") {
				clientIPStr = ip.String()
			}
		}
	} else {
		clientIPStr, _ = httpx.DirectPeerIP(r)
	}

	via := "unknown"
	if ip := net.ParseIP(clientIPStr); ip != nil {
		switch {
		case isTailscaleAddr(ip):
			via = "tailscale"
		case ip.IsLoopback():
			via = "local"
		case ip.IsPrivate() || (site != nil && site.ContainsLANIP(ip)):
			via = "lan"
		}
	}

	targetHost := strings.TrimSpace(r.Host)
	if trusted {
		if xfh := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); xfh != "" {
			if first, _, ok := strings.Cut(xfh, ","); ok {
				xfh = strings.TrimSpace(first)
			}
			if xfh != "" {
				targetHost = xfh
			}
		}
	}
	if h, _, err := net.SplitHostPort(targetHost); err == nil {
		targetHost = h
	}

	user := ""
	if trusted {
		user = strings.TrimSpace(r.Header.Get("Remote-User"))
	}

	return model.NetworkAccessVisitor{
		Via:        via,
		ClientIP:   clientIPStr,
		TargetHost: targetHost,
		User:       user,
	}
}

func readCachedNetcheck(ctx context.Context, a *Agent) model.TailscaleNetcheck {
	c := &a.sub.phase2.access
	now := time.Now()
	c.netcheckMu.Lock()
	if !c.netcheckAt.IsZero() && now.Sub(c.netcheckAt) < netcheckCacheTTL {
		cp := c.netcheck
		cp.Regions = append([]model.DerpRegionLatency(nil), cp.Regions...)
		c.netcheckMu.Unlock()
		return cp
	}
	c.netcheckMu.Unlock()

	site := a.siteConfig()
	container := strings.TrimSpace(site.TailscaleContainer)
	if container == "" || a.life.dockerClient == nil {
		return model.TailscaleNetcheck{Available: false, NATType: "unknown", Regions: []model.DerpRegionLatency{}}
	}
	nc := dc.ReadTailscaleNetcheck(ctx, a.life.dockerClient, container, site.GatewaySecurity.DerpRegionNames)

	c.netcheckMu.Lock()
	// Keep last good netcheck on transient failure if available; always update timestamp to avoid hot retry loops.
	if nc.Available || c.netcheckAt.IsZero() {
		c.netcheck = nc
	}
	c.netcheckAt = now
	cp := c.netcheck
	cp.Regions = append([]model.DerpRegionLatency(nil), cp.Regions...)
	c.netcheckMu.Unlock()
	if cp.Regions == nil {
		cp.Regions = []model.DerpRegionLatency{}
	}
	return cp
}

func warmNetworkAccessAsync(a *Agent, wg *sync.WaitGroup) {
	site := a.siteConfig()
	if site == nil || strings.TrimSpace(site.TailscaleContainer) == "" || a.life.dockerClient == nil {
		return
	}
	c := &a.sub.phase2.access
	c.netcheckMu.Lock()
	need := c.netcheckAt.IsZero() || time.Since(c.netcheckAt) >= netcheckCacheTTL
	c.netcheckMu.Unlock()
	if !need {
		return
	}
	wg.Add(1)
	go func() {
		defer recoverTask("async.netcheck")
		defer wg.Done()
		_ = readCachedNetcheck(a.life.ctx, a)
		_ = readCachedTailscaleServes(a.life.ctx, a)
	}()
}

func readCachedTailscaleServes(ctx context.Context, a *Agent) []model.TailscaleServeEntry {
	c := &a.sub.phase2.access
	now := time.Now()
	c.serveMu.Lock()
	if !c.serveAt.IsZero() && now.Sub(c.serveAt) < serveCacheTTL {
		cp := append([]model.TailscaleServeEntry(nil), c.serves...)
		c.serveMu.Unlock()
		return cp
	}
	c.serveMu.Unlock()

	site := a.siteConfig()
	container := strings.TrimSpace(site.TailscaleContainer)
	serves := []model.TailscaleServeEntry{}
	if container != "" && a.life.dockerClient != nil {
		serves = dc.ReadTailscaleServe(ctx, a.life.dockerClient, container)
	}

	c.serveMu.Lock()
	c.serves = serves
	c.serveAt = now
	cp := append([]model.TailscaleServeEntry(nil), serves...)
	c.serveMu.Unlock()
	return cp
}

func enrichCaddyRouteLabels(routes []model.CaddyAccessRoute, site *config.SiteConfig) []model.CaddyAccessRoute {
	if len(routes) == 0 || site == nil || len(site.Containers) == 0 {
		return routes
	}
	byHost := make(map[string]string, len(site.Containers))
	byContainer := make(map[string]string, len(site.Containers))
	for name, info := range site.Containers {
		lbl := strings.TrimSpace(info.Role)
		if lbl == "" {
			continue
		}
		byContainer[strings.ToLower(strings.TrimSpace(name))] = lbl
		if u, err := url.Parse(strings.TrimSpace(info.WebURL)); err == nil && u.Hostname() != "" {
			byHost[strings.ToLower(u.Hostname())] = lbl
		}
	}
	out := make([]model.CaddyAccessRoute, len(routes))
	copy(out, routes)
	for i := range out {
		if out[i].Label != "" {
			continue
		}
		if lbl := byHost[strings.ToLower(out[i].Host)]; lbl != "" {
			out[i].Label = lbl
			continue
		}
		upHost := out[i].Upstream
		if h, _, err := net.SplitHostPort(upHost); err == nil {
			upHost = h
		}
		if lbl := byContainer[strings.ToLower(strings.TrimSpace(upHost))]; lbl != "" {
			out[i].Label = lbl
		}
	}
	return out
}

func findContainerRunningInCache(dockers []DockerTelemetry, names ...string) (running bool, found bool) {
	for _, want := range names {
		w := strings.ToLower(strings.TrimSpace(want))
		if w == "" {
			continue
		}
		for _, c := range dockers {
			if strings.ToLower(strings.TrimSpace(c.Name)) == w {
				return c.Status == "running", true
			}
		}
	}
	return false, false
}

func readCachedCaddyAndRelay(ctx context.Context, a *Agent) (
	routes []model.CaddyAccessRoute,
	caddyRunning bool,
	relayRunning *bool,
) {
	c := &a.sub.phase2.access
	now := time.Now()
	c.caddyMu.Lock()
	if !c.caddyAt.IsZero() && now.Sub(c.caddyAt) < caddyAccessTTL {
		routes = append([]model.CaddyAccessRoute(nil), c.caddyRoutes...)
		caddyRunning = c.caddyRunning
		if c.relayChecked {
			v := c.relayRunning
			relayRunning = &v
		}
		c.caddyMu.Unlock()
		return
	}
	c.caddyMu.Unlock()

	site := a.siteConfig()
	caddyPath := site.EffectiveCaddyfilePath()
	routes = []model.CaddyAccessRoute{}
	if caddyPath != "" {
		if raw, err := dc.ReadFixedFile(caddyPath, maxCaddyAccessSize); err == nil {
			routes = enrichCaddyRouteLabels(dc.ParseCaddyfileAccessRoutes(string(raw)), site)
		}
	}

	a.cache.mu.RLock()
	dockers := append([]DockerTelemetry(nil), a.cache.cachedDocker...)
	a.cache.mu.RUnlock()

	if r, found := findContainerRunningInCache(dockers, "gateway-caddy", "caddy"); found {
		caddyRunning = r
	} else if a.life.dockerClient != nil {
		for _, cand := range []string{"gateway-caddy", "caddy"} {
			if r, _, ok := dc.ReadContainerHealth(ctx, a.life.dockerClient, cand); ok {
				caddyRunning = r
				break
			}
		}
	}

	var rChecked, rRun bool
	if relayName := strings.TrimSpace(site.GatewaySecurity.RelayContainer); relayName != "" {
		rChecked = true
		if r, found := findContainerRunningInCache(dockers, relayName); found {
			rRun = r
		} else if a.life.dockerClient != nil {
			if r, _, ok := dc.ReadContainerHealth(ctx, a.life.dockerClient, relayName); ok {
				rRun = r
			}
		}
		v := rRun
		relayRunning = &v
	}

	c.caddyMu.Lock()
	c.caddyAt = now
	c.caddyRoutes = routes
	c.caddyRunning = caddyRunning
	c.relayChecked = rChecked
	c.relayRunning = rRun
	c.caddyMu.Unlock()
	return
}

func (h phase2Routes) handleNetworkAccess(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	a := h.a
	site := a.siteConfig()
	gs := site.GatewaySecurity
	ctx := r.Context()

	visitor := detectNetworkAccessVisitor(r, site)
	certs, authelia, dns, _, _ := readGatewaySecuritySnapshot(ctx, a)
	routes, caddyRunning, relayRunning := readCachedCaddyAndRelay(ctx, a)
	netcheck := readCachedNetcheck(ctx, a)
	serves := readCachedTailscaleServes(ctx, a)

	a.cache.mu.RLock()
	ts := a.cache.tailscale
	a.cache.mu.RUnlock()
	if len(ts.Peers) > 0 {
		ts.Peers = append([]model.TailscalePeerInfo(nil), ts.Peers...)
		dc.ApplyTailscaleSiteHints(&ts, site)
	}
	peers := ts.Peers
	if peers == nil {
		peers = []model.TailscalePeerInfo{}
	}
	if certs == nil {
		certs = []dc.TLSCertInfo{}
	}
	if routes == nil {
		routes = []model.CaddyAccessRoute{}
	}
	if serves == nil {
		serves = []model.TailscaleServeEntry{}
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, NetworkAccessPayload{
		OK:        true,
		UpdatedAt: time.Now().Unix(),
		Visitor:   visitor,
		Architecture: model.NetworkAccessArchitecture{
			SubnetRouting:      gs.SubnetRouting,
			PublicExposedPorts: gs.PublicExposedPorts,
			TailnetLock:        gs.TailnetLock,
			GatewayModeLabel:   gs.GatewayModeLabel,
			PublicDNSProvider:  gs.PublicDNSProvider,
			PublicDNSDomain:    gs.PublicDNSDomain,
			PublicDNSTarget:    gs.PublicDNSTarget,
			RelayContainer:     gs.RelayContainer,
			RelayRunning:       relayRunning,
		},
		Tailscale: networkAccessTailscale{
			Online:         ts.Online,
			IP:             ts.IP,
			IPv6:           ts.IPv6,
			Version:        ts.Version,
			SelfHostName:   ts.SelfHostName,
			SelfRelay:      ts.SelfRelay,
			MagicDNSSuffix: ts.MagicDNSSuffix,
			DirectPeers:    ts.DirectPeers,
			RelayPeers:     ts.RelayPeers,
			Peers:          peers,
			Serves:         serves,
		},
		Netcheck: netcheck,
		Caddy: networkAccessCaddy{
			Configured:  site.EffectiveCaddyfilePath() != "",
			Running:     caddyRunning,
			TotalRoutes: len(routes),
			Routes:      routes,
		},
		Certs:    certs,
		Authelia: authelia,
		DNS:      dns,
	})
}
