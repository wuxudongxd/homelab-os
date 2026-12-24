package miwifi

import (
	"context"
	"net/url"
	"sort"
	"strings"

	"homelab-agent/internal/sysx"
)

// FetchInitInfo queries the public unauthenticated /api/xqsystem/init_info endpoint.
func (c *HTTPClient) FetchInitInfo(ctx context.Context) (*InitInfo, error) {
	var raw struct {
		Hardware       string    `json:"hardware"`
		Model          string    `json:"model"`
		DisplayName    string    `json:"displayName"`
		RouterName     string    `json:"routername"`
		ROMVersion     string    `json:"romversion"`
		RouterID       string    `json:"routerId"`
		MiIODID        string    `json:"miioDid"`
		NewEncryptMode FlexInt64 `json:"newEncryptMode"`
		Support160M    FlexInt64 `json:"support160M"`
		IPv6           FlexInt64 `json:"ipv6"`
		IsSupportMesh  FlexInt64 `json:"isSupportMesh"`
		ChildRouter    FlexInt64 `json:"child_router"`
	}
	if err := c.doPublicGet(ctx, "xqsystem/init_info", &raw); err != nil {
		c.recordUnreachable("init_info_failed")
		return nil, err
	}
	info := &InitInfo{
		Hardware:       strings.TrimSpace(raw.Hardware),
		Model:          strings.TrimSpace(raw.Model),
		DisplayName:    strings.TrimSpace(raw.DisplayName),
		RouterName:     strings.TrimSpace(raw.RouterName),
		ROMVersion:     strings.TrimSpace(raw.ROMVersion),
		RouterID:       strings.TrimSpace(raw.RouterID),
		MiIODID:        strings.TrimSpace(raw.MiIODID),
		NewEncryptMode: int(raw.NewEncryptMode),
		Support160M:    raw.Support160M == 1,
		IPv6Supported:  raw.IPv6 == 1,
		IsSupportMesh:  raw.IsSupportMesh == 1,
		ChildRouter:    raw.ChildRouter == 1,
	}
	c.mu.Lock()
	c.encryptKnown = true
	c.encryptMode = info.NewEncryptMode
	c.health.Reachable = true
	c.health.RouterModel = info.DisplayName
	c.health.Hardware = info.Hardware
	c.health.ROMVersion = info.ROMVersion
	c.health.RouterName = info.RouterName
	c.health.RouterID = info.RouterID
	c.mu.Unlock()
	return info, nil
}

