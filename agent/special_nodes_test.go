package main

import (
	"context"
	"net"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

func TestSpecialNodesTCPProbeAndARPFallback(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	tcpPort := ln.Addr().(*net.TCPAddr).Port

	calls := 0
	cache := &specialNodesCache{
		probeFn: func(ctx context.Context, ip string, port int) (bool, *float64) {
			calls++
			if ip == "127.0.0.1" {
				return probeSpecialNodeTCP(ctx, ip, port)
			}
			return false, nil
		},
		arpFn: func() map[string]string {
			return map[string]string{"192.0.2.60": "02:00:00:00:00:60"}
		},
	}

	nodes := []config.SpecialTopoNodeConfig{
		{ID: "accel", Name: "Game Box", Role: "game-accelerator", Label: "LAN Boost", IP: "127.0.0.1", Port: tcpPort},
		{ID: "arp-only", Name: "Bridge Node", Role: "bridge", IP: "192.0.2.60", MAC: "02:00:00:00:00:60", Port: 80},
		{ID: "offline", Name: "Offline Box", Role: "nas", IP: "192.0.2.61", Port: 80},
	}

	now := time.Unix(1700001000, 0)
	got := cache.refresh(context.Background(), nodes, nil, now)
	if len(got) != 3 {
		t.Fatalf("expected 3 special nodes, got %d", len(got))
	}
	if !got[0].Online || got[0].LatencyMs == nil || *got[0].LatencyMs < 0 {
		t.Fatalf("expected TCP reachable node with latency, got %+v", got[0])
	}
	if !got[1].Online || got[1].LatencyMs != nil {
		t.Fatalf("expected ARP fallback node online with nil latency, got %+v", got[1])
	}
	if got[2].Online {
		t.Fatalf("expected unreachable node offline, got %+v", got[2])
	}

	// Second call within 30s TTL hits cache with zero extra probes.
	prevCalls := calls
	_ = cache.refresh(context.Background(), nodes, nil, now.Add(10*time.Second))
	if calls != prevCalls {
		t.Fatalf("expected cache hit within 30s TTL, calls went %d -> %d", prevCalls, calls)
	}
}
