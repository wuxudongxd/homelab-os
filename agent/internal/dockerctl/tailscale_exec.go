package dockerctl

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/model"
)

const tailscaleExecMaxBytes = 256 << 10

// ParseTailscaleStatusJSON decodes `tailscale status --json` output into TailscaleTelemetry.
func ParseTailscaleStatusJSON(raw []byte) (model.TailscaleTelemetry, bool) {
	var out model.TailscaleTelemetry
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return out, false
	}
	if idx := bytes.IndexByte(trimmed, '{'); idx > 0 {
		trimmed = trimmed[idx:]
	}
	var parsed struct {
		Version      string `json:"Version"`
		BackendState string `json:"BackendState"`
		Self         struct {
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
	if len(parsed.Self.TailscaleIPs) > 0 {
		out.IP = parsed.Self.TailscaleIPs[0]
	}
	peers := make([]model.TailscalePeerInfo, 0, len(parsed.Peer))
	for key, p := range parsed.Peer {
		curAddr := strings.TrimSpace(p.CurAddr)
		direct := p.Online && curAddr != ""
		if p.Online {
			if curAddr != "" {
				out.DirectPeers++
			} else {
				out.RelayPeers++
			}
		}
		host := strings.TrimSpace(p.HostName)
		if host == "" {
			if dns := strings.TrimSpace(p.DNSName); dns != "" {
				host = strings.Split(dns, ".")[0]
			}
		}
		if host == "" {
			host = key
			if len(host) > 12 {
				host = host[:12]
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
		peers = append(peers, model.TailscalePeerInfo{
			HostName: host,
			OS:       strings.TrimSpace(p.OS),
			IP:       ip,
			Online:   p.Online,
			Active:   p.Active,
			Direct:   direct,
			Relay:    strings.TrimSpace(p.Relay),
			LastSeen: lastSeen,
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

// ReadTailscaleViaExec queries `tailscale status --json` inside a running Docker container
// over the Docker Engine Unix socket API with bounded timeout and response size.
func ReadTailscaleViaExec(ctx context.Context, client *http.Client, container string) (model.TailscaleTelemetry, bool) {
	if client == nil {
		return model.TailscaleTelemetry{}, false
	}
	container = strings.TrimSpace(strings.TrimPrefix(container, "/"))
	if !ContainerNameRE.MatchString(container) {
		return model.TailscaleTelemetry{}, false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	execCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	createBody := `{"AttachStdout":true,"AttachStderr":false,"Tty":false,"Cmd":["tailscale","status","--json"]}`
	createURL := "http://docker/containers/" + url.PathEscape(container) + "/exec"
	req, err := http.NewRequestWithContext(execCtx, http.MethodPost, createURL, strings.NewReader(createBody))
	if err != nil {
		return model.TailscaleTelemetry{}, false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return model.TailscaleTelemetry{}, false
	}
	createRaw, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	_ = resp.Body.Close()
	if readErr != nil || resp.StatusCode >= 400 {
		return model.TailscaleTelemetry{}, false
	}
	var created struct {
		ID string `json:"Id"`
	}
	if err := json.Unmarshal(createRaw, &created); err != nil || !ContainerIDRE.MatchString(created.ID) {
		return model.TailscaleTelemetry{}, false
	}

	startURL := "http://docker/exec/" + url.PathEscape(created.ID) + "/start"
	startReq, err := http.NewRequestWithContext(execCtx, http.MethodPost, startURL, strings.NewReader(`{"Detach":false,"Tty":false}`))
	if err != nil {
		return model.TailscaleTelemetry{}, false
	}
	startReq.Header.Set("Content-Type", "application/json")
	startResp, err := client.Do(startReq)
	if err != nil {
		return model.TailscaleTelemetry{}, false
	}
	raw, readErr := io.ReadAll(io.LimitReader(startResp.Body, tailscaleExecMaxBytes))
	_ = startResp.Body.Close()
	if readErr != nil || startResp.StatusCode >= 400 {
		return model.TailscaleTelemetry{}, false
	}
	return ParseTailscaleStatusJSON(DemuxStdout(raw))
}
