package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"homelab-agent/internal/httpx"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Durations offered by the console. Anything else is rejected.
var ctlDurations = map[string]int64{"15m": 900, "1h": 3600, "forever": 0}

type ctlRequest struct {
	Action   string `json:"action"`
	MAC      string `json:"mac"`
	Duration string `json:"duration"`
	Role     string `json:"role"`
	Proto    string `json:"proto"`
	ExtPort  int    `json:"extPort"`
	Ticket   string `json:"ticket"`
}

// params is the canonical form a ticket is bound to.
func (q ctlRequest) params() (string, bool) {
	switch q.Action {
	case ctlModePause, ctlModeLAN:
		_, ok := ctlDurations[q.Duration]
		return upperMAC(q.MAC) + "|" + q.Duration, ok && upperMAC(q.MAC) != ""
	case "emergency":
		return upperMAC(q.MAC), q.MAC == "" || upperMAC(q.MAC) != ""
	case "clear":
		return "", true
	case "upnp-revoke":
		p := strings.ToUpper(q.Proto)
		return p + "|" + strconv.Itoa(q.ExtPort), (p == "TCP" || p == "UDP") && q.ExtPort >= 1 && q.ExtPort <= 65535
	}
	return "", false
}

// ctlRestricts reports whether a control write adds to what is limited. Those
// share the network-change slot and wait for a pending change to be settled.
// Releasing, clearing and the rescue page never pass through here.
func ctlRestricts(r *http.Request) bool {
	switch r.URL.Path {
	case "/api/v1/policy/device-control":
		return true
	case "/api/v1/control/emergency":
		return true
	case "/api/v1/control/device":
		if r.Body == nil {
			return false
		}
		// Peek at what the handler will decode, then hand the same bytes on.
		head, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
		r.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(head), r.Body), r.Body}
		var q ctlRequest
		return json.Unmarshal(head, &q) == nil && (q.Action == ctlModePause || q.Action == ctlModeLAN)
	}
	return false
}

func ctlFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errCtlUnavailable):
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeUnavailable, "仅限网关")
	case errors.Is(err, errCtlDisarmed):
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeDisarmed, "管控写入尚未开放")
	case errors.Is(err, errCtlBusy):
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeBusy, "正在处理另一项变更，请重试")
	case errors.Is(err, errCtlImmune):
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "网关、接入点与当前操作设备不可限制")
	case errors.Is(err, errCtlOperator):
		writeAPIError(w, http.StatusForbidden, httpx.CodeOperatorUnverified, "无法确认当前操作设备")
	case errors.Is(err, errCtlTicket):
		writeAPIError(w, http.StatusForbidden, httpx.CodeInvalidTicket, "确认已失效，请重新操作")
	case errors.Is(err, errCtlFull):
		writeAPIError(w, http.StatusConflict, httpx.CodeLimitReached, "受限设备数量已达上限")
	case errors.Is(err, errCtlKernel):
		writeAPIError(w, http.StatusConflict, httpx.CodeKernelError, "内核状态未知，请重试解除")
	case errors.Is(err, errCtlGuardLost):
		writeAPIError(w, http.StatusConflict, httpx.CodeGuardLost, "限制已全部解除，管理入口保护未能保留")
	default:
		log.Printf("control: operation failed: %v", err)
		writeAPIError(w, http.StatusConflict, httpx.CodeConflict, "设备管控操作未完成")
	}
}

func writeControlDeviceBookErr(w http.ResponseWriter, opName string, err error) {
	switch err.Error() {
	case "无效参数":
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效参数")
	case "标签数量已达上限":
		writeAPIError(w, http.StatusBadRequest, httpx.CodeLimitReached, "标签数量已达上限")
	default:
		log.Printf("control: %s failed: %v", opName, err)
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "保存设备状态失败")
	}
}

func upnpRevokeUserMsg(err error) (string, bool) {
	switch err.Error() {
	case "无效参数",
		"租约文件位置异常",
		"租约不可读",
		"映射已不存在",
		"租约刚被更新，未改动，请重试",
		"租约写入失败，未改动",
		"服务重启失败，无法安全还原租约，请检查 miniupnpd",
		"服务重启失败，租约还原未确认，请检查 miniupnpd",
		"服务重启失败，租约文件已还原，请核对服务和映射状态",
		"服务已重启，但无法复核映射是否消失",
		"服务已重启，但映射仍然存在":
		return err.Error(), true
	default:
		return "", false
	}
}

type controlRoutes struct{ deps policyRoutesDeps }

