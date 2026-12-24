package miwifi

import (
	"context"
	"encoding/binary"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"homelab-agent/internal/sysx"
)

// FetchWAN queries /api/xqnetwork/wan_info and /api/xqnetwork/wan_link (with pppoe_status fallback).
func (c *HTTPClient) FetchWAN(ctx context.Context) (*RouterWAN, error) {
	var raw struct {
		Info struct {
			MAC     string    `json:"mac"`
			Link    FlexInt64 `json:"link"`
			Status  FlexInt64 `json:"status"`
			Uptime  FlexInt64 `json:"uptime"`
			MTU     FlexInt64 `json:"mtu"`
			Gateway string    `json:"gateWay"`
			DNS     string    `json:"dnsAddrs"`
			DNS1    string    `json:"dnsAddrs1"`
			Details struct {
				WANType string    `json:"wanType"`
				MTU     FlexInt64 `json:"mtu"`
			} `json:"details"`
			IPv4 []struct {
				IP   string `json:"ip"`
				Mask string `json:"mask"`
			} `json:"ipv4"`
			IPv6Info struct {
				WANType  string `json:"wanType"`
				IPv6Mode string `json:"ipv6_mode"`
				Up       bool   `json:"up"`
				IPv6     []struct {
					IP string `json:"ip"`
				} `json:"ipv6"`
			} `json:"ipv6_info"`
		} `json:"info"`
	}
	if err := c.doAuthGet(ctx, "xqnetwork/wan_info", nil, &raw); err != nil {
		return nil, err
	}

	wan := &RouterWAN{
		LinkUp:      raw.Info.Link == 1,
		Status:      int(raw.Info.Status),
		Proto:       strings.ToLower(strings.TrimSpace(raw.Info.Details.WANType)),
		Gateway:     strings.TrimSpace(raw.Info.Gateway),
		MTU:         int(raw.Info.MTU),
		UptimeSec:   max(int64(raw.Info.Uptime), 0),
		MAC:         strings.ToUpper(strings.TrimSpace(raw.Info.MAC)),
		IPv6Enabled: raw.Info.IPv6Info.Up,
		IPv6Mode:    strings.ToLower(strings.TrimSpace(raw.Info.IPv6Info.IPv6Mode)),
	}
	if wan.MTU <= 0 {
		wan.MTU = int(raw.Info.Details.MTU)
	}
	if len(raw.Info.IPv4) > 0 {
		wan.IPv4 = strings.TrimSpace(raw.Info.IPv4[0].IP)
		wan.Netmask = strings.TrimSpace(raw.Info.IPv4[0].Mask)
	}
	for _, d := range []string{raw.Info.DNS, raw.Info.DNS1} {
		for _, tok := range strings.Fields(d) {
			if tok != "" {
				wan.DNS = append(wan.DNS, tok)
			}
		}
	}
	if wan.IPv6Enabled && len(raw.Info.IPv6Info.IPv6) > 0 {
		wan.IPv6Prefix = strings.TrimSpace(raw.Info.IPv6Info.IPv6[0].IP)
	}

	var wl struct {
		Link FlexInt64 `json:"link"`
	}
	if c.doAuthGet(ctx, "xqnetwork/wan_link", nil, &wl) == nil {
		wan.LinkUp = wl.Link == 1
	}
	if wan.IPv4 == "" || wan.Proto == "" {
		c.fillWANFromPPPoEStatus(ctx, wan)
	}
	return wan, nil
}

func (c *HTTPClient) fillWANFromPPPoEStatus(ctx context.Context, wan *RouterWAN) {
	var raw struct {
		Proto string   `json:"proto"`
		GW    string   `json:"gw"`
		DNS   []string `json:"dns"`
		IP    struct {
			Address string `json:"address"`
			Mask    string `json:"mask"`
		} `json:"ip"`
	}
	if c.doAuthGet(ctx, "xqnetwork/pppoe_status", nil, &raw) != nil {
		return
	}
	if wan.Proto == "" {
		wan.Proto = strings.ToLower(strings.TrimSpace(raw.Proto))
	}
	if wan.IPv4 == "" {
		wan.IPv4 = strings.TrimSpace(raw.IP.Address)
		wan.Netmask = strings.TrimSpace(raw.IP.Mask)
	}
	if wan.Gateway == "" {
		wan.Gateway = strings.TrimSpace(raw.GW)
	}
	if len(wan.DNS) == 0 && len(raw.DNS) > 0 {
		wan.DNS = append(wan.DNS, raw.DNS...)
	}
}

