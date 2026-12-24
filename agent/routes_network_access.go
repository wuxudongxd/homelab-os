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
	netcheckMu  sync.Mutex
	netcheckAt  time.Time
	netcheck    model.TailscaleNetcheck
	lockStatus  dc.TailscaleLockStatus
	subnetKnown bool
	subnetRoute bool

	serveMu sync.Mutex
	serveAt time.Time
	serves  []model.TailscaleServeEntry

	caddyMu           sync.Mutex
	caddyAt           time.Time
	caddyRoutes       []model.CaddyAccessRoute
	caddyRunning      bool
	relayChecked      bool
	relayRunning      bool
	inboundRelayProto string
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

func readCachedNetcheck(ctx context.Context, a *Agent) (model.TailscaleNetcheck, dc.TailscaleLockStatus, bool, bool) {
	c := &a.sub.phase2.access
	now := time.Now()
	c.netcheckMu.Lock()
	if !c.netcheckAt.IsZero() && now.Sub(c.netcheckAt) < netcheckCacheTTL {
		cp := c.netcheck
		cp.Regions = append([]model.DerpRegionLatency(nil), cp.Regions...)
		lk, sk, sr := c.lockStatus, c.subnetKnown, c.subnetRoute
		c.netcheckMu.Unlock()
		return cp, lk, sk, sr
	}
	c.netcheckMu.Unlock()

	site := a.siteConfig()
	container := strings.TrimSpace(site.TailscaleContainer)
	if container == "" || a.life.dockerClient == nil {
		return model.TailscaleNetcheck{Available: false, NATType: "unknown", Regions: []model.DerpRegionLatency{}}, dc.TailscaleLockStatus{}, false, false
	}
	probeCtx := ctx
	if a.life.ctx != nil {
		var cancel context.CancelFunc
		probeCtx, cancel = context.WithTimeout(a.life.ctx, 12*time.Second)
		defer cancel()
	}
	nc := dc.ReadTailscaleNetcheck(probeCtx, a.life.dockerClient, container, site.GatewaySecurity.DerpRegionNames)
	lk := dc.ReadTailscaleLockStatus(probeCtx, a.life.dockerClient, container)
	sr, sk := dc.ReadTailscaleSubnetRouting(probeCtx, a.life.dockerClient, container)

	c.netcheckMu.Lock()
	// Keep last good netcheck on transient failure if available; always update timestamp to avoid hot retry loops.
	if nc.Available || c.netcheckAt.IsZero() {
		c.netcheck = nc
	}
	if lk.Known || c.netcheckAt.IsZero() {
		c.lockStatus = lk
	}
	if sk || c.netcheckAt.IsZero() {
		c.subnetKnown = sk
		c.subnetRoute = sr
	}
	c.netcheckAt = now
	cp := c.netcheck
	cp.Regions = append([]model.DerpRegionLatency(nil), cp.Regions...)
	outLK, outSK, outSR := c.lockStatus, c.subnetKnown, c.subnetRoute
	c.netcheckMu.Unlock()
	if cp.Regions == nil {
		cp.Regions = []model.DerpRegionLatency{}
	}
	return cp, outLK, outSK, outSR
}

