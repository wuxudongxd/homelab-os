package miwifi

import (
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"homelab-agent/internal/config"
	"homelab-agent/internal/insights"
	"homelab-agent/internal/model"
)

var (
	reMiIODID   = regexp.MustCompile(`(?i)(?:^|[_-])miio(\d{5,})(?:$|[_-])`)
	cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")
)

// BuildGatewayRouterTelemetry projects a MiWiFi Snapshot into the canonical telemetry struct.
// Missing hardware metrics (such as temperature when the router reports 0) stay nil, never fabricated.
func BuildGatewayRouterTelemetry(snap Snapshot, site *config.SiteConfig, hostUplinkSpeedMbps int) *model.GatewayRouterTelemetry {
	if site == nil || !site.MiWiFi.Enabled {
		return nil
	}
	authState := string(snap.Health.AuthState)
	if authState == "" {
		authState = string(AuthUnconfigured)
	}
	authenticated := snap.Health.AuthState == AuthOK
	out := &model.GatewayRouterTelemetry{
		Provider:      "miwifi",
		Model:         firstNonEmpty(site.MiWiFi.RouterModel, initDisplayName(snap.Init), statusDisplayName(snap.Status), initHardware(snap.Init)),
		Hardware:      firstNonEmpty(initHardware(snap.Init), statusPlatform(snap.Status), topoHardware(snap.Topo)),
		ROMVersion:    firstNonEmpty(initROMVersion(snap.Init), statusVersion(snap.Status)),
		Name:          firstNonEmpty(snap.RouterName, topoName(snap.Topo), initRouterName(snap.Init), site.MiWiFi.RouterName),
		Locale:        firstNonEmpty(snap.Locale, topoLocale(snap.Topo)),
		IP:            firstNonEmpty(snap.LANIP, topoIP(snap.Topo), baseURLHost(site.MiWiFi.BaseURL), site.GatewayIP),
		MAC:           firstNonEmpty(snap.LANMAC, statusHardwareMAC(snap.Status)),
		Online:        snap.Health.Reachable || (authenticated && snap.Status != nil),
		Authenticated: authenticated,
		AuthState:     authState,
		Degraded:      !authenticated,
		LastError:     snap.Health.LastError,
		MLOSupport:    snap.MLOSupport,
		MLOEnabled:    snap.MLOEnabled,
		PortForwards:  len(snap.PortForwards),
	}
	if snap.DMZKnown {
		v := snap.DMZEnabled
		out.DMZEnabled = &v
	}
	if snap.UPnP.Known {
		v := snap.UPnP.Enabled
		out.UPnPEnabled = &v
	}
	if snap.QoS.Known {
		v := snap.QoS.Enabled
		out.QoSEnabled = &v
	}

	applyStatusTelemetry(out, snap)
	applyWANTelemetry(out, snap.WAN)
	applyClientCounts(out, snap)
	applyGuestWifiTelemetry(out, snap.Radios)
	out.Ports = buildRouterPorts(snap.Ports, snap.WAN, site, hostUplinkSpeedMbps)
	return out
}

func applyGuestWifiTelemetry(out *model.GatewayRouterTelemetry, radios []RouterRadio) {
	for _, r := range radios {
		if !r.IsGuest {
			continue
		}
		en := r.Enabled
		out.GuestWifiEnabled = &en
		if r.SSID != "" {
			out.GuestWifiSsid = r.SSID
		}
		return
	}
}

func applyStatusTelemetry(out *model.GatewayRouterTelemetry, snap Snapshot) {
	st := snap.Status
	if st == nil {
		return
	}
	if st.UptimeSec > 0 {
		v := st.UptimeSec
		out.UptimeSec = &v
	}
	out.CPUCores = st.CPUCore
	out.CPUHz = st.CPUHz
	if st.CPULoadRatio != nil {
		pct := clampPct(round1(*st.CPULoadRatio * 100))
		out.CPULoadPct = &pct
	}
	if st.MemUsageRatio != nil {
		pct := clampPct(round1(*st.MemUsageRatio * 100))
		out.MemUsedPct = &pct
	}
	out.MemTotalMB = st.MemTotalMB
	if st.TempC != nil && *st.TempC > 0 {
		v := round1(*st.TempC)
		out.TempC = &v
	}
	out.OnlineClients = st.OnlineCount
	out.TotalClients = st.TotalCount
	if st.WANDownBytesSec >= 0 {
		mbps := round3(float64(st.WANDownBytesSec) * 8.0 / 1e6)
		out.WANDownMbps = &mbps
	}
	if st.WANUpBytesSec >= 0 {
		mbps := round3(float64(st.WANUpBytesSec) * 8.0 / 1e6)
		out.WANUpMbps = &mbps
	}
	if st.WANDownTotal > 0 {
		v := st.WANDownTotal
		out.WANDownTotalB = &v
	}
	if st.WANUpTotal > 0 {
		v := st.WANUpTotal
		out.WANUpTotalB = &v
	}
}