// FetchPorts combines /api/misystem/get_ps_map, /api/xqnetwork/lan_info, and /api/xqnetwork/wan_link.
func (c *HTTPClient) FetchPorts(ctx context.Context) ([]RouterPort, string, string, error) {
	var psMap struct {
		Ports []struct {
			Port    FlexInt64 `json:"port"`
			Index   FlexInt64 `json:"index"`
			Label   string    `json:"label"`
			Speed   string    `json:"speed"`
			Service string    `json:"service"`
		} `json:"ports"`
	}
	if err := c.doAuthGet(ctx, "misystem/get_ps_map", nil, &psMap); err != nil {
		return nil, "", "", err
	}

	var lanInfo struct {
		LinkList []*FlexInt64 `json:"linkList"`
		Info     struct {
			MAC  string `json:"mac"`
			IPv4 []struct {
				IP string `json:"ip"`
			} `json:"ipv4"`
		} `json:"info"`
	}
	lanOK := c.doAuthGet(ctx, "xqnetwork/lan_info", nil, &lanInfo) == nil

	var wanLink struct {
		Link FlexInt64 `json:"link"`
	}
	wanLinkOK := c.doAuthGet(ctx, "xqnetwork/wan_link", nil, &wanLink) == nil

	ports := make([]RouterPort, 0, len(psMap.Ports))
	for i, p := range psMap.Ports {
		idx := int(p.Index)
		if idx <= 0 {
			idx = int(p.Port)
		}
		if idx <= 0 {
			idx = i + 1
		}
		svc := strings.ToUpper(strings.TrimSpace(p.Service))
		role := "lan"
		if strings.HasPrefix(svc, "WAN") {
			role = "wan"
		}
		linkUp := false
		if role == "wan" {
			linkUp = wanLinkOK && wanLink.Link == 1
		} else if lanOK && idx-1 >= 0 && idx-1 < len(lanInfo.LinkList) && lanInfo.LinkList[idx-1] != nil {
			linkUp = *lanInfo.LinkList[idx-1] == 1
		}
		label := strings.TrimSpace(p.Label)
		if label == "" {
			label = strconv.Itoa(idx)
		}
		ports = append(ports, RouterPort{
			Index:        idx,
			Label:        label,
			Role:         role,
			MaxSpeedMbps: parsePortMaxSpeedMbps(p.Speed),
			LinkUp:       linkUp,
		})
	}

	lanIP := ""
	if lanOK && len(lanInfo.Info.IPv4) > 0 {
		lanIP = strings.TrimSpace(lanInfo.Info.IPv4[0].IP)
	}
	lanMAC := ""
	if lanOK {
		lanMAC = strings.ToUpper(strings.TrimSpace(lanInfo.Info.MAC))
	}
	return ports, lanIP, lanMAC, nil
}

