package policy

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/safeops"
	"homelab-agent/internal/sysx"
)

const (
	CtlStatePath = safeops.JournalDir + "/ctl.json"
	// Policy writes stay closed until the gateway drill has been completed and
	// this marker is created on the router by hand.
	CtlArmedPath = safeops.JournalDir + "/ctl-armed"
	TicketTTL    = 60 * time.Second
	MaxTicket    = 32
)

var (
	ErrUnavailable = errors.New("仅限网关")
	ErrDisarmed    = errors.New("管控写入尚未开放")
	ErrImmune      = errors.New("网关、接入点与当前操作设备不可限制")
	ErrOperator    = errors.New("无法确认当前操作设备")
	ErrFull        = errors.New("受限设备数量已达上限")
	ErrTicket      = errors.New("确认已失效，请重新操作")
	ErrBusy        = errors.New("正在处理另一项变更，请重试")
	ErrKernel      = errors.New("内核状态未知，请重试解除")
	ErrGuardLost   = errors.New("限制已全部解除，管理入口保护未能保留")
)

const (
	LoadTimeout   = 5 * time.Second
	DeleteTimeout = 3 * time.Second
	ListTimeout   = 2 * time.Second
	UnsavedLift   = "变更未能保存，重启后可能恢复旧限制"
	PhasePending  = "pending"
	PhaseApplied  = "applied"
	PhaseConfirm  = "confirmed"
)

// Entry represents a persisted device restriction.
type Entry struct {
	MAC      string `json:"mac"`
	Mode     string `json:"mode"`
	Deadline int64  `json:"deadline,omitempty"` // monotonic ns since boot, 0 is permanent
	Since    int64  `json:"since"`
	Phase    string `json:"phase"` // only confirmed entries can survive a restart
}

// Timed represents a temporary emergency exemption.
type Timed struct {
	MAC      string `json:"mac"`
	Deadline int64  `json:"deadline"`
}

// Operator identifies the caller requesting a control plane action.
type Operator struct {
	IP  string `json:"ip,omitempty"`
	MAC string `json:"mac,omitempty"`
	// A LAN client whose hardware address is unknown. It may lift limits, never add them.
	Unverified bool `json:"-"`
}

// Persist is the on-disk control plane journal payload.
type Persist struct {
	Boot      string   `json:"boot"`
	Entries   []Entry  `json:"entries,omitempty"`
	Emergency []Timed  `json:"emergency,omitempty"`
	Guard     []string `json:"guard,omitempty"` // management protection kept after a clear
	Operator  Operator `json:"operator"`
}

func (st Persist) clone() Persist {
	st.Entries = append([]Entry{}, st.Entries...)
	st.Emergency = append([]Timed{}, st.Emergency...)
	st.Guard = append([]string{}, st.Guard...)
	return st
}

// Runner is the only place that touches the kernel. Tests replace it.
type Runner struct {
	NFT       func(ctx context.Context, stdin string, args ...string) ([]byte, error)
	Conntrack func(ctx context.Context, ip string) error // nil when the tool is absent
	Wake      func(ctx context.Context, mac string) error
	Neigh     func(ctx context.Context, ip string) string
}

type ticketRecord struct {
	key [32]byte
	exp time.Time
}

// KernelState describes what the kernel is known to hold relative to memory.
type KernelState int

const (
	KernelSynced  KernelState = iota // the table matches St
	KernelOpen                       // the table is confirmed absent although St lists limits
	KernelUnknown                    // neither a load nor a removal could be confirmed
)

// Gate serializes writers. Unlike a mutex, waiting for it can be given up.
type Gate struct {
	once sync.Once
	ch   chan struct{}
}

// Acquire blocks until the gate slot is acquired or ctx expires.
func (g *Gate) Acquire(ctx context.Context) error {
	if ctx.Err() != nil {
		return ErrBusy
	}
	g.once.Do(func() { g.ch = make(chan struct{}, 1) })
	select {
	case g.ch <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ErrBusy
	}
}

// TryAcquire acquires the gate without blocking.
func (g *Gate) TryAcquire() bool {
	g.once.Do(func() { g.ch = make(chan struct{}, 1) })
	select {
	case g.ch <- struct{}{}:
		return true
	default:
		return false
	}
}

// Release frees the gate slot.
func (g *Gate) Release() { <-g.ch }

