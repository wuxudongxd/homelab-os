package miwifi

import (
	"encoding/json"
	"os"
	"sort"
	"sync"
	"time"

	"homelab-agent/internal/sysx"
)

const (
	wanRingWindowMinutes = 1440
	wanRingMaxFileBytes  = 256 << 10
)

// WANMinuteBucket holds observed household WAN byte deltas for one UTC minute.
type WANMinuteBucket struct {
	MinuteUnix int64  `json:"m"`
	RxBytes    uint64 `json:"rx"`
	TxBytes    uint64 `json:"tx"`
}

type wanRingFile struct {
	Version int               `json:"v"`
	Buckets []WANMinuteBucket `json:"buckets"`
}

// WANTrafficRing maintains a 1440-minute rolling 24h sum of router WAN counter deltas.
// It handles router reboots / counter resets cleanly without injecting spurious spikes.
type WANTrafficRing struct {
	mu      sync.RWMutex
	hasPrev bool
	prevRx  uint64
	prevTx  uint64
	buckets map[int64]*WANMinuteBucket
}

// NewWANTrafficRing creates an empty 24h WAN traffic delta ring.
func NewWANTrafficRing() *WANTrafficRing {
	return &WANTrafficRing{
		buckets: make(map[int64]*WANMinuteBucket, 64),
	}
}

// Observe records a cumulative WAN byte counter snapshot (from /api/misystem/status).
// The first call establishes a baseline; counter decreases (reboot/wrap) cleanly re-baseline.
func (r *WANTrafficRing) Observe(now time.Time, rxTotal, txTotal uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.hasPrev {
		r.hasPrev = true
		r.prevRx = rxTotal
		r.prevTx = txTotal
		return
	}
	if rxTotal < r.prevRx || txTotal < r.prevTx {
		// Counter reset (router reboot or 32/64-bit wrap): re-baseline without adding spike.
		r.prevRx = rxTotal
		r.prevTx = txTotal
		return
	}
	dRx := rxTotal - r.prevRx
	dTx := txTotal - r.prevTx
	r.prevRx = rxTotal
	r.prevTx = txTotal

	minUnix := now.Truncate(time.Minute).Unix()
	b := r.buckets[minUnix]
	if b == nil {
		b = &WANMinuteBucket{MinuteUnix: minUnix}
		r.buckets[minUnix] = b
	}
	b.RxBytes += dRx
	b.TxBytes += dTx
	r.pruneLocked(minUnix)
}

func (r *WANTrafficRing) pruneLocked(nowMinUnix int64) {
	cutoff := nowMinUnix - wanRingWindowMinutes*60
	for m := range r.buckets {
		if m < cutoff || m > nowMinUnix+60 {
			delete(r.buckets, m)
		}
	}
}

// Total24h returns the rolling 24-hour household WAN Rx/Tx byte totals and whether any buckets exist.
func (r *WANTrafficRing) Total24h(now time.Time) (rxBytes, txBytes uint64, ok bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	nowMin := now.Truncate(time.Minute).Unix()
	cutoff := nowMin - wanRingWindowMinutes*60
	for m, b := range r.buckets {
		if m < cutoff || m > nowMin+60 {
			continue
		}
		ok = true
		rxBytes += b.RxBytes
		txBytes += b.TxBytes
	}
	return rxBytes, txBytes, ok
}

// Buckets returns a sorted snapshot of all retained minute buckets.
func (r *WANTrafficRing) Buckets(now time.Time) []WANMinuteBucket {
	r.mu.RLock()
	defer r.mu.RUnlock()

	nowMin := now.Truncate(time.Minute).Unix()
	cutoff := nowMin - wanRingWindowMinutes*60
	out := make([]WANMinuteBucket, 0, len(r.buckets))
	for m, b := range r.buckets {
		if m < cutoff || m > nowMin+60 {
			continue
		}
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MinuteUnix < out[j].MinuteUnix })
	return out
}

// Save atomically persists retained minute buckets to path using sysx.Replace.
func (r *WANTrafficRing) Save(path string) error {
	if path == "" {
		return nil
	}
	buckets := r.Buckets(time.Now())
	if len(buckets) == 0 {
		return nil
	}
	raw, err := json.Marshal(wanRingFile{Version: 1, Buckets: buckets})
	if err != nil {
		return err
	}
	return sysx.Replace(path, raw, 0o644, false)
}

// Load restores valid non-expired minute buckets from path.
func (r *WANTrafficRing) Load(path string, now time.Time) error {
	if path == "" {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > wanRingMaxFileBytes {
		return os.ErrInvalid
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var parsed wanRingFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return err
	}

	nowMin := now.Truncate(time.Minute).Unix()
	cutoff := nowMin - wanRingWindowMinutes*60

	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range parsed.Buckets {
		if b.MinuteUnix < cutoff || b.MinuteUnix > nowMin+60 {
			continue
		}
		cp := b
		r.buckets[b.MinuteUnix] = &cp
	}
	return nil
}
