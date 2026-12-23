package autopilot

import (
	"context"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"homelab-agent/internal/config"
)

// ==================== AUTOPILOT TYPES & TOPOLOGY ====================

const (
	ModeDryRun = "dry_run"
	ModeActive = "active"
	ModePaused = "paused"

	// Warm Keep-Alive probe sizes: 128 KiB warmup + 512 KiB measured = 640 KiB total.
	warmProbeWarmupBytes  = 128 * 1024
	warmProbeMeasureBytes = 512 * 1024
	warmProbeTotalBytes   = warmProbeWarmupBytes + warmProbeMeasureBytes

	// Hard monthly traffic budget caps (bytes).
	perHostMonthlyCapBytes int64 = 1500 * 1024 * 1024 // 1.5 GB / host / month
	totalMonthlyCapBytes   int64 = 4000 * 1024 * 1024 // 4.0 GB / all hosts / month

	// Hysteresis thresholds calibrated on trans-Pacific exits.
	coreDegradeTTFBMs   = 400.0
	coreDegradeBodyMbps = 5.0
	coreRecoverTTFBMs   = 320.0
	coreRecoverBodyMbps = 6.0

	bulkDegradeTTFBMs   = 700.0
	bulkDegradeBodyMbps = 3.0
	bulkRecoverTTFBMs   = 550.0
	bulkRecoverBodyMbps = 4.0

	// Probe targets (HTTPS only).
	livenessPrimaryURL  = "https://www.gstatic.com/generate_204"
	livenessFallbackURL = "https://cp.cloudflare.com/generate_204"
	warmPrimaryURL      = "https://lax-ca-us-ping.vultr.com/vultr.com.100MB.bin"
	warmFallbackBaseURL = "https://speed.cloudflare.com/__down"

	// Cooldown, freshness, and fast-reverify windows.
	promoteCooldown     = 15 * time.Minute
	bulkPromoteCooldown = 30 * time.Minute
	reverifyDelay       = 15 * time.Second
	livenessFreshTTL    = 10 * time.Minute
	warmFreshTTL        = 90 * time.Minute
	maxPassiveSkip      = 2 * time.Hour
	maxLogEntries       = 80

	WanISPCacheTTL = 24 * time.Hour
)

var cstZone = time.FixedZone("Asia/Shanghai", 8*3600)

var backoffSteps = []time.Duration{
	5 * time.Minute,
	15 * time.Minute,
	30 * time.Minute,
	60 * time.Minute,
	120 * time.Minute,
	240 * time.Minute,
}

// The managed exits and lanes come from site.json, never from source.
type (
	ProtocolSpec = config.AutopilotProtocol
	HostSpec     = config.AutopilotHost
	LaneSpec     = config.AutopilotLane
)

type ProtocolProbeState struct {
	ID                string  `json:"id"`
	Label             string  `json:"label"`
	NodeName          string  `json:"nodeName"`
	Port              int     `json:"port"`
	Status            string  `json:"status"` // "unknown" | "healthy" | "degraded" | "down" | "config_error"
	ProbeGroupOK      bool    `json:"probeGroupOk"`
	HasLiveness       bool    `json:"hasLiveness"`
	Reachable         bool    `json:"reachable"`
	PendingConfirm    bool    `json:"pendingConfirm,omitempty"`
	HardDownConfirmed bool    `json:"hardDownConfirmed"`
	LivenessMs        float64 `json:"livenessMs"`
	LivenessAt        int64   `json:"livenessAt"`
	LivenessErr       string  `json:"livenessErr,omitempty"`
	LivenessFails     int     `json:"livenessFails"`
	WarmValid         bool    `json:"warmValid"`
	WarmTarget        string  `json:"warmTarget,omitempty"` // "vultr" | "cloudflare"
	WarmTTFBMs        float64 `json:"warmTtfbMs"`
	WarmBodyMbps      float64 `json:"warmBodyMbps"`
	WarmTotalMs       float64 `json:"warmTotalMs"`
	WarmAt            int64   `json:"warmAt"`                  // ONLY updated on valid Warm samples!
	WarmAttemptAt     int64   `json:"warmAttemptAt,omitempty"` // Updated on every attempt (valid or invalid)
	WarmErr           string  `json:"warmErr,omitempty"`
	WarmArtifactCount int     `json:"-"`
	CoreEligible      bool    `json:"coreEligible"`
	BulkEligible      bool    `json:"bulkEligible"`
	CoreFailStreak    int     `json:"coreFailStreak"`
	CorePassStreak    int     `json:"corePassStreak"`
	BulkFailStreak    int     `json:"bulkFailStreak"`
	BulkPassStreak    int     `json:"bulkPassStreak"`
	NextWarmAt        int64   `json:"nextWarmAt,omitempty"`
	FastRecoverStep   int     `json:"fastRecoverStep,omitempty"`
	PassiveExempt     bool    `json:"passiveExempt,omitempty"`
}