func warmNetworkAccessAsync(a *Agent, wg *sync.WaitGroup) {
	site := a.siteConfig()
	if site == nil {
		return
	}
	if strings.TrimSpace(site.EffectiveHARecorderDBPath()) != "" {
		a.sub.spatial.mu.Lock()
		needSpatial := a.sub.spatial.fetched.IsZero()
		a.sub.spatial.mu.Unlock()
		if needSpatial {
			wg.Add(1)
			go func() {
				defer recoverTask("async.spatial_warm")
				defer wg.Done()
				_ = readFloorplanSpatial(a.life.ctx, a)
			}()
		}
	}
	if strings.TrimSpace(site.TailscaleContainer) == "" || a.life.dockerClient == nil {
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
		_, _, _, _ = readCachedNetcheck(a.life.ctx, a)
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
	serveOK := false
	if container != "" && a.life.dockerClient != nil {
		probeCtx := ctx
		if a.life.ctx != nil {
			var cancel context.CancelFunc
			probeCtx, cancel = context.WithTimeout(a.life.ctx, 6*time.Second)
			defer cancel()
		}
		serves, serveOK = dc.ReadTailscaleServeChecked(probeCtx, a.life.dockerClient, container)
	}

	c.serveMu.Lock()
	if serveOK || c.serveAt.IsZero() {
		c.serves = serves
	}
	c.serveAt = now
	cp := append([]model.TailscaleServeEntry(nil), c.serves...)
	c.serveMu.Unlock()
	return cp
}

func enrichCaddyRouteLabels(routes []model.CaddyAccessRoute, site *config.SiteConfig) []model.CaddyAccessRoute {
	if len(routes) == 0 || site == nil {
		return routes
	}
	byHost := make(map[string]string, len(site.Containers)+len(site.GatewaySecurity.RouteLabels))
	byContainer := make(map[string]string, len(site.Containers))
	byIP := make(map[string]string, len(site.SpecialNodes))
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
	for host, lbl := range site.GatewaySecurity.RouteLabels {
		if h := strings.ToLower(strings.TrimSpace(host)); h != "" && strings.TrimSpace(lbl) != "" {
			byHost[h] = strings.TrimSpace(lbl)
		}
	}
	for _, sn := range site.SpecialNodes {
		if ip := strings.TrimSpace(sn.IP); ip != "" {
			lbl := strings.TrimSpace(sn.Name)
			if lbl == "" {
				lbl = strings.TrimSpace(sn.Label)
			}
			if lbl != "" {
				byIP[ip] = lbl
			}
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
		upHost = strings.Trim(strings.TrimSpace(upHost), "[]")
		if lbl := byContainer[strings.ToLower(upHost)]; lbl != "" {
			out[i].Label = lbl
			continue
		}
		if lbl := byIP[upHost]; lbl != "" {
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
	inboundRelayProto string,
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
		inboundRelayProto = c.inboundRelayProto
		c.caddyMu.Unlock()
		return
	}
	c.caddyMu.Unlock()

	site := a.siteConfig()
	caddyPath := site.EffectiveCaddyfilePath()
	routes = []model.CaddyAccessRoute{}
	if caddyPath != "" {
		if raw, err := dc.ReadFixedFile(caddyPath, maxCaddyAccessSize); err == nil {
			routes = enrichCaddyRouteLabels(dc.ParseCaddyfileAccessRoutesFor(string(raw), site.GatewaySecurity.AutheliaContainer), site)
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
		if proto, ok := dc.ReadInboundRelayProto(site.GatewaySecurity.InboundRelayConfigPath); ok {
			inboundRelayProto = proto
		}
	}

	c.caddyMu.Lock()
	c.caddyAt = now
	c.caddyRoutes = routes
	c.caddyRunning = caddyRunning
	c.relayChecked = rChecked
	c.relayRunning = rRun
	c.inboundRelayProto = inboundRelayProto
	c.caddyMu.Unlock()
	return
}

func isPrivateOrCGNATIP(raw string) (bool, bool) {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return false, false
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || isTailscaleAddr(ip) {
		return true, true
	}
	return false, true
}

func buildNetworkAccessArchitecture(
	a *Agent,
	site *config.SiteConfig,
	lockSt dc.TailscaleLockStatus,
	subnetKnown, subnetRoute bool,
	relayRunning *bool,
	inboundRelayProto string,
) model.NetworkAccessArchitecture {
	gs := site.GatewaySecurity
	subnetRouting := gs.SubnetRouting
	if subnetKnown {
		subnetRouting = subnetRoute
	}
	tailnetLock := gs.TailnetLock
	var lockSigned *bool
	var lockTrustedKeys *int
	if lockSt.Known {
		tailnetLock = lockSt.Enabled
		s := lockSt.NodeKeySigned
		lockSigned = &s
		k := lockSt.TrustedKeys
		lockTrustedKeys = &k
	}

	pubExposed := gs.PublicExposedPorts
	var wanIsPrivate *bool
	var routerPortForwards *int
	if site.IsFNOS() {
		if gw := buildGatewayRouterTelemetry(site); gw != nil {
			if gw.WanIsPrivate != nil {
				v := *gw.WanIsPrivate
				wanIsPrivate = &v
			} else if priv, ok := isPrivateOrCGNATIP(gw.WANIP); ok {
				wanIsPrivate = &priv
			}
			if gw.Online || gw.Authenticated {
				pf := gw.PortForwards
				routerPortForwards = &pf
				if wanIsPrivate != nil {
					if *wanIsPrivate {
						pubExposed = 0
					} else {
						pubExposed = pf
					}
				}
			}
		}
	}

	mihomoScope := "gateway-transparent"
	if site.IsFNOS() {
		mihomoScope = "explicit-proxy"
	}
	var mihomoProxy24hGB, mihomoDirect24hGB *float64
	if a.sub.traffic != nil {
		if pB, dB, ok := a.sub.traffic.mihomoTotals24h(time.Now()); ok {
			pGB := round2(float64(pB) / (1024 * 1024 * 1024))
			dGB := round2(float64(dB) / (1024 * 1024 * 1024))
			mihomoProxy24hGB = &pGB
			mihomoDirect24hGB = &dGB
		}
	}

	return model.NetworkAccessArchitecture{
		SubnetRouting:          subnetRouting,
		PublicExposedPorts:     pubExposed,
		TailnetLock:            tailnetLock,
		TailnetLockSigned:      lockSigned,
		TailnetLockTrustedKeys: lockTrustedKeys,
		WanIsPrivate:           wanIsPrivate,
		RouterPortForwards:     routerPortForwards,
		GatewayModeLabel:       gs.GatewayModeLabel,
		PublicDNSProvider:      gs.PublicDNSProvider,
		PublicDNSDomain:        gs.PublicDNSDomain,
		PublicDNSTarget:        gs.PublicDNSTarget,
		RelayContainer:         gs.RelayContainer,
		RelayRunning:           relayRunning,
		InboundRelayContainer:  gs.RelayContainer,
		InboundRelayRunning:    relayRunning,
		InboundRelayProto:      inboundRelayProto,
		MihomoScope:            mihomoScope,
		MihomoProxy24hGB:       mihomoProxy24hGB,
		MihomoDirect24hGB:      mihomoDirect24hGB,
	}
}

func (h phase2Routes) handleNetworkAccess(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	a := h.a
	site := a.siteConfig()
	ctx := r.Context()

	visitor := detectNetworkAccessVisitor(r, site)
	certs, authelia, dns, _, _ := readGatewaySecuritySnapshot(ctx, a)
	routes, caddyRunning, relayRunning, inboundRelayProto := readCachedCaddyAndRelay(ctx, a)
	netcheck, lockSt, subnetKnown, subnetRoute := readCachedNetcheck(ctx, a)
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

	arch := buildNetworkAccessArchitecture(a, site, lockSt, subnetKnown, subnetRoute, relayRunning, inboundRelayProto)

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, NetworkAccessPayload{
		OK:           true,
		UpdatedAt:    time.Now().Unix(),
		Visitor:      visitor,
		Architecture: arch,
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
