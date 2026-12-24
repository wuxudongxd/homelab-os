package dockerctl

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
)

const tailscaleExecMaxBytes = 256 << 10

func classifyTailscaleLinkType(online bool, curAddr string, site *config.SiteConfig) string {
	if !online {
		return "offline"
	}
	curAddr = strings.TrimSpace(curAddr)
	if curAddr == "" {
		return "derp"
	}
	host := curAddr
	if h, _, err := net.SplitHostPort(curAddr); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	if ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || (site != nil && site.ContainsLANIP(ip))) {
		return "lan-direct"
	}
	return "wan-direct"
}

// ParseTailscaleStatusJSON decodes `tailscale status --json` output into TailscaleTelemetry.
func ParseTailscaleStatusJSON(raw []byte) (model.TailscaleTelemetry, bool) {
	return ParseTailscaleStatusJSONWithSite(raw, nil)
}

// ParseTailscaleStatusJSONWithSite decodes `tailscale status --json` and applies site-level
// LAN/DERP classification for linkType and isDerpNode without hardcoding private values.
func ParseTailscaleStatusJSONWithSite(raw []byte, site *config.SiteConfig) (model.TailscaleTelemetry, bool) {
	var out model.TailscaleTelemetry
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return out, false
	}
	if idx := bytes.IndexByte(trimmed, '{'); idx > 0 {
		trimmed = trimmed[idx:]
	}
	var parsed struct {
		Version        string `json:"Version"`
		BackendState   string `json:"BackendState"`
		MagicDNSSuffix string `json:"MagicDNSSuffix"`
		Self           struct {
			HostName     string   `json:"HostName"`
			Relay        string   `json:"Relay"`
			TailscaleIPs []string `json:"TailscaleIPs"`
		} `json:"Self"`
		Peer map[string]struct {
			HostName     string   `json:"HostName"`
			DNSName      string   `json:"DNSName"`
			OS           string   `json:"OS"`
			TailscaleIPs []string `json:"TailscaleIPs"`
			Online       bool     `json:"Online"`
			Active       bool     `json:"Active"`
			CurAddr      string   `json:"CurAddr"`
			Relay        string   `json:"Relay"`
			RxBytes      int64    `json:"RxBytes"`
			TxBytes      int64    `json:"TxBytes"`
			LastSeen     string   `json:"LastSeen"`
		} `json:"Peer"`
	}
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return out, false
	}
	out.Version = parsed.Version
	out.Online = parsed.BackendState == "Running"
	out.SelfHostName = strings.TrimSpace(parsed.Self.HostName)
	out.SelfRelay = strings.TrimSpace(parsed.Self.Relay)
	out.MagicDNSSuffix = strings.TrimSpace(parsed.MagicDNSSuffix)
	for _, cand := range parsed.Self.TailscaleIPs {
		c := strings.TrimSpace(cand)
		if c == "" {
			continue
		}
		if strings.Contains(c, ":") {
			if out.IPv6 == "" {
				out.IPv6 = c
			}
		} else if out.IP == "" {
			out.IP = c
		}
	}
	if out.IP == "" && len(parsed.Self.TailscaleIPs) > 0 {
		out.IP = strings.TrimSpace(parsed.Self.TailscaleIPs[0])
	}

	peers := make([]model.TailscalePeerInfo, 0, len(parsed.Peer))
	for key, p := range parsed.Peer {
		curAddr := strings.TrimSpace(p.CurAddr)
		direct := p.Online && curAddr != ""
		host := strings.TrimSpace(p.HostName)
		if host == "" || strings.EqualFold(host, "localhost") {
			if dns := strings.TrimSpace(p.DNSName); dns != "" {
				if lbl := strings.TrimSpace(strings.Split(dns, ".")[0]); lbl != "" {
					host = lbl
				}
			}
		}
		if host == "" {
			host = key
			if len(host) > 12 {
				host = host[:12]
			}
		}
		isDerp := site != nil && site.IsDerpPeerName(host)
		if p.Online && !isDerp {
			if curAddr != "" {
				out.DirectPeers++
			} else {
				out.RelayPeers++
			}
		}
		ip := ""
		for _, cand := range p.TailscaleIPs {
			c := strings.TrimSpace(cand)
			if c != "" && !strings.Contains(c, ":") {
				ip = c
				break
			}
		}
		if ip == "" && len(p.TailscaleIPs) > 0 {
			ip = strings.TrimSpace(p.TailscaleIPs[0])
		}
		lastSeen := strings.TrimSpace(p.LastSeen)
		if strings.HasPrefix(lastSeen, "0001-01-01") {
			lastSeen = ""
		}
		rx := p.RxBytes
		if rx < 0 {
			rx = 0
		}
		tx := p.TxBytes
		if tx < 0 {
			tx = 0
		}
		linkType := classifyTailscaleLinkType(p.Online, curAddr, site)
		rawRelay := strings.TrimSpace(p.Relay)
		activeRelay := ""
		if linkType == "derp" {
			activeRelay = rawRelay
		}
		peers = append(peers, model.TailscalePeerInfo{
			HostName:   host,
			OS:         strings.TrimSpace(p.OS),
			IP:         ip,
			Online:     p.Online,
			Active:     p.Active,
			Direct:     direct,
			Relay:      activeRelay,
			HomeRelay:  rawRelay,
			CurAddr:    curAddr,
			LinkType:   linkType,
			IsDerpNode: isDerp,
			RxBytes:    rx,
			TxBytes:    tx,
			LastSeen:   lastSeen,
		})
	}
	sort.Slice(peers, func(i, j int) bool {
		if peers[i].Online != peers[j].Online {
			return peers[i].Online
		}
		if peers[i].Active != peers[j].Active {
			return peers[i].Active
		}
		if peers[i].Direct != peers[j].Direct {
			return peers[i].Direct
		}
		return strings.ToLower(peers[i].HostName) < strings.ToLower(peers[j].HostName)
	})
	if len(peers) > 0 {
		out.Peers = peers
	}
	return out, true
}