// FetchRadios queries /api/xqnetwork/wifi_diag_detail_all (falling back to wifi_detail_all)
// and /api/xqnetwork/get_hostap_mlo. Wi-Fi password fields are deliberately omitted from the wire struct.
func (c *HTTPClient) FetchRadios(ctx context.Context) ([]RouterRadio, bool, bool, error) {
	var raw struct {
		Info []struct {
			Ifname      string     `json:"ifname"`
			SSID        string     `json:"ssid"`
			Status      FlexString `json:"status"`
			WiFiMode    FlexString `json:"wifimode"`
			AX          FlexString `json:"ax"`
			Bandwidth   FlexString `json:"bandwidth"`
			Channel     FlexString `json:"channel"`
			TxPwr       FlexString `json:"txpwr"`
			Hidden      FlexString `json:"hidden"`
			IfType      FlexString `json:"iftype"`
			Type        FlexString `json:"type"`
			IsGuest     FlexInt64  `json:"is_guest"`
			Signal      *FlexInt64 `json:"signal"`
			ChannelInfo struct {
				Channel   FlexInt64 `json:"channel"`
				Bandwidth FlexInt64 `json:"bandwidth"`
			} `json:"channelInfo"`
		} `json:"info"`
	}
	if err := c.doAuthGet(ctx, "xqnetwork/wifi_diag_detail_all", nil, &raw); err != nil || len(raw.Info) == 0 {
		raw.Info = nil
		if err2 := c.doAuthGet(ctx, "xqnetwork/wifi_detail_all", nil, &raw); err2 != nil {
			return nil, false, false, err2
		}
	}

	var mlo struct {
		Enable  FlexInt64 `json:"mlo_enable"`
		Support FlexInt64 `json:"mlo_support"`
	}
	mloSupport, mloEnabled := false, false
	if c.doAuthGet(ctx, "xqnetwork/get_hostap_mlo", nil, &mlo) == nil {
		mloSupport = mlo.Support == 1
		mloEnabled = mlo.Enable == 1
	}

	newSt, _ := c.FetchNewStatus(ctx)

	radios := make([]RouterRadio, 0, len(raw.Info))
	for _, r := range raw.Info {
		ch := int(r.ChannelInfo.Channel)
		if ch <= 0 {
			ch, _ = strconv.Atoi(strings.TrimSpace(string(r.Channel)))
		}
		bw := int(r.ChannelInfo.Bandwidth)
		if bw <= 0 {
			bw, _ = strconv.Atoi(strings.TrimSpace(string(r.Bandwidth)))
		}
		ifname := strings.TrimSpace(r.Ifname)
		lowIface := strings.ToLower(ifname)
		ifTypeStr := strings.TrimSpace(string(r.IfType))
		isGuest := r.IsGuest == 1 ||
			ifTypeStr == "3" ||
			strings.EqualFold(ifTypeStr, "guest") ||
			strings.EqualFold(strings.TrimSpace(string(r.Type)), "guest") ||
			strings.Contains(lowIface, "guest") ||
			lowIface == "wl14" || lowIface == "wl2" || lowIface == "wl3"
		band := "2.4 GHz"
		if ch > 14 || strings.EqualFold(ifname, "wl0") || ifTypeStr == "2" {
			band = "5 GHz"
		}
		var noise *int
		if r.Signal != nil && *r.Signal < 0 {
			v := int(*r.Signal)
			noise = &v
		}
		clients := 0
		if newSt != nil && !isGuest {
			if band == "5 GHz" {
				clients = newSt.Clients5G
			} else {
				clients = newSt.Clients2G
			}
		}
		wifiMode := strings.TrimSpace(string(r.WiFiMode))
		if wifiMode == "" && strings.TrimSpace(string(r.AX)) == "1" {
			wifiMode = "11ax"
		}
		radios = append(radios, RouterRadio{
			Iface:         ifname,
			SSID:          strings.TrimSpace(r.SSID),
			Band:          band,
			Enabled:       strings.TrimSpace(string(r.Status)) == "1",
			Channel:       ch,
			WidthMHz:      bw,
			WiFiMode:      wifiMode,
			TxPowerMode:   strings.ToLower(strings.TrimSpace(string(r.TxPwr))),
			NoiseFloorDbm: noise,
			Hidden:        strings.TrimSpace(string(r.Hidden)) == "1",
			IsGuest:       isGuest,
			ClientsCount:  clients,
		})
	}
	return radios, mloSupport, mloEnabled, nil
}

// FetchDHCPPool queries /api/xqnetwork/lan_dhcp and computes the start/end IPv4 pool bounds.
func (c *HTTPClient) FetchDHCPPool(ctx context.Context) (*DHCPPoolInfo, error) {
	var raw struct {
		Info struct {
			Start     FlexInt64 `json:"start"`
			Limit     FlexInt64 `json:"limit"`
			LeaseTime string    `json:"leasetime"`
			Ignore    FlexInt64 `json:"ignore"`
			LANIP     []struct {
				IP   string `json:"ip"`
				Mask string `json:"mask"`
			} `json:"lanIp"`
		} `json:"info"`
	}
	if err := c.doAuthGet(ctx, "xqnetwork/lan_dhcp", nil, &raw); err != nil {
		return nil, err
	}
	pool := &DHCPPoolInfo{
		Enabled:   raw.Info.Ignore != 1,
		StartHost: int(raw.Info.Start),
		Limit:     int(raw.Info.Limit),
		LeaseTime: strings.TrimSpace(raw.Info.LeaseTime),
	}
	if len(raw.Info.LANIP) > 0 {
		pool.LANIP = strings.TrimSpace(raw.Info.LANIP[0].IP)
		pool.LANMask = strings.TrimSpace(raw.Info.LANIP[0].Mask)
		pool.StartIP, pool.EndIP = computeDHCPBounds(pool.LANIP, pool.LANMask, pool.StartHost, pool.Limit)
	}
	return pool, nil
}

