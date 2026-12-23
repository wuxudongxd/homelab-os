package policy

import (
	"context"
	"errors"
	"log"
	"net"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/sysx"
)

// DeviceControlBackend delegates per-device WAN pause/resume to an upstream router API
// instead of local nftables rules.
type DeviceControlBackend interface {
	Name() string
	Available() bool
	IsImmune(mac string) bool
	PauseWAN(ctx context.Context, mac string) error
	ResumeWAN(ctx context.Context, mac string) error
	VerifyPaused(ctx context.Context, mac string) (bool, error)
	ListExternallyPaused(ctx context.Context) ([]string, error)
}

// BackendRunner constructs a non-OpenWrt Runner that never invokes nft or etherwake.
// Wake uses pure UDP Wake-on-LAN magic packets and Neigh queries the configured LAN interface.
func BackendRunner(siteFn func() *config.SiteConfig) *Runner {
	return &Runner{
		Wake: func(_ context.Context, mac string) error {
			hw, err := net.ParseMAC(mac)
			if err != nil {
				return errors.New("无效参数")
			}
			return SendWOL(siteFn, hw)
		},
		Neigh: func(ctx context.Context, ip string) string {
			lan := "eth0"
			if siteFn != nil {
				if site := siteFn(); site != nil {
					lan = site.LANInterfaceName()
				}
			}
			out, err := sysx.Command(ctx, "ip", "neigh", "show", ip, "dev", lan).Output()
			if err != nil {
				return ""
			}
			f := strings.Fields(string(out))
			for i := 0; i+1 < len(f); i++ {
				if f[i] == "lladdr" {
					return UpperMAC(f[i+1])
				}
			}
			return ""
		},
	}
}

// enforcedPausedSet returns MACs currently held paused in st (ignoring wall-clock expiry,
// reflecting what was last applied to the backend).
func enforcedPausedSet(st Persist) map[string]bool {
	exempt := make(map[string]bool, len(st.Emergency))
	for _, em := range st.Emergency {
		if m := UpperMAC(em.MAC); m != "" {
			exempt[m] = true
		}
	}
	out := make(map[string]bool, len(st.Entries))
	for _, e := range st.Entries {
		m := UpperMAC(e.MAC)
		if m != "" && !exempt[m] {
			out[m] = true
		}
	}
	return out
}

// effectivePausedSet returns MACs that should be paused at monotonic instant now.
func effectivePausedSet(st Persist, now int64) map[string]bool {
	pruned, _ := Prune(st, now)
	return enforcedPausedSet(pruned)
}

func (c *ControlPlane) isBackendImmune(mac string) bool {
	return c.Backend != nil && c.Backend.IsImmune(mac)
}

func (c *ControlPlane) restoreBackend() {
	ctx := context.Background()
	if c.gate.Acquire(ctx) != nil {
		return
	}
	defer c.finishWrite(c.clears.Load())
	if c.apply.Acquire(ctx) != nil {
		return
	}
	defer c.apply.Release()

	c.Mu.Lock()
	prev := c.St.clone()
	c.Mu.Unlock()

	now := int64(c.uptime())
	pruned, changed := Prune(prev, now)

	if c.Backend.Available() {
		rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		prevSet := enforcedPausedSet(prev)
		nextSet := effectivePausedSet(pruned, now)
		for mac := range prevSet {
			if !nextSet[mac] {
				_ = c.Backend.ResumeWAN(rctx, mac)
			}
		}
		if len(nextSet) > 0 {
			extList, err := c.Backend.ListExternallyPaused(rctx)
			extSet := make(map[string]bool, len(extList))
			if err == nil {
				for _, m := range extList {
					extSet[UpperMAC(m)] = true
				}
			}
			for mac := range nextSet {
				if err != nil || !extSet[mac] {
					_ = c.Backend.PauseWAN(rctx, mac)
				}
			}
		}
	}

	c.settle(pruned, KernelSynced)
	if changed {
		if err := c.save(pruned); err != nil {
			log.Printf("control plane backend restore save failed: %v", err)
		}
	}
}

func (c *ControlPlane) transactBackend(ctx context.Context, op *Operator, explicitResumeMAC string, mutate func(st *Persist, now int64) error) error {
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

	var added *Entry
	for i := range next.Entries {
		if next.Entries[i].Phase == PhasePending {
			added = &next.Entries[i]
			break
		}
	}
	if added != nil && c.save(next) != nil {
		return errors.New("限制未能记录，未执行")
	}

	if err := c.beginApply(ctx, epoch); err != nil {
		return err
	}
	kctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()

	toPause, toResume := diffBackendTargets(prev, next, now, added, explicitResumeMAC)
	pausedNow, err := c.applyBackendDelta(kctx, toPause, toResume)
	if err != nil {
		for _, m := range pausedNow {
			_ = c.Backend.ResumeWAN(kctx, m)
		}
		c.settle(prev, KernelSynced)
		c.apply.Release()
		_ = c.noteSaved(epoch, c.save(prev))
		return err
	}

	for i := range next.Entries {
		if next.Entries[i].Phase == PhasePending || next.Entries[i].Phase == PhaseApplied {
			next.Entries[i].Phase = PhaseConfirm
		}
	}

	if added != nil {
		c.apply.Release()
		saveErr := c.saveConfirmed(next)
		if e := c.beginApply(context.Background(), epoch); e != nil {
			return e
		}
		if saveErr != nil {
			_ = c.Backend.ResumeWAN(kctx, added.MAC)
			c.settle(prev, KernelSynced)
			c.apply.Release()
			_ = c.noteSaved(epoch, c.save(prev))
			return errors.New("确认记录写入失败")
		}
		c.settle(next, KernelSynced)
		c.apply.Release()
		if noteErr := c.noteSaved(epoch, nil); noteErr != nil {
			log.Printf("control plane backend journal retire failed: %v", noteErr)
		}
		return nil
	}

	c.settle(next, KernelSynced)
	c.apply.Release()
	if noteErr := c.noteSaved(epoch, c.save(next)); noteErr != nil {
		log.Printf("control plane backend journal save failed: %v", noteErr)
	}
	return nil
}

