package ops

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"homelab-agent/internal/model"
	"homelab-agent/internal/safeops"
	"homelab-agent/internal/traffic"
)

// Host bundles runtime callbacks from the root agent so root bridge methods stay one-line forwards.
type Host struct {
	Ctx          context.Context
	DataDir      string
	Installed    bool
	Notifier     *Notifier
	Config       ConfigHooks
	Resources    []SnapshotResource
	SnapMu       *sync.Mutex
	NikkiMu      *sync.Mutex
	UCIMu        *sync.Mutex
	StateMu      *sync.Mutex
	MetaMu       *sync.Mutex
	Capture      *CaptureStore
	CaptureSlot  chan struct{}
	CTSlot       chan struct{}
	TraceSlot    chan struct{}
	ProbeSlot    chan struct{}
	RunTool      ToolExecFn
	WanDev       func() string
	CapWanDev    func() string
	InitdEnabled func(string) (bool, error)
	Confirmed    func(*http.Request, string, string) bool
	RecordAudit  func(string, string, string, map[string]string)
	SetOutcome   func(context.Context, string, string)
	IPToName       map[string]string
	IPToMac        map[string]string
	ScanCT         func(context.Context, bool) (*ConntrackSnapshot, error)
	LocalAddrs     func() map[string]bool
	ConntrackScope string
	Mihomo       MihomoClientConfig
	MihomoVer    *string
	MihomoMode   *string
	MihomoPrx    *map[string]json.RawMessage
	MihomoSel    *map[string]string
	MihomoRSS    *float64
	MihomoAt     *time.Time
	RuleProvs    *[]model.MihomoRuleProvider
	LatestSum    func() *traffic.LiveMihomoConnSummary
	RSSFn        func() float64
	SelFn        func(map[string]json.RawMessage) map[string]string
	SnapDir      string
	StageFn      func(http.ResponseWriter, *http.Request, safeops.Service, safeops.Service, []byte, []byte)
}

func (h Host) RegNotify(m *http.ServeMux) {
	RegisterNotifyRoutes(m, NotifyRouteDeps{Notifier: h.Notifier, RecordAudit: h.RecordAudit, SetAuditOutcome: h.SetOutcome})
}
func (h Host) Stage(w http.ResponseWriter, r *http.Request, o, n safeops.Service, b, af []byte) {
	StageConfig(w, r, o, n, b, af, h.Config)
}
func (h Host) RegRecovery(m *http.ServeMux, fn func() Host) {
	RegisterRecoveryRoutes(m, func() ConfigHooks { return fn().Config })
}
func (h Host) NetChanges(n http.Handler, fn func() Host) http.Handler {
	return NetworkChangesMiddleware(n, func() ConfigHooks { return fn().Config })
}
func (h Host) snapDeps() SnapshotDeps {
	return SnapshotDeps{
		Dir: h.SnapDir, Resources: h.Resources, SnapMu: h.SnapMu, NikkiMu: h.NikkiMu, UCIMu: h.UCIMu,
		Confirmed: h.Confirmed, ReadInitdEnabled: h.InitdEnabled, StageConfig: h.StageFn, RecordAudit: h.RecordAudit,
	}
}
func (h Host) Snaps(w http.ResponseWriter, r *http.Request) { HandleSnapshots(w, r, h.snapDeps()) }
func (h Host) SnapRestore(w http.ResponseWriter, r *http.Request) {
	HandleSnapshotRestore(w, r, h.snapDeps())
}
func (h Host) sqmDeps() SQMDeps {
	return SQMDeps{
		InstalledRouter: h.Installed, UCIMu: h.UCIMu, CurrentWanDevice: h.WanDev, ReadInitdEnabled: h.InitdEnabled,
		UCIExecRun: h.Config.UCIExecRun, UCIExecOutput: h.Config.UCIExecOutput, StageConfig: h.StageFn,
	}
}
func (h Host) SQMMode(w http.ResponseWriter, r *http.Request) { HandleSQMMode(w, r, h.sqmDeps()) }
func (h Host) SQMApply(w http.ResponseWriter, r *http.Request, m string, d, u int) {
	ApplySQM(w, r, m, d, u, h.sqmDeps())
}
func (h Host) MReq(c context.Context, m, p string, b io.Reader) (*http.Response, error) {
	return MihomoReqCtx(c, h.Mihomo, m, p, b)
}
func (h Host) MWait(d time.Duration) bool { return WaitMihomoHealthyDetached(h.Mihomo, d) }
func (h Host) MRecover()                  { RecoverPendingNikkiRollback(h.DataDir, h.Mihomo) }
func (h Host) MRulesErr() ([]model.MihomoRuleProvider, error) {
	return FetchMihomoRuleProviders(h.Ctx, h.Mihomo)
}
func (h Host) MRules() []model.MihomoRuleProvider {
	return FetchMihomoRuleProvidersOrNil(h.Ctx, h.Mihomo)
}
func (h Host) MRefresh(force bool) {
	RefreshMihomoMetaDirect(h.Ctx, h.Mihomo, force, h.MetaMu, h.StateMu, h.MihomoVer, h.MihomoMode, h.MihomoPrx, h.MihomoSel, h.MihomoRSS, h.MihomoAt, h.RSSFn, h.SelFn)
}
func (h Host) MRead() model.MihomoTelemetry {
	return ReadMihomoTelemetryLocked(h.StateMu, h.LatestSum(), h.MihomoVer, h.MihomoMode, h.MihomoPrx, h.MihomoSel, h.MihomoRSS, h.RuleProvs)
}
func (h Host) names(ips []string) map[string]string { return LookupLocked(h.StateMu, h.IPToName, ips) }
func (h Host) ctDeps() ConntrackDeps {
	return ConntrackDeps{Slot: h.CTSlot, Scan: h.ScanCT, LocalAddrs: h.LocalAddrs, LookupName: h.names, Scope: h.ConntrackScope}
}
func (h Host) CT(w http.ResponseWriter, r *http.Request)    { HandleConntrack(w, r, h.ctDeps()) }
func (h Host) Samba(w http.ResponseWriter, r *http.Request) { HandleSambaSessions(w, r, h.ctDeps()) }
func (h Host) Trace(w http.ResponseWriter, r *http.Request) {
	HandleTraceroute(w, r, h.TraceSlot, h.RunTool)
}
func (h Host) MDNS(w http.ResponseWriter, r *http.Request) {
	HandleMDNS(w, r, h.ProbeSlot, h.RunTool, h.names)
}
func (h Host) Cap(w http.ResponseWriter, r *http.Request) {
	HandleCapture(w, r, CaptureDeps{
		Store: h.Capture, Slot: h.CaptureSlot, Run: h.RunTool, WanDevice: h.CapWanDev, Confirmed: h.Confirmed,
		IsKnownIP: func(ip string) bool { return HasKeyLocked(h.StateMu, h.IPToMac, ip) }, RecordAudit: h.RecordAudit,
	})
}
