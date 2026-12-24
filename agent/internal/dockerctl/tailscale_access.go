package dockerctl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/model"
)

var defaultDerpRegionNames = map[int]string{
	1:  "纽约",
	2:  "旧金山",
	3:  "新加坡",
	4:  "法兰克福",
	5:  "悉尼",
	6:  "孟买",
	7:  "东京",
	8:  "伦敦",
	9:  "达拉斯",
	10: "西雅图",
	11: "圣保罗",
	12: "芝加哥",
	13: "丹佛",
	14: "阿姆斯特丹",
	15: "约翰内斯堡",
	16: "迈阿密",
	17: "洛杉矶",
	18: "巴黎",
	19: "马德里",
	20: "香港",
	21: "多伦多",
	22: "华沙",
	23: "迪拜",
	24: "檀香山",
	25: "内罗毕",
	26: "纽伦堡",
	27: "阿什本",
	28: "赫尔辛基",
}

var derpRegionCodeNames = map[string]string{
	"nyc": "纽约",
	"sfo": "旧金山",
	"sin": "新加坡",
	"fra": "法兰克福",
	"syd": "悉尼",
	"bom": "孟买",
	"blr": "班加罗尔",
	"tok": "东京",
	"lhr": "伦敦",
	"dfw": "达拉斯",
	"sea": "西雅图",
	"sao": "圣保罗",
	"ord": "芝加哥",
	"den": "丹佛",
	"ams": "阿姆斯特丹",
	"jnb": "约翰内斯堡",
	"mia": "迈阿密",
	"lax": "洛杉矶",
	"par": "巴黎",
	"mad": "马德里",
	"hkg": "香港",
	"tor": "多伦多",
	"waw": "华沙",
	"dbi": "迪拜",
	"hnl": "檀香山",
	"nai": "内罗毕",
	"nue": "纽伦堡",
	"iad": "阿什本",
	"hel": "赫尔辛基",
}

// ParseTailscaleDerpMapJSON decodes `tailscale debug derp-map` output into regionID -> localized display name.
func ParseTailscaleDerpMapJSON(raw []byte) map[string]string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if idx := bytes.IndexByte(trimmed, '{'); idx >= 0 {
		trimmed = trimmed[idx:]
	} else {
		return nil
	}
	var parsed struct {
		Regions map[string]struct {
			RegionID   int    `json:"RegionID"`
			RegionCode string `json:"RegionCode"`
			RegionName string `json:"RegionName"`
		} `json:"Regions"`
	}
	if err := json.Unmarshal(trimmed, &parsed); err != nil || len(parsed.Regions) == 0 {
		return nil
	}
	out := make(map[string]string, len(parsed.Regions))
	for idStr, reg := range parsed.Regions {
		key := strings.TrimSpace(idStr)
		if key == "" && reg.RegionID > 0 {
			key = strconv.Itoa(reg.RegionID)
		}
		if key == "" {
			continue
		}
		code := strings.ToLower(strings.TrimSpace(reg.RegionCode))
		if zh, ok := derpRegionCodeNames[code]; ok {
			out[key] = zh
			continue
		}
		if name := strings.TrimSpace(reg.RegionName); name != "" {
			out[key] = name
		} else if code != "" {
			out[key] = code
		}
	}
	return out
}

// MergeDerpRegionNames merges live derp-map region labels with explicit site overrides (overrides win).
func MergeDerpRegionNames(live, override map[string]string) map[string]string {
	if len(live) == 0 && len(override) == 0 {
		return nil
	}
	out := make(map[string]string, len(live)+len(override))
	for k, v := range live {
		if t := strings.TrimSpace(v); t != "" {
			out[strings.TrimSpace(k)] = t
		}
	}
	for k, v := range override {
		if t := strings.TrimSpace(v); t != "" {
			out[strings.TrimSpace(k)] = t
		}
	}
	return out
}

