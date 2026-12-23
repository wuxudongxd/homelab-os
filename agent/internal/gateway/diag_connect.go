package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"homelab-agent/internal/miwifi"
	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
	"homelab-agent/internal/traffic"
)

// The connectivity diagnoser is read only. It walks the same path a packet
// takes: name resolution, proxy rule and live connection, device limits, exit.
const (
	diagDNSTail  = 256 << 10
	diagMaxConns = 6
	ctlModePause = "pause"
	ctlModeLAN   = "lan"
)

var DiagDomainRe = regexp.MustCompile(`^(?i)[a-z0-9_]([a-z0-9_-]{0,62})(\.[a-z0-9_]([a-z0-9_-]{0,62}))+$`)

type DiagDNS struct {
	Available     bool
	RouterManaged bool
	Queries       int
	// The target device asked nothing; every field below describes what other
	// devices saw. That is supporting evidence, never a finding about the target.
	OtherOnly bool
	LastAt    string
	Answers   []string
	NXDomain  bool
	Blocked   bool
	FakeIP    bool
}

type DiagConn struct {
	Host, Dst, Rule, Payload string
	Chain                    []string
	Up, Down                 int64
}

type DiagNode struct {
	Name    string
	Known   bool
	DelayMs int // 0 with Known means the last probe timed out
}

type DiagFacts struct {
	Domain, MAC, IP, Name string
	HasDevice, Online     bool
	Ctl                   string // "", pause, lan, guard
	EmergencySec          int64
	WanKnown, WanOnline   bool
	DNS                   DiagDNS
	MihomoOnline          bool
	Conns                 []DiagConn
	ConnTotal             int
	Node                  DiagNode
}

type DiagStep struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Status   string   `json:"status"` // ok | warn | bad | none
	Summary  string   `json:"summary"`
	Evidence []string `json:"evidence,omitempty"`
}

type DiagReport struct {
	Level      string     `json:"level"`
	Conclusion string     `json:"conclusion"`
	Steps      []DiagStep `json:"steps"`
}

// DiagDeps supplies runtime state and Mihomo access for DiagnoseConnectivity.
type DiagDeps struct {
	MAC, IP, Domain string
	Clients         ClientMaps
	CachedSystem    *model.SystemTelemetry
	Proxies         *map[string]json.RawMessage
	LookupControl   func(mac string) (mode string, emergencySec int64)
	MihomoReqCtx    func(ctx context.Context, method, path string, body io.Reader) (*http.Response, error)
}

func IsFakeIP(s string) bool {
	ip := net.ParseIP(s).To4()
	return ip != nil && ip[0] == 198 && ip[1]&0xfe == 18
}

// ParseDnsmasqTail scans log-queries=extra lines for one name. clients holds
// every address of the target device, IPv6 included; nil means no device was
// named. With a device it reads that device's queries and says so when the
// only ones on record came from elsewhere.
func ParseDnsmasqTail(data []byte, domain string, clients map[string]bool) DiagDNS {
	res := DiagDNS{Available: true}
	domain = strings.ToLower(strings.TrimSuffix(domain, "."))
	var mine, others []string
	for _, raw := range bytes.Split(data, []byte{'\n'}) {
		line := string(raw)
		i := strings.Index(line, "]: ")
		if i < 0 || !strings.Contains(strings.ToLower(line), domain) {
			continue
		}
		f := strings.Fields(line[i+3:])
		if len(f) < 5 || !strings.EqualFold(strings.TrimSuffix(f[3], "."), domain) {
			continue
		}
		from, _, _ := strings.Cut(f[1], "/")
		if clients != nil && !clients[CanonicalIPString(from)] {
			others = append(others, line)
		} else {
			mine = append(mine, line)
		}
	}
	lines := mine
	if len(mine) == 0 && clients != nil {
		lines, res.OtherOnly = others, len(others) > 0
	}
	var serial string
	for _, line := range lines {
		i := strings.Index(line, "]: ")
		f := strings.Fields(line[i+3:])
		verb := f[2]
		if strings.HasPrefix(verb, "query[") {
			res.Queries++
			if f[0] != serial {
				serial, res.Answers, res.NXDomain, res.Blocked, res.FakeIP = f[0], nil, false, false, false
			}
			if j := strings.Index(line, " dnsmasq"); j > 0 {
				res.LastAt = line[:j]
			}
			continue
		}
		if f[0] != serial || f[4] != "is" || len(f) < 6 {
			continue
		}
		val := f[5]
		switch {
		case strings.HasPrefix(val, "NXDOMAIN"):
			res.NXDomain = true
		case val == "0.0.0.0" || val == "::":
			res.Blocked = true
		case net.ParseIP(val) != nil:
			res.FakeIP = res.FakeIP || IsFakeIP(val)
			if len(res.Answers) < 6 {
				res.Answers = append(res.Answers, val)
			}
		}
	}
	return res
}

