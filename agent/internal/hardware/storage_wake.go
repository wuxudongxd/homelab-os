package hardware

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/httpx"
)

// BlockStat holds kernel block I/O counters read from /sys/block/<dev>/stat.
type BlockStat struct {
	ReadIOs      uint64 `json:"readIos"`
	ReadSectors  uint64 `json:"readSectors"`
	WriteIOs     uint64 `json:"writeIos"`
	WriteSectors uint64 `json:"writeSectors"`
	InFlight     uint64 `json:"inFlight"`
}

// ParseBlockStat parses a Linux /sys/block/<dev>/stat line.
func ParseBlockStat(s string) (BlockStat, bool) {
	f := strings.Fields(s)
	if len(f) < 9 {
		return BlockStat{}, false
	}
	var v [9]uint64
	for i := range v {
		n, err := strconv.ParseUint(f[i], 10, 64)
		if err != nil {
			return BlockStat{}, false
		}
		v[i] = n
	}
	return BlockStat{ReadIOs: v[0], ReadSectors: v[2], WriteIOs: v[4], WriteSectors: v[6], InFlight: v[8]}, true
}

// WakeEvent records one spin-up or post-silence I/O wake of the data disk.
type WakeEvent struct {
	Ts       int64    `json:"ts"`
	Reads    uint64   `json:"reads"`
	Writes   uint64   `json:"writes"`
	ReadKB   uint64   `json:"readKb"`
	WriteKB  uint64   `json:"writeKb"`
	Holders  []string `json:"holders"` // processes with the volume open when it woke
	Internal string   `json:"internal,omitempty"`
	// Inferred: the drive never reported standby. It was only assumed asleep
	// after a long silence, so this may not have been a real spin-up.
	Inferred bool `json:"inferred,omitempty"`
}

// WakeState holds the lock-protected state of a disk wake tracer.
type WakeState struct {
	StatPath  string
	ProcRoot  string
	Mount     string
	Prev      BlockStat
	HavePrev  bool
	Awake     bool
	Inferred  bool
	LastIO    time.Time
	QuietFrom time.Time
	SampledAt time.Time
	Events    []WakeEvent
	OwnReason string
	OwnFrom   time.Time
	OwnUntil  time.Time
	OwnStart  BlockStat
	OwnValid  bool
}

// WakeTracer tracks spin-ups of a spinning data disk via kernel counters only.
type WakeTracer struct {
	Mu    sync.Mutex
	State WakeState
}

