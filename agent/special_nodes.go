package main

import (
	"bufio"
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
)

const (
	specialNodesCacheTTL = 30 * time.Second
	specialNodeProbeWait = 500 * time.Millisecond
)

type specialNodesCache struct {
	mu      sync.Mutex
	cached  []model.SpecialNodeTelemetry
	fetched time.Time
	probeFn func(ctx context.Context, ip string, port int) (bool, *float64)
	arpFn   func() map[string]string
}

func probeSpecialNodeTCP(ctx context.Context, ip string, port int) (bool, *float64) {
	if port <= 0 || port > 65535 {
		port = 80
	}
	if ctx == nil {
		ctx = context.Background()
	}
	pctx, cancel := context.WithTimeout(ctx, specialNodeProbeWait)
	defer cancel()

	start := time.Now()
	d := net.Dialer{Timeout: specialNodeProbeWait}
	conn, err := d.DialContext(pctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
	elapsed := round1(float64(time.Since(start).Microseconds()) / 1000.0)
	if err == nil {
		_ = conn.Close()
		return true, &elapsed
	}
	// TCP RST (connection refused) still proves the LAN host is online and reachable.
	if errors.Is(err, syscall.ECONNREFUSED) {
		return true, &elapsed
	}
	return false, nil
}

func readProcNetARPAlive(path string) map[string]string {
	out := make(map[string]string)
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		fields := strings.Fields(sc.Text())
		if len(fields) < 4 {
			continue
		}
		ip, flags, mac := fields[0], fields[2], strings.ToUpper(fields[3])
		if flags == "0x0" || mac == "00:00:00:00:00:00" {
			continue
		}
		out[ip] = mac
	}
	return out
}

func (c *specialNodesCache) snapshot() []model.SpecialNodeTelemetry {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cached) == 0 {
		return nil
	}
	cp := make([]model.SpecialNodeTelemetry, len(c.cached))
	copy(cp, c.cached)
	return cp
}

func (c *specialNodesCache) refresh(ctx context.Context, nodes []config.SpecialTopoNodeConfig, clients []ClientTelemetry, now time.Time) []model.SpecialNodeTelemetry {
	if len(nodes) == 0 {
		c.mu.Lock()
		c.cached = nil
		c.fetched = now
		c.mu.Unlock()
		return nil
	}
	c.mu.Lock()
	if !c.fetched.IsZero() && now.Sub(c.fetched) < specialNodesCacheTTL && len(c.cached) == len(nodes) {
		cp := make([]model.SpecialNodeTelemetry, len(c.cached))
		copy(cp, c.cached)
		c.mu.Unlock()
		return cp
	}
	probe := c.probeFn
	arpReader := c.arpFn
	c.mu.Unlock()

	if probe == nil {
		probe = probeSpecialNodeTCP
	}
	if arpReader == nil {
		arpReader = func() map[string]string { return readProcNetARPAlive("/proc/net/arp") }
	}

	onlineByIP := make(map[string]bool, len(clients))
	onlineByMAC := make(map[string]bool, len(clients))
	for _, cl := range clients {
		if !cl.Online {
			continue
		}
		if cl.IP != "" {
			onlineByIP[cl.IP] = true
		}
		if cl.MAC != "" {
			onlineByMAC[strings.ToUpper(cl.MAC)] = true
		}
	}
	var arpAlive map[string]string
	arpLoaded := false

	out := make([]model.SpecialNodeTelemetry, 0, len(nodes))
	for _, cfg := range nodes {
		online, lat := probe(ctx, cfg.IP, cfg.Port)
		if !online {
			if onlineByIP[cfg.IP] || (cfg.MAC != "" && onlineByMAC[strings.ToUpper(cfg.MAC)]) {
				online = true
			} else {
				if !arpLoaded {
					arpAlive = arpReader()
					arpLoaded = true
				}
				if _, ok := arpAlive[cfg.IP]; ok {
					online = true
				}
			}
		}
		out = append(out, model.SpecialNodeTelemetry{
			ID:        cfg.ID,
			Name:      cfg.Name,
			Role:      cfg.Role,
			Label:     cfg.Label,
			IP:        cfg.IP,
			MAC:       cfg.MAC,
			Online:    online,
			LatencyMs: lat,
		})
	}

	c.mu.Lock()
	c.cached = out
	c.fetched = now
	cp := make([]model.SpecialNodeTelemetry, len(out))
	copy(cp, out)
	c.mu.Unlock()
	return cp
}