// ReadTailscaleDerpMap queries `tailscale debug derp-map` inside container for live DERP region names.
func ReadTailscaleDerpMap(ctx context.Context, client *http.Client, container string) map[string]string {
	raw, ok := execDockerCommand(ctx, client, container, []string{"tailscale", "debug", "derp-map"}, 4*time.Second, 128<<10)
	if !ok {
		return nil
	}
	return ParseTailscaleDerpMapJSON(raw)
}

// TailscaleLockStatus holds live Tailnet Lock status parsed from `tailscale lock status --json`.
type TailscaleLockStatus struct {
	Known         bool
	Enabled       bool
	NodeKeySigned bool
	TrustedKeys   int
	FilteredPeers int
}

// ParseTailscaleLockStatusJSON decodes `tailscale lock status --json` output.
func ParseTailscaleLockStatusJSON(raw []byte) (TailscaleLockStatus, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return TailscaleLockStatus{}, false
	}
	if idx := bytes.IndexByte(trimmed, '{'); idx >= 0 {
		trimmed = trimmed[idx:]
	} else {
		return TailscaleLockStatus{}, false
	}
	var parsed struct {
		Enabled       bool              `json:"Enabled"`
		NodeKeySigned bool              `json:"NodeKeySigned"`
		TrustedKeys   []json.RawMessage `json:"TrustedKeys"`
		FilteredPeers []json.RawMessage `json:"FilteredPeers"`
	}
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return TailscaleLockStatus{}, false
	}
	return TailscaleLockStatus{
		Known:         true,
		Enabled:       parsed.Enabled,
		NodeKeySigned: parsed.NodeKeySigned,
		TrustedKeys:   len(parsed.TrustedKeys),
		FilteredPeers: len(parsed.FilteredPeers),
	}, true
}

// ReadTailscaleLockStatus runs `tailscale lock status --json` inside container.
func ReadTailscaleLockStatus(ctx context.Context, client *http.Client, container string) TailscaleLockStatus {
	raw, ok := execDockerCommand(ctx, client, container, []string{"tailscale", "lock", "status", "--json"}, 4*time.Second, 128<<10)
	if !ok {
		return TailscaleLockStatus{}
	}
	st, parsedOK := ParseTailscaleLockStatusJSON(raw)
	if !parsedOK {
		return TailscaleLockStatus{}
	}
	return st
}

// ParseTailscaleSubnetPrefsJSON checks `tailscale debug prefs` for advertised subnet routes.
func ParseTailscaleSubnetPrefsJSON(raw []byte) (subnetRouting bool, ok bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return false, false
	}
	if idx := bytes.IndexByte(trimmed, '{'); idx >= 0 {
		trimmed = trimmed[idx:]
	} else {
		return false, false
	}
	var parsed struct {
		AdvertiseRoutes []string `json:"AdvertiseRoutes"`
		RouteAll        bool     `json:"RouteAll"`
	}
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return false, false
	}
	for _, r := range parsed.AdvertiseRoutes {
		if strings.TrimSpace(r) != "" {
			return true, true
		}
	}
	return false, true
}

// ReadTailscaleSubnetRouting queries `tailscale debug prefs` inside container for live AdvertiseRoutes state.
func ReadTailscaleSubnetRouting(ctx context.Context, client *http.Client, container string) (bool, bool) {
	raw, ok := execDockerCommand(ctx, client, container, []string{"tailscale", "debug", "prefs"}, 4*time.Second, 64<<10)
	if !ok {
		return false, false
	}
	return ParseTailscaleSubnetPrefsJSON(raw)
}

func resolveDerpRegionName(id int, customNames map[string]string) string {
	if customNames != nil {
		if name := strings.TrimSpace(customNames[strconv.Itoa(id)]); name != "" {
			return name
		}
	}
	if name, ok := defaultDerpRegionNames[id]; ok {
		return name
	}
	if id >= 900 {
		return fmt.Sprintf("自建 DERP #%d", id)
	}
	return fmt.Sprintf("DERP #%d", id)
}

