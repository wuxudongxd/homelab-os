package autopilot

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"homelab-agent/internal/sysx"
)

func (e *Engine) loadPersisted() {
	raw, err := os.ReadFile(e.path)
	if err != nil || len(raw) == 0 {
		return
	}
	var p persistedState
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	if p.Mode == ModeDryRun || p.Mode == ModeActive || p.Mode == ModePaused {
		e.mode = p.Mode
	}
	curMonth := e.now().In(cstZone).Format("2006-01")
	if p.MonthKey == curMonth {
		e.monthKey = curMonth
		for hid, b := range p.MonthlyBytes {
			if st, ok := e.hostStates[hid]; ok && b >= 0 {
				st.MonthlyBytes = b
			}
		}
	} else {
		e.monthKey = curMonth
	}
	for lid, locked := range p.LaneLocks {
		if ls, ok := e.laneStates[lid]; ok {
			ls.Locked = locked
		}
	}
	for hid, ov := range p.HostProtoOverride {
		if hst, ok := e.hostStates[hid]; ok {
			hst.ManualProtocolOverride = ov
		}
	}
	if len(p.Events) > 0 {
		if len(p.Events) > maxLogEntries {
			p.Events = p.Events[len(p.Events)-maxLogEntries:]
		}
		e.events = p.Events
	}
}