// ApplyTailscaleSiteHints refreshes linkType, isDerpNode, and non-DERP peer counts
// on an existing TailscaleTelemetry snapshot.
func ApplyTailscaleSiteHints(ts *model.TailscaleTelemetry, site *config.SiteConfig) {
	if ts == nil || len(ts.Peers) == 0 {
		return
	}
	directPeers, relayPeers := 0, 0
	for i := range ts.Peers {
		p := &ts.Peers[i]
		p.LinkType = classifyTailscaleLinkType(p.Online, p.CurAddr, site)
		if p.HomeRelay == "" && p.Relay != "" {
			p.HomeRelay = p.Relay
		}
		if p.LinkType == "derp" {
			p.Relay = p.HomeRelay
		} else {
			p.Relay = ""
		}
		if site != nil {
			p.IsDerpNode = site.IsDerpPeerName(p.HostName)
		}
		if !p.Online || p.IsDerpNode {
			continue
		}
		if p.Direct || strings.TrimSpace(p.CurAddr) != "" {
			directPeers++
		} else {
			relayPeers++
		}
	}
	ts.DirectPeers = directPeers
	ts.RelayPeers = relayPeers
}

// DemuxStdout strips Docker's 8-byte multiplexed stream headers, keeping stdout (type 1)
// frames intact. Falls back to raw bytes when the stream is already unframed JSON.
func DemuxStdout(raw []byte) []byte {
	if len(raw) < 8 {
		return raw
	}
	if raw[0] != 1 && raw[0] != 2 || raw[1] != 0 || raw[2] != 0 || raw[3] != 0 {
		return raw
	}
	var out bytes.Buffer
	i := 0
	for i+8 <= len(raw) {
		stream := raw[i]
		if (stream != 1 && stream != 2) || raw[i+1] != 0 || raw[i+2] != 0 || raw[i+3] != 0 {
			out.Write(raw[i:])
			break
		}
		sz := int(binary.BigEndian.Uint32(raw[i+4 : i+8]))
		i += 8
		if sz < 0 || i+sz > len(raw) {
			if stream == 1 {
				out.Write(raw[i:])
			}
			break
		}
		if stream == 1 {
			out.Write(raw[i : i+sz])
		}
		i += sz
	}
	return out.Bytes()
}

func execDockerCommand(ctx context.Context, client *http.Client, container string, cmd []string, timeout time.Duration, maxBytes int64) ([]byte, bool) {
	if client == nil || len(cmd) == 0 {
		return nil, false
	}
	container = strings.TrimSpace(strings.TrimPrefix(container, "/"))
	if !ContainerNameRE.MatchString(container) {
		return nil, false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	if maxBytes <= 0 {
		maxBytes = tailscaleExecMaxBytes
	}
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	createPayload, err := json.Marshal(struct {
		AttachStdout bool     `json:"AttachStdout"`
		AttachStderr bool     `json:"AttachStderr"`
		Tty          bool     `json:"Tty"`
		Cmd          []string `json:"Cmd"`
	}{
		AttachStdout: true,
		AttachStderr: false,
		Tty:          false,
		Cmd:          cmd,
	})
	if err != nil {
		return nil, false
	}
	createURL := "http://docker/containers/" + url.PathEscape(container) + "/exec"
	req, err := http.NewRequestWithContext(execCtx, http.MethodPost, createURL, bytes.NewReader(createPayload))
	if err != nil {
		return nil, false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	createRaw, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	_ = resp.Body.Close()
	if readErr != nil || resp.StatusCode >= 400 {
		return nil, false
	}
	var created struct {
		ID string `json:"Id"`
	}
	if err := json.Unmarshal(createRaw, &created); err != nil || !ContainerIDRE.MatchString(created.ID) {
		return nil, false
	}

	startURL := "http://docker/exec/" + url.PathEscape(created.ID) + "/start"
	startReq, err := http.NewRequestWithContext(execCtx, http.MethodPost, startURL, strings.NewReader(`{"Detach":false,"Tty":false}`))
	if err != nil {
		return nil, false
	}
	startReq.Header.Set("Content-Type", "application/json")
	startResp, err := client.Do(startReq)
	if err != nil {
		return nil, false
	}
	raw, readErr := io.ReadAll(io.LimitReader(startResp.Body, maxBytes))
	_ = startResp.Body.Close()
	if readErr != nil || startResp.StatusCode >= 400 {
		return nil, false
	}
	return DemuxStdout(raw), true
}

// ReadTailscaleViaExec queries `tailscale status --json` inside a running Docker container
// over the Docker Engine Unix socket API with bounded timeout and response size.
func ReadTailscaleViaExec(ctx context.Context, client *http.Client, container string) (model.TailscaleTelemetry, bool) {
	return ReadTailscaleViaExecWithSite(ctx, client, container, nil)
}

// ReadTailscaleViaExecWithSite queries `tailscale status --json` and applies site LAN/DERP hints.
func ReadTailscaleViaExecWithSite(ctx context.Context, client *http.Client, container string, site *config.SiteConfig) (model.TailscaleTelemetry, bool) {
	raw, ok := execDockerCommand(ctx, client, container, []string{"tailscale", "status", "--json"}, 4*time.Second, tailscaleExecMaxBytes)
	if !ok {
		return model.TailscaleTelemetry{}, false
	}
	return ParseTailscaleStatusJSONWithSite(raw, site)
}
