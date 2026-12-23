package main

import (
	"context"
	"maps"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"homelab-agent/internal/guardian"
	"homelab-agent/internal/policy"
)

const ctlModePause, ctlModeLAN, ctlTicketTTL, ctlUnsavedLift, ctlDevicesMaxSize, deviceVersion = policy.ModePause, policy.ModeLAN, policy.TicketTTL, policy.UnsavedLift, policy.DevicesMaxSize, policy.DeviceVersion

var (
	errCtlUnavailable, errCtlDisarmed, errCtlImmune, errCtlOperator, errCtlFull, errCtlTicket = policy.ErrUnavailable, policy.ErrDisarmed, policy.ErrImmune, policy.ErrOperator, policy.ErrFull, policy.ErrTicket
	errCtlBusy, errCtlKernel, errCtlGuardLost, rescueHost, upperMAC                           = policy.ErrBusy, policy.ErrKernel, policy.ErrGuardLost, "127.0.0.1:4443", policy.UpperMAC
	runDeviceCommand, rescueCfg                                                               = policy.RunDeviceCommand, policy.RescueConfig{Host: func() string { return rescueHost }, Site: activeSite, GuardianAlive: guardian.Alive, GuardianRestore: guardian.Restore}
)

type (
	ctlOperator           = policy.Operator
	deviceCommand         = policy.DeviceCommand
	deviceRuntime         = policy.DeviceRuntime
	devicePlan            = policy.DevicePlan
	deviceValidationError = policy.DeviceValidationError
	ctlTopology           struct{ policy.Topology }
	ctlGate               struct{ policy.Gate }
	ctlRunner             struct {
		wake func(context.Context, string) error
	}
	ctlDeviceBook struct {
		*policy.DeviceBook
		corrupt bool
	}
	controlPlane struct {
		*policy.ControlPlane
		mu      *sync.Mutex
		st      *policy.Persist
		run     *ctlRunner
		devices *ctlDeviceBook
	}
)

