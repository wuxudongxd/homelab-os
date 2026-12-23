package policy

import (
	"context"
	"errors"
	"log"
	"net"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/sysx"
)

// Ordinary changes serialize their journal writes. Rescue can take the kernel
// slot during any disk write. A superseded writer must never reapply its snapshot.
func (c *ControlPlane) transact(ctx context.Context, op *Operator, mutate func(st *Persist, now int64) error) error {
	if c.Backend != nil {
		return c.transactBackend(ctx, op, "", mutate)
	}
	if c.Runner == nil {
		return ErrUnavailable
	}
	// Capture the clear epoch before waiting for the journal lock. A rescue
	// clear that finishes while we are queued must invalidate this restrict.
	epoch := c.clears.Load()
	if err := c.gate.Acquire(ctx); err != nil {
		return err
	}
	defer c.finishWrite(epoch)
	if epoch != c.clears.Load() {
		return ErrBusy
	}
	c.Mu.Lock()
	prev := c.St.clone()
	c.Mu.Unlock()
	now := int64(c.uptime())
	next, _ := Prune(prev, now)
	if err := mutate(&next, now); err != nil {
		return err
	}
	if op != nil {
		next.Operator = *op
	}
	adds := false
	for _, e := range next.Entries {
		adds = adds || e.Phase == PhasePending
	}
	if adds && c.save(next) != nil {
		return errors.New("限制未能记录，未执行")
	}

	if err := c.beginApply(ctx, epoch); err != nil {
		return err
	}
	topo := c.Topology()
	now = int64(c.uptime())
	next, _ = Prune(next, now)
	out, err := c.nft(ctx, LoadTimeout, BuildCtlScript(topo, Rules(next, now)), "-f", "-")
	if err != nil {
		return c.rollback(ctx, epoch, prev, strings.TrimSpace(string(out)))
	}
	var added *Entry
	for i := range next.Entries {
		if next.Entries[i].Phase == PhasePending {
			added = &next.Entries[i]
			added.Phase = PhaseApplied
			break
		}
	}
	c.settle(next, KernelSynced)
	c.apply.Release()

	if added != nil {
		// The existing intent ticket authorizes the change. Only a successful
		// kernel readback and durable final record complete the transaction.
		appliedErr := c.save(next)
		if err := c.beginApply(context.Background(), epoch); err != nil {
			return err
		}
		if appliedErr != nil || !c.verifyLimit(context.WithoutCancel(ctx), *added) {
			return c.rollback(ctx, epoch, prev, "新限制未能确认")
		}
		next = next.clone()
		for i := range next.Entries {
			if next.Entries[i].Phase == PhaseApplied {
				next.Entries[i].Phase = PhaseConfirm
			}
		}
		c.apply.Release()
	}

	if added != nil {
		err = c.saveConfirmed(next)
		if e := c.beginApply(context.Background(), epoch); e != nil {
			return e
		}
		if err != nil {
			return c.rollback(ctx, epoch, prev, "确认记录写入失败")
		}
		c.settle(next, KernelSynced)
		c.apply.Release()
	} else {
		err = c.save(next)
	}
	// Journal failures are published as unsaved state; the kernel change itself
	// already settled. Callers such as Release must still succeed on a dead disk.
	if noteErr := c.noteSaved(epoch, err); noteErr != nil {
		log.Printf("control plane journal save failed: %v", noteErr)
	}
	return nil
}

// One timer for the nearest deadline. The kernel already released the device;
// this only removes the now-empty chains from the forward path.
func (c *ControlPlane) scheduleLocked() {
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	if c.kernel != KernelSynced {
		return
	}
	var next int64
	for _, e := range c.St.Entries {
		if e.Deadline != 0 && (next == 0 || e.Deadline < next) {
			next = e.Deadline
		}
	}
	if c.Backend != nil {
		for _, e := range c.St.Emergency {
			if e.Deadline != 0 && (next == 0 || e.Deadline < next) {
				next = e.Deadline
			}
		}
	}
	if next == 0 {
		return
	}
	wait := time.Duration(next-int64(c.uptime())) + 2*time.Second
	c.timer = time.AfterFunc(max(wait, time.Second), c.Expire)
}