func (e *Engine) savePersistedLocked() error {
	if e.dataDir == "" {
		return nil
	}
	mb := make(map[string]int64, len(e.hostStates))
	hov := make(map[string]bool)
	for id, st := range e.hostStates {
		mb[id] = st.MonthlyBytes
		if st.ManualProtocolOverride {
			hov[id] = true
		}
	}
	locks := make(map[string]bool, len(e.laneStates))
	for id, ls := range e.laneStates {
		if ls.Locked {
			locks[id] = true
		}
	}
	p := persistedState{
		Mode:              e.mode,
		MonthKey:          e.monthKey,
		MonthlyBytes:      mb,
		LaneLocks:         locks,
		HostProtoOverride: hov,
		Events:            e.events,
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return sysx.Replace(e.path, data, 0o600, false)
}

func (e *Engine) savePersistedBestEffortLocked() {
	if err := e.savePersistedLocked(); err != nil {
		log.Printf("autopilot persist failed: %v", err)
	}
}

func (e *Engine) appendEventLocked(ev DecisionEvent) {
	if ev.Ts == 0 {
		now := e.now().In(cstZone)
		ev.Ts = now.Unix()
		ev.Time = now.Format("01-02 15:04:05")
	}
	e.events = append([]DecisionEvent{ev}, e.events...)
	if e.deps.OnEvent != nil {
		e.deps.OnEvent(ev)
	}
	if len(e.events) > maxLogEntries {
		e.events = e.events[:maxLogEntries]
	}
}

func (e *Engine) rolloverMonthLocked(now time.Time) {
	mk := now.In(cstZone).Format("2006-01")
	if e.monthKey != mk {
		e.monthKey = mk
		for _, st := range e.hostStates {
			st.MonthlyBytes = 0
			st.ReservedBytes = 0
		}
	}
}

func (e *Engine) totalCommittedAndReservedLocked() int64 {
	var sum int64
	for _, st := range e.hostStates {
		sum += st.MonthlyBytes + st.ReservedBytes
	}
	return sum
}

func (e *Engine) reserveBudgetLocked(hostID string, estimate int64) bool {
	if e.budgetPersistErr != "" {
		// P1-H: Retry disk persistence once so recovery after transient disk issue is automatic!
		if err := e.savePersistedLocked(); err != nil {
			e.budgetPersistErr = "月探测流量持久化失败，已暂停新增带宽探测: " + err.Error()
			return false
		}
		e.budgetPersistErr = ""
	}
	if estimate <= 0 {
		return true
	}
	if e.totalCommittedAndReservedLocked()+estimate > totalMonthlyCapBytes {
		return false
	}
	st, ok := e.hostStates[hostID]
	if !ok {
		return false
	}
	if st.MonthlyBytes+st.ReservedBytes+estimate > perHostMonthlyCapBytes {
		return false
	}
	st.ReservedBytes += estimate
	return true
}

func (e *Engine) reconcileBudgetAndPersistLocked(hostID string, reserved, actual int64) {
	st, ok := e.hostStates[hostID]
	if !ok {
		return
	}
	st.ReservedBytes -= reserved
	if st.ReservedBytes < 0 {
		st.ReservedBytes = 0
	}
	if actual > 0 {
		st.MonthlyBytes += actual
	}
	if err := e.savePersistedLocked(); err != nil {
		e.budgetPersistErr = "月探测流量持久化失败，已暂停新增带宽探测: " + err.Error()
	} else {
		e.budgetPersistErr = ""
	}
}

// isBusyWindowLocked is unified across scheduling AND Snapshot().
// Daytime (08:00-23:59) is busy ONLY if real user proxy traffic occurred within the last 15m!
func (e *Engine) isBusyWindowLocked(now time.Time) bool {
	if e.lastProxyBusy.IsZero() {
		return false
	}
	h := now.In(cstZone).Hour()
	if h < 8 {
		return false
	}
	return now.Sub(e.lastProxyBusy) < 15*time.Minute
}

func (e *Engine) loadNikkiProxyAuth() (string, string) {
	e.authMu.Lock()
	defer e.authMu.Unlock()
	if time.Since(e.authChecked) < 30*time.Second && e.authUser != "" {
		return e.authUser, e.authPass
	}
	e.authChecked = time.Now()
	e.mu.Lock()
	cfgPath := strings.TrimSpace(e.deps.MihomoConfigPath)
	e.mu.Unlock()
	if cfgPath == "" {
		cfgPath = "/etc/nikki/run/config.yaml"
	}
	fi, err := os.Stat(cfgPath)
	if err != nil {
		return e.authUser, e.authPass
	}
	if !e.authMtime.IsZero() && fi.ModTime().Equal(e.authMtime) && e.authUser != "" {
		return e.authUser, e.authPass
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return e.authUser, e.authPass
	}
	inAuth := false
	for _, line := range strings.Split(string(raw), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(line, "authentication:") {
			inAuth = true
			continue
		}
		if inAuth {
			if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") && trim != "" {
				break
			}
			if strings.HasPrefix(trim, "- ") {
				val := strings.Trim(strings.TrimPrefix(trim, "- "), `"' `)
				if u, p, ok := strings.Cut(val, ":"); ok {
					e.authUser = u
					e.authPass = p
					e.authMtime = fi.ModTime()
					return u, p
				}
			}
		}
	}
	return e.authUser, e.authPass
}

// ==================== PASSIVE TELEMETRY HOOK ====================

// ObservePassiveTraffic tracks ONLY real user proxy traffic (excluding probes & speedtests!)
// and resets streaks on absent ticks or gaps.
func (e *Engine) ObservePassiveTraffic(userProxyRateMbps float64, leafRatesMbps map[string]float64, gapDetected bool) {
	now := e.now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if userProxyRateMbps >= 0.05 {
		e.lastProxyBusy = now
	}
	if gapDetected {
		for leaf := range e.managedLeaves {
			e.passiveStreak[leaf] = 0
		}
		return
	}
	for leaf := range e.managedLeaves {
		if leafRatesMbps[leaf] >= 15.0 {
			e.passiveStreak[leaf]++
			if e.passiveStreak[leaf] >= 3 {
				e.passiveFastAt[leaf] = now
			}
		} else {
			e.passiveStreak[leaf] = 0
		}
	}
}

func (e *Engine) isPassiveExemptLocked(pst *ProtocolProbeState, now time.Time) bool {
	if pst == nil || !pst.WarmValid || !pst.CoreEligible || !pst.BulkEligible {
		return false
	}
	if pst.WarmAt == 0 || now.Sub(time.Unix(pst.WarmAt, 0)) >= maxPassiveSkip {
		return false
	}
	ts, ok := e.passiveFastAt[pst.NodeName]
	if !ok {
		return false
	}
	return now.Sub(ts) <= 10*time.Minute
}