func computeDHCPBounds(ipStr, maskStr string, start, limit int) (string, string) {
	ip, err1 := netip.ParseAddr(ipStr)
	mask, err2 := netip.ParseAddr(maskStr)
	if err1 != nil || err2 != nil || !ip.Is4() || !mask.Is4() || start <= 0 || limit <= 0 {
		return "", ""
	}
	ipB := ip.As4()
	maskB := mask.As4()
	ipU := binary.BigEndian.Uint32(ipB[:])
	maskU := binary.BigEndian.Uint32(maskB[:])
	netU := ipU & maskU
	bcastU := netU | ^maskU
	startU := netU + uint32(start)
	endU := startU + uint32(limit) - 1
	if startU <= netU || startU >= bcastU {
		return "", ""
	}
	if endU >= bcastU {
		endU = bcastU - 1
	}
	var sArr, eArr [4]byte
	binary.BigEndian.PutUint32(sArr[:], startU)
	binary.BigEndian.PutUint32(eArr[:], endU)
	return netip.AddrFrom4(sArr).String(), netip.AddrFrom4(eArr).String()
}

// FetchPortForwards queries /api/xqsystem/portforward for both single (ftype=1) and range (ftype=2)
// rules plus /api/xqsystem/dmz (with xqnetwork/dmz fallback).
// Returns dmzEnabled as *bool so callers can distinguish known-false from unknown/unqueried.
func (c *HTTPClient) FetchPortForwards(ctx context.Context) ([]PortForwardRule, *bool, error) {
	var all []PortForwardRule
	for _, ftype := range []int{1, 2} {
		q := url.Values{}
		q.Set("ftype", strconv.Itoa(ftype))
		var raw struct {
			List []struct {
				Name     string     `json:"name"`
				Proto    FlexInt64  `json:"proto"`
				SrcPort  FlexString `json:"srcport"`
				DestIP   string     `json:"destip"`
				DestPort FlexString `json:"destport"`
			} `json:"list"`
		}
		if err := c.doAuthGet(ctx, "xqsystem/portforward", q, &raw); err != nil {
			if ftype == 1 {
				return nil, nil, err
			}
			continue
		}
		for _, item := range raw.List {
			src := strings.TrimSpace(string(item.SrcPort))
			dst := strings.TrimSpace(string(item.DestPort))
			if dst == "" {
				dst = src
			}
			all = append(all, PortForwardRule{
				Name:     strings.TrimSpace(item.Name),
				Proto:    portForwardProto(int(item.Proto)),
				SrcPort:  src,
				DestIP:   strings.TrimSpace(item.DestIP),
				DestPort: dst,
				IsRange:  ftype == 2 || strings.Contains(src, "-"),
			})
		}
	}

	var dmzEnabled *bool
	var dmz struct {
		Status FlexInt64 `json:"status"`
	}
	if c.doAuthGet(ctx, "xqsystem/dmz", nil, &dmz) == nil || c.doAuthGet(ctx, "xqnetwork/dmz", nil, &dmz) == nil {
		// MiWiFi DMZ status semantics (from router web/prosetting/dmz JS):
		// 1 = enabled, 0 = disabled, 2 = disabled/locked while port forwarding is active.
		on := dmz.Status == 1
		dmzEnabled = &on
	}
	return all, dmzEnabled, nil
}

func portForwardProto(code int) string {
	switch code {
	case 1:
		return "TCP"
	case 2:
		return "UDP"
	case 3:
		return "TCP/UDP"
	default:
		return "TCP/UDP"
	}
}

