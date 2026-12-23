package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/safeops"
	"log"
	"maps"
	"net/http"
	"sort"
	"time"
)

func (s *policy6State) snapshot() DeviceControlStore {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.devStore // copy-on-write, including all loaded records
}
func (s *policy6State) publishPlan(p devicePlan, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kernelUnknown.Store(err != nil)
	if err != nil {
		s.retryDevice = true
		s.runtime = nil
		s.checkedAt = 0
		s.deviceError = "网关策略未确认，等待重试"
		if s.releasePending.Load() {
			s.deviceError = ctlUnsavedLift
		}
		return
	}
	var n int32
	for _, r := range p.Status {
		if r.Down > 0 || r.Up > 0 || r.State == "scheduled" || r.State == "quota-block" {
			n++
		}
	}
	s.activeCount.Store(n)
	s.runtime = p.Status
	s.checkedAt = time.Now().Unix()
	s.deviceError = ""
	s.retryDevice = false
}
func (s *policy6State) refreshDevices(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 9*time.Second)
	defer cancel()
	if s.deviceGate.acquire(ctx) != nil {
		return
	}
	defer s.deviceGate.release()
	if s.command == nil {
		return
	}
	if s.deviceReadFailed && !s.releasePending.Load() {
		s.publishPlan(devicePlan{}, errors.New("设备策略存储未就绪"))
		return
	}
	st := s.snapshot()
	s.mu.Lock()
	force := s.retryDevice || s.checkedAt == 0
	s.mu.Unlock()
	if s.releasePending.Load() {
		_ = s.commitDevices(ctx, st, st, true)
		return
	}
	if len(st.Devices) == 0 && !force {
		return
	}
	if safeops.Installed(nil).HasPending() {
		return
	}
	if s.a.sub.ctl != nil && !s.a.sub.ctl.armed() {
		st.Devices = nil
	}
	p := s.plan(ctx, st.Devices, time.Now().In(cstZone))
	err := s.applyPlan(ctx, p, force)
	s.publishPlan(p, err)
}

var (
	errDeviceCommitRestoreUnknown = errors.New("策略应用和还原未确认，请检查网关")
	errDeviceCommitRolledBack     = errors.New("策略未生效，已还原原设置")
)

func deviceCommitErrorMessage(err error) string {
	switch {
	case errors.Is(err, errCtlDisarmed):
		return "管控写入尚未开放"
	case errors.Is(err, errDeviceCommitRestoreUnknown):
		return "策略应用和还原未确认，请检查网关"
	case errors.Is(err, errDeviceCommitRolledBack):
		return "策略未生效，已还原原设置"
	default:
		return "设备策略更新失败"
	}
}

// A change is acknowledged only after the kernel and the durable copy agree.
// Never update maps in place: the migration worker may still read the old copy.
func (s *policy6State) commitDevices(ctx context.Context, old, next DeviceControlStore, clear bool) error {
	if s.a.sub.ctl != nil && !s.a.sub.ctl.armed() && !clear {
		// A delete is still allowed when disarmed. It must not re-arm other records.
		if len(next.Devices) >= len(old.Devices) {
			return errCtlDisarmed
		}
	}
	devices := next.Devices
	if s.a.sub.ctl != nil && !s.a.sub.ctl.armed() {
		devices = nil
	}
	p := s.plan(ctx, devices, time.Now().In(cstZone))
	previous := s.applied
	if previous.Status == nil && !clear {
		previous = s.plan(ctx, old.Devices, time.Now().In(cstZone))
	}
	if s.a.sub.ctl != nil && !s.a.sub.ctl.armed() {
		previous = devicePlan{}
	}
	s.mu.Lock()
	force := s.retryDevice || s.checkedAt == 0 || clear
	s.mu.Unlock()
	if clear {
		return s.releaseDevices(ctx, old, next, p)
	}
	err := s.applyPlan(ctx, p, force)
	if err == nil {
		s.mu.Lock()
		s.devStore = next
		if saveErr := s.saveDevicesLocked(); saveErr != nil {
			s.devStore = old
			err = errors.New("策略保存失败")
		}
		s.mu.Unlock()
	}
	if err != nil {
		restore, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		rb := s.applyPlan(restore, previous, true)
		s.publishPlan(previous, rb)
		if rb != nil {
			return errDeviceCommitRestoreUnknown
		}
		return fmt.Errorf("%w: %w", errDeviceCommitRolledBack, err)
	}
	s.publishPlan(p, err)
	return err
}

type policyRequest struct {
	Preview       DevicePolicyRecord `json:"preview"`
	Action        string             `json:"action"`
	Device        DevicePolicyRecord `json:"device"`
	MAC           string             `json:"mac"`
	AntiRandomMAC bool               `json:"antiRandomMac"`
	Ticket        string             `json:"ticket"`
}