func (h controlRoutes) register(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/control/status", h.handleControlStatus)

	// Step one: the server names what will happen and hands out a ticket for exactly that.
	mux.HandleFunc("/api/v1/control/prepare", h.controlPost(h.handleControlPrepare))
	mux.HandleFunc("/api/v1/control/device", h.controlPost(h.handleControlDevice))
	mux.HandleFunc("/api/v1/control/emergency", h.controlPost(h.handleControlEmergency))
	mux.HandleFunc("/api/v1/control/clear", h.controlPost(h.handleControlClear))
	mux.HandleFunc("/api/v1/control/wol", h.controlPost(h.handleControlWOL))
	mux.HandleFunc("/api/v1/control/role", h.controlPost(h.handleControlRole))
	mux.HandleFunc("/api/v1/control/trust", h.controlPost(h.handleControlTrust))

	diagSlot := make(chan struct{}, 1)
	mux.HandleFunc("/api/v1/control/diagnose", func(w http.ResponseWriter, r *http.Request) {
		h.handleControlDiagnose(w, r, diagSlot)
	})

	// Under /api/v1/system/ so it shares the single network-change slot.
	mux.HandleFunc("/api/v1/system/sqm-mode", h.deps.HandleSQMMode)

	mux.HandleFunc("/api/v1/control/upnp", h.handleControlUPnP)
	mux.HandleFunc("/api/v1/control/upnp/revoke", h.controlPost(h.handleControlUPnPRevoke))
}

func (h controlRoutes) controlPost(fn func(w http.ResponseWriter, r *http.Request, q ctlRequest, op ctlOperator)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
			return
		}
		ctl := h.deps.Control()
		if ctl == nil {
			ctlFail(w, errCtlUnavailable)
			return
		}
		var q ctlRequest
		if err := decodeJSONBody(w, r, &q, 4096); err != nil {
			writeDecodeJSONError(w, err, "bad json")
			return
		}
		// Lifting limits never depends on identifying the caller.
		op, _ := ctl.operator(r, true)
		fn(w, r, q, op)
	}
}

// redeemControlTicket enforces the server side of the two-step confirmation.
func (h controlRoutes) redeemControlTicket(w http.ResponseWriter, q ctlRequest, op ctlOperator) bool {
	params, ok := q.params()
	if !ok {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效参数")
		return false
	}
	if err := h.deps.Control().Redeem(q.Ticket, q.Action, params, op.IP); err != nil {
		ctlFail(w, err)
		return false
	}
	return true
}

// auditControlAction records restrictions and their release with the device they touch.
func (h controlRoutes) auditControlAction(level, summary string, q ctlRequest, op ctlOperator, err error) {
	f := map[string]string{"action": q.Action, "client": op.IP, "status": "ok"}
	if mac := upperMAC(q.MAC); mac != "" {
		f["target"] = mac
	}
	if err != nil {
		level, f["status"], f["reason"] = "warn", "failed", err.Error()
		summary += "未执行"
	}
	h.deps.RecordAudit("operation", level, summary, f)
}

func (h controlRoutes) writeControlResult(w http.ResponseWriter, op ctlOperator, err error) {
	if err != nil {
		ctlFail(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "status": h.deps.Control().Status(op)})
}

func (h controlRoutes) handleControlStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	ctl := h.deps.Control()
	if ctl == nil {
		ctlFail(w, errCtlUnavailable)
		return
	}
	op, _ := ctl.operator(r, false)
	writeJSON(w, ctl.Status(op))
}

func (h controlRoutes) handleControlPrepare(w http.ResponseWriter, _ *http.Request, q ctlRequest, op ctlOperator) {
	if isFNOSPlatform(activeSite()) && (q.Action == ctlModeLAN || q.Action == "upnp-revoke") {
		writeUnsupportedPlatform(w, "当前主路由不支持该控制操作")
		return
	}
	ctl := h.deps.Control()
	params, ok := q.params()
	if !ok {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效参数")
		return
	}
	if q.Action != "clear" && op.Unverified {
		ctlFail(w, errCtlOperator)
		return
	}
	if q.Action == ctlModePause || q.Action == ctlModeLAN {
		if mac := upperMAC(q.MAC); ctl.topology().immune(mac) || mac == op.MAC {
			ctlFail(w, errCtlImmune)
			return
		}
	}
	if q.Action != "clear" && !ctl.armed() {
		ctlFail(w, errCtlDisarmed)
		return
	}
	ticket, err := ctl.Issue(q.Action, params, op.IP)
	if err != nil {
		log.Printf("control: issue ticket failed: %v", err)
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "无法签发确认")
		return
	}
	writeJSON(w, map[string]any{"ticket": ticket, "expiresIn": int(ctlTicketTTL / time.Second)})
}

func (h controlRoutes) handleControlDevice(w http.ResponseWriter, r *http.Request, q ctlRequest, op ctlOperator) {
	ctl := h.deps.Control()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
	defer cancel()
	if q.Action == "release" {
		err := ctl.Release(ctx, op, q.MAC)
		h.auditControlAction("notice", "解除设备限制", q, op, err)
		h.writeControlResult(w, op, err)
		return
	}
	if q.Action != ctlModePause && q.Action != ctlModeLAN {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效操作")
		return
	}
	if isFNOSPlatform(activeSite()) && q.Action == ctlModeLAN {
		writeUnsupportedPlatform(w, "当前主路由仅支持暂停上网，不支持仅留内网模式")
		return
	}
	if !h.redeemControlTicket(w, q, op) {
		return
	}
	err := ctl.Restrict(ctx, op, q.MAC, q.Action, ctlDurations[q.Duration])
	summary := "暂停设备上网"
	if q.Action == ctlModeLAN {
		summary = "设备仅留内网"
	}
	h.auditControlAction("warn", summary, q, op, err)
	h.writeControlResult(w, op, err)
}