func diffBackendTargets(prev, next Persist, now int64, added *Entry, explicitResumeMAC string) (toPause, toResume []string) {
	prevSet := enforcedPausedSet(prev)
	nextSet := effectivePausedSet(next, now)
	pauseSeen := make(map[string]bool)
	resumeSeen := make(map[string]bool)

	for mac := range nextSet {
		if !prevSet[mac] || (added != nil && added.MAC == mac) {
			if !pauseSeen[mac] {
				pauseSeen[mac] = true
				toPause = append(toPause, mac)
			}
		}
	}
	for mac := range prevSet {
		if !nextSet[mac] {
			if !resumeSeen[mac] {
				resumeSeen[mac] = true
				toResume = append(toResume, mac)
			}
		}
	}
	if explicitResumeMAC != "" && !nextSet[explicitResumeMAC] && !resumeSeen[explicitResumeMAC] {
		toResume = append(toResume, explicitResumeMAC)
	}
	sort.Strings(toPause)
	sort.Strings(toResume)
	return toPause, toResume
}

func (c *ControlPlane) applyBackendDelta(ctx context.Context, toPause, toResume []string) ([]string, error) {
	var pausedNow []string
	for _, mac := range toPause {
		if err := c.Backend.PauseWAN(ctx, mac); err != nil {
			return pausedNow, err
		}
		pausedNow = append(pausedNow, mac)
		paused, err := c.Backend.VerifyPaused(ctx, mac)
		if err != nil || !paused {
			return pausedNow, errors.New("新限制未能确认")
		}
	}
	for _, mac := range toResume {
		if err := c.Backend.ResumeWAN(ctx, mac); err != nil {
			return pausedNow, err
		}
		paused, err := c.Backend.VerifyPaused(ctx, mac)
		if err != nil || paused {
			return pausedNow, errors.New("解除限制未能确认")
		}
	}
	return pausedNow, nil
}

func (c *ControlPlane) clearBackend(ctx context.Context) (saved bool, err error) {
	if err := c.apply.Acquire(ctx); err != nil {
		return false, err
	}
	c.Mu.Lock()
	next := c.St.clone()
	c.Mu.Unlock()

	kctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()

	targets := make(map[string]bool)
	for _, e := range next.Entries {
		if m := UpperMAC(e.MAC); m != "" {
			targets[m] = true
		}
	}
	for _, g := range next.Guard {
		if m := UpperMAC(g); m != "" {
			targets[m] = true
		}
	}
	if ext, listErr := c.Backend.ListExternallyPaused(kctx); listErr == nil {
		for _, m := range ext {
			if norm := UpperMAC(m); norm != "" {
				targets[norm] = true
			}
		}
	} else if len(targets) == 0 {
		c.apply.Release()
		return false, listErr
	}

	macs := make([]string, 0, len(targets))
	for m := range targets {
		macs = append(macs, m)
	}
	sort.Strings(macs)

	var failed []string
	for _, mac := range macs {
		if rerr := c.Backend.ResumeWAN(kctx, mac); rerr != nil {
			failed = append(failed, mac)
			continue
		}
		if paused, verr := c.Backend.VerifyPaused(kctx, mac); verr != nil || paused {
			failed = append(failed, mac)
		}
	}
	if len(failed) > 0 {
		c.setKernel(KernelUnknown)
		c.apply.Release()
		c.recordAudit("operation", "critical", "清空设备限制未能全部确认", map[string]string{"failed": strings.Join(failed, ",")})
		return false, ErrKernel
	}

	next.Entries, next.Emergency, next.Guard = nil, nil, nil
	c.Mu.Lock()
	epoch := c.clears.Add(1)
	c.St, c.kernel, c.unsaved = next, KernelSynced, UnsavedLift
	c.scheduleLocked()
	c.publishLocked()
	canSave := c.gate.TryAcquire()
	c.Mu.Unlock()
	c.apply.Release()
	if !canSave {
		return false, nil
	}

	done := make(chan bool, 1)
	go func() {
		defer sysx.RecoverTask("ctl_backend_save")
		defer c.finishWrite(epoch)
		werr := c.noteSaved(epoch, c.save(next))
		if werr != nil {
			log.Printf("control plane backend clear save failed: %v", werr)
		}
		done <- werr == nil && epoch == c.clears.Load()
	}()
	select {
	case saved = <-done:
	case <-time.After(time.Second):
	case <-ctx.Done():
	case <-c.baseContext().Done():
	}
	return saved, nil
}
