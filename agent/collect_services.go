package main

import (
	"context"
	"encoding/json"
	"fmt"
	"homelab-agent/internal/config"
	dc "homelab-agent/internal/dockerctl"
	"homelab-agent/internal/sysx"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

func readTailscaleLive() TailscaleTelemetry {
	return readTailscaleLiveFor(nil, activeSite())
}

func readTailscaleLiveFor(dockerClient *http.Client, site *config.SiteConfig) TailscaleTelemetry {
	if site != nil && strings.TrimSpace(site.TailscaleContainer) != "" && dockerClient != nil {
		if ts, ok := dc.ReadTailscaleViaExecWithSite(context.Background(), dockerClient, site.TailscaleContainer, site); ok {
			return ts
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := sysx.Command(ctx, "tailscale", "status", "--json").Output()
	if err != nil {
		return TailscaleTelemetry{}
	}
	ts, _ := dc.ParseTailscaleStatusJSONWithSite(raw, site)
	return ts
}

func readSystemdHostServices(svcs []config.SystemdServiceCfg) []HostServiceTelemetry {
	if len(svcs) == 0 {
		return []HostServiceTelemetry{}
	}
	units := make([]string, 0, len(svcs))
	for _, s := range svcs {
		if u := strings.TrimSpace(s.Unit); u != "" {
			units = append(units, u)
		}
	}
	if len(units) == 0 {
		return []HostServiceTelemetry{}
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return []HostServiceTelemetry{}
	}
	args := append([]string{"show", "--property=Id,ActiveState,UnitFileState", "--"}, units...)
	raw, err := cmdOutputTimeout(3*time.Second, "systemctl", args...)
	type unitState struct {
		active string
		file   string
	}
	states := make(map[string]unitState, len(units))
	if err == nil {
		var curID string
		var cur unitState
		flush := func() {
			if curID != "" {
				states[curID] = cur
			}
			curID = ""
			cur = unitState{}
		}
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				flush()
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			switch k {
			case "Id":
				curID = v
			case "ActiveState":
				cur.active = v
			case "UnitFileState":
				cur.file = v
			}
		}
		flush()
	}
	res := make([]HostServiceTelemetry, 0, len(svcs))
	for _, s := range svcs {
		st := states[s.Unit]
		res = append(res, HostServiceTelemetry{
			ID:      s.ID,
			Name:    s.Name,
			Running: st.active == "active",
			Enabled: st.file == "enabled" || st.file == "static",
		})
	}
	return res
}

func readHostServices() []HostServiceTelemetry {
	if site := activeSite(); site != nil && (site.IsFNOS() || len(site.SystemdServices) > 0) {
		return readSystemdHostServices(site.SystemdServices)
	}
	defs := []struct {
		id   string
		name string
	}{
		{"dnsmasq", "Dnsmasq DNS / DHCP"},
		{"nikki", "Mihomo（Nikki）"},
		{"tailscale", "Tailscale 外网救援"},
		{"sqm", "SQM CAKE 防膨胀"},
		{"dockerd", "Docker 引擎"},
		{"uhttpd", "LuCI 管理后台"},
		{"dropbear", "Dropbear SSH"},
	}
	var res []HostServiceTelemetry
	for _, d := range defs {
		initPath := "/etc/init.d/" + d.id
		if _, err := os.Stat(initPath); err != nil {
			continue
		}
		running := false
		if out, err := cmdCombinedTimeout(3*time.Second, initPath, "status"); err == nil {
			if strings.Contains(strings.ToLower(string(out)), "running") {
				running = true
			}
		}
		enabled := cmdRunTimeout(3*time.Second, initPath, "enabled") == nil
		res = append(res, HostServiceTelemetry{
			ID:      d.id,
			Name:    d.name,
			Running: running,
			Enabled: enabled,
		})
	}
	return res
}

func detectWanL3Device() string {
	if site := activeSite(); site != nil && site.IsFNOS() {
		return ""
	}
	if dev := currentWanDevice(); dev != "" {
		return dev
	}
	return "pppoe-wan"
}

// SQM writes require the device reported by the router, never a guessed name.
func currentWanDevice() string {
	if site := activeSite(); site != nil && site.IsFNOS() {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := sysx.Command(ctx, "ubus", "call", "network.interface.wan", "status").Output()
	if err == nil {
		var st struct {
			L3Device string `json:"l3_device"`
		}
		if json.Unmarshal(out, &st) == nil && st.L3Device != "" {
			return st.L3Device
		}
	}
	return ""
}

func readSQMConfig() SQMTelemetry {
	if site := activeSite(); site != nil && site.IsFNOS() {
		return SQMTelemetry{}
	}
	dev := currentWanDevice()
	if !regexpIface(dev) {
		return SQMTelemetry{}
	}
	out, err := cmdOutputTimeout(4*time.Second, "uci", "show", "sqm")
	if err != nil {
		return SQMTelemetry{}
	}
	st := parseSQMMode(string(out), dev)
	if st.Conflict != "" {
		return SQMTelemetry{}
	}
	return SQMTelemetry{Iface: st.Iface, Enabled: st.Mode != sqmOff, DownKbps: st.DownKbps, UpKbps: st.UpKbps, Qdisc: st.Qdisc}
}

func readInitdEnabled(service string) (bool, error) {
	err := cmdRunTimeout(3*time.Second, "/etc/init.d/"+service, "enabled")
	if err == nil {
		return true, nil
	}
	if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

func (a *Agent) fetchDockerStats() map[string]dockerStatSample {
	res := make(map[string]dockerStatSample)
	ctx, cancel := context.WithTimeout(a.life.ctx, 6*time.Second)
	defer cancel()
	listReq, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/json", nil)
	if err != nil {
		return res
	}
	resp, err := a.life.dockerClient.Do(listReq)
	if err != nil {
		return res
	}
	defer resp.Body.Close()
	var containers []struct {
		ID    string   `json:"Id"`
		Names []string `json:"Names"`
	}
	if json.NewDecoder(resp.Body).Decode(&containers) != nil {
		return res
	}
	activeIDs := make(map[string]struct{}, len(containers))
	type statOut struct {
		shortID string
		sample  dockerStatSample
	}
	outCh := make(chan statOut, len(containers))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, c := range containers {
		if ctx.Err() != nil {
			break
		}
		shortID := c.ID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		activeIDs[shortID] = struct{}{}
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		res[shortID] = dockerStatSample{Name: name}
		wg.Add(1)
		go func(cid, sid, cname string) {
			defer recoverTask("docker_stats")
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			sReq, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://docker/containers/%s/stats?stream=false&one-shot=true", cid), nil)
			if err != nil {
				return
			}
			sResp, err := a.life.dockerClient.Do(sReq)
			if err != nil {
				return
			}
			defer sResp.Body.Close()
			var st struct {
				MemoryStats struct {
					Usage uint64 `json:"usage"`
					Limit uint64 `json:"limit"`
					Stats struct {
						InactiveFile uint64 `json:"inactive_file"`
						Cache        uint64 `json:"cache"`
					} `json:"stats"`
				} `json:"memory_stats"`
				CPUStats struct {
					CPUUsage struct {
						TotalUsage uint64 `json:"total_usage"`
					} `json:"cpu_usage"`
					SystemCPUUsage uint64 `json:"system_cpu_usage"`
					OnlineCPUs     uint64 `json:"online_cpus"`
				} `json:"cpu_stats"`
				PreCPUStats struct {
					CPUUsage struct {
						TotalUsage uint64 `json:"total_usage"`
					} `json:"cpu_usage"`
					SystemCPUUsage uint64 `json:"system_cpu_usage"`
				} `json:"precpu_stats"`
				Networks map[string]struct {
					RxBytes uint64 `json:"rx_bytes"`
					TxBytes uint64 `json:"tx_bytes"`
				} `json:"networks"`
			}
			if json.NewDecoder(sResp.Body).Decode(&st) != nil {
				return
			}
			memUsed := st.MemoryStats.Usage
			cache := st.MemoryStats.Stats.InactiveFile
			if cache == 0 {
				cache = st.MemoryStats.Stats.Cache
			}
			if memUsed > cache {
				memUsed -= cache
			}
			var cpuPct float64
			curCPU := st.CPUStats.CPUUsage.TotalUsage
			curSys := st.CPUStats.SystemCPUUsage
			a.cache.mu.Lock()
			prev, hasPrev := a.cache.dockerPrevCPU[sid]
			a.cache.dockerPrevCPU[sid] = [2]uint64{curCPU, curSys}
			a.cache.mu.Unlock()
			if hasPrev && curCPU >= prev[0] && curSys > prev[1] {
				cpuDelta := float64(curCPU - prev[0])
				sysDelta := float64(curSys - prev[1])
				cpus := float64(st.CPUStats.OnlineCPUs)
				if cpus <= 0 {
					cpus = 4
				}
				cpuPct = round1((cpuDelta / sysDelta) * cpus * 100.0)
			} else if st.PreCPUStats.SystemCPUUsage > 0 && curCPU >= st.PreCPUStats.CPUUsage.TotalUsage && curSys > st.PreCPUStats.SystemCPUUsage {
				cpuDelta := float64(curCPU - st.PreCPUStats.CPUUsage.TotalUsage)
				sysDelta := float64(curSys - st.PreCPUStats.SystemCPUUsage)
				cpus := float64(st.CPUStats.OnlineCPUs)
				if cpus <= 0 {
					cpus = 4
				}
				cpuPct = round1((cpuDelta / sysDelta) * cpus * 100.0)
			}
			sample := dockerStatSample{
				CPUPct:     cpuPct,
				MemMB:      round1(float64(memUsed) / (1024 * 1024)),
				MemLimitMB: round1(float64(st.MemoryStats.Limit) / (1024 * 1024)),
				Name:       cname,
				Sampled:    true,
				HasNet:     len(st.Networks) > 0,
			}
			for _, n := range st.Networks {
				sample.NetRx += n.RxBytes
				sample.NetTx += n.TxBytes
			}
			outCh <- statOut{shortID: sid, sample: sample}
		}(c.ID, shortID, name)
	}
	wg.Wait()
	close(outCh)
	for item := range outCh {
		res[item.shortID] = item.sample
	}
	// Prune stale container IDs so dockerPrevCPU never grows unbounded across recreations.
	a.cache.mu.Lock()
	for id := range a.cache.dockerPrevCPU {
		if _, ok := activeIDs[id]; !ok {
			delete(a.cache.dockerPrevCPU, id)
		}
	}
	a.cache.mu.Unlock()
	(dockerBridge{a}).observeDockerStats(res)
	return res
}