func applyWANTelemetry(out *model.GatewayRouterTelemetry, wan *RouterWAN) {
	if wan == nil {
		return
	}
	out.WANMAC = wan.MAC
	out.WANProto = wan.Proto
	out.WANIP = wan.IPv4
	out.WANGateway = wan.Gateway
	out.WANIPv6 = wan.IPv6Prefix
	out.IPv6Enabled = wan.IPv6Enabled
	if priv, ok := isPrivateOrCGNATIPv4(wan.IPv4); ok {
		out.WanIsPrivate = &priv
	}
	if wan.UptimeSec > 0 {
		v := wan.UptimeSec
		out.WANUptimeSec = &v
	}
}

func applyClientCounts(out *model.GatewayRouterTelemetry, snap Snapshot) {
	if len(snap.Clients) > 0 {
		var online, wifi, wired int
		for _, cl := range snap.Clients {
			if !cl.Online {
				continue
			}
			online++
			if cl.Band == "wired" {
				wired++
			} else {
				wifi++
			}
		}
		if out.OnlineClients == 0 {
			out.OnlineClients = online
		}
		if out.TotalClients == 0 {
			out.TotalClients = len(snap.Clients)
		}
		out.WiFiClients = wifi
		out.WiredClients = wired
		return
	}
	if snap.NewStatus != nil {
		out.WiFiClients = snap.NewStatus.Clients2G + snap.NewStatus.Clients5G
		if out.OnlineClients == 0 {
			out.OnlineClients = snap.NewStatus.OnlineCount
		}
	}
}

func buildRouterPorts(ports []RouterPort, wan *RouterWAN, site *config.SiteConfig, hostUplinkSpeedMbps int) []model.GatewayRouterPort {
	if len(ports) == 0 {
		return nil
	}
	activeLANs := 0
	for _, p := range ports {
		if p.Role == "lan" && p.LinkUp {
			activeLANs++
		}
	}
	hostPeer := ""
	if site != nil {
		hostPeer = strings.TrimSpace(site.HostName)
		if hostPeer == "" {
			hostPeer = site.GatewayDeviceLabel()
		}
	}
	hostPeerAssigned := false
	out := make([]model.GatewayRouterPort, 0, len(ports))
	for _, p := range ports {
		gp := model.GatewayRouterPort{
			Index:        p.Index,
			Label:        p.Label,
			Role:         p.Role,
			MaxSpeedMbps: p.MaxSpeedMbps,
			LinkUp:       p.LinkUp,
		}
		if p.Role == "wan" && p.LinkUp && wan != nil && wan.Gateway != "" {
			gp.PeerName = "WAN"
		}
		if p.Role == "lan" && p.LinkUp && !hostPeerAssigned {
			matchBySpeed := hostUplinkSpeedMbps >= 2500 && p.MaxSpeedMbps >= 2500
			soleActiveLAN := activeLANs == 1
			if matchBySpeed || soleActiveLAN {
				hostPeerAssigned = true
				gp.PeerName = hostPeer
				if hostUplinkSpeedMbps > 0 {
					spd := hostUplinkSpeedMbps
					gp.SpeedMbps = &spd
				}
			}
		}
		out = append(out, gp)
	}
	return out
}