// Expire prunes expired timed restrictions and cleans up now-empty kernel chains.
func (c *ControlPlane) Expire() {
	defer sysx.RecoverTask("control expiry")
	if c.Backend != nil {
		c.Mu.Lock()
		now := int64(c.uptime())
		_, changed := Prune(c.St, now)
		if !changed {
			c.scheduleLocked()
		}
		c.Mu.Unlock()
		if !changed {
			return
		}
		ctx, cancel := context.WithTimeout(c.baseContext(), 10*time.Second)
		defer cancel()
		if c.transactBackend(ctx, nil, "", func(next *Persist, now int64) error {
			*next, _ = Prune(*next, now)
			return nil
		}) == nil {
			c.recordAudit("operation", "info", "限时设备限制到期自动解除", nil)
		}
		return
	}
	c.Mu.Lock()
	now := int64(c.uptime())
	st, changed := Prune(c.St, now)
	if changed {
		c.St = st
		c.scheduleLocked()
		c.publishLocked()
	} else {
		c.scheduleLocked()
	}
	c.Mu.Unlock()
	if !changed {
		return
	}
	ctx, cancel := context.WithTimeout(c.baseContext(), 10*time.Second)
	defer cancel()
	if c.transact(ctx, nil, func(next *Persist, now int64) error {
		c.Mu.Lock()
		defer c.Mu.Unlock()
		if c.kernel != KernelSynced {
			return ErrBusy
		}
		*next, _ = Prune(c.St, now)
		return nil
	}) == nil {
		c.recordAudit("operation", "info", "限时设备限制到期自动解除", nil)
	}
}

func dropMAC(st *Persist, mac string) {
	entries := st.Entries[:0]
	for _, e := range st.Entries {
		if e.MAC != mac {
			entries = append(entries, e)
		}
	}
	st.Entries = entries
	em := st.Emergency[:0]
	for _, e := range st.Emergency {
		if e.MAC != mac {
			em = append(em, e)
		}
	}
	st.Emergency = em
	guard := st.Guard[:0]
	for _, g := range st.Guard {
		if g != mac {
			guard = append(guard, g)
		}
	}
	st.Guard = guard
}

// Restrict pauses a device or leaves it LAN only. seconds 0 is permanent.
func (c *ControlPlane) Restrict(ctx context.Context, op Operator, mac, mode string, seconds int64) error {
	mac = UpperMAC(mac)
	if mac == "" || (mode != ModePause && mode != ModeLAN) || seconds < 0 || seconds > 24*3600 {
		return errors.New("无效参数")
	}
	if !c.Armed() {
		if c.Runner == nil {
			return ErrUnavailable
		}
		return ErrDisarmed
	}
	if op.Unverified {
		return ErrOperator
	}
	if c.Topology().IsImmune(mac) || c.isBackendImmune(mac) || (op.MAC != "" && op.MAC == mac) {
		return ErrImmune
	}
	err := c.transact(ctx, &op, func(st *Persist, now int64) error {
		dropMAC(st, mac)
		if len(st.Entries)+len(st.Guard) >= MaxEntries {
			return ErrFull
		}
		e := Entry{MAC: mac, Mode: mode, Since: time.Now().Unix(), Phase: PhasePending}
		if seconds > 0 {
			e.Deadline = now + seconds*int64(time.Second)
		}
		st.Entries = append(st.Entries, e)
		return nil
	})
	if err == nil {
		c.flushConntrack(ctx, mac)
	}
	return err
}

// Release lifts every limit on one device, including retained management protection.
func (c *ControlPlane) Release(ctx context.Context, op Operator, mac string) error {
	mac = UpperMAC(mac)
	if mac == "" {
		return errors.New("无效参数")
	}
	if c.Backend != nil {
		return c.transactBackend(ctx, &op, mac, func(st *Persist, _ int64) error { dropMAC(st, mac); return nil })
	}
	return c.transact(ctx, &op, func(st *Persist, _ int64) error { dropMAC(st, mac); return nil })
}

// Emergency exempts one restricted device, or all of them, for an hour. The
// exemption is a kernel set timeout and ends without this process.
func (c *ControlPlane) Emergency(ctx context.Context, op Operator, mac string) error {
	return c.EmergencyFor(ctx, op, mac, EmergencyTTLSec)
}

