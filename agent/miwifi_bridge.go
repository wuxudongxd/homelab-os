package main

import (
	"time"

	"homelab-agent/internal/config"
	gw "homelab-agent/internal/gateway"
	"homelab-agent/internal/miwifi"
	"homelab-agent/internal/model"
	"homelab-agent/internal/policy"
)

var miwifiRuntime miwifi.Runtime

func initMiWiFiRuntime(site *config.SiteConfig, dataDir string) {
	miwifiRuntime.Start(site, dataDir)
	if site != nil && site.IsFNOS() && site.MiWiFi.Enabled {
		gw.SetMiWiFiSource(miwifiRuntime.Snapshot, site.LANInterfaceName())
	} else {
		gw.SetMiWiFiSource(nil, "")
	}
}

func stopMiWiFiRuntime() {
	gw.SetMiWiFiSource(nil, "")
	miwifiRuntime.Stop()
}

func activeMiWiFiPoller() *miwifi.Poller {
	return miwifiRuntime.Poller()
}

func activeMiWiFiControlBackend() policy.DeviceControlBackend {
	if site := activeSite(); site != nil && site.IsFNOS() && site.MiWiFi.Enabled {
		return miwifiRuntime.ControlBackend()
	}
	return nil
}

func buildGatewayRouterTelemetry(site *config.SiteConfig) *model.GatewayRouterTelemetry {
	return miwifiRuntime.BuildGatewayRouterTelemetry(site)
}

func miwifiCapabilitySignals(site *config.SiteConfig) (configured bool, authenticated bool, hasPause bool) {
	return miwifiRuntime.CapabilitySignals(site)
}

func miwifiTraffic24hTotal() (down uint64, up uint64, ok bool) {
	return miwifiRuntime.Traffic24hTotal(time.Now())
}

func setMiWiFiRateSink(fn func(at time.Time, upBytesSec, downBytesSec int64)) {
	miwifiRuntime.SetRateSink(fn)
}

func syncMiWiFiUIActive(active bool) {
	miwifiRuntime.SetUIActive(active)
}