// FetchStatus queries /api/misystem/status for WAN rates/totals and router CPU/memory/uptime.
func (c *HTTPClient) FetchStatus(ctx context.Context) (*RouterStatus, error) {
	var raw struct {
		CPU struct {
			Core FlexInt64    `json:"core"`
			Hz   string       `json:"hz"`
			Load *FlexFloat64 `json:"load"`
		} `json:"cpu"`
		Mem struct {
			Usage *FlexFloat64 `json:"usage"`
			Total string       `json:"total"`
			Hz    string       `json:"hz"`
			Type  string       `json:"type"`
		} `json:"mem"`
		Temperature FlexFloat64 `json:"temperature"`
		UpTime      FlexFloat64 `json:"upTime"`
		Count       struct {
			Online FlexInt64 `json:"online"`
			All    FlexInt64 `json:"all"`
		} `json:"count"`
		Hardware struct {
			MAC         string `json:"mac"`
			Platform    string `json:"platform"`
			Version     string `json:"version"`
			Channel     string `json:"channel"`
			DisplayName string `json:"displayName"`
		} `json:"hardware"`
		WAN struct {
			DownSpeed    FlexInt64  `json:"downspeed"`
			UpSpeed      FlexInt64  `json:"upspeed"`
			Download     FlexUint64 `json:"download"`
			Upload       FlexUint64 `json:"upload"`
			MaxDownSpeed FlexInt64  `json:"maxdownloadspeed"`
			MaxUpSpeed   FlexInt64  `json:"maxuploadspeed"`
		} `json:"wan"`
		Dev []struct {
			MAC    string    `json:"mac"`
			Online FlexInt64 `json:"online"`
		} `json:"dev"`
	}
	if err := c.doAuthGet(ctx, "misystem/status", nil, &raw); err != nil {
		return nil, err
	}
	st := &RouterStatus{
		SampledAt:        c.nowFunc(),
		CPUCore:          int(raw.CPU.Core),
		CPUHz:            strings.TrimSpace(raw.CPU.Hz),
		MemTotalMB:       parseMemTotalMB(raw.Mem.Total),
		MemType:          strings.TrimSpace(raw.Mem.Type),
		MemHz:            strings.TrimSpace(raw.Mem.Hz),
		UptimeSec:        int64(raw.UpTime),
		OnlineCount:      int(raw.Count.Online),
		TotalCount:       int(raw.Count.All),
		HardwareMAC:      strings.ToUpper(strings.TrimSpace(raw.Hardware.MAC)),
		Platform:         strings.TrimSpace(raw.Hardware.Platform),
		Version:          strings.TrimSpace(raw.Hardware.Version),
		Channel:          strings.TrimSpace(raw.Hardware.Channel),
		DisplayName:      strings.TrimSpace(raw.Hardware.DisplayName),
		WANDownBytesSec:  max(int64(raw.WAN.DownSpeed), 0),
		WANUpBytesSec:    max(int64(raw.WAN.UpSpeed), 0),
		WANDownTotal:     uint64(raw.WAN.Download),
		WANUpTotal:       uint64(raw.WAN.Upload),
		WANMaxDownBytesS: max(int64(raw.WAN.MaxDownSpeed), 0),
		WANMaxUpBytesS:   max(int64(raw.WAN.MaxUpSpeed), 0),
	}
	if raw.CPU.Load != nil && *raw.CPU.Load >= 0 && *raw.CPU.Load <= 1.0 {
		v := float64(*raw.CPU.Load)
		st.CPULoadRatio = &v
	}
	if raw.Mem.Usage != nil && *raw.Mem.Usage >= 0 && *raw.Mem.Usage <= 1.0 {
		v := float64(*raw.Mem.Usage)
		st.MemUsageRatio = &v
	}
	if raw.Temperature > 0 {
		t := float64(raw.Temperature)
		st.TempC = &t
	}
	if len(raw.Dev) > 0 {
		st.DevOnlineSec = make(map[string]int64, len(raw.Dev))
		for _, d := range raw.Dev {
			mac := strings.ToUpper(sysx.NormalizeMAC(d.MAC))
			if mac != "" && int64(d.Online) > 0 {
				st.DevOnlineSec[mac] = int64(d.Online)
			}
		}
	}
	return st, nil
}

// FetchNewStatus queries /api/misystem/newstatus for per-band station counts.
// Deliberately ignores Wi-Fi passphrases.
func (c *HTTPClient) FetchNewStatus(ctx context.Context) (*NewStatusSummary, error) {
	var raw struct {
		Count FlexInt64 `json:"count"`
		BSD   FlexInt64 `json:"bsd"`
		G2    struct {
			OnlineCount FlexInt64 `json:"online_sta_count"`
			SSID        string    `json:"ssid"`
		} `json:"2g"`
		G5 struct {
			OnlineCount FlexInt64 `json:"online_sta_count"`
			SSID        string    `json:"ssid"`
		} `json:"5g"`
	}
	if err := c.doAuthGet(ctx, "misystem/newstatus", nil, &raw); err != nil {
		return nil, err
	}
	return &NewStatusSummary{
		OnlineCount: int(raw.Count),
		BSD:         raw.BSD == 1,
		SSID2G:      strings.TrimSpace(raw.G2.SSID),
		Clients2G:   int(raw.G2.OnlineCount),
		SSID5G:      strings.TrimSpace(raw.G5.SSID),
		Clients5G:   int(raw.G5.OnlineCount),
	}, nil
}

type rawDeviceList struct {
	List []struct {
		MAC       string    `json:"mac"`
		Name      string    `json:"name"`
		OName     string    `json:"oname"`
		Online    FlexInt64 `json:"online"`
		Type      FlexInt64 `json:"type"`
		IsAP      FlexInt64 `json:"isap"`
		PctlV2    FlexInt64 `json:"pctlv2"`
		Parent    string    `json:"parent"`
		Authority struct {
			WAN FlexInt64 `json:"wan"`
		} `json:"authority"`
		IP []struct {
			IP        string    `json:"ip"`
			Active    FlexInt64 `json:"active"`
			DownSpeed FlexInt64 `json:"downspeed"`
			UpSpeed   FlexInt64 `json:"upspeed"`
			Online    FlexInt64 `json:"online"`
		} `json:"ip"`
		Statistics struct {
			DownSpeed FlexInt64 `json:"downspeed"`
			UpSpeed   FlexInt64 `json:"upspeed"`
			Online    FlexInt64 `json:"online"`
		} `json:"statistics"`
	} `json:"list"`
}