// BuildClientTelemetries converts MiWiFi clients into model.ClientTelemetry entries.
// Wi-Fi RSSI, SNR, and PHY link speed are left at zero (omitted in JSON) because MiWiFi HTTP APIs do not expose them.
func BuildClientTelemetries(snap Snapshot, site *config.SiteConfig, haLabels map[string]insights.HADeviceLabel) []model.ClientTelemetry {
	if len(snap.Clients) == 0 {
		return nil
	}
	ssid24, ssid5 := radioSSIDs(snap)
	uplinkNode := "router"
	lanIface := "eth0"
	if site != nil {
		if ap, ok := site.PrimaryAP(); ok && ap.ID != "" {
			uplinkNode = ap.ID
		}
		lanIface = site.LANInterfaceName()
	}
	haIdx := buildHAModelIndex(haLabels)
	out := make([]model.ClientTelemetry, 0, len(snap.Clients))
	for _, cl := range snap.Clients {
		if cl.MAC == "" {
			continue
		}
		hostname := firstNonEmpty(cl.Name, cl.OriginName, cl.IP, cl.MAC)
		iface := cl.Iface
		if cl.Online && iface == "" {
			switch cl.Band {
			case "wired":
				iface = lanIface
			case "2.4g":
				iface = "wl1"
			case "5g":
				iface = "wl0"
			case "iot":
				iface = "wl14"
			}
		}
		ssid := resolveClientSSID(cl.Band, ssid24, ssid5)
		uptimeSec := maxInt64(cl.UptimeSec, 0)
		if uptimeSec == 0 && snap.Status != nil && snap.Status.DevOnlineSec != nil {
			if s := snap.Status.DevOnlineSec[cl.MAC]; s > 0 {
				uptimeSec = s
			}
		}
		ct := model.ClientTelemetry{
			MAC:             cl.MAC,
			IP:              cl.IP,
			Hostname:        hostname,
			FixedIP:         cl.FixedIP,
			Online:          cl.Online,
			Interface:       iface,
			Band:            cl.Band,
			SSID:            ssid,
			UplinkNode:      uplinkNode,
			RxMbps:          round4(float64(maxInt64(cl.DownBytesSec, 0)) * 8.0 / 1e6),
			TxMbps:          round4(float64(maxInt64(cl.UpBytesSec, 0)) * 8.0 / 1e6),
			UptimeSec:       uptimeSec,
			InternetPaused:  !cl.WANAllowed,
			FamilyProtected: cl.FamilyProtected,
		}
		if cl.HasCumulative {
			ct.TotalRxGB = round2(float64(cl.TotalDownBytes) / (1024 * 1024 * 1024))
			ct.TotalTxGB = round2(float64(cl.TotalUpBytes) / (1024 * 1024 * 1024))
		}
		if label, ok := haIdx.match(cl.Name, cl.OriginName); ok {
			ct.HAName = label.Name
			ct.HARoom = label.Room
		}
		out = append(out, ct)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		if out[i].FixedIP != out[j].FixedIP {
			return out[i].FixedIP
		}
		return out[i].IP < out[j].IP
	})
	return out
}

// BuildRadioTelemetries converts MiWiFi radios into model.RadioTelemetry entries.
// Unmeasured metrics (dBm TxPower, max rate, neighbor scan counts) stay 0 with ScanAvailable=false.
func BuildRadioTelemetries(snap Snapshot) []model.RadioTelemetry {
	if len(snap.Radios) == 0 {
		return nil
	}
	scanAvail := false
	out := make([]model.RadioTelemetry, 0, len(snap.Radios))
	for _, r := range snap.Radios {
		if r.IsGuest || (!r.Enabled && r.Channel == 0 && r.SSID == "") {
			continue
		}
		rt := model.RadioTelemetry{
			Iface:         r.Iface,
			SSID:          r.SSID,
			Band:          r.Band,
			Channel:       r.Channel,
			FreqGHz:       channelToFreqGHz(r.Channel),
			WidthMHz:      r.WidthMHz,
			TxPowerMode:   r.TxPowerMode,
			ClientsCount:  r.ClientsCount,
			ScanAvailable: &scanAvail,
		}
		if r.NoiseFloorDbm != nil && *r.NoiseFloorDbm < 0 {
			rt.NoiseFloorDbm = *r.NoiseFloorDbm
		}
		out = append(out, rt)
	}
	return out
}

type haModelIndex struct {
	byDID          map[string]insights.HADeviceLabel
	uniqueByModel  map[string]insights.HADeviceLabel
	ambiguousModel map[string]bool
}

func buildHAModelIndex(haLabels map[string]insights.HADeviceLabel) haModelIndex {
	idx := haModelIndex{
		byDID:          haLabels,
		uniqueByModel:  make(map[string]insights.HADeviceLabel),
		ambiguousModel: make(map[string]bool),
	}
	seenDID := make(map[string]bool)
	for did, lbl := range haLabels {
		canon := strings.ReplaceAll(did, "_", ".")
		if seenDID[canon] {
			continue
		}
		seenDID[canon] = true
		normModel := normalizeModelToken(lbl.Model)
		if normModel == "" {
			continue
		}
		if idx.ambiguousModel[normModel] {
			continue
		}
		if existing, exists := idx.uniqueByModel[normModel]; exists && (existing.Name != lbl.Name || existing.Room != lbl.Room) {
			delete(idx.uniqueByModel, normModel)
			idx.ambiguousModel[normModel] = true
			continue
		}
		idx.uniqueByModel[normModel] = lbl
	}
	return idx
}

