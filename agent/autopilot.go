package main

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"homelab-agent/internal/autopilot"
	"homelab-agent/internal/config"
)

const (
	autopilotModePaused = autopilot.ModePaused
	wanISPCacheTTL      = autopilot.WanISPCacheTTL
)

type (
	AutopilotDecisionEvent = autopilot.DecisionEvent
	wanISPCache            = autopilot.WanISPCache
)

type ProxyAutopilot struct {
	*autopilot.Engine
	onEvent      func(AutopilotDecisionEvent)
	mode         string
	probing      atomic.Bool
	cycleSeq     uint64
	prober       autopilot.Prober
	mu           sync.Mutex
	frozen       bool
	freezeReason string
}

func NewProxyAutopilot(dataDir string, topology config.AutopilotConfig) *ProxyAutopilot {
	ap := &ProxyAutopilot{}
	ap.Engine = autopilot.New(dataDir, topology, autopilot.Deps{
		OnEvent: func(ev autopilot.DecisionEvent) {
			if ap.onEvent != nil {
				ap.onEvent(ev)
			}
		},
	})
	return ap
}

func (ap *ProxyAutopilot) Run(ctx context.Context, a *Agent) {
	ap.Engine.SetDeps(a.autopilotDeps(ap.onEvent))
	ap.Engine.Run(ctx)
}

func (a *Agent) autopilotDeps(onEvent func(AutopilotDecisionEvent)) autopilot.Deps {
	return autopilot.Deps{
		MihomoReq: (opsBridge{a}).mihomoReq,
		IsWANDown: func() bool {
			a.rates.mu.Lock()
			defer a.rates.mu.Unlock()
			return a.rates.lineDown(time.Now())
		},
		TryAcquireBandwidth: func() bool {
			return autopilot.TryAcquireBandwidthSlot(&a.ops.speedMu, &a.ops.speedTesting, a.ops.proxyTestSem)
		},
		ReleaseBandwidth:  func() { autopilot.ReleaseBandwidthSlot(a.ops.proxyTestSem) },
		RefreshMihomoMeta: (opsBridge{a}).refreshMihomoMeta,
		PublishTelemetry:  a.publishTelemetryOnce,
		OnEvent:          onEvent,
		SpeedTestGroup:   a.siteConfig().SpeedTest.ProxyGroup,
		MihomoConfigPath: a.siteConfig().Mihomo.ConfigPath,
	}
}

func (a *Agent) acquireWANBandwidthSlot(ctx context.Context) bool {
	return autopilot.AcquireWANBandwidthSlot(ctx, &a.ops.speedMu, &a.ops.speedTesting, a.ops.proxyTestSem)
}

func (a *Agent) releaseWANBandwidthSlot() {
	autopilot.ReleaseWANBandwidthSlot(&a.ops.speedMu, &a.ops.speedTesting, a.ops.proxyTestSem)
}

func (a *Agent) resolveWanISP(wanIP string) (string, string, string) {
	return autopilot.ResolveWanISP(a.life.ctx, a.life.cfg.DataDir, wanIP, &a.rates.mu, &a.rates.wanISPCache, &a.rates.wanISPAttempts)
}
