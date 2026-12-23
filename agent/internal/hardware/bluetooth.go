package hardware

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"homelab-agent/internal/httpx"
	"homelab-agent/internal/model"
	"homelab-agent/internal/safeops"
	"homelab-agent/internal/sysx"
)

const (
	// BTLogLimit is the maximum bytes tailed from the AP bluetooth service log.
	BTLogLimit = 262144
	// BTTailCmd is the remote command used to read recent bluetooth gateway logs.
	BTTailCmd  = "/data/docker/docker exec miot_central tail -c 262144 /tmp/bt_service/bt_service.log"
	BTInterval = 30 * time.Second
	BTLease    = 12 * time.Second
)

var (
	btID          = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$`)
	btGatewayLine = regexp.MustCompile(`parser_bt_gateway_info [0-9]+: gateway did:([A-Za-z0-9._-]+), pdid:[0-9]+, version:([A-Za-z0-9._-]+),`)
	btPayload     = regexp.MustCompile(`\bjs\s*=\s*`)
)

// BTGateway represents a discovered Bluetooth mesh gateway.
type BTGateway struct {
	BTIdentity
	DID      string `json:"did"`
	Firmware string `json:"firmware,omitempty"`
}

// BTProperty is a single sanitized property change observed from a device.
type BTProperty struct {
	SIID  int             `json:"siid"`
	PIID  int             `json:"piid"`
	Value json.RawMessage `json:"value"`
	At    *time.Time      `json:"at,omitempty"`
}

// BTDevice represents a Bluetooth/Mesh device parsed from AP logs.
type BTDevice struct {
	BTIdentity
	DID        string       `json:"did"`
	Alias      string       `json:"alias,omitempty"`
	Type       string       `json:"type,omitempty"`
	Gateway    string       `json:"gateway,omitempty"`
	RSSI       *int         `json:"rssi,omitempty"`
	Hops       *int         `json:"hops,omitempty"`
	Heartbeat  *time.Time   `json:"heartbeat,omitempty"`
	LastSeen   *time.Time   `json:"lastSeen,omitempty"`
	MAC        string       `json:"mac,omitempty"`
	Product    *int         `json:"product,omitempty"`
	Properties []BTProperty `json:"properties,omitempty"`
}

// BTSnapshot is the JSON response served for discovered Bluetooth devices.
type BTSnapshot struct {
	Available bool                             `json:"available"`
	Source    string                           `json:"source,omitempty"` // "" (ap-log) | "ha-registry"
	Reason    string                           `json:"reason,omitempty"`
	ReadAt    time.Time                        `json:"readAt"`
	Adapter   *model.BluetoothAdapterTelemetry `json:"adapter,omitempty"`
	Gateways  []BTGateway                      `json:"gateways"`
	Devices   []BTDevice                       `json:"devices"`
}

func (d *BTDevice) seen(at *time.Time) {
	if at != nil && (d.LastSeen == nil || at.After(*d.LastSeen)) {
		d.LastSeen = at
	}
}

// BTReadingValue sanitizes a property value. Property strings can contain
// opaque identifiers or credentials, so only numeric readings, booleans, and
// known state strings are published.
func BTReadingValue(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || raw[0] != '"' {
		return raw
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		switch strings.ToLower(s) {
		case "on", "off", "open", "closed", "locked", "unlocked", "idle", "active", "true", "false":
			return raw
		}
	}
	return nil
}

func btLogTime(line []byte) *time.Time {
	const layout = "01/02/06 15:04:05.000"
	if len(line) < len(layout) {
		return nil
	}
	t, e := time.ParseInLocation(layout, string(line[:len(layout)]), cstZone)
	if e != nil {
		return nil
	}
	return &t
}

func parseBTKeepAlive(method string, params json.RawMessage, line []byte, getDevice func(id, gw string) *BTDevice) {
	var rows []struct {
		DID, Parent string
		RSSI, Hops  *int
		TS          int64
	}
	if json.Unmarshal(params, &rows) != nil {
		return
	}
	for _, row := range rows {
		d := getDevice(row.DID, row.Parent)
		if d == nil {
			continue
		}
		d.Type = "ble"
		if method == "_sync.ble_mesh_keep_alive" {
			d.Type = "mesh"
		}
		var heartbeat *time.Time
		if row.TS > 0 && row.TS <= 253402300799 {
			t := time.Unix(row.TS, 0).UTC()
			heartbeat = &t
		} else {
			heartbeat = btLogTime(line)
		}
		if d.Heartbeat == nil || heartbeat != nil && !heartbeat.Before(*d.Heartbeat) {
			d.Heartbeat = heartbeat
			d.RSSI, d.Hops = row.RSSI, row.Hops
		}
		d.seen(heartbeat)
	}
}

func parseBTProperties(params json.RawMessage, line []byte, getDevice func(id, gw string) *BTDevice) {
	var rows []struct {
		DID, From  string
		SIID, PIID int
		Value      json.RawMessage
	}
	if json.Unmarshal(params, &rows) != nil {
		return
	}
	for _, row := range rows {
		if row.SIID <= 0 || row.PIID <= 0 || len(row.Value) == 0 || len(row.Value) > 256 || row.Value[0] == '{' || row.Value[0] == '[' {
			continue
		}
		d := getDevice(row.DID, row.From)
		if d == nil {
			continue
		}
		at := btLogTime(line)
		d.seen(at)
		d.Properties = append(d.Properties, BTProperty{row.SIID, row.PIID, BTReadingValue(row.Value), at})
		if len(d.Properties) > 5 {
			d.Properties = d.Properties[1:]
		}
	}
}

func parseBTEvent(params json.RawMessage, line []byte, getDevice func(id, gw string) *BTDevice) {
	var row struct {
		From string
		Dev  struct {
			DID, MAC string
			PDID     *int
		}
	}
	if json.Unmarshal(params, &row) != nil {
		return
	}
	d := getDevice(row.Dev.DID, row.From)
	if d == nil {
		return
	}
	d.seen(btLogTime(line))
	if d.Type == "" {
		d.Type = "ble"
	}
	if macRegex.MatchString(row.Dev.MAC) {
		d.MAC = strings.ToUpper(row.Dev.MAC)
	}
	if row.Dev.PDID != nil {
		d.Product = row.Dev.PDID
	}
}

// ParseBluetooth extracts Bluetooth gateways and devices from bt_service.log output.
func ParseBluetooth(raw []byte) BTSnapshot {
	devices := make(map[string]*BTDevice)
	gateways := make(map[string]string)
	getDevice := func(id, gw string) *BTDevice {
		if !btID.MatchString(id) {
			return nil
		}
		d := devices[id]
		if d == nil {
			d = &BTDevice{DID: id}
			devices[id] = d
		}
		if btID.MatchString(gw) {
			d.Gateway = gw
			if _, ok := gateways[gw]; !ok {
				gateways[gw] = ""
			}
		}
		return d
	}
	for _, line := range bytes.Split(raw, []byte{'\n'}) {
		if m := btGatewayLine.FindSubmatch(line); m != nil && btID.Match(m[1]) {
			gateways[string(m[1])] = string(m[2])
			continue
		}
		loc := btPayload.FindIndex(line)
		if loc == nil {
			continue
		}
		var frame struct {
			Method string
			Params json.RawMessage
		}
		if json.Unmarshal(line[loc[1]:], &frame) != nil {
			continue
		}
		switch frame.Method {
		case "_sync.ble_mesh_keep_alive", "_sync.ble_keep_alive":
			parseBTKeepAlive(frame.Method, frame.Params, line, getDevice)
		case "properties_changed":
			parseBTProperties(frame.Params, line, getDevice)
		case "_async.ble_event":
			parseBTEvent(frame.Params, line, getDevice)
		}
	}
	if len(devices) == 0 && len(gateways) == 0 {
		return BTSnapshot{Reason: "无可识别的蓝牙日志"}
	}
	s := BTSnapshot{Available: true, Gateways: []BTGateway{}, Devices: []BTDevice{}}
	for _, id := range slices.Sorted(maps.Keys(gateways)) {
		s.Gateways = append(s.Gateways, BTGateway{DID: id, Firmware: gateways[id]})
	}
	for _, id := range slices.Sorted(maps.Keys(devices)) {
		s.Devices = append(s.Devices, *devices[id])
	}
	return s
}

// BluetoothDeps injects host runtime hooks required by BluetoothStore.
type BluetoothDeps struct {
	Ctx           func() context.Context
	StartWorker   func(fn func())
	Run           ToolExecFunc
	SSHArgs       func(script string) []string
	RegistryOnly  func() bool
	SysRoot       func() string
	AliasPath     func() string
	HADir         func() string
	ObserveStatus func(available bool)
}

// BluetoothStore manages leased Bluetooth log polling and persistent device aliases.
type BluetoothStore struct {
	mu          sync.Mutex
	until, next time.Time
	running     bool
	ready       chan struct{}
	cached      BTSnapshot
	aliasMu     sync.Mutex
	aliasPath   string
	aliases     map[string]string
}

func (b *BluetoothStore) resolveAliasPath(deps BluetoothDeps) string {
	if deps.AliasPath != nil {
		if p := deps.AliasPath(); p != "" {
			return p
		}
	}
	return b.aliasPath
}

// View returns the latest Bluetooth snapshot, extending the active polling lease.
// One timer runs per active lease; concurrent viewers share the cached result or in-flight read.
func (b *BluetoothStore) View(ctx context.Context, deps BluetoothDeps) (BTSnapshot, error) {
	now := time.Now()
	b.mu.Lock()
	b.until = now.Add(BTLease)
	if !b.running {
		b.running = true
		if !now.Before(b.next) {
			b.ready = make(chan struct{})
		}
		if deps.StartWorker != nil {
			deps.StartWorker(func() { b.Loop(deps) })
		} else {
			go func() {
				defer sysx.RecoverTask("bluetooth")
				b.Loop(deps)
			}()
		}
	}
	ready := b.ready
	b.mu.Unlock()
	if ready != nil {
		select {
		case <-ctx.Done():
			return BTSnapshot{}, ctx.Err()
		case <-ready:
		}
	}
	b.mu.Lock()
	s := b.cached
	b.mu.Unlock()
	if !s.Available {
		return s, nil
	}
	b.aliasMu.Lock()
	defer b.aliasMu.Unlock()
	if err := b.loadAliasesLocked(b.resolveAliasPath(deps)); err != nil {
		return BTSnapshot{ReadAt: s.ReadAt, Reason: "蓝牙别名读取失败"}, nil
	}
	s.Devices = slices.Clone(s.Devices)
	for i := range s.Devices {
		s.Devices[i].Alias = b.aliases[s.Devices[i].DID]
	}
	return s, nil
}

// Loop polls the Bluetooth gateway log while the active UI lease remains valid.
func (b *BluetoothStore) Loop(deps BluetoothDeps) {
	ctx := context.Background()
	if deps.Ctx != nil && deps.Ctx() != nil {
		ctx = deps.Ctx()
	}
	for {
		b.mu.Lock()
		now := time.Now()
		if ctx.Err() != nil || !now.Before(b.until) {
			b.running = false
			if b.ready != nil {
				close(b.ready)
				b.ready = nil
			}
			b.mu.Unlock()
			return
		}
		delay := b.next.Sub(now)
		if delay <= 0 && b.ready == nil {
			b.ready = make(chan struct{})
		}
		b.mu.Unlock()
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
			case <-timer.C:
			}
			continue
		}
		haDir := ""
		if deps.HADir != nil {
			haDir = deps.HADir()
		}
		var args []string
		if deps.SSHArgs != nil {
			args = deps.SSHArgs(BTTailCmd)
		}
		registryOnly := (deps.RegistryOnly != nil && deps.RegistryOnly()) ||
			(deps.SSHArgs != nil && len(args) == 0 && haDir != "")
		var s BTSnapshot
		if registryOnly {
			sysRoot := "/sys"
			if deps.SysRoot != nil && deps.SysRoot() != "" {
				sysRoot = deps.SysRoot()
			}
			s = ReadHABluetoothInventory(haDir, sysRoot)
		} else {
			var raw []byte
			var err error
			if deps.Run != nil {
				raw, err = deps.Run(ctx, ToolCmd{Class: "ap-log", Name: "/usr/bin/ssh", Args: args, Timeout: 5 * time.Second, MaxOut: BTLogLimit})
			} else {
				err = ErrToolUnavailable
			}
			s = BTSnapshot{Reason: "蓝牙网关日志不可用"}
			if err == nil {
				s = ParseBluetooth(raw)
				if s.Available && haDir != "" {
					AddBluetoothNames(&s, haDir)
				}
			} else if errors.Is(err, ErrToolBusy) {
				s.Reason = "网关读取繁忙"
			} else if errors.Is(err, ErrToolTimeout) {
				s.Reason = "网关读取超时"
			}
		}
		if ctx.Err() == nil && deps.ObserveStatus != nil {
			deps.ObserveStatus(s.Available)
		}
		s.ReadAt = time.Now()
		b.mu.Lock()
		b.cached = s
		b.next = now.Add(BTInterval)
		close(b.ready)
		b.ready = nil
		b.mu.Unlock()
	}
}

func (b *BluetoothStore) loadAliasesLocked(path string) error {
	if b.aliases != nil && b.aliasPath == path {
		return nil
	}
	m := map[string]string{}
	if path != "" {
		raw, err := safeops.Read(path, 1<<20)
		if err == nil {
			if json.Unmarshal(raw, &m) != nil || m == nil {
				return errors.New("invalid aliases")
			}
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	b.aliasPath = path
	b.aliases = m
	return nil
}

// SaveAlias persists or clears a manual alias for a Bluetooth device DID.
func (b *BluetoothStore) SaveAlias(path, id, alias string) error {
	b.aliasMu.Lock()
	defer b.aliasMu.Unlock()
	if err := b.loadAliasesLocked(path); err != nil {
		return err
	}
	next := maps.Clone(b.aliases)
	if alias == "" {
		delete(next, id)
	} else {
		next[id] = alias
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if len(raw) > 1<<20 {
		return errors.New("alias capacity exceeded")
	}
	if err = sysx.Replace(path, raw, 0o600, false); err != nil {
		return err
	}
	b.aliases = next
	return nil
}

// ReadHABluetoothInventory reads Xiaomi/Bluetooth devices directly from Home Assistant
// .storage registries without AP SSH access. RSSI and Hops are intentionally omitted (nil)
// so no unmeasured RF telemetry is ever fabricated.
func ReadHABluetoothInventory(haDir, sysRoot string) BTSnapshot {
	if sysRoot == "" {
		sysRoot = "/sys"
	}
	adapter := readBluetoothAdapterAt(sysRoot, nil)
	snap := BTSnapshot{
		Source:   "ha-registry",
		Adapter:  adapter,
		Gateways: []BTGateway{},
		Devices:  []BTDevice{},
	}
	if strings.TrimSpace(haDir) == "" {
		snap.Reason = "未配置 Home Assistant 设备目录"
		return snap
	}
	root, err := os.OpenRoot(haDir)
	if err != nil {
		snap.Reason = "无法读取 Home Assistant 设备目录"
		return snap
	}
	defer root.Close()

	var devices struct {
		Data struct {
			Devices []struct {
				Identifiers [][]string `json:"identifiers"`
				Connections [][]string `json:"connections"`
				Name        string     `json:"name"`
				Model       string     `json:"model"`
				CustomName  string     `json:"name_by_user"`
				Area        string     `json:"area_id"`
				Disabled    string     `json:"disabled_by"`
			} `json:"devices"`
		} `json:"data"`
	}
	if !registryFile(root, "core.device_registry", 2<<20, &devices) {
		snap.Reason = "无法解析 Home Assistant 设备注册表"
		return snap
	}
	var areas struct {
		Data struct {
			Areas []struct {
				ID     string `json:"id"`
				AreaID string `json:"area_id"`
				Name   string `json:"name"`
			} `json:"areas"`
		} `json:"data"`
	}
	rooms := make(map[string]string)
	if registryFile(root, "core.area_registry", 128<<10, &areas) {
		for _, a := range areas.Data.Areas {
			key := strings.TrimSpace(a.ID)
			if key == "" {
				key = strings.TrimSpace(a.AreaID)
			}
			if key != "" {
				rooms[key] = registryLabel(a.Name)
			}
		}
	}
	seen := make(map[string]bool)
	for _, d := range devices.Data.Devices {
		if d.Disabled != "" {
			continue
		}
		did, devType := extractHABTIdentifier(d.Identifiers)
		if did == "" || seen[did] {
			continue
		}
		seen[did] = true
		name := registryLabel(d.CustomName)
		if name == "" {
			name = registryLabel(d.Name)
		}
		var mac string
		for _, conn := range d.Connections {
			if len(conn) == 2 && (conn[0] == "bluetooth" || conn[0] == "mac") && macRegex.MatchString(conn[1]) {
				mac = strings.ToUpper(conn[1])
				break
			}
		}
		snap.Devices = append(snap.Devices, BTDevice{
			BTIdentity: BTIdentity{
				Name:  name,
				Room:  rooms[d.Area],
				Model: registryLabel(d.Model),
			},
			DID:  did,
			Type: devType,
			MAC:  mac,
		})
	}
	slices.SortFunc(snap.Devices, func(a, b BTDevice) int { return strings.Compare(a.DID, b.DID) })
	if len(snap.Devices) > 0 || adapter != nil {
		snap.Available = true
	} else {
		snap.Reason = "未发现已注册的蓝牙设备"
	}
	return snap
}

func extractHABTIdentifier(ids [][]string) (did, devType string) {
	for _, id := range ids {
		if len(id) != 2 {
			continue
		}
		switch id[0] {
		case "xiaomi_home":
			raw, ok := strings.CutPrefix(id[1], "cn_")
			if !ok {
				continue
			}
			if strings.HasPrefix(raw, "blt_") {
				cand := strings.ReplaceAll(raw, "_", ".")
				if btID.MatchString(cand) {
					return cand, "ble"
				}
			}
			if btID.MatchString(raw) {
				return raw, "mesh"
			}
		case "bluetooth", "bthome", "xiaomi_ble":
			cand := strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(id[1])), ":", "")
			if btID.MatchString(cand) {
				return cand, "ble"
			}
		}
	}
	return "", ""
}

// RegisterRoutes mounts the Bluetooth device and alias endpoints onto mux.
func (b *BluetoothStore) RegisterRoutes(mux *http.ServeMux, deps BluetoothDeps) {
	mux.HandleFunc("GET /api/v1/bluetooth/devices", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
			return
		}
		if deps.Ctx == nil || deps.Ctx() == nil {
			httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "蓝牙采集不可用")
			return
		}
		s, err := b.View(r.Context(), deps)
		if err == nil {
			httpx.WriteJSON(w, s)
		}
	})
	mux.HandleFunc("POST /api/v1/bluetooth/alias", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			DID   string
			Alias *string
		}
		if err := httpx.DecodeJSONBody(w, r, &body, 1024); err != nil {
			httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeInvalidJSON, "请求格式无效")
			return
		}
		if !btID.MatchString(body.DID) || body.Alias == nil || utf8.RuneCountInString(*body.Alias) > 64 {
			httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "设备标识或别名无效")
			return
		}
		if err := b.SaveAlias(b.resolveAliasPath(deps), body.DID, strings.TrimSpace(*body.Alias)); err != nil {
			httpx.WriteAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "蓝牙别名保存失败")
			return
		}
		httpx.WriteJSON(w, map[string]bool{"ok": true})
	})
}