// MaskPublicEndpoint masks the lower octets/hextets of a public ip:port endpoint for UI display.
func MaskPublicEndpoint(endpoint string) string {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return ""
	}
	host, port, err := net.SplitHostPort(endpoint)
	hasPort := err == nil
	if !hasPort {
		host = endpoint
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	if ip == nil {
		return ""
	}
	var masked string
	if v4 := ip.To4(); v4 != nil {
		masked = fmt.Sprintf("%d.%d.*.*", v4[0], v4[1])
		if hasPort {
			return masked + ":" + port
		}
		return masked
	}
	parts := strings.Split(ip.String(), ":")
	if len(parts) >= 2 {
		masked = parts[0] + ":" + parts[1] + "::*"
	} else {
		masked = "*::*"
	}
	if hasPort {
		return "[" + masked + "]:" + port
	}
	return masked
}

// ParseTailscaleNetcheckJSON parses `tailscale netcheck --format=json` output.
// Handles Go time.Duration nanosecond latencies (live Tailscale) as well as millisecond values.
func ParseTailscaleNetcheckJSON(raw []byte, regionNames map[string]string, now time.Time) (model.TailscaleNetcheck, bool) {
	empty := model.TailscaleNetcheck{
		Available: false,
		NATType:   "unknown",
		Regions:   []model.DerpRegionLatency{},
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return empty, false
	}
	if idx := bytes.IndexByte(trimmed, '{'); idx >= 0 {
		trimmed = trimmed[idx:]
	} else {
		return empty, false
	}

	var parsed struct {
		UDP                   bool               `json:"UDP"`
		IPv4                  bool               `json:"IPv4"`
		IPv6                  bool               `json:"IPv6"`
		MappingVariesByDestIP *bool              `json:"MappingVariesByDestIP"`
		PreferredDERP         int                `json:"PreferredDERP"`
		GlobalV4              string             `json:"GlobalV4"`
		GlobalV6              string             `json:"GlobalV6"`
		RegionLatency         map[string]float64 `json:"RegionLatency"`
	}
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return empty, false
	}

	natType := "unknown"
	if parsed.MappingVariesByDestIP != nil {
		if *parsed.MappingVariesByDestIP {
			natType = "symmetric"
		} else {
			natType = "cone"
		}
	}

	regions := make([]model.DerpRegionLatency, 0, len(parsed.RegionLatency))
	var prefLat *float64
	for idStr, rawLat := range parsed.RegionLatency {
		id, err := strconv.Atoi(strings.TrimSpace(idStr))
		if err != nil || id <= 0 || rawLat <= 0 || math.IsNaN(rawLat) || math.IsInf(rawLat, 0) {
			continue
		}
		ms := rawLat
		if rawLat >= 10000 {
			ms = rawLat / 1e6
		}
		ms = math.Round(ms*10) / 10
		pref := id == parsed.PreferredDERP
		if pref {
			v := ms
			prefLat = &v
		}
		regions = append(regions, model.DerpRegionLatency{
			ID:        id,
			Name:      resolveDerpRegionName(id, regionNames),
			LatencyMs: ms,
			Preferred: pref,
			Custom:    id >= 900,
		})
	}
	sort.Slice(regions, func(i, j int) bool {
		if regions[i].LatencyMs != regions[j].LatencyMs {
			return regions[i].LatencyMs < regions[j].LatencyMs
		}
		return regions[i].ID < regions[j].ID
	})

	pub := strings.TrimSpace(parsed.GlobalV4)
	if pub == "" {
		pub = strings.TrimSpace(parsed.GlobalV6)
	}
	prefName := ""
	if parsed.PreferredDERP > 0 {
		prefName = resolveDerpRegionName(parsed.PreferredDERP, regionNames)
	}
	return model.TailscaleNetcheck{
		Available:             true,
		UDP:                   parsed.UDP,
		IPv4:                  parsed.IPv4,
		IPv6:                  parsed.IPv6,
		MappingVariesByDestIP: parsed.MappingVariesByDestIP,
		NATType:               natType,
		PreferredDERP:         parsed.PreferredDERP,
		PreferredDERPName:     prefName,
		PreferredLatencyMs:    prefLat,
		PublicEndpointMasked:  MaskPublicEndpoint(pub),
		PublicEndpoint:        pub,
		Regions:               regions,
		UpdatedAt:             now.Unix(),
	}, true
}