type HostState struct {
	ID                     string                         `json:"id"`
	GroupName              string                         `json:"groupName"`
	Label                  string                         `json:"label"`
	Tier                   string                         `json:"tier"`
	Status                 string                         `json:"status"` // "unknown" | "healthy" | "degraded" | "down" | "config_error"
	UnknownLeaf            bool                           `json:"unknownLeaf,omitempty"`
	ManualProtocolOverride bool                           `json:"manualProtocolOverride,omitempty"`
	ActiveProtocol         string                         `json:"activeProtocol"` // "" when UnknownLeaf==true
	ActiveNode             string                         `json:"activeNode"`     // actual live Mihomo `now`
	LastManagedNode        string                         `json:"-"`
	RecommendedProtocol    string                         `json:"recommendedProtocol,omitempty"`
	Reachable              bool                           `json:"reachable"`
	CoreEligible           bool                           `json:"coreEligible"`
	BulkEligible           bool                           `json:"bulkEligible"`
	MonthlyBytes           int64                          `json:"monthlyBytes"`
	ReservedBytes          int64                          `json:"-"`
	BackoffUntil           int64                          `json:"backoffUntil,omitempty"`
	BackoffStep            int                            `json:"backoffStep,omitempty"`
	BackoffCycleID         uint64                         `json:"-"`
	Protocols              map[string]*ProtocolProbeState `json:"protocols"`
}

type LaneState struct {
	ID               string `json:"id"`
	GroupName        string `json:"groupName"`
	Label            string `json:"label"`
	LiveNow          string `json:"liveNow"`
	Recommended      string `json:"recommended"`
	WouldSwitch      bool   `json:"wouldSwitch"`
	Reason           string `json:"reason,omitempty"`
	Locked           bool   `json:"locked"`
	ExternalOverride bool   `json:"externalOverride"`
	LastSwitchAt     int64  `json:"lastSwitchAt,omitempty"`
	CooldownUntil    int64  `json:"cooldownUntil,omitempty"`
	LastManagedNow   string `json:"-"`
}

type DecisionEvent struct {
	Ts          int64  `json:"ts"`
	Time        string `json:"time"`
	Kind        string `json:"kind"` // "probe" | "dry_run" | "switch" | "protocol" | "freeze" | "override" | "cleanup" | "mode"
	Target      string `json:"target"`
	From        string `json:"from,omitempty"`
	To          string `json:"to,omitempty"`
	Reason      string `json:"reason"`
	Applied     bool   `json:"applied"`
	ClosedConns int    `json:"closedConns,omitempty"`
}

type Snapshot struct {
	OK              bool            `json:"ok"`
	Mode            string          `json:"mode"` // "dry_run" | "active" | "paused"
	Frozen          bool            `json:"frozen"`
	FreezeReason    string          `json:"freezeReason,omitempty"`
	PersistErr      string          `json:"persistErr,omitempty"`
	MonthKey        string          `json:"monthKey"`
	TotalMonthlyMB  float64         `json:"totalMonthlyMb"`
	TotalCapMB      float64         `json:"totalCapMb"`
	PerHostCapMB    float64         `json:"perHostCapMb"`
	BudgetExhausted bool            `json:"budgetExhausted"`
	BusyWindow      bool            `json:"busyWindow"`
	Probing         bool            `json:"probing"`
	LastLivenessAt  int64           `json:"lastLivenessAt"`
	LastWarmAt      int64           `json:"lastWarmAt"`
	Hosts           []HostState     `json:"hosts"`
	Lanes           []LaneState     `json:"lanes"`
	Events          []DecisionEvent `json:"events"`
}

type persistedState struct {
	Mode              string           `json:"mode"`
	MonthKey          string           `json:"monthKey"`
	MonthlyBytes      map[string]int64 `json:"monthlyBytes"`
	LaneLocks         map[string]bool  `json:"laneLocks"`
	HostProtoOverride map[string]bool  `json:"hostProtoOverride,omitempty"`
	Events            []DecisionEvent  `json:"events"`
}

// ==================== PROBER & DEPENDENCY INTERFACES ====================

type LivenessResult struct {
	OK        bool
	LatencyMs float64
	Status    int
	Target    string
	Err       string
}

type WarmProbeResult struct {
	Valid    bool
	Reused   bool
	Target   string // "vultr" | "cloudflare"
	TTFBMs   float64
	BodyMbps float64
	TotalMs  float64
	Bytes    int64
	Err      string
}

type Prober interface {
	ProbeLiveness(ctx context.Context, port int, targetURL string) LivenessResult
	ProbeWarm(ctx context.Context, port int, useFallback bool) WarmProbeResult
}

type liveProber struct {
	authFn func() (user, pass string)
}

// Deps supplies host-level runtime callbacks without importing package main.
type Deps struct {
	MihomoReq           func(method, path string, body io.Reader) (*http.Response, error)
	IsWANDown           func() bool
	TryAcquireBandwidth func() bool
	ReleaseBandwidth    func()
	RefreshMihomoMeta   func(force bool)
	PublishTelemetry    func()
	OnEvent             func(DecisionEvent) // must not block; called with e.mu held
	Prober              Prober
	SpeedTestGroup      string // reserved for manual speed tests, never touched
	MihomoConfigPath    string // optional override for /etc/nikki/run/config.yaml
}