// View is what the rescue page shows. It is swapped whole, so reading it takes
// no lock and never waits for a kernel command.
type View struct {
	Limits  int
	Unknown bool
	Note    string
}

// Policy6State provides optional read/clear hooks into device policy enforcement.
type Policy6State struct {
	AntiRandomMAC  bool
	ActiveCount    int
	KernelUnknown  bool
	ReleasePending bool
	Clear          func(ctx context.Context) error
}

// ClientMapRefs holds pointers to the host's mutex-guarded client lookup maps.
type ClientMapRefs struct {
	Mu        *sync.Mutex
	Aliases   *map[string]string
	IPToName  *map[string]string
	IPToMAC   *map[string]string
	MACToIPv4 *map[string]string
}

// ControlDeps decouples ControlPlane from the root Agent.
type ControlDeps struct {
	InstalledRouter bool
	DeviceBookPath  string
	StatePath       string
	ArmedPath       string
	Boot            string
	Uptime          func() time.Duration
	TopologyFn      func() Topology
	Runner          *Runner
	Backend         DeviceControlBackend
	Site            func() *config.SiteConfig
	StartWorker     func(func())
	BaseContext     func() context.Context
	RecordAudit     func(category, level, summary string, fields map[string]string)
	Notify          func(category, key, title, detail string) bool
	AuditInfo       func(mac string) (firstSeen int64, tracks []string)
	Policy6         func() Policy6State
	Clients         ClientMapRefs
}

// ControlPlane coordinates device pause/LAN-only limits, tickets, journal
// durability, and emergency kill-switch recovery.
type ControlPlane struct {
	gate   Gate          // serializes ordinary changes and disk writes
	apply  Gate          // only kernel transactions, never disk I/O
	clears atomic.Uint64 // invalidates a writer superseded by rescue during a save
	// Mu guards the fields below. It is never held across a command or a disk
	// write, so reading the status does not wait for a stuck nft.
	Mu        sync.Mutex
	deps      ControlDeps
	path      string
	armedPath string
	boot      string
	uptime    func() time.Duration
	topology  func() Topology
	Runner    *Runner
	Backend   DeviceControlBackend
	St        Persist // last state confirmed against the kernel
	kernel    KernelState
	loadErr   string
	unsaved   string // set while the state file is behind St
	conntrack string // last flush outcome
	timer     *time.Timer
	tickets   map[string]ticketRecord
	Devices   *DeviceBook
	view      atomic.Pointer[View]
	Now       func() time.Time
	// Disk access, replaced by tests. nil uses the real file system.
	writeFile func(path string, data []byte) error
	// syncConfirming, when set, replaces the directory Sync after unlinking the
	// confirming marker so tests can inject Sync failures.
	syncConfirming func() error
}

var rescueCtl atomic.Pointer[ControlPlane]