// ==================== CONTROL API (IMMEDIATE ABORT + actMu BARRIER) ====================

func (e *Engine) TriggerProbeNow() {
	select {
	case e.probeNowCh <- struct{}{}:
	default:
	}
}

// SetMode immediately updates mode & bumps policyGen under mu (aborting any pending batch steps immediately!),
// then acquires actMu as a barrier so returning guarantees ZERO in-flight PUT/DELETE remain!
func (e *Engine) SetMode(mode string) error {
	if mode != ModeDryRun && mode != ModeActive && mode != ModePaused {
		return fmt.Errorf("invalid mode %q", mode)
	}

	// Step 1 (for safe modes dry_run/paused): capture prev BEFORE mutating & immediately signal abort!
	var origPrev string
	var earlyChanged bool
	if mode != ModeActive {
		e.mu.Lock()
		origPrev = e.mode
		e.policyGen++
		if e.mode != mode {
			e.mode = mode
			e.modePersistDirty = true
			earlyChanged = true
		}
		e.mu.Unlock()
	}

	// Step 2: actMu barrier drains any single in-flight PUT/verify/cleanup step!
	e.actMu.Lock()
	defer e.actMu.Unlock()

	e.mu.Lock()
	prev := e.mode
	if earlyChanged {
		prev = origPrev
	}
	if !earlyChanged && prev == mode && !e.modePersistDirty {
		e.mu.Unlock()
		return nil
	}
	e.mode = mode
	e.policyGen++
	err := e.savePersistedLocked()
	if err != nil {
		if mode == ModeActive {
			e.mode = prev
			e.policyGen++
			e.mu.Unlock()
			return fmt.Errorf("persist autopilot mode: %w", err)
		}
		e.modePersistDirty = true
		e.mu.Unlock()
		return fmt.Errorf("persist safe mode %s: %w", mode, err)
	}
	e.modePersistDirty = false
	if prev != mode {
		e.appendEventLocked(DecisionEvent{
			Kind:    "mode",
			Target:  "Autopilot",
			From:    prev,
			To:      mode,
			Reason:  "用户手动切换托管模式",
			Applied: true,
		})
		e.savePersistedBestEffortLocked()
	}
	e.mu.Unlock()

	if mode != ModePaused {
		e.TriggerProbeNow()
	}
	return nil
}

func (e *Engine) SetLaneLock(laneID string, locked bool) error {
	// Immediate abort signal when locking.
	if locked {
		e.mu.Lock()
		if ls, ok := e.laneStates[laneID]; ok {
			ls.Locked = true
			e.policyGen++
		}
		e.mu.Unlock()
	}

	e.actMu.Lock()
	defer e.actMu.Unlock()

	e.mu.Lock()
	ls, ok := e.laneStates[laneID]
	if !ok {
		e.mu.Unlock()
		return fmt.Errorf("unknown lane %q", laneID)
	}
	prevLocked := ls.Locked
	prevExt := ls.ExternalOverride
	ls.Locked = locked
	if !locked {
		ls.ExternalOverride = false
		ls.LastManagedNow = ls.LiveNow
	}
	e.policyGen++
	err := e.savePersistedLocked()
	if err != nil {
		if !locked {
			ls.Locked = prevLocked
			ls.ExternalOverride = prevExt
			e.policyGen++
		}
		e.mu.Unlock()
		return fmt.Errorf("persist lane lock: %w", err)
	}
	e.appendEventLocked(DecisionEvent{
		Kind:    "override",
		Target:  ls.GroupName,
		Reason:  map[bool]string{true: "用户锁定该车道，暂停自动切换", false: "用户解锁该车道，恢复自动托管"}[locked],
		Applied: true,
	})
	e.savePersistedBestEffortLocked()
	e.mu.Unlock()
	return nil
}