func readFileTail(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	off := max(fi.Size()-limit, 0)
	buf := make([]byte, fi.Size()-off)
	n, err := f.ReadAt(buf, off)
	if err != nil && err != io.EOF {
		return nil, err
	}
	buf = buf[:n]
	if off > 0 {
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		}
	}
	return buf, nil
}

func diagBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// Diagnose turns collected facts into one conclusion and its evidence chain.
func Diagnose(f DiagFacts) DiagReport {
	who := f.Name
	if who == "" {
		who = "该设备"
	}
	var steps []DiagStep
	if f.Domain != "" {
		steps = append(steps, diagnoseDNSStep(f, who))
	}
	proxyStep, rejected := diagnoseProxyStep(f)
	steps = append(steps, proxyStep)
	if f.HasDevice {
		steps = append(steps, diagnoseControlStep(f))
	}
	egressStep := diagnoseEgressStep(f)
	steps = append(steps, egressStep)

	level, conclusion := diagnoseVerdict(f, who, rejected, egressStep.Status)
	return DiagReport{
		Level:      level,
		Conclusion: conclusion,
		Steps:      steps,
	}
}

func diagnoseDNSStep(f DiagFacts, who string) DiagStep {
	s := DiagStep{ID: "dns", Title: "DNS"}
	d := f.DNS
	switch {
	case d.OtherOnly:
		s.Status, s.Summary = "none", who+"近期没有查询该域名"
	case !d.Available && d.RouterManaged:
		s.Status, s.Summary = "none", "路由器托管 DNS（无本地查询日志）"
	case !d.Available:
		s.Status, s.Summary = "none", "查询日志不可读"
	case d.Queries == 0:
		s.Status, s.Summary = "none", "近期没有该域名的查询"
	case d.NXDomain:
		s.Status, s.Summary = "bad", "域名不存在"
	case d.Blocked:
		s.Status, s.Summary = "bad", "被解析为空地址"
	case len(d.Answers) == 0:
		s.Status, s.Summary = "warn", "有查询，未见应答"
	case d.FakeIP:
		s.Status, s.Summary = "ok", "已由代理接管解析"
	default:
		s.Status, s.Summary = "ok", "解析正常"
	}
	if d.Queries > 0 {
		from, got := "", ""
		if d.OtherOnly {
			from = "其他设备"
		}
		switch {
		case d.NXDomain:
			got = "域名不存在"
		case d.Blocked:
			got = "空地址"
		case len(d.Answers) > 0:
			got = "应答 " + strings.Join(d.Answers, " / ")
		}
		s.Evidence = append(s.Evidence, fmt.Sprintf("%s查询 %d 次，最近 %s", from, d.Queries, d.LastAt))
		if got != "" && (d.OtherOnly || len(d.Answers) > 0) {
			s.Evidence = append(s.Evidence, from+got)
		}
	}
	return s
}

func diagnoseProxyStep(f DiagFacts) (DiagStep, bool) {
	p := DiagStep{ID: "proxy", Title: "代理"}
	rejected := false
	switch {
	case !f.MihomoOnline:
		p.Status, p.Summary = "bad", "Mihomo 未响应"
	case len(f.Conns) == 0:
		p.Status, p.Summary = "none", "没有匹配的实时连接"
	default:
		p.Status, p.Summary = "ok", fmt.Sprintf("%d 条实时连接", f.ConnTotal)
		for _, c := range f.Conns {
			exit := strings.Join(c.Chain, " ← ")
			leaf := ""
			if len(c.Chain) > 0 {
				leaf = strings.ToUpper(c.Chain[0])
			}
			if strings.HasPrefix(leaf, "REJECT") {
				rejected = true
			}
			target := c.Host
			if target == "" {
				target = c.Dst
			}
			rule := c.Rule
			if c.Payload != "" {
				rule += "(" + c.Payload + ")"
			}
			p.Evidence = append(p.Evidence, fmt.Sprintf("%s / %s / %s / 上 %s 下 %s", target, rule, exit, diagBytes(c.Up), diagBytes(c.Down)))
		}
		if rejected {
			p.Status, p.Summary = "bad", "命中拒绝规则"
		}
	}
	return p, rejected
}