func (h policy6Routes) handleDevicePolicy(w http.ResponseWriter, r *http.Request) {
	if isFNOSPlatform(activeSite()) {
		writeUnsupportedPlatform(w, "当前主机平台不支持单机 QoS / 配额 / 时段策略")
		return
	}
	s := h.deps.Policy6()
	if s == nil {
		ctlFail(w, errCtlUnavailable)
		return
	}
	if r.Method == http.MethodGet {
		h.handleDevicePolicyGet(w, r, s)
		return
	}
	q, ok := decodeDevicePolicyRequest(w, r)
	if !ok {
		return
	}
	op, t, ok := h.authorizeDevicePolicy(w, r, s, q.Action)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 12*time.Second)
	defer cancel()
	if err := s.deviceGate.acquire(ctx); err != nil {
		ctlFail(w, err)
		return
	}
	defer s.deviceGate.release()
	if s.deviceReadFailed {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "设备策略文件不可读，未覆盖原记录")
		return
	}
	if s.releasePending.Load() {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, ctlUnsavedLift)
		return
	}
	old := s.snapshot()
	next := old
	next.Devices = maps.Clone(old.Devices)
	mac := upperMAC(q.MAC)
	if q.MAC == "" {
		mac = upperMAC(q.Device.MAC)
	}
	now := time.Now()
	if (q.Action == "delete" || q.Action == "override30m") && mac != "" && mac == upperMAC(op.MAC) {
		ctlFail(w, errCtlImmune)
		return
	}
	switch q.Action {
	case "anti_random_mac":
		h.handleAntiRandomMAC(w, s, old, q.AntiRandomMAC)
		return
	case "delete":
		if mac == "" {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效 MAC")
			return
		}
		if v := r.URL.Query().Get("revision"); v != "" && v != fmt.Sprint(old.Devices[mac].UpdatedAt) {
			writeAPIError(w, http.StatusConflict, httpx.CodeConflict, "设置已变更，请刷新后重试")
			return
		}
		delete(next.Devices, mac)
	case "override30m":
		if !validDevice(mac, t) {
			ctlFail(w, errCtlImmune)
			return
		}
		rec, exists := old.Devices[mac]
		if !exists {
			rec = DevicePolicyRecord{MAC: mac, Name: q.Device.Name, Enabled: true}
		}
		if len(rec.Name) > 256 {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "设备名过长")
			return
		}
		rec.OverrideUntil = now.Add(30 * time.Minute).Unix()
		rec.UpdatedAt = max(now.Unix(), rec.UpdatedAt+1)
		next.Devices[mac] = rec
	default:
		var done bool
		mac, done = h.applyDevicePolicyUpsert(w, s, q, op, t, old, &next, now)
		if done {
			return
		}
	}
	if len(next.Devices) > policy6MaxDevices {
		ctlFail(w, errCtlFull)
		return
	}
	if err := s.commitDevices(ctx, old, next, false); err != nil {
		log.Printf("handleDevicePolicy commitDevices failed (mac=%s): %v", mac, err)
		msg := deviceCommitErrorMessage(err)
		h.deps.RecordAudit("operation", "warn", "设备策略更新失败", map[string]string{"mac": mac, "reason": msg})
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, msg)
		return
	}
	h.finishDevicePolicyWrite(w, ctx, s, q.Action, op, mac, next.Devices[mac])
}

func (h policy6Routes) handleDevicePolicyGet(w http.ResponseWriter, r *http.Request, s *policy6State) {
	ctl := h.deps.Control()
	s.mu.Lock()
	list := make([]DevicePolicyRecord, 0, len(s.devStore.Devices))
	for _, rec := range s.devStore.Devices {
		list = append(list, rec)
	}
	result := map[string]any{"antiRandomMac": s.devStore.AntiRandomMAC, "devices": list, "runtime": s.runtime, "checkedAt": s.checkedAt, "error": s.deviceError, "policyVersion": deviceVersion}
	s.mu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].UpdatedAt > list[j].UpdatedAt })
	if ctl != nil {
		result["armed"] = ctl.armed() && s.command != nil && !s.deviceReadFailed && !s.releasePending.Load()
		if op, err := ctl.operator(r, false); err == nil && op.MAC != "" {
			result["operatorMac"] = op.MAC
		}
	}
	writeJSON(w, result)
}

func decodeDevicePolicyRequest(w http.ResponseWriter, r *http.Request) (policyRequest, bool) {
	var q policyRequest
	switch r.Method {
	case http.MethodPost:
		if decodeJSONBody(w, r, &q, 16384) != nil {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeInvalidJSON, "无效请求")
			return q, false
		}
		if q.Action == "" {
			q.Action = "upsert"
		}
		if q.Action != "prepare" && q.Action != "upsert" && q.Action != "override30m" && q.Action != "anti_random_mac" {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效操作")
			return q, false
		}
	case http.MethodDelete:
		q.Action = "delete"
		q.MAC = r.URL.Query().Get("mac")
	default:
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return q, false
	}
	return q, true
}