// ==================== PURE HYSTERESIS EVALUATOR ====================

func evaluateEligibility(reachable bool, warmValid bool, ttfbMs, bodyMbps float64, prevCore, prevBulk bool) (coreOK, bulkOK bool) {
	if !reachable || !warmValid {
		return false, false
	}
	if prevCore {
		coreOK = ttfbMs <= coreDegradeTTFBMs && bodyMbps >= coreDegradeBodyMbps
	} else {
		coreOK = ttfbMs < coreRecoverTTFBMs && bodyMbps >= coreRecoverBodyMbps
	}
	if prevBulk {
		bulkOK = ttfbMs <= bulkDegradeTTFBMs && bodyMbps >= bulkDegradeBodyMbps
	} else {
		bulkOK = ttfbMs < bulkRecoverTTFBMs && bodyMbps >= bulkRecoverBodyMbps
	}
	return coreOK, bulkOK
}

// ==================== AUTOPILOT ENGINE ====================

type Engine struct {
	dataDir string
	path    string
	hosts   []HostSpec
	lanes   []LaneSpec
	prober  Prober
	deps    Deps
	nowFn   func() time.Time

	// Strict lock order: actMu -> mu (NEVER acquire actMu while holding mu).
	// actMu is held PER SINGLE actuation step (never across a whole multi-step batch) so SetMode/SetLaneLock
	// can bump policyGen under mu immediately, abort remaining steps, and drain any single in-flight PUT via actMu barrier!
	actMu            sync.Mutex
	mu               sync.Mutex
	policyGen        uint64
	cycleSeq         uint64
	mode             string
	modePersistDirty bool
	budgetPersistErr string
	frozen           bool
	freezeReason     string
	monthKey         string
	hostStates       map[string]*HostState
	laneStates       map[string]*LaneState
	events           []DecisionEvent
	lastLivenessAt   int64
	lastWarmAt       int64
	probing          atomic.Bool

	managedLeaves map[string]bool
	passiveFastAt map[string]time.Time
	passiveStreak map[string]int
	lastProxyBusy time.Time // zero at boot: daytime idle until real user proxy traffic arrives!

	authMu      sync.Mutex
	authUser    string
	authPass    string
	authMtime   time.Time
	authChecked time.Time

	probeNowCh chan struct{}
}

// New builds the engine for the given topology. An empty or invalid topology leaves it
// without hosts or lanes, so it never probes or switches anything.
func New(dataDir string, topology config.AutopilotConfig, deps Deps) *Engine {
	if err := topology.Validate(); err != nil {
		log.Printf("autopilot disabled: %v", err)
		topology = config.AutopilotConfig{}
	}
	now := time.Now()
	e := &Engine{
		dataDir:       dataDir,
		path:          filepath.Join(dataDir, "autopilot.json"),
		hosts:         topology.Hosts,
		lanes:         topology.Lanes,
		deps:          deps,
		nowFn:         time.Now,
		mode:          ModeDryRun,
		monthKey:      now.In(cstZone).Format("2006-01"),
		hostStates:    make(map[string]*HostState, 4),
		laneStates:    make(map[string]*LaneState, 4),
		managedLeaves: make(map[string]bool, 8),
		passiveFastAt: make(map[string]time.Time),
		passiveStreak: make(map[string]int),
		probeNowCh:    make(chan struct{}, 1),
	}
	if deps.Prober != nil {
		e.prober = deps.Prober
	} else {
		e.prober = &liveProber{authFn: e.loadNikkiProxyAuth}
	}

	for _, hs := range e.hosts {
		pmap := make(map[string]*ProtocolProbeState, len(hs.Protocols))
		for _, ps := range hs.Protocols {
			e.managedLeaves[ps.NodeName] = true
			pmap[ps.ID] = &ProtocolProbeState{
				ID:       ps.ID,
				Label:    ps.Label,
				NodeName: ps.NodeName,
				Port:     ps.Port,
				Status:   "unknown",
			}
		}
		e.hostStates[hs.ID] = &HostState{
			ID:             hs.ID,
			GroupName:      hs.GroupName,
			Label:          hs.Label,
			Tier:           hs.Tier,
			Status:         "unknown",
			ActiveProtocol: hs.Protocols[0].ID,
			ActiveNode:     hs.Protocols[0].NodeName,
			Protocols:      pmap,
		}
	}
	for _, ls := range e.lanes {
		e.laneStates[ls.ID] = &LaneState{
			ID:        ls.ID,
			GroupName: ls.GroupName,
			Label:     ls.Label,
		}
	}
	e.loadPersisted()
	return e
}

func (e *Engine) SetDeps(deps Deps) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if deps.OnEvent == nil {
		deps.OnEvent = e.deps.OnEvent
	}
	e.deps = deps
	if deps.Prober != nil {
		e.prober = deps.Prober
	}
}

func (e *Engine) runtimeDeps() (Deps, Prober) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.deps, e.prober
}

func (e *Engine) now() time.Time {
	if e.nowFn != nil {
		return e.nowFn()
	}
	return time.Now()
}