// FetchUPnP queries /api/xqsystem/upnp.
func (c *HTTPClient) FetchUPnP(ctx context.Context) (UPnPInfo, error) {
	var raw struct {
		Status FlexInt64 `json:"status"`
		List   []struct {
			Protocol string    `json:"protocol"`
			RPort    FlexInt64 `json:"rport"`
			IP       string    `json:"ip"`
			CPort    FlexInt64 `json:"cport"`
			Name     string    `json:"name"`
		} `json:"list"`
	}
	if err := c.doAuthGet(ctx, "xqsystem/upnp", nil, &raw); err != nil {
		return UPnPInfo{}, err
	}
	leases := make([]UPnPLeaseInfo, 0, len(raw.List))
	for _, item := range raw.List {
		leases = append(leases, UPnPLeaseInfo{
			Proto:   strings.ToUpper(strings.TrimSpace(item.Protocol)),
			ExtPort: int(item.RPort),
			IntAddr: strings.TrimSpace(item.IP),
			IntPort: int(item.CPort),
			Desc:    strings.TrimSpace(item.Name),
		})
	}
	return UPnPInfo{Known: true, Enabled: raw.Status == 1, Leases: leases}, nil
}

// FetchQoS queries /api/misystem/qos_info.
func (c *HTTPClient) FetchQoS(ctx context.Context) (QoSInfo, error) {
	var raw struct {
		Status struct {
			On   FlexInt64 `json:"on"`
			Mode FlexInt64 `json:"mode"`
		} `json:"status"`
		Band struct {
			Upload   FlexFloat64 `json:"upload"`
			Download FlexFloat64 `json:"download"`
		} `json:"band"`
		List []struct {
			MAC  string `json:"mac"`
			Name string `json:"name"`
			QoS  struct {
				MaxUp   FlexFloat64 `json:"maxup"`
				MaxDown FlexFloat64 `json:"maxdown"`
				Level   FlexInt64   `json:"level"`
			} `json:"qos"`
		} `json:"list"`
	}
	if err := c.doAuthGet(ctx, "misystem/qos_info", nil, &raw); err != nil {
		return QoSInfo{}, err
	}
	devs := make([]QoSDeviceLimit, 0, len(raw.List))
	for _, d := range raw.List {
		mac := strings.ToUpper(sysx.NormalizeMAC(d.MAC))
		if mac == "" {
			continue
		}
		devs = append(devs, QoSDeviceLimit{
			MAC:         mac,
			Name:        strings.TrimSpace(d.Name),
			MaxUpKBps:   float64(d.QoS.MaxUp),
			MaxDownKBps: float64(d.QoS.MaxDown),
			Level:       int(d.QoS.Level),
		})
	}
	return QoSInfo{
		Known:          true,
		Enabled:        raw.Status.On == 1,
		Mode:           int(raw.Status.Mode),
		UploadBandMbps: float64(raw.Band.Upload),
		DownBandMbps:   float64(raw.Band.Download),
		Devices:        devs,
	}, nil
}

// FetchTopo queries /api/misystem/topo_graph and /api/misystem/router_name.
func (c *HTTPClient) FetchTopo(ctx context.Context) (*TopoInfo, error) {
	var raw struct {
		Graph struct {
			SSID     string    `json:"ssid"`
			IP       string    `json:"ip"`
			Locale   string    `json:"locale"`
			Name     string    `json:"name"`
			Hardware string    `json:"hardware"`
			Mode     FlexInt64 `json:"mode"`
			ReNumber FlexInt64 `json:"renumber"`
			Onlines  FlexInt64 `json:"onlines"`
		} `json:"graph"`
	}
	if err := c.doAuthGet(ctx, "misystem/topo_graph", nil, &raw); err != nil {
		return nil, err
	}
	topo := &TopoInfo{
		Name:      strings.TrimSpace(raw.Graph.Name),
		Locale:    strings.TrimSpace(raw.Graph.Locale),
		Hardware:  strings.TrimSpace(raw.Graph.Hardware),
		IP:        strings.TrimSpace(raw.Graph.IP),
		SSID:      strings.TrimSpace(raw.Graph.SSID),
		Mode:      int(raw.Graph.Mode),
		MeshCount: int(raw.Graph.ReNumber),
		Online:    int(raw.Graph.Onlines),
	}
	if topo.Name == "" || topo.Locale == "" {
		var rn struct {
			Name   string `json:"name"`
			Locale string `json:"locale"`
		}
		if c.doAuthGet(ctx, "misystem/router_name", nil, &rn) == nil {
			if topo.Name == "" {
				topo.Name = strings.TrimSpace(rn.Name)
			}
			if topo.Locale == "" {
				topo.Locale = strings.TrimSpace(rn.Locale)
			}
		}
	}
	return topo, nil
}
