package main

import (
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/model"
)

const (
	hwHistoryStepSec  = 120
	hwHistoryCapacity = 720 // 24 hours at 2-minute resolution
)

// HardwareHistoryStore maintains a 24-hour in-memory ring buffer of host thermal,
// CPU/memory, and aggregate disk I/O telemetry for mini-trend sparklines.
type HardwareHistoryStore struct {
	mu     sync.Mutex
	points []model.HardwareHistoryPoint
}

func NewHardwareHistoryStore() *HardwareHistoryStore {
	return &HardwareHistoryStore{
		points: make([]model.HardwareHistoryPoint, 0, 64),
	}
}

func extractNVMeTemps(disks []DiskTelemetry) (nvme1, nvme2 *float64) {
	type nvmeReading struct {
		key  string
		temp float64
	}
	var list []nvmeReading
	for _, d := range disks {
		if d.TempC <= 0 {
			continue
		}
		isNVMe := strings.EqualFold(d.DriveBus, "nvme") ||
			strings.Contains(strings.ToLower(d.PhysicalDev), "nvme") ||
			strings.Contains(strings.ToLower(d.Device), "nvme") ||
			strings.EqualFold(d.ID, "vol1") ||
			strings.EqualFold(d.ID, "vol2") ||
			strings.EqualFold(d.ID, "nvme")
		if !isNVMe {
			continue
		}
		key := d.PhysicalDev
		if key == "" {
			key = d.ID
		}
		list = append(list, nvmeReading{key: strings.ToLower(key), temp: round1(d.TempC)})
	}
	if len(list) == 0 {
		return nil, nil
	}
	sort.Slice(list, func(i, j int) bool { return list[i].key < list[j].key })
	// Deduplicate by physical device key.
	dedup := list[:0]
	for _, item := range list {
		if len(dedup) > 0 && dedup[len(dedup)-1].key == item.key {
			continue
		}
		dedup = append(dedup, item)
	}
	t1 := dedup[0].temp
	nvme1 = &t1
	if len(dedup) > 1 {
		t2 := dedup[1].temp
		nvme2 = &t2
	}
	return nvme1, nvme2
}

func buildHardwareHistoryPoint(now time.Time, sys SystemTelemetry, disks []DiskTelemetry, ioRates map[string]diskIORate) model.HardwareHistoryPoint {
	pt := model.HardwareHistoryPoint{Ts: now.Unix()}
	if sys.TempC != nil && *sys.TempC > 0 {
		v := round1(*sys.TempC)
		pt.CPUTempC = &v
	}
	pt.NVMe1TempC, pt.NVMe2TempC = extractNVMeTemps(disks)
	if sys.CPUPct != nil && *sys.CPUPct >= 0 {
		v := round1(*sys.CPUPct)
		pt.CPUPct = &v
	}
	if sys.MemUsedGB != nil && sys.MemTotalGB != nil && *sys.MemTotalGB > 0 {
		pct := round1((*sys.MemUsedGB / *sys.MemTotalGB) * 100.0)
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
		pt.MemPct = &pct
	}
	if len(ioRates) > 0 {
		var rSum, wSum float64
		for _, r := range ioRates {
			if r.ReadMBs >= 0 {
				rSum += r.ReadMBs
			}
			if r.WriteMBs >= 0 {
				wSum += r.WriteMBs
			}
		}
		rv := math.Round(rSum*100) / 100
		wv := math.Round(wSum*100) / 100
		pt.DiskReadMBs = &rv
		pt.DiskWriteMBs = &wv
	}
	return pt
}

// Record appends a sample on boot (first frame) and whenever at least hwHistoryStepSec has elapsed.
// Within an existing bucket, it fills any previously nil metrics (such as async disk temps on boot).
func (h *HardwareHistoryStore) Record(now time.Time, sys SystemTelemetry, disks []DiskTelemetry, ioRates map[string]diskIORate) {
	if h == nil {
		return
	}
	pt := buildHardwareHistoryPoint(now, sys, disks, ioRates)
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.points) == 0 {
		h.points = append(h.points, pt)
		return
	}
	last := &h.points[len(h.points)-1]
	if pt.Ts-last.Ts < hwHistoryStepSec {
		if last.CPUTempC == nil && pt.CPUTempC != nil {
			last.CPUTempC = pt.CPUTempC
		}
		if last.NVMe1TempC == nil && pt.NVMe1TempC != nil {
			last.NVMe1TempC = pt.NVMe1TempC
		}
		if last.NVMe2TempC == nil && pt.NVMe2TempC != nil {
			last.NVMe2TempC = pt.NVMe2TempC
		}
		if last.CPUPct == nil && pt.CPUPct != nil {
			last.CPUPct = pt.CPUPct
		}
		if last.MemPct == nil && pt.MemPct != nil {
			last.MemPct = pt.MemPct
		}
		if last.DiskReadMBs == nil && pt.DiskReadMBs != nil {
			last.DiskReadMBs = pt.DiskReadMBs
		}
		if last.DiskWriteMBs == nil && pt.DiskWriteMBs != nil {
			last.DiskWriteMBs = pt.DiskWriteMBs
		}
		return
	}
	if len(h.points) >= hwHistoryCapacity {
		copy(h.points, h.points[1:])
		h.points[len(h.points)-1] = pt
		return
	}
	h.points = append(h.points, pt)
}

func (h *HardwareHistoryStore) Snapshot() model.HardwareHistoryResponse {
	if h == nil {
		return model.HardwareHistoryResponse{OK: true, StepSec: hwHistoryStepSec, Points: []model.HardwareHistoryPoint{}}
	}
	h.mu.Lock()
	cp := make([]model.HardwareHistoryPoint, len(h.points))
	copy(cp, h.points)
	h.mu.Unlock()
	return model.HardwareHistoryResponse{
		OK:      true,
		StepSec: hwHistoryStepSec,
		Points:  cp,
	}
}

func recordHardwareHistoryFromCache(a *Agent) {
	if a == nil || a.sub.hwHistory == nil {
		return
	}
	a.cache.mu.RLock()
	sys := a.cache.cachedSystem
	disks := append([]DiskTelemetry(nil), a.cache.cachedDisks...)
	ioRates := make(map[string]diskIORate, len(a.cache.diskIORates))
	for k, v := range a.cache.diskIORates {
		ioRates[k] = v
	}
	a.cache.mu.RUnlock()
	a.sub.hwHistory.Record(time.Now(), sys, disks, ioRates)
}