// RunExternalSelect serializes a user's manual Mihomo selector write against Autopilot's actMu
// and immediately signals policyGen abort before waiting on actMu.
func (e *Engine) RunExternalSelect(groupName, selected string, doPut func() error) error {
	e.mu.Lock()
	e.policyGen++
	e.mu.Unlock()

	e.actMu.Lock()
	defer e.actMu.Unlock()

	if err := doPut(); err != nil {
		return err
	}
	e.applyExternalSelectLocked(groupName, selected)
	return nil
}

func (e *Engine) applyExternalSelectLocked(groupName, selected string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, ls := range e.laneStates {
		if ls.GroupName == groupName {
			ls.LiveNow = selected
			ls.ExternalOverride = true
			ls.LastManagedNow = selected
			e.policyGen++
			e.appendEventLocked(DecisionEvent{
				Kind:    "override",
				Target:  groupName,
				To:      selected,
				Reason:  "检测到手动切组，自动暂停该车道托管",
				Applied: true,
			})
			e.savePersistedBestEffortLocked()
			return
		}
	}
	for _, hs := range e.hosts {
		if hs.GroupName == groupName {
			hst := e.hostStates[hs.ID]
			hst.ActiveNode = selected
			hst.LastManagedNode = selected
			hst.ManualProtocolOverride = true
			matched := false
			for _, ps := range hs.Protocols {
				if ps.NodeName == selected {
					hst.ActiveProtocol = ps.ID
					hst.UnknownLeaf = false
					matched = true
					break
				}
			}
			if !matched {
				hst.ActiveProtocol = ""
				hst.UnknownLeaf = true
				hst.Status = "config_error"
			}
			e.policyGen++
			e.appendEventLocked(DecisionEvent{
				Kind:    "override",
				Target:  groupName,
				To:      selected,
				Reason:  "检测到手动切换主机协议，已保护该主机不自动切回",
				Applied: true,
			})
			e.savePersistedBestEffortLocked()
			return
		}
	}
}

func (e *Engine) Snapshot() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()

	now := e.now()
	hosts := make([]HostState, 0, len(e.hosts))
	for _, hs := range e.hosts {
		st := e.hostStates[hs.ID]
		cp := *st
		cp.Protocols = make(map[string]*ProtocolProbeState, len(st.Protocols))
		for k, v := range st.Protocols {
			vc := *v
			cp.Protocols[k] = &vc
		}
		hosts = append(hosts, cp)
	}
	lanes := make([]LaneState, 0, len(e.lanes))
	for _, ls := range e.lanes {
		lanes = append(lanes, *e.laneStates[ls.ID])
	}
	evs := make([]DecisionEvent, len(e.events))
	copy(evs, e.events)

	var totalBytes int64
	for _, st := range e.hostStates {
		totalBytes += st.MonthlyBytes
	}
	return Snapshot{
		OK:              true,
		Mode:            e.mode,
		Frozen:          e.frozen,
		FreezeReason:    e.freezeReason,
		PersistErr:      e.budgetPersistErr,
		MonthKey:        e.monthKey,
		TotalMonthlyMB:  sysx.Round2(float64(totalBytes) / (1024 * 1024)),
		TotalCapMB:      sysx.Round1(float64(totalMonthlyCapBytes) / (1024 * 1024)),
		PerHostCapMB:    sysx.Round1(float64(perHostMonthlyCapBytes) / (1024 * 1024)),
		BudgetExhausted: e.totalCommittedAndReservedLocked() >= totalMonthlyCapBytes || e.budgetPersistErr != "",
		BusyWindow:      e.isBusyWindowLocked(now),
		Probing:         e.probing.Load(),
		LastLivenessAt:  e.lastLivenessAt,
		LastWarmAt:      e.lastWarmAt,
		Hosts:           hosts,
		Lanes:           lanes,
		Events:          evs,
	}
}
