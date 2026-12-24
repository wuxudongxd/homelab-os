package main

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
	dc "homelab-agent/internal/dockerctl"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/insights"
	"homelab-agent/internal/model"
)

const (
	haSpatialCacheTTL       = 3 * time.Second
	gatewaySecurityCacheTTL = 30 * time.Second
)

type haSpatialCache struct {
	mu          sync.Mutex
	cached      insights.FloorplanSpatialPayload
	fetched     time.Time
	routerLedOn *bool
}

func (c *haSpatialCache) latestRouterLedOn() *bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.routerLedOn == nil {
		return nil
	}
	v := *c.routerLedOn
	return &v
}

type gatewaySecurityCache struct {
	mu           sync.Mutex
	fetched      time.Time
	certs        []dc.TLSCertInfo
	authelia     dc.Authelia24hSummary
	dns          dc.SplitDNSSummary
	cronFailures []dc.CronicleFailure
	restarted24h map[string]int
}

type phase2State struct {
	special specialNodesCache
	sec     gatewaySecurityCache
	access  networkAccessCache
}

type gatewaySecurityTailscale struct {
	Online       bool                      `json:"online"`
	IP           string                    `json:"ip,omitempty"`
	Version      string                    `json:"version,omitempty"`
	SelfHostName string                    `json:"selfHostName,omitempty"`
	SelfRelay    string                    `json:"selfRelay,omitempty"`
	DirectPeers  int                       `json:"directPeers"`
	RelayPeers   int                       `json:"relayPeers"`
	Peers        []model.TailscalePeerInfo `json:"peers"`
}

// GatewaySecurityPayload is returned by GET /api/v1/gateway/security.
type GatewaySecurityPayload struct {
	OK        bool                     `json:"ok"`
	UpdatedAt int64                    `json:"updatedAt"`
	Certs     []dc.TLSCertInfo         `json:"certs"`
	Authelia  dc.Authelia24hSummary    `json:"authelia"`
	DNS       dc.SplitDNSSummary       `json:"dns"`
	Tailscale gatewaySecurityTailscale `json:"tailscale"`
}

func readFloorplanSpatial(ctx context.Context, a *Agent) insights.FloorplanSpatialPayload {
	c := &a.sub.spatial
	c.mu.Lock()
	if !c.fetched.IsZero() && time.Since(c.fetched) < haSpatialCacheTTL {
		cp := c.cached
		c.mu.Unlock()
		return cp
	}
	c.mu.Unlock()

	site := a.siteConfig()
	dbPath := site.EffectiveHARecorderDBPath()
	storageDir := a.sub.bluetooth.haDir
	if storageDir == "" {
		storageDir = site.HAStorageDir()
	}
	res := insights.QueryHASpatial(ctx, dbPath, storageDir, site)

	c.mu.Lock()
	c.cached = res
	c.fetched = time.Now()
	if res.RouterLedOn != nil {
		v := *res.RouterLedOn
		c.routerLedOn = &v
	}
	c.mu.Unlock()
	return res
}

func readGatewaySecuritySnapshot(ctx context.Context, a *Agent) (
	certs []dc.TLSCertInfo,
	authelia dc.Authelia24hSummary,
	dns dc.SplitDNSSummary,
	cronFailures []dc.CronicleFailure,
	restarted24h map[string]int,
) {
	c := &a.sub.phase2.sec
	now := time.Now()
	c.mu.Lock()
	if !c.fetched.IsZero() && now.Sub(c.fetched) < gatewaySecurityCacheTTL {
		certs = append([]dc.TLSCertInfo(nil), c.certs...)
		authelia = c.authelia
		dns = c.dns
		cronFailures = append([]dc.CronicleFailure(nil), c.cronFailures...)
		restarted24h = c.restarted24h
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()

	site := a.siteConfig()
	gs := site.GatewaySecurity
	certs = dc.ReadCaddyCerts(gs.CaddyCertDir, site.EffectiveCertWarnDays())
	if caddyPath := site.EffectiveCaddyfilePath(); caddyPath != "" && len(certs) > 0 {
		if raw, err := dc.ReadFixedFile(caddyPath, maxCaddyAccessSize); err == nil {
			parsed := dc.ParseCaddyfileAccessRoutesFor(string(raw), gs.AutheliaContainer)
			activeHosts := make([]string, 0, len(parsed))
			for _, r := range parsed {
				if r.Host != "" {
					activeHosts = append(activeHosts, r.Host)
				}
			}
			certs = dc.MarkOrphanedCaddyCerts(certs, activeHosts)
		}
	}
	authelia = dc.ReadAuthelia24hWithDB(ctx, a.life.dockerClient, gs.AutheliaContainer, gs.AutheliaDBPath)

	dnsDomain := gs.SplitDNSDomain
	dnsTarget := gs.SplitDNSTarget
	if liveDom, liveIP, ok := dc.ReadCorefileSplitDNS(gs.CorefilePath); ok {
		dnsDomain = liveDom
		dnsTarget = liveIP
	}
	dns = dc.SplitDNSSummary{
		Configured:    gs.DNSContainer != "" || dnsDomain != "",
		ContainerName: gs.DNSContainer,
		Domain:        dnsDomain,
		TargetIP:      dnsTarget,
	}
	if gs.DNSContainer != "" && a.life.dockerClient != nil {
		if running, health, ok := dc.ReadContainerHealth(ctx, a.life.dockerClient, gs.DNSContainer); ok {
			dns.Running = running
			dns.Health = health
		}
	}

	cronFailures = dc.ReadCronicleFailures(gs.CronicleDataDir, now)

	a.cache.mu.RLock()
	dockers := append([]DockerTelemetry(nil), a.cache.cachedDocker...)
	a.cache.mu.RUnlock()
	restarted24h = dc.ReadRecentContainerRestarts(ctx, a.life.dockerClient, dockers)

	c.mu.Lock()
	c.fetched = now
	c.certs = certs
	c.authelia = authelia
	c.dns = dns
	c.cronFailures = cronFailures
	c.restarted24h = restarted24h
	c.mu.Unlock()
	return
}

type phase2Routes struct{ a *Agent }

func (h phase2Routes) register(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/floorplan/spatial", h.handleFloorplanSpatial)
	mux.HandleFunc("/api/v1/alerts", h.handleAlerts)
	mux.HandleFunc("/api/v1/gateway/security", h.handleGatewaySecurity)
	mux.HandleFunc("/api/v1/hardware/history", h.handleHardwareHistory)
	mux.HandleFunc("/api/v1/network/access", h.handleNetworkAccess)
}

func (h phase2Routes) handleFloorplanSpatial(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, readFloorplanSpatial(r.Context(), h.a))
}