type rawMacBindInfo struct {
	DeviceList []struct {
		MAC        string    `json:"mac"`
		IP         string    `json:"ip"`
		Name       string    `json:"name"`
		Hostname   string    `json:"hostname"`
		OriginName string    `json:"origin_name"`
		Online     FlexInt64 `json:"online"`
		Port       FlexInt64 `json:"port"`
		Tag        FlexInt64 `json:"tag"`
		IsAP       FlexInt64 `json:"isap"`
		Parent     string    `json:"parent"`
		Authority  struct {
			WAN FlexInt64 `json:"wan"`
		} `json:"authority"`
		Statistics struct {
			Dev       string     `json:"dev"`
			Upload    FlexUint64 `json:"upload"`
			Download  FlexUint64 `json:"download"`
			UpSpeed   FlexInt64  `json:"upspeed"`
			DownSpeed FlexInt64  `json:"downspeed"`
			Online    FlexInt64  `json:"online"`
		} `json:"statistics"`
	} `json:"devicelist"`
	List []struct {
		MAC  string    `json:"mac"`
		IP   string    `json:"ip"`
		Name string    `json:"name"`
		Tag  FlexInt64 `json:"tag"`
	} `json:"list"`
}

// FetchClients fuses /api/misystem/devicelist?online=0 and /api/xqnetwork/macbind_info
// so both online/offline identities and per-client cumulative bytes + static DHCP flags are present.
func (c *HTTPClient) FetchClients(ctx context.Context) ([]RouterClient, []DHCPBinding, error) {
	q := url.Values{}
	q.Set("online", "0")
	var rawList rawDeviceList
	if err := c.doAuthGet(ctx, "misystem/devicelist", q, &rawList); err != nil {
		return nil, nil, err
	}

	var rawBind rawMacBindInfo
	bindOK := c.doAuthGet(ctx, "xqnetwork/macbind_info", nil, &rawBind) == nil

	byMAC := make(map[string]*RouterClient, len(rawList.List))
	for _, item := range rawList.List {
		mac := strings.ToUpper(sysx.NormalizeMAC(item.MAC))
		if mac == "" {
			continue
		}
		ip, ipOnline := pickDeviceIPAndOnline(item.IP)
		online := item.Online == 1
		band := ""
		if online {
			band = classifyClientBand(int(item.Type), "")
		}
		uptimeSec := max(int64(item.Statistics.Online), 0)
		if uptimeSec == 0 && ipOnline > 0 {
			uptimeSec = ipOnline
		}
		byMAC[mac] = &RouterClient{
			MAC:             mac,
			IP:              ip,
			Name:            strings.TrimSpace(item.Name),
			OriginName:      strings.TrimSpace(item.OName),
			Online:          online,
			ConnType:        int(item.Type),
			Band:            band,
			IsAP:            int(item.IsAP),
			ParentMAC:       strings.ToUpper(strings.TrimSpace(item.Parent)),
			WANAllowed:      item.Authority.WAN != 0,
			FamilyProtected: item.PctlV2 == 1,
			UptimeSec:       uptimeSec,
			DownBytesSec:    max(int64(item.Statistics.DownSpeed), 0),
			UpBytesSec:      max(int64(item.Statistics.UpSpeed), 0),
		}
	}

	var bindings []DHCPBinding
	if bindOK {
		bindings = mergeMacBindClients(byMAC, &rawBind)
	}

	clients := make([]RouterClient, 0, len(byMAC))
	for _, cl := range byMAC {
		clients = append(clients, *cl)
	}
	sort.Slice(clients, func(i, j int) bool {
		if clients[i].Online != clients[j].Online {
			return clients[i].Online
		}
		if clients[i].FixedIP != clients[j].FixedIP {
			return clients[i].FixedIP
		}
		return clients[i].MAC < clients[j].MAC
	})
	return clients, bindings, nil
}