func diagnoseControlStep(f DiagFacts) DiagStep {
	c := DiagStep{ID: "control", Title: "设备管控"}
	switch {
	case f.Ctl == ctlModePause && f.EmergencySec > 0, f.Ctl == ctlModeLAN && f.EmergencySec > 0:
		c.Status, c.Summary = "warn", fmt.Sprintf("限制已临时解除，剩余 %d 分钟", (f.EmergencySec+59)/60)
	case f.Ctl == ctlModePause:
		c.Status, c.Summary = "bad", "已暂停上网"
	case f.Ctl == ctlModeLAN:
		c.Status, c.Summary = "bad", "仅留内网"
	default:
		c.Status, c.Summary = "ok", "未限制"
	}
	if !f.Online {
		c.Evidence = append(c.Evidence, "设备当前离线")
	}
	if f.IP != "" {
		c.Evidence = append(c.Evidence, f.IP+" / "+f.MAC)
	}
	return c
}

func diagnoseEgressStep(f DiagFacts) DiagStep {
	e := DiagStep{ID: "egress", Title: "出口"}
	switch {
	case f.WanKnown && !f.WanOnline:
		e.Status, e.Summary = "bad", "WAN 离线"
	case f.Node.Name != "" && f.Node.Known && f.Node.DelayMs == 0:
		e.Status, e.Summary = "bad", f.Node.Name+" 最近一次测速超时"
	case f.Node.Name != "" && f.Node.Known:
		e.Status, e.Summary = "ok", fmt.Sprintf("%s %d ms", f.Node.Name, f.Node.DelayMs)
	case f.Node.Name != "":
		e.Status, e.Summary = "none", f.Node.Name+" 暂无测速记录"
	case f.WanKnown:
		e.Status, e.Summary = "ok", "WAN 在线"
	default:
		e.Status, e.Summary = "none", "—"
	}
	return e
}

func diagnoseVerdict(f DiagFacts, who string, rejected bool, egressStatus string) (string, string) {
	limited := f.HasDevice && (f.Ctl == ctlModePause || f.Ctl == ctlModeLAN) && f.EmergencySec <= 0
	// Only the target's own lookups can decide the conclusion.
	dns := f.DNS
	if dns.OtherOnly {
		dns = DiagDNS{Available: true}
	}
	switch {
	case limited && f.Ctl == ctlModePause:
		return "bad", who + "已被暂停上网"
	case limited:
		return "bad", who + "仅留内网，无法访问外网"
	case f.WanKnown && !f.WanOnline:
		return "bad", "WAN 离线，全屋外网不通"
	case f.Domain != "" && dns.NXDomain:
		return "bad", f.Domain + " 域名不存在"
	case f.Domain != "" && dns.Blocked:
		return "bad", f.Domain + " 被解析为空地址"
	case !f.MihomoOnline:
		return "bad", "代理内核未响应"
	case rejected:
		return "bad", "被代理规则拒绝"
	case egressStatus == "bad":
		return "bad", "出口节点 " + f.Node.Name + " 不可用"
	case f.HasDevice && !f.Online:
		return "warn", who + "当前离线"
	case f.Domain != "" && dns.Available && dns.Queries > 0 && len(dns.Answers) == 0:
		return "warn", f.Domain + " 有查询但未见应答"
	case len(f.Conns) > 0:
		return "ok", "链路正常，流量经 " + strings.Join(f.Conns[0].Chain, " ← ")
	case f.Domain != "" && dns.Queries == 0:
		return "none", "近期没有访问 " + f.Domain + " 的记录"
	default:
		return "ok", "未发现阻断"
	}
}

type MihomoConnList struct {
	Connections []struct {
		Metadata struct {
			SourceIP        string `json:"sourceIP"`
			Host            string `json:"host"`
			DestinationIP   string `json:"destinationIP"`
			DestinationPort string `json:"destinationPort"`
			SniffHost       string `json:"sniffHost"`
		} `json:"metadata"`
		Upload      int64    `json:"upload"`
		Download    int64    `json:"download"`
		Chains      []string `json:"chains"`
		Rule        string   `json:"rule"`
		RulePayload string   `json:"rulePayload"`
	} `json:"connections"`
}

func MatchDiagConns(list *MihomoConnList, domain string, ips map[string]bool) ([]DiagConn, int) {
	var out []DiagConn
	total := 0
	domain = strings.ToLower(domain)
	for _, c := range list.Connections {
		host := strings.ToLower(c.Metadata.Host)
		if host == "" {
			host = strings.ToLower(c.Metadata.SniffHost)
		}
		if domain != "" && host != domain && !strings.HasSuffix(host, "."+domain) {
			continue
		}
		if ips != nil && !ips[CanonicalIPString(c.Metadata.SourceIP)] {
			continue
		}
		total++
		if len(out) < diagMaxConns {
			out = append(out, DiagConn{Host: host, Dst: net.JoinHostPort(c.Metadata.DestinationIP, c.Metadata.DestinationPort),
				Rule: c.Rule, Payload: c.RulePayload, Chain: c.Chains, Up: c.Upload, Down: c.Download})
		}
	}
	return out, total
}