func (h policy6Routes) authorizeDevicePolicy(w http.ResponseWriter, r *http.Request, s *policy6State, action string) (ctlOperator, ctlTopology, bool) {
	ctl := h.deps.Control()
	var op ctlOperator
	t := defaultCtlTopology()
	if s.command == nil {
		ctlFail(w, errCtlUnavailable)
		return op, t, false
	}
	if ctl != nil {
		t = ctl.topology()
		if action != "delete" || ctl.armed() {
			if !ctl.armed() {
				ctlFail(w, errCtlDisarmed)
				return op, t, false
			}
			var err error
			op, err = ctl.operator(r, true)
			if err != nil {
				ctlFail(w, err)
				return op, t, false
			}
		}
	} else if installedRouter {
		ctlFail(w, errCtlUnavailable)
		return op, t, false
	}
	return op, t, true
}

func (h policy6Routes) handleAntiRandomMAC(w http.ResponseWriter, s *policy6State, old DeviceControlStore, enabled bool) {
	s.mu.Lock()
	s.devStore.AntiRandomMAC = enabled
	err := s.saveDevicesLocked()
	if err != nil {
		s.devStore = old
	}
	s.mu.Unlock()
	if err != nil {
		log.Printf("handleAntiRandomMAC save failed: %v", err)
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "保存失败")
		return
	}
	h.deps.RecordAudit("operation", "notice", "更新陌生设备随机地址提醒", nil)
	writeJSON(w, map[string]any{"ok": true, "antiRandomMac": enabled, "kernelMessage": "提醒设置已更新"})
}

func (h policy6Routes) applyDevicePolicyUpsert(
	w http.ResponseWriter,
	s *policy6State,
	q policyRequest,
	op ctlOperator,
	t ctlTopology,
	old DeviceControlStore,
	next *DeviceControlStore,
	now time.Time,
) (string, bool) {
	ctl := h.deps.Control()
	d := q.Device
	if q.Action == "prepare" {
		d = q.Preview
	}
	if err := validateDevice(&d, t); err != nil {
		if errors.Is(err, errCtlImmune) {
			ctlFail(w, err)
		} else {
			log.Printf("applyDevicePolicyUpsert validation failed: %v", err)
			msg := "设备策略参数无效"
			var vErr deviceValidationError
			if errors.As(err, &vErr) {
				msg = string(vErr)
			}
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, msg)
		}
		return "", true
	}
	mac := d.MAC
	if mac == upperMAC(op.MAC) {
		ctlFail(w, errCtlImmune)
		return mac, true
	}
	current := old.Devices[mac]
	if current.UpdatedAt != d.UpdatedAt {
		writeAPIError(w, http.StatusConflict, httpx.CodeConflict, "设置已变更，请刷新后重试")
		return mac, true
	}
	d.OverrideUntil = current.OverrideUntil
	d.PolicyVersion = deviceVersion
	if ctl != nil {
		raw, _ := json.Marshal(d)
		if q.Action == "prepare" {
			ticket, err := ctl.Issue("device-policy", string(raw), op.IP)
			if err != nil {
				ctlFail(w, err)
				return mac, true
			}
			writeJSON(w, map[string]any{"ticket": ticket, "expiresIn": int(ctlTicketTTL / time.Second)})
			return mac, true
		}
		if err := ctl.Redeem(q.Ticket, "device-policy", string(raw), op.IP); err != nil {
			ctlFail(w, err)
			return mac, true
		}
	}
	d.IP = s.lookupIPv4(mac)
	d.UpdatedAt = max(now.Unix(), current.UpdatedAt+1)
	next.Devices[mac] = d
	return mac, false
}

func (h policy6Routes) finishDevicePolicyWrite(
	w http.ResponseWriter,
	ctx context.Context,
	s *policy6State,
	action string,
	op ctlOperator,
	mac string,
	saved DevicePolicyRecord,
) {
	msg := "策略已更新"
	if action == "delete" {
		msg = "设备策略已清除"
	}
	if action == "override30m" {
		msg = "设备策略已临时放行 30 分钟"
		if c := h.deps.Control(); c != nil {
			c.mu.Lock()
			paused := false
			for _, e := range c.st.Entries {
				if e.MAC == mac {
					paused = true
					break
				}
			}
			c.mu.Unlock()
			if paused {
				if err := c.emergencyFor(ctx, op, mac, 1800); err != nil {
					msg = "限速与排期已放行，手动暂停仍然有效"
					writeJSON(w, map[string]any{"ok": true, "kernelApplied": false, "kernelMessage": msg})
					return
				}
			}
		}
	}
	if s.applied.Status[mac].QuotaUnknown {
		msg = "流量库不可用，配额暂未执行"
	}
	h.deps.RecordAudit("operation", "notice", msg, map[string]string{"mac": mac, "action": action})
	writeJSON(w, map[string]any{"ok": true, "device": saved, "kernelApplied": !s.applied.Status[mac].QuotaUnknown, "kernelMessage": msg})
}
