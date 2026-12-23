package policy

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"
)

type fakeBackend struct {
	mu           sync.Mutex
	avail        bool
	immune       map[string]bool
	paused       map[string]bool
	pauseCalls   []string
	resumeCalls  []string
	failPause    bool
	failVerify   bool
	failResume   bool
	rejectChange bool
}

func newFakeBackend(immune ...string) *fakeBackend {
	imm := map[string]bool{}
	for _, m := range immune {
		imm[UpperMAC(m)] = true
	}
	return &fakeBackend{
		avail:  true,
		immune: imm,
		paused: map[string]bool{},
	}
}

func (f *fakeBackend) Name() string { return "fake-miwifi" }
func (f *fakeBackend) Available() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.avail
}
func (f *fakeBackend) IsImmune(mac string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.immune[UpperMAC(mac)]
}
func (f *fakeBackend) PauseWAN(_ context.Context, mac string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := UpperMAC(mac)
	f.pauseCalls = append(f.pauseCalls, m)
	if f.failPause {
		return errors.New("router unreachable")
	}
	if !f.rejectChange {
		f.paused[m] = true
	}
	return nil
}
func (f *fakeBackend) ResumeWAN(_ context.Context, mac string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := UpperMAC(mac)
	f.resumeCalls = append(f.resumeCalls, m)
	if f.failResume {
		return errors.New("router unreachable")
	}
	if !f.rejectChange {
		delete(f.paused, m)
	}
	return nil
}
func (f *fakeBackend) VerifyPaused(_ context.Context, mac string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failVerify {
		return false, errors.New("verify failed")
	}
	return f.paused[UpperMAC(mac)], nil
}
func (f *fakeBackend) ListExternallyPaused(_ context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.paused))
	for m, ok := range f.paused {
		if ok {
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out, nil
}

func TestControlPlaneWithDeviceControlBackend(t *testing.T) {
	dir := t.TempDir()
	clk := newTestClock(100 * time.Second)
	be := newFakeBackend(tGateway)

	// Guard against any accidental nft invocation.
	nftCalled := false
	runner := &Runner{
		NFT: func(context.Context, string, ...string) ([]byte, error) {
			nftCalled = true
			return nil, errors.New("nft must never run when Backend is active")
		},
	}

	cp := NewControlPlane(ControlDeps{
		InstalledRouter: false,
		DeviceBookPath:  filepath.Join(dir, "control-devices.json"),
		Boot:            "boot-test-1",
		Uptime:          clk.now,
		TopologyFn:      testTopology,
		Runner:          runner,
		Backend:         be,
	})
	op := Operator{IP: "192.0.2.50", MAC: tOperator}
	ctx := context.Background()

	if !cp.Armed() {
		t.Fatal("expected Armed()=true when Backend.Available()==true")
	}
	// State path must NOT collide with control-devices.json.
	if filepath.Base(cp.Path()) != "ctl.json" {
		t.Fatalf("unexpected state path %q", cp.Path())
	}

	// Immune MAC rejected before calling backend.
	if err := cp.Restrict(ctx, op, tGateway, ModePause, 900); !errors.Is(err, ErrImmune) {
		t.Fatalf("expected ErrImmune for immune MAC, got %v", err)
	}

	// Disarmed when backend unavailable.
	be.mu.Lock()
	be.avail = false
	be.mu.Unlock()
	if err := cp.Restrict(ctx, op, tKid, ModePause, 900); !errors.Is(err, ErrDisarmed) {
		t.Fatalf("expected ErrDisarmed when backend unavailable, got %v", err)
	}
	be.mu.Lock()
	be.avail = true
	be.mu.Unlock()

	// Real timed pause (15m) calls PauseWAN + VerifyPaused and persists ctl.json.
	if err := cp.Restrict(ctx, op, tKid, ModePause, 900); err != nil {
		t.Fatalf("Restrict failed: %v", err)
	}
	if !be.paused[tKid] {
		t.Fatalf("expected %s paused in backend", tKid)
	}
	st := cp.Status(op)
	if !st.Available || !st.Armed || len(st.Devices) != 1 || st.Devices[0].MAC != tKid {
		t.Fatalf("unexpected status after Restrict: %+v", st)
	}

	// EmergencyFor temporarily resumes the paused device.
	if err := cp.EmergencyFor(ctx, op, tKid, 300); err != nil {
		t.Fatalf("EmergencyFor failed: %v", err)
	}
	if be.paused[tKid] {
		t.Fatalf("expected EmergencyFor to resume %s on backend", tKid)
	}

	// Advancing past emergency (301s) but before pause expiry (900s) re-pauses on Expire().
	clk.add(301 * time.Second)
	cp.Expire()
	if !be.paused[tKid] {
		t.Fatalf("expected Expire() after emergency to re-pause %s", tKid)
	}

	// Advancing past pause deadline (total > 900s) resumes on Expire().
	clk.add(650 * time.Second)
	cp.Expire()
	if be.paused[tKid] {
		t.Fatalf("expected Expire() after deadline to resume %s", tKid)
	}
	if len(cp.Status(op).Devices) != 0 {
		t.Fatalf("expected empty status after expiry, got %+v", cp.Status(op).Devices)
	}

	// Clear must resume BOTH tracked and externally-paused MACs.
	if err := cp.Restrict(ctx, op, tKid, ModePause, 0); err != nil {
		t.Fatalf("permanent Restrict failed: %v", err)
	}
	be.mu.Lock()
	be.paused[tCamera] = true // externally paused on router
	be.mu.Unlock()

	saved, err := cp.Clear(ctx)
	if err != nil || !saved {
		t.Fatalf("Clear failed: saved=%v err=%v", saved, err)
	}
	if be.paused[tKid] || be.paused[tCamera] {
		t.Fatalf("expected Clear to unpause both tracked and external devices: %+v", be.paused)
	}

	// Release can also unpause an externally-paused device not in ctl.json.
	be.mu.Lock()
	be.paused[tTV] = true
	be.mu.Unlock()
	if err := cp.Release(ctx, op, tTV); err != nil {
		t.Fatalf("Release external device failed: %v", err)
	}
	if be.paused[tTV] {
		t.Fatalf("expected Release to unpause externally paused %s", tTV)
	}

	// Read-back failure must rollback cleanly and leave St unchanged.
	be.mu.Lock()
	be.rejectChange = true
	be.mu.Unlock()
	if err := cp.Restrict(ctx, op, tKid, ModePause, 0); err == nil {
		t.Fatal("expected Restrict to fail on read-back mismatch")
	}
	if len(cp.Status(op).Devices) != 0 {
		t.Fatalf("expected clean rollback after read-back failure: %+v", cp.Status(op).Devices)
	}
	if nftCalled {
		t.Fatal("nft was invoked despite Backend being active")
	}
}