func (idx haModelIndex) match(name, originName string) (insights.HADeviceLabel, bool) {
	if len(idx.byDID) == 0 {
		return insights.HADeviceLabel{}, false
	}
	for _, candidate := range []string{originName, name} {
		if candidate == "" {
			continue
		}
		if m := reMiIODID.FindStringSubmatch(candidate); len(m) == 2 {
			if lbl, ok := idx.byDID[m[1]]; ok {
				return lbl, true
			}
		}
	}
	for _, candidate := range []string{originName, name} {
		norm := normalizeModelToken(candidate)
		if norm == "" {
			continue
		}
		if lbl, ok := idx.uniqueByModel[norm]; ok {
			return lbl, true
		}
		for _, suffix := range []string{" miio", " mibt", " miap"} {
			if base, _, found := strings.Cut(norm, suffix); found {
				if lbl, ok := idx.uniqueByModel[strings.TrimSpace(base)]; ok {
					return lbl, true
				}
			}
		}
	}
	return insights.HADeviceLabel{}, false
}

func normalizeModelToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	replacer := strings.NewReplacer(".", " ", "-", " ", "_", " ")
	return strings.Join(strings.Fields(replacer.Replace(s)), " ")
}

func radioSSIDs(snap Snapshot) (ssid24, ssid5 string) {
	for _, r := range snap.Radios {
		if r.IsGuest || r.SSID == "" {
			continue
		}
		if strings.Contains(r.Band, "5") {
			ssid5 = r.SSID
		} else if strings.Contains(r.Band, "2.4") {
			ssid24 = r.SSID
		}
	}
	if snap.NewStatus != nil {
		if ssid24 == "" {
			ssid24 = snap.NewStatus.SSID2G
		}
		if ssid5 == "" {
			ssid5 = snap.NewStatus.SSID5G
		}
	}
	return ssid24, ssid5
}

func resolveClientSSID(band, ssid24, ssid5 string) string {
	switch band {
	case "wired":
		return "有线直连 (ETH)"
	case "5g":
		if ssid5 != "" {
			return ssid5
		}
		return "WLAN 5G"
	case "2.4g":
		if ssid24 != "" {
			return ssid24
		}
		return "WLAN 2.4G"
	case "iot":
		return "IoT WLAN"
	default:
		return ""
	}
}

func channelToFreqGHz(ch int) string {
	switch {
	case ch == 14:
		return "2.484 GHz"
	case ch >= 1 && ch <= 13:
		return fmt.Sprintf("%.3f GHz", float64(2407+ch*5)/1000.0)
	case ch >= 36:
		return fmt.Sprintf("%.3f GHz", float64(5000+ch*5)/1000.0)
	default:
		return ""
	}
}

func baseURLHost(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func initDisplayName(i *InitInfo) string {
	if i == nil {
		return ""
	}
	return i.DisplayName
}

func initHardware(i *InitInfo) string {
	if i == nil {
		return ""
	}
	return i.Hardware
}

func initROMVersion(i *InitInfo) string {
	if i == nil {
		return ""
	}
	return i.ROMVersion
}

func initRouterName(i *InitInfo) string {
	if i == nil {
		return ""
	}
	return i.RouterName
}

func statusDisplayName(s *RouterStatus) string {
	if s == nil {
		return ""
	}
	return s.DisplayName
}

func statusPlatform(s *RouterStatus) string {
	if s == nil {
		return ""
	}
	return s.Platform
}

func statusVersion(s *RouterStatus) string {
	if s == nil {
		return ""
	}
	return s.Version
}

func statusHardwareMAC(s *RouterStatus) string {
	if s == nil {
		return ""
	}
	return s.HardwareMAC
}

func topoHardware(t *TopoInfo) string {
	if t == nil {
		return ""
	}
	return t.Hardware
}

func topoName(t *TopoInfo) string {
	if t == nil {
		return ""
	}
	return t.Name
}

func topoLocale(t *TopoInfo) string {
	if t == nil {
		return ""
	}
	return t.Locale
}

func topoIP(t *TopoInfo) string {
	if t == nil {
		return ""
	}
	return t.IP
}

func clampPct(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

func isPrivateOrCGNATIPv4(ipStr string) (bool, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil || !addr.Is4() {
		return false, false
	}
	return addr.IsPrivate() || cgnatPrefix.Contains(addr) || addr.IsLoopback() || addr.IsLinkLocalUnicast(), true
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