// VolumeHolders returns sorted process names whose cwd or open fds lie under mount.
func VolumeHolders(procRoot, mount string) []string {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil
	}
	found := map[string]bool{}
	for i, e := range entries {
		if i > 8192 || len(found) >= 8 {
			break
		}
		pid := e.Name()
		if pid == "" || pid[0] < '0' || pid[0] > '9' {
			continue
		}
		base := filepath.Join(procRoot, pid)
		on := false
		if cwd, err := os.Readlink(base + "/cwd"); err == nil && IsSubpath(mount, cwd) {
			on = true
		}
		if !on {
			fds, _ := os.ReadDir(base + "/fd")
			for j, fd := range fds {
				if j > 512 {
					break
				}
				if target, err := os.Readlink(base + "/fd/" + fd.Name()); err == nil && IsSubpath(mount, target) {
					on = true
					break
				}
			}
		}
		if on {
			if name := ClipText(ReadTrim(base+"/comm"), 32); name != "" {
				found[name] = true
			}
		}
	}
	out := make([]string, 0, len(found))
	for name := range found {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// ReadWakeStat reads the current BlockStat from statPath without acquiring any lock.
func ReadWakeStat(statPath string) (BlockStat, bool) {
	raw, err := os.ReadFile(statPath)
	if err != nil {
		return BlockStat{}, false
	}
	return ParseBlockStat(string(raw))
}

func (s *WakeState) ownIO(cur BlockStat) bool {
	return s.OwnValid && (cur.ReadIOs > s.OwnStart.ReadIOs || cur.WriteIOs > s.OwnStart.WriteIOs)
}

// MarkOwn records the start of an intentional HomeLab read of the spinning disk.
func (s *WakeState) MarkOwn(start BlockStat, ok bool, reason string, d time.Duration, now time.Time) {
	s.OwnStart, s.OwnValid = start, ok
	s.OwnReason, s.OwnFrom = reason, now
	s.OwnUntil = now.Add(d)
}

// EndOwn releases or extends an intentional read claim when the operation finishes.
func (s *WakeState) EndOwn(cur BlockStat, ok bool, reason string, success bool, now time.Time) {
	if s.OwnReason != reason {
		return
	}
	s.OwnUntil = now
	if success && ok && s.HavePrev && s.ownIO(cur) && (cur.ReadIOs > s.Prev.ReadIOs || cur.WriteIOs > s.Prev.WriteIOs) {
		s.OwnUntil = s.OwnUntil.Add(UsageOwnGrace)
	} else {
		s.OwnReason = ""
	}
}

// SampleLocked evaluates one sysfs counter observation while holding the caller's mutex.
// When an event is returned, the caller should unlock, collect VolumeHolders, relock,
// and call CommitEvent.
func (s *WakeState) SampleLocked(cur BlockStat, ok bool, now time.Time, power string) *WakeEvent {
	if !ok {
		s.HavePrev = false
		return nil
	}
	s.SampledAt = now
	// Any counter going backwards is a wrap or reset: start the baseline over.
	if !s.HavePrev || cur.ReadIOs < s.Prev.ReadIOs || cur.WriteIOs < s.Prev.WriteIOs ||
		cur.ReadSectors < s.Prev.ReadSectors || cur.WriteSectors < s.Prev.WriteSectors {
		s.Prev, s.HavePrev = cur, true
		s.Awake, s.Inferred = power != "standby", false
		s.QuietFrom = now
		return nil
	}
	reads, writes := cur.ReadIOs-s.Prev.ReadIOs, cur.WriteIOs-s.Prev.WriteIOs
	rkb, wkb := (cur.ReadSectors-s.Prev.ReadSectors)/2, (cur.WriteSectors-s.Prev.WriteSectors)/2
	s.Prev = cur
	if reads+writes == 0 {
		quiet := now.Sub(s.QuietFrom)
		switch {
		case power == "active":
			s.Awake, s.Inferred = true, false
			s.QuietFrom = now
		case !s.Awake:
			if power == "standby" {
				s.Inferred = false // the drive has confirmed it since
			}
		case power == "standby" && quiet > 90*time.Second:
			s.Awake, s.Inferred = false, false
		case power != "standby" && quiet > 20*time.Minute:
			s.Awake, s.Inferred = false, true
		}
		return nil
	}
	s.LastIO, s.QuietFrom = now, now
	if s.Awake {
		return nil
	}
	s.Awake = true
	ev := WakeEvent{Ts: now.UnixMilli(), Reads: reads, Writes: writes, ReadKB: rkb, WriteKB: wkb, Inferred: s.Inferred}
	s.Inferred = false
	if !now.Before(s.OwnFrom) && now.Before(s.OwnUntil) && s.ownIO(cur) {
		ev.Internal = s.OwnReason
	}
	return &ev
}

// CommitEvent records a completed WakeEvent at the head of the bounded history ring.
func (s *WakeState) CommitEvent(ev *WakeEvent) {
	if ev.Holders == nil {
		ev.Holders = []string{}
	}
	s.Events = append([]WakeEvent{*ev}, s.Events...)
	if len(s.Events) > 50 {
		s.Events = s.Events[:50]
	}
}

// SnapshotPayload builds the JSON payload for /api/v1/tools/storage/wake.
func (s WakeState) SnapshotPayload(power string) map[string]any {
	out := map[string]any{"state": power, "events": append([]WakeEvent{}, s.Events...)}
	if s.HavePrev {
		out["stat"] = s.Prev
		out["sampledAt"] = s.SampledAt.UnixMilli()
	}
	if !s.LastIO.IsZero() {
		out["lastIoAt"] = s.LastIO.UnixMilli()
	}
	return out
}

// WakeMirror binds caller-owned fields and mutex to WakeState transitions.
type WakeMirror struct {
	Mu        *sync.Mutex
	StatPath  string
	ProcRoot  string
	Mount     string
	Prev      *BlockStat
	HavePrev  *bool
	Awake     *bool
	Inferred  *bool
	LastIO    *time.Time
	QuietFrom *time.Time
	OwnReason *string
	OwnUntil  *time.Time
}

func (m WakeMirror) syncFrom(s *WakeState) {
	*m.Prev, *m.HavePrev, *m.Awake, *m.Inferred = s.Prev, s.HavePrev, s.Awake, s.Inferred
	*m.LastIO, *m.QuietFrom, *m.OwnReason, *m.OwnUntil = s.LastIO, s.QuietFrom, s.OwnReason, s.OwnUntil
}

// RunMarkOwn reads the current stat baseline and records an intentional disk read under m.Mu.
func (s *WakeState) RunMarkOwn(m WakeMirror, reason string, d time.Duration) {
	st, ok := ReadWakeStat(m.StatPath)
	m.Mu.Lock()
	s.MarkOwn(st, ok, reason, d, time.Now())
	m.syncFrom(s)
	m.Mu.Unlock()
}

// RunEndOwn completes an intentional disk read claim under m.Mu.
func (s *WakeState) RunEndOwn(m WakeMirror, reason string, okRun bool) {
	st, ok := ReadWakeStat(m.StatPath)
	m.Mu.Lock()
	s.EndOwn(st, ok, reason, okRun, time.Now())
	m.syncFrom(s)
	m.Mu.Unlock()
}

// Sample reads m.StatPath, detects a wake transition under m.Mu, resolves holders unlocked, and commits the event.
func (s *WakeState) Sample(m WakeMirror, now time.Time, power string) *WakeEvent {
	cur, ok := ReadWakeStat(m.StatPath)
	m.Mu.Lock()
	s.HavePrev = *m.HavePrev
	ev := s.SampleLocked(cur, ok, now, power)
	m.syncFrom(s)
	m.Mu.Unlock()
	if ev == nil {
		return nil
	}
	ev.Holders = VolumeHolders(m.ProcRoot, m.Mount)
	m.Mu.Lock()
	s.CommitEvent(ev)
	m.syncFrom(s)
	m.Mu.Unlock()
	return ev
}

// FormatWakeAudit formats the audit summary and structured fields for a WakeEvent.
func FormatWakeAudit(ev *WakeEvent) (string, map[string]string) {
	fields := map[string]string{
		"reads":   strconv.FormatUint(ev.Reads, 10),
		"writes":  strconv.FormatUint(ev.Writes, 10),
		"holders": strings.Join(ev.Holders, ", "),
		"homelab": ev.Internal,
	}
	summary := "机械盘被唤醒"
	if ev.Inferred {
		// Never seen in standby: a long silence ended, which is not proof of a spin-up.
		summary = "机械盘长时间静默后恢复读写"
		fields["inferred"] = "1"
	}
	if ev.Internal != "" {
		summary += "（" + ev.Internal + "）"
	}
	return summary, fields
}

// AuditWakeEvent emits a disk audit entry when ev is non-nil.
func AuditWakeEvent(ev *WakeEvent, record func(category, level, summary string, fields map[string]string)) {
	if ev == nil || record == nil {
		return
	}
	sum, fields := FormatWakeAudit(ev)
	record("disk", "notice", sum, fields)
}

// HandleDiskWake writes the current SATA wake trace snapshot as JSON.
func HandleDiskWake(w http.ResponseWriter, r *http.Request, snapshot func() map[string]any) {
	if r.Method != http.MethodGet {
		httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	httpx.WriteJSON(w, snapshot())
}

// HandleDiskWakeState reads power, locks mu, and serves st.SnapshotPayload(power).
func HandleDiskWakeState(w http.ResponseWriter, r *http.Request, getPower func() string, mu *sync.Mutex, st *WakeState) {
	HandleDiskWake(w, r, func() map[string]any {
		power := getPower()
		mu.Lock()
		defer mu.Unlock()
		return st.SnapshotPayload(power)
	})
}

// HandleDiskWakeUnavailable reports that wake tracing is not applicable (e.g. SSD/NVMe-only host).
func HandleDiskWakeUnavailable(w http.ResponseWriter, r *http.Request) {
	HandleDiskWake(w, r, func() map[string]any {
		return map[string]any{"available": false, "state": "active", "events": []WakeEvent{}}
	})
}