func (h controlRoutes) handleControlEmergency(w http.ResponseWriter, r *http.Request, q ctlRequest, op ctlOperator) {
	q.Action = "emergency"
	if !h.redeemControlTicket(w, q, op) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
	defer cancel()
	err := h.deps.Control().Emergency(ctx, op, q.MAC)
	h.auditControlAction("warn", "临时解除设备限制 1 小时", q, op, err)
	h.writeControlResult(w, op, err)
}

func (h controlRoutes) handleControlClear(w http.ResponseWriter, r *http.Request, q ctlRequest, op ctlOperator) {
	q.Action = "clear"
	if !h.redeemControlTicket(w, q, op) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
	defer cancel()
	_, err := h.deps.Control().Clear(ctx)
	h.auditControlAction("warn", "清空全部设备限制", q, op, err)
	h.writeControlResult(w, op, err)
}

func (h controlRoutes) handleControlWOL(w http.ResponseWriter, r *http.Request, q ctlRequest, _ ctlOperator) {
	ctl := h.deps.Control()
	mac := upperMAC(q.MAC)
	if mac == "" {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "无效参数")
		return
	}
	if ctl.run == nil || ctl.run.wake == nil {
		ctlFail(w, errCtlUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := ctl.run.wake(ctx, mac); err != nil {
		log.Printf("control: wake %s failed: %v", mac, err)
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "唤醒包发送失败")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (h controlRoutes) handleControlRole(w http.ResponseWriter, _ *http.Request, q ctlRequest, op ctlOperator) {
	if err := h.deps.Control().devices.SetRole(q.MAC, q.Role); err != nil {
		writeControlDeviceBookErr(w, "set role", err)
		return
	}
	h.writeControlResult(w, op, nil)
}

func (h controlRoutes) handleControlTrust(w http.ResponseWriter, _ *http.Request, q ctlRequest, op ctlOperator) {
	ctl := h.deps.Control()
	if err := ctl.devices.Trust(q.MAC, q.Role); err != nil {
		writeControlDeviceBookErr(w, "trust", err)
		return
	}
	h.writeControlResult(w, op, nil)
}

func (h controlRoutes) handleControlDiagnose(w http.ResponseWriter, r *http.Request, diagSlot chan struct{}) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	mac, ip, domain := upperMAC(q.Get("mac")), strings.TrimSpace(q.Get("ip")), strings.ToLower(strings.TrimSpace(q.Get("domain")))
	if (q.Get("mac") != "" && mac == "") || (ip != "" && net.ParseIP(ip) == nil) ||
		(domain != "" && (len(domain) > 253 || !diagDomainRe.MatchString(domain))) || (mac == "" && ip == "" && domain == "") {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "请输入设备或域名")
		return
	}
	select {
	case diagSlot <- struct{}{}:
		defer func() { <-diagSlot }()
	default:
		writeAPIError(w, http.StatusTooManyRequests, httpx.CodeBusy, "诊断进行中")
		return
	}
	writeJSON(w, h.deps.DiagnoseConnectivity(r.Context(), mac, ip, domain))
}

func (h controlRoutes) handleControlUPnP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	if !installedRouter && !isFNOSPlatform(activeSite()) {
		ctlFail(w, errCtlUnavailable)
		return
	}
	st := h.deps.UPnPStatus(r.Context())
	if !st.Known {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "UPnP 租约读取不完整")
		return
	}
	writeJSON(w, st)
}

func (h controlRoutes) handleControlUPnPRevoke(w http.ResponseWriter, r *http.Request, q ctlRequest, op ctlOperator) {
	if isFNOSPlatform(activeSite()) {
		writeUnsupportedPlatform(w, "当前主路由不支持远程撤销 UPnP 映射")
		return
	}
	q.Action = "upnp-revoke"
	if !h.redeemControlTicket(w, q, op) {
		return
	}
	if !h.deps.Control().armed() {
		ctlFail(w, errCtlDisarmed)
		return
	}
	upnpMu.Lock()
	defer upnpMu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Second)
	defer cancel()
	if err := systemUPnP().revoke(ctx, q.Proto, q.ExtPort); err != nil {
		if msg, ok := upnpRevokeUserMsg(err); ok {
			writeAPIError(w, http.StatusConflict, httpx.CodeConflict, msg)
			return
		}
		log.Printf("control: upnp revoke %s:%d failed: %v", q.Proto, q.ExtPort, err)
		writeAPIError(w, http.StatusConflict, httpx.CodeConflict, "撤销 UPnP 映射失败")
		return
	}
	writeJSON(w, map[string]any{"ok": true, "upnp": h.deps.UPnPStatus(r.Context())})
}