func (t ctlTopology) immune(m string) bool                                    { return t.IsImmune(m) }
func (g *ctlGate) acquire(c context.Context) error                            { return g.Acquire(c) }
func (g *ctlGate) release()                                                   { g.Release() }
func defaultCtlTopology() ctlTopology                                         { return ctlTopology{policy.DefaultTopology(activeSite)} }
func (c *controlPlane) armed() bool                                           { return c.Armed() }
func (c *controlPlane) topology() ctlTopology                                 { return ctlTopology{c.Topology()} }
func (c *controlPlane) observeDevices(l []ClientTelemetry)                    { c.ObserveDevices(l) }
func (c *controlPlane) operator(r *http.Request, p bool) (ctlOperator, error) { return c.Op(r, p) }
func (c *controlPlane) emergencyFor(x context.Context, o ctlOperator, m string, s int64) error {
	return c.EmergencyFor(x, o, m, s)
}
func wrapBook(b *policy.DeviceBook) *ctlDeviceBook              { return &ctlDeviceBook{b, b != nil && b.Corrupt()} }
func serveRescue(c context.Context) error                       { return policy.ServeRescue(c, rescueCfg) }
func validDevice(m string, t ctlTopology) bool                  { return policy.ValidDevice(m, t.Topology) }
func toPolDev(d DevicePolicyRecord) policy.DevicePolicyRecord   { return policy.DevicePolicyRecord(d) }
func fromPolDev(d policy.DevicePolicyRecord) DevicePolicyRecord { return DevicePolicyRecord(d) }
func validateDevice(d *DevicePolicyRecord, t ctlTopology) error {
	return policy.ValidateGeneric(d, t.Topology, toPolDev, fromPolDev)
}
func sendMagicPacketUDP(m net.HardwareAddr) error { return policy.SendWOL(activeSite, m) }
func applyZoneFirewallNFT(x context.Context, r []ZoneFirewallRule, iot []string) (bool, string, map[string]bool) {
	return policy.ApplyZoneFirewallNFT(x, activeSite(), installedRouter, policy.ConvertSlice(r, func(z ZoneFirewallRule) policy.ZoneFirewallRule { return policy.ZoneFirewallRule(z) }), iot)
}
func newControlPlane(a *Agent) *controlPlane {
	deps := policy.ControlDeps{
		InstalledRouter: installedRouter, DeviceBookPath: dataFile(a.life.cfg.DataDir, "control-devices.json"),
		Site: activeSite, StartWorker: a.startWorker, BaseContext: a.agentBaseContext, RecordAudit: a.recordAudit, Notify: a.sub.notify.publish,
		Clients: policy.ClientMapRefs{Mu: &a.clients.mu, Aliases: &a.clients.aliases, IPToName: &a.clients.ipToName, IPToMAC: &a.clients.ipToMac, MACToIPv4: &a.clients.macToIPv4},
		AuditInfo: func(mac string) (int64, []string) {
			if a.sub.audit == nil {
				return 0, nil
			}
			if mac != "" {
				_, m := a.sub.audit.QueryEvents(mac, "", time.Now().Unix(), 1)
				return m.FirstSeen, nil
			}
			a.sub.audit.mu.RLock()
			defer a.sub.audit.mu.RUnlock()
			return 0, slices.Collect(maps.Keys(a.sub.audit.tracks))
		},
		Policy6: func() policy.Policy6State {
			if s := a.sub.policy6; s != nil {
				return policy.Policy6State{AntiRandomMAC: s.snapshot().AntiRandomMAC, ActiveCount: int(s.activeCount.Load()), KernelUnknown: s.kernelUnknown.Load(), ReleasePending: s.releasePending.Load(), Clear: s.clearDevices}
			}
			return policy.Policy6State{}
		},
	}
	if !installedRouter && activeSite().IsFNOS() {
		if be := activeMiWiFiControlBackend(); be != nil {
			deps.Backend = be
			deps.StatePath = dataFile(a.life.cfg.DataDir, "ctl.json")
			deps.Runner = policy.BackendRunner(activeSite)
			deps.TopologyFn = func() policy.Topology {
				t := policy.DefaultTopology(activeSite)
				t.LAN = activeSite().LANInterfaceName()
				t.Immune = append(t.Immune, miwifiRuntime.RouterMACs()...)
				return t
			}
		}
	}
	in := policy.NewControlPlane(deps)
	c := &controlPlane{in, &in.Mu, &in.St, nil, wrapBook(in.Devices)}
	if in.Runner != nil {
		c.run = &ctlRunner{in.Runner.Wake}
	}
	return c
}
func (s *policy6State) ctlPtr() *policy.ControlPlane {
	if s.a != nil && s.a.sub.ctl != nil {
		return s.a.sub.ctl.ControlPlane
	}
	return nil
}
func (s *policy6State) plan(x context.Context, d map[string]DevicePolicyRecord, n time.Time) devicePlan {
	if s.a != nil && s.a.sub.db != nil {
		return policy.PlanFor(x, d, s.ctlPtr(), activeSite, s.a.sub.db.DeviceDayBytes, n, toPolDev)
	}
	return policy.PlanFor(x, d, s.ctlPtr(), activeSite, nil, n, toPolDev)
}
func (s *policy6State) applyPlan(x context.Context, p devicePlan, f bool) error {
	return policy.ApplyPlanFor(x, s.command, &s.applied, p, s.snapshot().Devices, &s.releasePending, s.releaseOwners, f, installedRouter, toPolDev)
}
func (s *policy6State) initRescue() {
	policy.InitRescueFor(&s.releasePath, &s.releasePending, &s.releaseOwners, &s.devStore.Devices, s.devStore.ReleaseOwners, s.ctlPtr(), toPolDev, fromPolDev)
}
func (s *policy6State) releaseDevices(x context.Context, o, n DeviceControlStore, p devicePlan) error {
	return policy.ReleaseFor(x, &s.mu, s.releasePath, &s.releasePending, &s.releaseOwners, &s.devStore, &s.devStore.ReleaseOwners, o.Devices, n, s.saveDevicesLocked, s.applyPlan, s.publishPlan, p)
}
func (s *policy6State) clearDevices(x context.Context) error {
	return policy.ClearFor(x, s.command != nil, &s.deviceGate.Gate, &s.releasePending, &s.kernelUnknown, s.checkedAt, s.snapshot, func(st DeviceControlStore) map[string]DevicePolicyRecord { return st.Devices }, func(st *DeviceControlStore, d map[string]DevicePolicyRecord) { st.Devices = d }, func(c context.Context, o, n DeviceControlStore) error { return s.commitDevices(c, o, n, true) }, toPolDev, fromPolDev)
}
func (s *policy6State) collectIoTMACs() []string { return policy.CollectIoTMACsFrom(s.ctlPtr()) }
func (s *policy6State) reconcileZBF(x context.Context) (bool, string, []ZoneFirewallRule) {
	return policy.ReconcileZBF(x, &s.applyMu, &s.mu, &s.zoneStore.Rules, &s.lastIoTKey, s.collectIoTMACs, s.applyZBF, func(r *ZoneFirewallRule, m map[string]bool) { r.KernelEnforced = m[r.ID] })
}
func (s *policy6State) runReconciler(x context.Context) {
	policy.RunReconciler(x, &s.mu, &s.lastIoTKey, s.refreshDevices, s.collectIoTMACs, func(c context.Context) { _, _, _ = s.reconcileZBF(c) })
}