// ReadTailscaleNetcheck runs `tailscale netcheck --format=json` inside container with a 6s budget,
// enriching region names from live `tailscale debug derp-map` merged with optional site overrides.
func ReadTailscaleNetcheck(ctx context.Context, client *http.Client, container string, regionNames map[string]string) model.TailscaleNetcheck {
	empty := model.TailscaleNetcheck{
		Available: false,
		NATType:   "unknown",
		Regions:   []model.DerpRegionLatency{},
	}
	raw, ok := execDockerCommand(ctx, client, container, []string{"tailscale", "netcheck", "--format=json"}, 6*time.Second, 128<<10)
	if !ok {
		return empty
	}
	liveDerp := ReadTailscaleDerpMap(ctx, client, container)
	mergedNames := MergeDerpRegionNames(liveDerp, regionNames)
	nc, parsedOK := ParseTailscaleNetcheckJSON(raw, mergedNames, time.Now())
	if !parsedOK {
		return empty
	}
	return nc
}

func inferServeLabel(proto string, port int, target string) string {
	low := strings.ToLower(strings.TrimSpace(target))
	if proto == "tcp" && (port == 22 || port%100 == 22 || strings.HasSuffix(low, ":22") || strings.HasSuffix(low, ":8022")) {
		return "远程 SSH"
	}
	return ""
}

// ParseTailscaleServeJSON decodes `tailscale serve status --json` output into serve tunnel entries.
func ParseTailscaleServeJSON(raw []byte) ([]model.TailscaleServeEntry, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return []model.TailscaleServeEntry{}, true
	}
	if idx := bytes.IndexByte(trimmed, '{'); idx >= 0 {
		trimmed = trimmed[idx:]
	} else {
		return nil, false
	}
	var parsed struct {
		TCP map[string]struct {
			TCPForward string `json:"TCPForward"`
			HTTPS      bool   `json:"HTTPS"`
		} `json:"TCP"`
		Web map[string]struct {
			Handlers map[string]struct {
				Proxy string `json:"Proxy"`
			} `json:"Handlers"`
		} `json:"Web"`
		AllowFunnel map[string]bool `json:"AllowFunnel"`
	}
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return nil, false
	}
	funnelPort := func(port int, hostPort string) bool {
		if parsed.AllowFunnel[hostPort] {
			return true
		}
		suffix := ":" + strconv.Itoa(port)
		for k, enabled := range parsed.AllowFunnel {
			if enabled && (k == strconv.Itoa(port) || strings.HasSuffix(k, suffix)) {
				return true
			}
		}
		return false
	}

	out := make([]model.TailscaleServeEntry, 0, len(parsed.TCP)+len(parsed.Web))
	for portStr, entry := range parsed.TCP {
		port, err := strconv.Atoi(strings.TrimSpace(portStr))
		if err != nil || port <= 0 || port > 65535 {
			continue
		}
		target := strings.TrimSpace(entry.TCPForward)
		if target == "" {
			continue
		}
		out = append(out, model.TailscaleServeEntry{
			Proto:       "tcp",
			ListenPort:  port,
			Target:      target,
			TailnetOnly: !funnelPort(port, portStr),
			Label:       inferServeLabel("tcp", port, target),
		})
	}
	for hostPort, web := range parsed.Web {
		port := 443
		proto := "https"
		if _, pStr, err := net.SplitHostPort(hostPort); err == nil {
			if p, perr := strconv.Atoi(pStr); perr == nil && p > 0 && p <= 65535 {
				port = p
			}
		}
		if port == 80 {
			proto = "http"
		}
		for _, h := range web.Handlers {
			target := strings.TrimSpace(h.Proxy)
			if target == "" {
				continue
			}
			out = append(out, model.TailscaleServeEntry{
				Proto:       proto,
				ListenPort:  port,
				Target:      target,
				TailnetOnly: !funnelPort(port, hostPort),
				Label:       inferServeLabel(proto, port, target),
			})
		}
	}
	sortServeEntries(out)
	return out, true
}