func pickDeviceIPAndOnline(ips []struct {
	IP        string    `json:"ip"`
	Active    FlexInt64 `json:"active"`
	DownSpeed FlexInt64 `json:"downspeed"`
	UpSpeed   FlexInt64 `json:"upspeed"`
	Online    FlexInt64 `json:"online"`
}) (string, int64) {
	var fallback string
	var fallbackOnline int64
	for _, e := range ips {
		ip := strings.TrimSpace(e.IP)
		if ip == "" || ip == "0.0.0.0" {
			continue
		}
		if e.Active == 1 {
			return ip, max(int64(e.Online), 0)
		}
		if fallback == "" {
			fallback = ip
			fallbackOnline = max(int64(e.Online), 0)
		}
	}
	return fallback, fallbackOnline
}

func mergeMacBindClients(byMAC map[string]*RouterClient, raw *rawMacBindInfo) []DHCPBinding {
	bindings := make([]DHCPBinding, 0, len(raw.List))
	staticMACs := make(map[string]DHCPBinding, len(raw.List))
	for _, b := range raw.List {
		mac := strings.ToUpper(sysx.NormalizeMAC(b.MAC))
		if mac == "" {
			continue
		}
		entry := DHCPBinding{MAC: mac, IP: strings.TrimSpace(b.IP), Name: strings.TrimSpace(b.Name)}
		bindings = append(bindings, entry)
		staticMACs[mac] = entry
		if cl, ok := byMAC[mac]; ok {
			cl.FixedIP = true
			if cl.IP == "" {
				cl.IP = entry.IP
			}
			if cl.Name == "" {
				cl.Name = entry.Name
			}
		}
	}
	for _, d := range raw.DeviceList {
		mac := strings.ToUpper(sysx.NormalizeMAC(d.MAC))
		if mac == "" {
			continue
		}
		dev := strings.TrimSpace(d.Statistics.Dev)
		cleanIP := cleanClientIP(d.IP)
		cl, ok := byMAC[mac]
		if !ok {
			online := d.Online == 1
			band := ""
			if dev != "" {
				band = classifyClientBand(int(d.Port), dev)
			} else if online {
				band = classifyClientBand(int(d.Port), "")
			}
			cl = &RouterClient{
				MAC:        mac,
				IP:         cleanIP,
				Name:       strings.TrimSpace(d.Name),
				OriginName: strings.TrimSpace(d.OriginName),
				Online:     online,
				ConnType:   int(d.Port),
				Band:       band,
				IsAP:       int(d.IsAP),
				ParentMAC:  strings.ToUpper(strings.TrimSpace(d.Parent)),
				WANAllowed: d.Authority.WAN != 0,
			}
			byMAC[mac] = cl
		}
		if cl.IP == "" {
			cl.IP = cleanIP
		}
		if cl.OriginName == "" {
			cl.OriginName = strings.TrimSpace(d.OriginName)
		}
		if cl.OriginName == "" {
			cl.OriginName = strings.TrimSpace(d.Hostname)
		}
		if d.Tag == 2 {
			cl.FixedIP = true
		}
		if dev != "" {
			cl.Iface = dev
			cl.Band = classifyClientBand(cl.ConnType, dev)
		}
		cl.TotalDownBytes = uint64(d.Statistics.Download)
		cl.TotalUpBytes = uint64(d.Statistics.Upload)
		cl.HasCumulative = true
		if d.Statistics.Online > 0 && cl.UptimeSec == 0 {
			cl.UptimeSec = int64(d.Statistics.Online)
		}
		if d.Statistics.DownSpeed > 0 && cl.DownBytesSec == 0 {
			cl.DownBytesSec = int64(d.Statistics.DownSpeed)
		}
		if d.Statistics.UpSpeed > 0 && cl.UpBytesSec == 0 {
			cl.UpBytesSec = int64(d.Statistics.UpSpeed)
		}
	}
	sort.Slice(bindings, func(i, j int) bool { return bindings[i].MAC < bindings[j].MAC })
	return bindings
}

func cleanClientIP(raw string) string {
	ip := strings.TrimSpace(raw)
	if ip == "" || ip == "0.0.0.0" {
		return ""
	}
	return ip
}

func classifyClientBand(connType int, iface string) string {
	switch strings.ToLower(strings.TrimSpace(iface)) {
	case "eth":
		return "wired"
	case "wl1":
		return "2.4g"
	case "wl0":
		return "5g"
	case "wl14", "wl16", "wl17":
		return "iot"
	}
	switch connType {
	case 0, 4:
		return "wired"
	case 1:
		return "2.4g"
	case 2, 5:
		return "5g"
	case 3:
		return "iot"
	default:
		return "wired"
	}
}
