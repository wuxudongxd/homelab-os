package main

import (
	"testing"
	"time"
)

func TestHardwareHistoryRingBuffer(t *testing.T) {
	store := NewHardwareHistoryStore()
	base := time.Unix(1700000000, 0)

	f64 := func(v float64) *float64 { return &v }
	sys := SystemTelemetry{
		TempC:      f64(44.2),
		CPUPct:     f64(18.5),
		MemUsedGB:  f64(6.4),
		MemTotalGB: f64(16.0),
	}
	disks := []DiskTelemetry{
		{ID: "vol2", PhysicalDev: "nvme1n1", DriveBus: "nvme", TempC: 41.0},
		{ID: "vol1", PhysicalDev: "nvme0n1", DriveBus: "nvme", TempC: 37.5},
	}
	ioRates := map[string]diskIORate{
		"nvme0n1": {ReadMBs: 1.25, WriteMBs: 0.50},
		"nvme1n1": {ReadMBs: 2.00, WriteMBs: 1.10},
	}

	// Boot sample seeds immediately (even before disks exist).
	store.Record(base, sys, nil, nil)
	snap := store.Snapshot()
	if !snap.OK || snap.StepSec != hwHistoryStepSec || len(snap.Points) != 1 {
		t.Fatalf("unexpected boot snapshot: %+v", snap)
	}
	if snap.Points[0].CPUTempC == nil || *snap.Points[0].CPUTempC != 44.2 || snap.Points[0].MemPct == nil || *snap.Points[0].MemPct != 40.0 {
		t.Fatalf("unexpected boot metrics: %+v", snap.Points[0])
	}

	// Within the 120s window, missing NVMe temps & disk I/O backfill onto the seed point without duplicating.
	store.Record(base.Add(10*time.Second), sys, disks, ioRates)
	snap = store.Snapshot()
	if len(snap.Points) != 1 {
		t.Fatalf("expected 1 point within bucket, got %d", len(snap.Points))
	}
	p0 := snap.Points[0]
	if p0.NVMe1TempC == nil || *p0.NVMe1TempC != 37.5 || p0.NVMe2TempC == nil || *p0.NVMe2TempC != 41.0 {
		t.Fatalf("expected sorted NVMe temps (37.5 / 41.0), got %+v", p0)
	}
	if p0.DiskReadMBs == nil || *p0.DiskReadMBs != 3.25 || p0.DiskWriteMBs == nil || *p0.DiskWriteMBs != 1.6 {
		t.Fatalf("expected aggregated disk I/O (3.25 / 1.6), got %+v", p0)
	}

	// Ring capacity caps cleanly at 720 points.
	for i := 1; i <= hwHistoryCapacity+15; i++ {
		store.Record(base.Add(time.Duration(i*hwHistoryStepSec)*time.Second), sys, disks, ioRates)
	}
	snap = store.Snapshot()
	if len(snap.Points) != hwHistoryCapacity {
		t.Fatalf("expected ring capped at %d, got %d", hwHistoryCapacity, len(snap.Points))
	}
	wantFirstTs := base.Add(time.Duration(16*hwHistoryStepSec) * time.Second).Unix()
	if snap.Points[0].Ts != wantFirstTs {
		t.Fatalf("oldest ring timestamp = %d, want %d", snap.Points[0].Ts, wantFirstTs)
	}
}

func TestHardwareHistoryPersistenceRoundTrip(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().Truncate(time.Second)
	f64 := func(v float64) *float64 { return &v }
	sys := SystemTelemetry{TempC: f64(49.5), CPUPct: f64(12.0), MemUsedGB: f64(8.0), MemTotalGB: f64(16.0)}

	s1 := NewHardwareHistoryStoreAt(dir)
	s1.Record(now.Add(-4*time.Minute), sys, nil, nil)
	s1.Record(now.Add(-2*time.Minute), sys, nil, nil)
	s1.Record(now, sys, nil, nil)

	s2 := NewHardwareHistoryStoreAt(dir)
	snap := s2.Snapshot()
	if len(snap.Points) != 3 {
		t.Fatalf("expected 3 restored points after reload, got %d (%+v)", len(snap.Points), snap.Points)
	}
	if snap.Points[2].CPUTempC == nil || *snap.Points[2].CPUTempC != 49.5 {
		t.Fatalf("unexpected restored point: %+v", snap.Points[2])
	}
}
