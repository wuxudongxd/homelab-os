package main

import (
	"encoding/json"
	"homelab-agent/internal/model"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// rateSaveMu serializes rate-cache.json and wan-health.json writes across
// periodic recordWAN background workers and graceful shutdown flushes.
var rateSaveMu sync.Mutex

type RateSample = model.RateSample

const (
	// 40 minutes at 2 s/sample covers a 3600 CSS px plot at 3 px per sample.
	rateCapacity = 1200
	ratePollSize = 60
)

func recentRates(s []RateSample, limit int) []RateSample {
	return s[max(0, len(s)-limit):]
}

// A graceful upgrade can reuse recent samples without writing on every tick.
// Only rates and timestamps go in this private cache, never any connections.
type rateCache struct {
	WAN      []RateSample `json:"wan"`
	Mihomo   []RateSample `json:"mihomo"`
	Proxy    []RateSample `json:"proxy,omitempty"`
	WANHours []WANHour    `json:"wanHours,omitempty"`
}

func (a *Agent) saveRates() {
	if a.life.cfg.DataDir == "" {
		return
	}
	cache := a.cache.cachedTelem.Load()
	if cache == nil || cache.history == nil {
		return
	}
	snap := cache.history
	// The published snapshot goes stale while nobody is watching; the hour table does not.
	a.rates.mu.Lock()
	hours := append([]WANHour(nil), a.rates.wanHours...)
	a.rates.mu.Unlock()
	raw, err := json.Marshal(rateCache{
		WAN: snap.WANRates, Mihomo: snap.Mihomo.Rates,
		Proxy: snap.Mihomo.ProxyRates, WANHours: hours,
	})
	if err != nil {
		log.Printf("saveRates marshal failed: %v", err)
		return
	}
	rateSaveMu.Lock()
	err = atomicWriteFile(filepath.Join(a.life.cfg.DataDir, "rate-cache.json"), raw, 0o644)
	rateSaveMu.Unlock()
	if err != nil {
		log.Printf("saveRates write failed: %v", err)
	}
	a.saveWANHours(hours)
}

func (a *Agent) saveWANHours(hours []WANHour) {
	if len(hours) == 0 || a.life.cfg.DataDir == "" {
		return
	}
	raw, err := json.Marshal(hours)
	if err != nil {
		log.Printf("saveWANHours marshal failed: %v", err)
		return
	}
	rateSaveMu.Lock()
	err = atomicWriteFile(filepath.Join(a.life.cfg.DataDir, "wan-health.json"), raw, 0o644)
	rateSaveMu.Unlock()
	if err != nil {
		log.Printf("saveWANHours write failed: %v", err)
	}
}

func sanitizeWANHours(hours []WANHour, nowMs int64) []WANHour {
	if len(hours) == 0 {
		return nil
	}
	curHour := nowMs / 3600000
	out := make([]WANHour, 0, len(hours))
	var lastHour int64
	for _, h := range hours {
		if h.Hour <= curHour-24 || h.Hour > curHour || h.Hour <= lastHour {
			continue
		}
		if h.Samples <= 0 || h.Online < 0 || h.Online > h.Samples || h.MaxLatency < 0 {
			continue
		}
		out = append(out, h)
		lastHour = h.Hour
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (a *Agent) restoreRates() {
	defer func() {
		if site := a.siteConfig(); site != nil && site.IsFNOS() && site.MiWiFi.Enabled {
			setMiWiFiRateSink(func(at time.Time, upBytesSec, downBytesSec int64) {
				if upBytesSec < 0 || downBytesSec < 0 {
					return
				}
				ts := at.UnixMilli()
				a.rates.mu.Lock()
				if n := len(a.rates.wanRates); n > 0 && ts <= a.rates.wanRates[n-1].At {
					ts = a.rates.wanRates[n-1].At + 1
				}
				a.rates.wanRates = append(recentRates(a.rates.wanRates, rateCapacity-1), RateSample{
					At:   ts,
					Up:   upBytesSec,
					Down: downBytesSec,
				})
				a.rates.mu.Unlock()
			})
		}
	}()
	now := time.Now().UnixMilli()
	// Always restore 24h WAN health history independently (survives power loss & restarts!)
	var restoredHours []WANHour
	whFile := filepath.Join(a.life.cfg.DataDir, "wan-health.json")
	if info, err := os.Lstat(whFile); err == nil && info.Mode().IsRegular() && info.Size() <= 64*1024 {
		if raw, err := os.ReadFile(whFile); err == nil {
			var savedHours []WANHour
			if json.Unmarshal(raw, &savedHours) == nil {
				restoredHours = sanitizeWANHours(savedHours, now)
			}
		}
	}
	if len(restoredHours) > 0 {
		a.rates.mu.Lock()
		a.rates.wanHours = restoredHours
		a.rates.mu.Unlock()
	}

	file := filepath.Join(a.life.cfg.DataDir, "rate-cache.json")
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 256*1024 {
		return
	}
	raw, err := os.ReadFile(file)
	var saved rateCache
	if err != nil || json.Unmarshal(raw, &saved) != nil {
		return
	}
	restore := func(samples []RateSample) []RateSample {
		if len(samples) == 0 || now-samples[len(samples)-1].At > 60000 {
			return nil
		}
		samples = recentRates(samples, rateCapacity)
		var last int64
		for _, s := range samples {
			if s.At <= last || s.At > now || s.Up < 0 || s.Down < 0 {
				return nil
			}
			last = s.At
		}
		return samples
	}
	restoredWAN := restore(saved.WAN)
	var fallbackHours []WANHour
	if len(saved.WANHours) > 0 {
		fallbackHours = sanitizeWANHours(saved.WANHours, now)
	}
	a.rates.mu.Lock()
	if len(a.rates.wanHours) == 0 && len(fallbackHours) > 0 {
		a.rates.wanHours = fallbackHours
	}
	a.rates.wanRates = restoredWAN
	a.rates.mu.Unlock()
	// Called before starting the sampler goroutines.
	summary := a.sub.traffic.LatestSummary()
	summary.Rates = restore(saved.Mihomo)
	summary.ProxyRates = restore(saved.Proxy)
	summary.ProxyRatePending = len(summary.ProxyRates) > 0
}

func appendRate(series []RateSample, now time.Time, dt float64, tx, rx, prevTx, prevRx uint64) []RateSample {
	if dt < 0.2 || dt > 6 || tx < prevTx || rx < prevRx {
		return nil
	}
	series = recentRates(series, rateCapacity-1)
	return append(series, RateSample{At: now.UnixMilli(), Up: int64(float64(tx-prevTx)/dt + .5), Down: int64(float64(rx-prevRx)/dt + .5)})
}

type trafficTotals = model.TrafficTotals

// mihomoTotals24h returns the last 24h Mihomo-observed proxy vs direct bytes strictly from
// Mihomo's own traffic buckets (never mixed with upstream router WAN counters).
func (tc *TrafficCollector) mihomoTotals24h(now time.Time) (proxyBytes, directBytes uint64, ok bool) {
	if tc == nil {
		return 0, 0, false
	}
	cutoff := now.Truncate(time.Minute).Add(-24 * time.Hour).Unix()
	tc.mu.RLock()
	defer tc.mu.RUnlock()
	seen := false
	add := func(b *TrafficMinuteBucket) {
		if b == nil || b.MinuteUnix < cutoff {
			return
		}
		seen = true
		proxyBytes += b.ProxyDown + b.ProxyUp
		directBytes += b.DirectDown + b.DirectUp
	}
	for _, b := range tc.sealed {
		add(b)
	}
	add(tc.current)
	return proxyBytes, directBytes, seen
}

// Use the same minute boundary and unfiltered counters as 24h analytics.
// The live header needs neither domain rankings nor another client poll.
func (tc *TrafficCollector) totals24h(now time.Time) *trafficTotals {
	cutoff := now.Truncate(time.Minute).Add(-24 * time.Hour).Unix()
	tc.mu.RLock()
	defer tc.mu.RUnlock()
	if site := activeSite(); site != nil && site.IsFNOS() {
		down, up, ok := miwifiTraffic24hTotal()
		if !ok {
			return nil
		}
		var proxy uint64
		addProxy := func(b *TrafficMinuteBucket) {
			if b != nil && b.MinuteUnix >= cutoff {
				proxy += b.ProxyDown + b.ProxyUp
			}
		}
		for _, b := range tc.sealed {
			addProxy(b)
		}
		addProxy(tc.current)
		return &trafficTotals{Total: down + up, Proxy: proxy}
	}
	var totals trafficTotals
	seen := false
	add := func(b *TrafficMinuteBucket) {
		if b == nil || b.MinuteUnix < cutoff {
			return
		}
		seen = true
		totals.Proxy += b.ProxyDown + b.ProxyUp
		totals.Total += b.ProxyDown + b.ProxyUp + b.DirectDown + b.DirectUp
	}
	for _, b := range tc.sealed {
		add(b)
	}
	add(tc.current)
	if !seen {
		return nil
	}
	return &totals
}

type WANHour = model.WANHour

func (a *Agent) recordWAN(t int64, sys SystemTelemetry) []WANHour {
	if !a.rates.wanProbeAt.IsZero() && a.rates.wanProbeOnline != sys.WanOnline {
		label := "WAN 断线"
		if sys.WanOnline {
			label = "WAN 已恢复"
		}
		a.sub.notify.publish("wan", "wan", label, "")
	}
	var lat float64
	if sys.WanLatencyMs != nil {
		lat = *sys.WanLatencyMs
	}
	a.rates.wanProbeAt, a.rates.wanProbeOnline, a.rates.wanLatencyMs = time.UnixMilli(t), sys.WanOnline, lat
	hour := t / 3600000
	for len(a.rates.wanHours) > 0 && a.rates.wanHours[0].Hour <= hour-24 {
		a.rates.wanHours = a.rates.wanHours[1:]
	}
	rolled := false
	if len(a.rates.wanHours) == 0 || a.rates.wanHours[len(a.rates.wanHours)-1].Hour != hour {
		a.rates.wanHours = append(a.rates.wanHours, WANHour{Hour: hour})
		rolled = true
	}
	h := &a.rates.wanHours[len(a.rates.wanHours)-1]
	h.Samples++
	if sys.WanOnline {
		h.Online++
	}
	if sys.WanLatencyMs != nil {
		h.MaxLatency = maxFloat(h.MaxLatency, *sys.WanLatencyMs)
	}
	// Persist on hour rollover or roughly every 5 minutes (20 x 15s samples) so restarts/reboots never lose 24h health
	if rolled || h.Samples == 1 || h.Samples%20 == 0 {
		snapshot := append([]WANHour(nil), a.rates.wanHours...)
		a.startWorker(func() { a.saveWANHours(snapshot) })
	}
	return a.rates.wanHours
}

// /connections may omit memory entirely. Only report the local process RSS
// when a single matching process can be identified.
func mihomoRSS() float64 {
	out, err := cmdOutputTimeout(time.Second, "pidof", "mihomo")
	ids := strings.Fields(string(out))
	if err != nil || len(ids) != 1 {
		return 0
	}
	pid, err := strconv.Atoi(ids[0])
	if err != nil || pid < 1 {
		return 0
	}
	status, err := os.ReadFile(filepath.Join("/proc", ids[0], "status"))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(status), "\n") {
		if !strings.HasPrefix(line, "VmRSS:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[2] == "kB" {
			kb, _ := strconv.ParseUint(fields[1], 10, 64)
			return round1(float64(kb) / 1024)
		}
	}
	return 0
}

// Compact snapshots omit the proxy catalog. Keep just the group selections
// so the Network page can still resolve the same exit as Proxy.
func groupSelections(proxies map[string]json.RawMessage) map[string]string {
	selections := make(map[string]string)
	for name, raw := range proxies {
		var p struct {
			Now string `json:"now"`
		}
		if json.Unmarshal(raw, &p) == nil && p.Now != "" {
			selections[name] = p.Now
		}
	}
	return selections
}