// SystemRunner creates the production nft/conntrack/etherwake/ip-neigh runner.
func SystemRunner() *Runner {
	r := &Runner{
		NFT: func(ctx context.Context, stdin string, args ...string) ([]byte, error) {
			cmd := sysx.Command(ctx, "nft", args...)
			if stdin != "" {
				cmd.Stdin = strings.NewReader(stdin)
			}
			return cmd.CombinedOutput()
		},
		Wake: func(ctx context.Context, mac string) error {
			return sysx.Command(ctx, "etherwake", "-i", "br-lan", mac).Run()
		},
		Neigh: func(ctx context.Context, ip string) string {
			out, err := sysx.Command(ctx, "ip", "neigh", "show", ip, "dev", "br-lan").Output()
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
	if _, err := exec.LookPath("conntrack"); err == nil {
		r.Conntrack = func(ctx context.Context, ip string) error {
			err := sysx.Command(ctx, "conntrack", "-D", "-s", ip).Run()
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() == 1 {
				return nil // nothing matched
			}
			return err
		}
	}
	return r
}

// NewControlPlane constructs and (on an installed router) boots a ControlPlane.
func NewControlPlane(deps ControlDeps) *ControlPlane {
	statePath := deps.StatePath
	if statePath == "" {
		if deps.Backend != nil && deps.DeviceBookPath != "" {
			statePath = filepath.Join(filepath.Dir(deps.DeviceBookPath), "ctl.json")
		} else {
			statePath = CtlStatePath
		}
	}
	armedPath := deps.ArmedPath
	if armedPath == "" {
		armedPath = CtlArmedPath
	}
	uptime := deps.Uptime
	if uptime == nil {
		uptime = safeops.Uptime
	}
	topoFn := deps.TopologyFn
	if topoFn == nil {
		topoFn = func() Topology { return DefaultTopology(deps.Site) }
	}
	c := &ControlPlane{
		deps:      deps,
		path:      statePath,
		armedPath: armedPath,
		boot:      deps.Boot,
		uptime:    uptime,
		topology:  topoFn,
		Runner:    deps.Runner,
		Backend:   deps.Backend,
		tickets:   map[string]ticketRecord{},
		Devices:   NewDeviceBookAt(deps.DeviceBookPath),
	}
	if deps.InstalledRouter {
		b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
		c.boot = strings.TrimSpace(string(b))
		if c.Runner == nil {
			c.Runner = SystemRunner()
		}
		c.kernel = KernelUnknown
		c.Load()
		c.Mu.Lock()
		c.publishLocked()
		c.Mu.Unlock()
		rescueCtl.Store(c)
		if deps.StartWorker != nil {
			deps.StartWorker(c.Restore)
		}
	} else if deps.Backend != nil {
		if c.boot == "" {
			b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
			c.boot = strings.TrimSpace(string(b))
			if c.boot == "" {
				c.boot = "backend"
			}
		}
		if c.Runner == nil {
			c.Runner = BackendRunner(deps.Site)
		}
		c.Load()
		c.Mu.Lock()
		if deps.StartWorker != nil {
			c.kernel = KernelUnknown
		} else {
			c.kernel = KernelSynced
			c.scheduleLocked()
		}
		c.publishLocked()
		c.Mu.Unlock()
		rescueCtl.Store(c)
		if deps.StartWorker != nil {
			deps.StartWorker(c.Restore)
		}
	}
	return c
}

// Path returns the journal file path.
func (c *ControlPlane) Path() string {
	if c == nil {
		return ""
	}
	return c.path
}

// Topology returns the current LAN topology snapshot.
func (c *ControlPlane) Topology() Topology {
	if c != nil && c.topology != nil {
		return c.topology()
	}
	return DefaultTopology(nil)
}

func (c *ControlPlane) recordAudit(cat, level, summary string, fields map[string]string) {
	if c != nil && c.deps.RecordAudit != nil {
		c.deps.RecordAudit(cat, level, summary, fields)
	}
}

func (c *ControlPlane) notify(cat, key, title, detail string) {
	if c != nil && c.deps.Notify != nil {
		_ = c.deps.Notify(cat, key, title, detail)
	}
}

func (c *ControlPlane) withClientMaps(fn func(aliases, ipToName, ipToMac, macToIPv4 map[string]string)) {
	if c == nil {
		return
	}
	cl := c.deps.Clients
	if cl.Aliases == nil && cl.IPToName == nil && cl.IPToMAC == nil && cl.MACToIPv4 == nil {
		return
	}
	if cl.Mu != nil {
		cl.Mu.Lock()
		defer cl.Mu.Unlock()
	}
	var a, n, m, v map[string]string
	if cl.Aliases != nil {
		a = *cl.Aliases
	}
	if cl.IPToName != nil {
		n = *cl.IPToName
	}
	if cl.IPToMAC != nil {
		m = *cl.IPToMAC
	}
	if cl.MACToIPv4 != nil {
		v = *cl.MACToIPv4
	}
	fn(a, n, m, v)
}

func (c *ControlPlane) baseContext() context.Context {
	if c != nil && c.deps.BaseContext != nil {
		return c.deps.BaseContext()
	}
	return context.Background()
}

// Load restores only confirmed limits. A pending, applied or legacy unmarked
// record cannot prove completion, so startup gives up that limit.
// Timed entries belong to the boot that created them and go with it.
func (c *ControlPlane) Load() {
	if _, err := os.Stat(c.path + ".confirming"); err == nil {
		// Discard the unconfirmed file while the marker still exists. Removing
		// the marker first would leave a half-published limit replayable after
		// a crash between the two deletes. If the journal cannot be removed or
		// the unlink is not durable, keep the marker so the next boot retries.
		if err := os.Remove(c.path); err != nil && !os.IsNotExist(err) {
			c.loadErr = "上次确认未完成，无法丢弃未确认限制"
			return
		}
		if c.writeFile == nil {
			if d, err := os.Open(filepath.Dir(c.path)); err != nil {
				c.loadErr = "上次确认未完成，无法确认丢弃已落盘"
				return
			} else {
				syncErr := d.Sync()
				d.Close()
				if syncErr != nil {
					c.loadErr = "上次确认未完成，无法确认丢弃已落盘"
					return
				}
			}
		}
		// Journal discard is already durable; never restore the marker on Sync
		// failure or the next boot would try to discard a missing ctl.json again.
		if err := c.retireConfirming(false); err != nil {
			c.loadErr = "上次确认未完成，清理标记失败"
			return
		}
		c.loadErr = "上次确认未完成，已放弃未确认限制"
		return
	}
	b, err := safeops.Read(c.path, 64<<10)
	if err != nil {
		return
	}
	var st Persist
	if json.Unmarshal(b, &st) != nil {
		c.loadErr = "管控记录损坏"
		return
	}
	kept := st.Entries[:0]
	for _, e := range st.Entries {
		if e.Phase == PhaseConfirm && (st.Boot == c.boot && c.boot != "" || e.Deadline == 0) {
			kept = append(kept, e)
		}
	}
	st.Entries = kept
	if st.Boot != c.boot || c.boot == "" {
		st.Emergency, st.Operator, st.Boot = nil, Operator{}, c.boot
	}
	st, _ = Prune(st, int64(c.uptime()))
	c.St = st // startup, before publishing the control plane
}

// Restore loads the kept state into the kernel once at startup.
func (c *ControlPlane) Restore() {
	if c.Backend != nil {
		c.restoreBackend()
		return
	}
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
	st := c.St.clone()
	c.Mu.Unlock()
	now := int64(c.uptime())
	st, _ = Prune(st, now)
	state := KernelSynced
	if len(st.Entries)+len(st.Guard) == 0 {
		// Nothing to restore. Remove a table left behind by an earlier process.
		if out, err := c.nft(ctx, ListTimeout, "", "list", "tables"); (err != nil || TableListed(out)) && !c.openKernel(ctx) {
			state = KernelUnknown
		}
	} else if _, err := c.nft(ctx, LoadTimeout, BuildCtlScript(c.Topology(), Rules(st, now)), "-f", "-"); err != nil {
		state = KernelOpen
		if !c.openKernel(ctx) {
			state = KernelUnknown
		}
	}
	c.settle(st, state)
}

// Armed reports whether policy writes are enabled on this gateway.
func (c *ControlPlane) Armed() bool {
	if c.Backend != nil {
		return c.Backend.Available()
	}
	_, err := os.Stat(c.armedPath)
	return c.Runner != nil && err == nil
}

// Left returns the whole seconds left until a deadline, rounded up. Zero or less is expired.
func Left(deadline, now int64) int64 {
	if deadline <= now {
		return 0
	}
	return 1 + (deadline-now-1)/int64(time.Second)
}

// Prune drops expired entries at now and reports whether anything changed.
func Prune(st Persist, now int64) (Persist, bool) {
	out := st
	out.Entries, out.Emergency = nil, nil
	for _, e := range st.Entries {
		if e.Deadline == 0 || Left(e.Deadline, now) > 0 {
			out.Entries = append(out.Entries, e)
		}
	}
	for _, e := range st.Emergency {
		if Left(e.Deadline, now) > 0 {
			out.Emergency = append(out.Emergency, e)
		}
	}
	out.Guard = append([]string{}, st.Guard...)
	return out, len(out.Entries) != len(st.Entries) || len(out.Emergency) != len(st.Emergency)
}

// Rules renders the state at one instant. The same clock reading decides
// which members are expired and how long the others may last.
func Rules(st Persist, now int64) Ruleset {
	rs := Ruleset{OperatorMAC: st.Operator.MAC, OperatorIP: st.Operator.IP}
	for _, e := range st.Entries {
		el := Elem{MAC: e.MAC, Permanent: e.Deadline == 0}
		if !el.Permanent {
			el.Timeout = Left(e.Deadline, now)
		}
		if e.Mode == ModeLAN {
			rs.LANOnly = append(rs.LANOnly, el)
		} else {
			rs.Paused = append(rs.Paused, el)
		}
	}
	for _, e := range st.Emergency {
		rs.Emergency = append(rs.Emergency, Elem{MAC: e.MAC, Timeout: Left(e.Deadline, now)})
	}
	for _, mac := range st.Guard {
		rs.Guard = append(rs.Guard, Elem{MAC: mac, Permanent: true})
	}
	return rs
}