var (
	reServeSource = regexp.MustCompile(`(?i)\|--\s+(tcp|https|http)://[^:\s]+:(\d+)`)
	reServeTarget = regexp.MustCompile(`(?i)\|--\>\s+(?:tcp|https|http)://(\S+)`)
)

// ParseTailscaleServeText parses human-readable `tailscale serve status` output as a fallback.
func ParseTailscaleServeText(raw []byte) []model.TailscaleServeEntry {
	out := make([]model.TailscaleServeEntry, 0)
	var curProto string
	var curPort int
	curTailnetOnly := true
	seen := make(map[string]bool)

	for _, line := range strings.Split(string(raw), "\n") {
		s := strings.TrimSpace(line)
		if m := reServeSource.FindStringSubmatch(s); len(m) == 3 {
			if p, err := strconv.Atoi(m[2]); err == nil && p > 0 && p <= 65535 {
				curProto = strings.ToLower(m[1])
				curPort = p
				low := strings.ToLower(s)
				curTailnetOnly = !strings.Contains(low, "funnel on")
			}
			continue
		}
		if m := reServeTarget.FindStringSubmatch(s); len(m) == 2 && curPort > 0 && curProto != "" {
			target := strings.TrimSpace(m[1])
			key := fmt.Sprintf("%s|%d|%s", curProto, curPort, target)
			if !seen[key] {
				seen[key] = true
				out = append(out, model.TailscaleServeEntry{
					Proto:       curProto,
					ListenPort:  curPort,
					Target:      target,
					TailnetOnly: curTailnetOnly,
					Label:       inferServeLabel(curProto, curPort, target),
				})
			}
			curProto = ""
			curPort = 0
		}
	}
	sortServeEntries(out)
	return out
}

func sortServeEntries(out []model.TailscaleServeEntry) {
	sort.Slice(out, func(i, j int) bool {
		if out[i].Proto != out[j].Proto {
			return out[i].Proto < out[j].Proto
		}
		if out[i].ListenPort != out[j].ListenPort {
			return out[i].ListenPort < out[j].ListenPort
		}
		return out[i].Target < out[j].Target
	})
}

// ReadTailscaleServeChecked queries `tailscale serve status --json` (falling back to text status),
// reporting whether the probe succeeded so callers can retain last-good cache on transient failures.
func ReadTailscaleServeChecked(ctx context.Context, client *http.Client, container string) ([]model.TailscaleServeEntry, bool) {
	if raw, ok := execDockerCommand(ctx, client, container, []string{"tailscale", "serve", "status", "--json"}, 4*time.Second, 64<<10); ok {
		if entries, parsedOK := ParseTailscaleServeJSON(raw); parsedOK {
			return entries, true
		}
	}
	if raw, ok := execDockerCommand(ctx, client, container, []string{"tailscale", "serve", "status"}, 4*time.Second, 64<<10); ok {
		return ParseTailscaleServeText(raw), true
	}
	return []model.TailscaleServeEntry{}, false
}

// ReadTailscaleServe queries `tailscale serve status --json` (falling back to text status).
func ReadTailscaleServe(ctx context.Context, client *http.Client, container string) []model.TailscaleServeEntry {
	entries, _ := ReadTailscaleServeChecked(ctx, client, container)
	return entries
}