func (h phase2Routes) handleAlerts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	a := h.a
	a.cache.mu.RLock()
	sys := a.cache.cachedSystem
	disks := append([]DiskTelemetry(nil), a.cache.cachedDisks...)
	dockers := append([]DockerTelemetry(nil), a.cache.cachedDocker...)
	a.cache.mu.RUnlock()

	spatial := readFloorplanSpatial(r.Context(), a)
	certs, _, _, cronFailures, restarted24h := readGatewaySecuritySnapshot(r.Context(), a)

	items := buildAttentionAlerts(alertsInput{
		Site:         a.siteConfig(),
		System:       sys,
		Disks:        disks,
		Dockers:      dockers,
		Restarted24h: restarted24h,
		Spatial:      spatial,
		Certs:        certs,
		CronFailures: cronFailures,
		Now:          time.Now(),
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, AttentionAlertsPayload{
		OK:        true,
		UpdatedAt: time.Now().Unix(),
		Items:     items,
	})
}

func (h phase2Routes) handleGatewaySecurity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	a := h.a
	certs, authelia, dns, _, _ := readGatewaySecuritySnapshot(r.Context(), a)

	a.cache.mu.RLock()
	ts := a.cache.tailscale
	a.cache.mu.RUnlock()
	if len(ts.Peers) > 0 {
		ts.Peers = append([]model.TailscalePeerInfo(nil), ts.Peers...)
		dc.ApplyTailscaleSiteHints(&ts, a.siteConfig())
	}
	peers := ts.Peers
	if peers == nil {
		peers = []model.TailscalePeerInfo{}
	}
	if certs == nil {
		certs = []dc.TLSCertInfo{}
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, GatewaySecurityPayload{
		OK:        true,
		UpdatedAt: time.Now().Unix(),
		Certs:     certs,
		Authelia:  authelia,
		DNS:       dns,
		Tailscale: gatewaySecurityTailscale{
			Online:       ts.Online,
			IP:           ts.IP,
			Version:      ts.Version,
			SelfHostName: ts.SelfHostName,
			SelfRelay:    ts.SelfRelay,
			DirectPeers:  ts.DirectPeers,
			RelayPeers:   ts.RelayPeers,
			Peers:        peers,
		},
	})
}

func (h phase2Routes) handleHardwareHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	if h.a != nil && h.a.sub.hwHistory != nil {
		h.a.sub.hwHistory.BindDataDir(h.a.life.cfg.DataDir)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, h.a.sub.hwHistory.Snapshot())
}

// apNodeExcludedSets collects router/AP MACs and IPs to exclude from AP client counters
// without excluding regular wired hosts that happen to be pause-immune in site.InfraMACs.
func apNodeExcludedSets(site *config.SiteConfig, clients []ClientTelemetry) (map[string]bool, map[string]bool) {
	apMACs := make(map[string]bool, len(site.APNodes)*2)
	apIPs := make(map[string]bool, len(site.APNodes)+1)
	if gwIP := strings.TrimSpace(site.GatewayIP); gwIP != "" {
		apIPs[gwIP] = true
	}
	for _, cfgAP := range site.APNodes {
		if m := strings.ToUpper(strings.TrimSpace(cfgAP.MAC)); m != "" {
			apMACs[m] = true
		}
		if ip := strings.TrimSpace(cfgAP.IP); ip != "" {
			apIPs[ip] = true
		}
		if matched := matchAPClient(cfgAP, clients); matched != nil {
			if m := strings.ToUpper(strings.TrimSpace(matched.MAC)); m != "" {
				apMACs[m] = true
			}
			if ip := strings.TrimSpace(matched.IP); ip != "" {
				apIPs[ip] = true
			}
		}
	}
	return apMACs, apIPs
}