// DiagSourceIPs resolves every address of the target device (IPv4 and IPv6),
// or the given address itself when no known device owns it.
func DiagSourceIPs(mac, ip string, ipToMac map[string]string, extra ...string) map[string]bool {
	if mac == "" && ip == "" {
		return nil
	}
	ips := map[string]bool{}
	if mac == "" {
		if addr := CanonicalIPString(ip); addr != "" {
			ips[addr] = true
		}
		return ips
	}
	for addr, m := range ipToMac {
		if strings.EqualFold(m, mac) {
			extra = append(extra, addr)
		}
	}
	for _, addr := range extra {
		if addr = CanonicalIPString(addr); addr != "" {
			if owner := ipToMac[addr]; owner != "" && !strings.EqualFold(owner, mac) {
				continue
			}
			ips[addr] = true
		}
	}
	return ips
}

func DiagnoseConnectivity(ctx context.Context, deps DiagDeps) DiagReport {
	f := DiagFacts{Domain: deps.Domain}
	mac, ip := deps.MAC, deps.IP
	var ips map[string]bool
	var proxies map[string]json.RawMessage
	if deps.Clients.Mu != nil {
		deps.Clients.Mu.Lock()
		ipToMac := *deps.Clients.IPToMAC
		macToIPv4 := *deps.Clients.MACToIPv4
		if mac == "" && ip != "" {
			mac = strings.ToUpper(sysx.NormalizeMAC(ipToMac[CanonicalIPString(ip)]))
		}
		ips = DiagSourceIPs(mac, ip, ipToMac, macToIPv4[mac])
		if mac != "" {
			f.HasDevice, f.MAC = true, mac
			f.IP = macToIPv4[mac]
			f.Name = (*deps.Clients.Aliases)[mac]
			for _, c := range *deps.Clients.Clients {
				if strings.EqualFold(c.MAC, mac) {
					f.Online = c.Online
					if f.Name == "" {
						f.Name = traffic.ClientDisplayName(c)
					}
				}
			}
		}
		if deps.CachedSystem != nil {
			f.WanKnown, f.WanOnline = deps.CachedSystem.Host != "", deps.CachedSystem.WanOnline
		}
		if deps.Proxies != nil {
			proxies = *deps.Proxies
		}
		deps.Clients.Mu.Unlock()
	}
	if mac != "" && deps.LookupControl != nil {
		f.Ctl, f.EmergencySec = deps.LookupControl(mac)
	}
	miwifiFn, _ := activeMiWiFiSource()
	if !f.WanKnown && miwifiFn != nil {
		if snap, ok := miwifiFn(); ok && snap.Health.AuthState == miwifi.AuthOK && snap.WAN != nil {
			f.WanKnown = true
			f.WanOnline = snap.WAN.LinkUp && snap.WAN.IPv4 != ""
		}
	}
	if f.Domain != "" {
		if data, err := readFileTail(DefaultDnsmasqLogPath, diagDNSTail); err == nil {
			f.DNS = ParseDnsmasqTail(data, f.Domain, ips)
		} else if miwifiFn != nil {
			f.DNS.RouterManaged = true
		}
	}
	if deps.MihomoReqCtx != nil {
		rctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if resp, err := deps.MihomoReqCtx(rctx, http.MethodGet, "/connections", nil); err == nil {
			var list MihomoConnList
			if resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&list) == nil {
				f.MihomoOnline = true
				if f.Domain != "" || len(ips) > 0 {
					f.Conns, f.ConnTotal = MatchDiagConns(&list, f.Domain, ips)
				}
			}
			resp.Body.Close()
		}
	}
	if len(f.Conns) > 0 && len(f.Conns[0].Chain) > 0 {
		f.Node.Name = f.Conns[0].Chain[0]
		var node struct {
			History []struct {
				Delay int `json:"delay"`
			} `json:"history"`
		}
		if raw, ok := proxies[f.Node.Name]; ok && json.Unmarshal(raw, &node) == nil && len(node.History) > 0 {
			f.Node.Known, f.Node.DelayMs = true, node.History[len(node.History)-1].Delay
		}
		if up := strings.ToUpper(f.Node.Name); up == "DIRECT" || strings.HasPrefix(up, "REJECT") {
			f.Node = DiagNode{}
		}
	}
	return Diagnose(f)
}