// EmergencyFor exempts one restricted device, or all of them, for seconds.
func (c *ControlPlane) EmergencyFor(ctx context.Context, op Operator, mac string, seconds int64) error {
	if mac != "" {
		if mac = UpperMAC(mac); mac == "" {
			return errors.New("无效参数")
		}
	}
	if !c.Armed() {
		return ErrDisarmed
	}
	if op.Unverified {
		return ErrOperator
	}
	return c.transact(ctx, &op, func(st *Persist, now int64) error {
		deadline := now + seconds*int64(time.Second)
		var em []Timed
		hit := false
		for _, e := range st.Entries {
			if mac == "" || e.MAC == mac {
				em = append(em, Timed{MAC: e.MAC, Deadline: deadline})
				hit = true
			}
		}
		if !hit {
			return errors.New("没有受限设备")
		}
		for _, e := range st.Emergency {
			if mac != "" && e.MAC != mac {
				em = append(em, e)
			}
		}
		st.Emergency = em
		return nil
	})
}

// Clear is the kill switch and has its own path: the kernel is released and
// the result confirmed before anything is written, so a dead disk cannot keep
// a device limited.
func (c *ControlPlane) Clear(ctx context.Context) (saved bool, err error) {
	if c.Backend != nil {
		return c.clearBackend(ctx)
	}
	if c.deps.Policy6 != nil && c.Runner != nil {
		if clearFn := c.deps.Policy6().Clear; clearFn != nil {
			defer func() {
				restore, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				defer cancel()
				if e := clearFn(restore); e != nil {
					saved = false
					err = errors.Join(err, e)
				}
			}()
		}
	}
	if c.Runner == nil {
		return false, ErrUnavailable
	}
	if err := c.apply.Acquire(ctx); err != nil {
		return false, err
	}
	c.Mu.Lock()
	next := c.St.clone()
	c.Mu.Unlock()
	next, _ = Prune(next, int64(c.uptime()))
	seen := map[string]bool{}
	var guard []string
	for _, g := range next.Guard {
		if !seen[g] {
			seen[g] = true
			guard = append(guard, g)
		}
	}
	for _, e := range next.Entries {
		if !seen[e.MAC] && len(guard) < MaxEntries {
			seen[e.MAC] = true
			guard = append(guard, e.MAC)
		}
	}
	sort.Strings(guard)
	next.Entries, next.Emergency, next.Guard = nil, nil, guard

	kctx := context.WithoutCancel(ctx)
	script := BuildCtlScript(c.Topology(), Rules(next, int64(c.uptime())))
	_, loadErr := c.nft(kctx, LoadTimeout, script, "-f", "-")
	guarded := loadErr == nil && c.verifyClear(kctx, len(guard) > 0)
	if !guarded {
		if !c.openKernel(kctx) {
			c.setKernel(KernelUnknown)
			c.apply.Release()
			c.recordAudit("operation", "critical", "清空设备限制未能确认，内核状态未知", nil)
			return false, ErrKernel
		}
		next.Guard = nil
		if len(guard) != 0 {
			err = ErrGuardLost
		}
	}

	c.Mu.Lock()
	epoch := c.clears.Add(1)
	c.St, c.kernel, c.unsaved = next, KernelSynced, UnsavedLift
	c.scheduleLocked()
	c.publishLocked()
	canSave := c.gate.TryAcquire()
	c.Mu.Unlock()
	c.apply.Release()
	if !canSave {
		return false, err
	}

	done := make(chan bool, 1)
	go func() {
		defer sysx.RecoverTask("ctl_save")
		defer c.finishWrite(epoch)
		werr := c.noteSaved(epoch, c.save(next))
		if werr != nil {
			log.Printf("control plane clear journal save failed: %v", werr)
		}
		done <- werr == nil && epoch == c.clears.Load()
	}()
	select {
	case saved = <-done:
	case <-time.After(time.Second):
	case <-ctx.Done():
	case <-c.baseContext().Done():
	}
	return saved, err
}

func (c *ControlPlane) flushConntrack(ctx context.Context, mac string) {
	run := c.Runner
	if run == nil || run.Conntrack == nil {
		c.setConntrack("unavailable")
		return
	}
	var ips []string
	c.withClientMaps(func(_, _, ipToMac, _ map[string]string) {
		for ip, m := range ipToMac {
			if strings.EqualFold(m, mac) && net.ParseIP(ip) != nil && len(ips) < 16 {
				ips = append(ips, ip)
			}
		}
	})
	state := "ok"
	for _, ip := range ips {
		if run.Conntrack(ctx, ip) != nil {
			state = "failed"
		}
	}
	c.setConntrack(state)
}

func (c *ControlPlane) setConntrack(s string) {
	c.Mu.Lock()
	c.conntrack = s
	c.Mu.Unlock()
}
