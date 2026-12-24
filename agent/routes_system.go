package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/ops"
	"homelab-agent/internal/sysx"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var (
	systemExecCombined = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return sysx.Command(ctx, name, args...).CombinedOutput()
	}
	systemRebootDelay = 2 * time.Second
	canExecFNOSReboot = func() bool {
		if _, err := exec.LookPath("systemctl"); err != nil {
			return false
		}
		st, err := os.Stat("/run/systemd/system")
		return err == nil && st.IsDir()
	}
	systemRebootExec = func(ctx context.Context) error {
		if isFNOSPlatform(activeSite()) {
			return sysx.Command(ctx, "systemctl", "reboot").Run()
		}
		return sysx.Command(ctx, "reboot").Run()
	}
)

type systemRoutes struct{ a *Agent }

func (h systemRoutes) register(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/service", h.handleServiceControl)
	mux.HandleFunc("/api/v1/system/sqm", h.handleSystemSQM)
	mux.HandleFunc("/api/v1/system/fan", h.handleSystemFan)
	mux.HandleFunc("/api/v1/system/wan-reconnect", h.handleWANReconnect)
	mux.HandleFunc("/api/v1/system/backup", h.handleSystemBackup)
	mux.HandleFunc("/api/v1/system/reboot", h.handleSystemReboot)
}

func (h systemRoutes) handleServiceControl(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Name   string `json:"name"`
		Action string `json:"action"`
	}
	if err := decodeJSONBody(w, r, &body, 4096); err != nil {
		writeDecodeJSONError(w, err, "bad json")
		return
	}
	if isFNOSPlatform(a.siteConfig()) {
		h.handleFNOSServiceControl(w, r, body.Name, body.Action)
		return
	}
	allowed := map[string]bool{
		"nikki": true, "tailscale": true, "sqm": true,
		"dnsmasq": true, "dockerd": true, "uhttpd": true,
	}
	if !allowed[body.Name] {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "service not allowed")
		return
	}
	if body.Action != "start" && body.Action != "stop" && body.Action != "restart" {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid action")
		return
	}
	if body.Name == "dnsmasq" && body.Action == "stop" {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "核心 DHCP/DNS 服务 dnsmasq 不允许关闭，仅支持重启")
		return
	}
	if (body.Name == "uhttpd" || body.Name == "dockerd") && body.Action != "start" {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "管理入口受保护")
		return
	}
	if body.Action == "stop" || body.Action == "restart" {
		if !a.confirmed(r, "service-stop", body.Name+":"+body.Action) {
			writeAPIError(w, http.StatusPreconditionRequired, httpx.CodeConfirmRequired, "需要二次确认")
			return
		}
	}
	if body.Name == "nikki" {
		a.ops.nikkiMu.Lock()
		defer a.ops.nikkiMu.Unlock()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	out, err := systemExecCombined(ctx, "/etc/init.d/"+body.Name, body.Action)
	svcs := readHostServices()
	a.cache.mu.Lock()
	a.cache.hostServices = svcs
	a.cache.mu.Unlock()
	a.publishTelemetryOnce()
	level := "notice"
	if body.Action == "stop" {
		level = "warn"
	}
	a.recordAudit("operation", level, fmt.Sprintf("服务控制 %s %s", body.Name, body.Action), map[string]string{
		"service": body.Name,
		"action":  body.Action,
		"ok":      strconv.FormatBool(err == nil),
		"client":  requestClientIP(r),
	})
	if err != nil {
		log.Printf("system: service %s %s failed: %v (output=%q)", body.Name, body.Action, err, strings.TrimSpace(string(out)))
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "服务控制执行失败")
		return
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		log.Printf("system: service %s %s output: %q", body.Name, body.Action, s)
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (h systemRoutes) handleFNOSServiceControl(w http.ResponseWriter, r *http.Request, name, action string) {
	a := h.a
	svc, ok := a.siteConfig().SystemdServiceByID(name)
	if !ok {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "service not allowed")
		return
	}
	if action != "start" && action != "stop" && action != "restart" {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid action")
		return
	}
	if action == "stop" && !svc.AllowStop {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "该主机服务受保护，禁止停止")
		return
	}
	if action == "restart" && !svc.AllowRestart {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "该主机服务受保护，禁止重启")
		return
	}
	if action == "stop" || action == "restart" {
		if !a.confirmed(r, "service-stop", name+":"+action) {
			writeAPIError(w, http.StatusPreconditionRequired, httpx.CodeConfirmRequired, "需要二次确认")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	out, err := systemExecCombined(ctx, "systemctl", action, svc.Unit)
	if errors.Is(err, exec.ErrNotFound) {
		writeUnsupportedPlatform(w, "当前容器运行环境不支持 systemd 主机服务控制")
		return
	}
	svcs := readHostServices()
	a.cache.mu.Lock()
	a.cache.hostServices = svcs
	a.cache.mu.Unlock()
	a.publishTelemetryOnce()
	level := "notice"
	if action == "stop" {
		level = "warn"
	}
	a.recordAudit("operation", level, fmt.Sprintf("主机服务控制 %s %s", name, action), map[string]string{
		"service": name,
		"unit":    svc.Unit,
		"action":  action,
		"ok":      strconv.FormatBool(err == nil),
		"client":  requestClientIP(r),
	})
	if err != nil {
		log.Printf("system: systemd %s %s failed: %v (output=%q)", svc.Unit, action, err, strings.TrimSpace(string(out)))
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "服务控制执行失败")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (h systemRoutes) handleSystemSQM(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if isFNOSPlatform(a.siteConfig()) {
		writeUnsupportedPlatform(w, "当前主机平台不支持 SQM 队列控制")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, readSQMConfig())
		return
	}
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Enabled  bool `json:"enabled"`
		DownKbps int  `json:"downKbps"`
		UpKbps   int  `json:"upKbps"`
	}
	if err := decodeJSONBody(w, r, &body, 4096); err != nil {
		writeDecodeJSONError(w, err, "bad json")
		return
	}
	if body.DownKbps < 1000 || body.DownKbps > 10000000 || body.UpKbps < 1000 || body.UpKbps > 10000000 {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid bandwidth kbps (must be 1000..10000000)")
		return
	}
	mode := sqmOff
	if body.Enabled {
		mode = sqmBoth
	}
	a.recordAudit("operation", "notice", "提交 SQM 带宽队列变更", map[string]string{
		"enabled":  strconv.FormatBool(body.Enabled),
		"downKbps": strconv.Itoa(body.DownKbps),
		"upKbps":   strconv.Itoa(body.UpKbps),
		"client":   requestClientIP(r),
	})
	(opsBridge{a}).applySQM(w, r, mode, body.DownKbps, body.UpKbps)
}

func (h systemRoutes) handleSystemFan(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if a.sub.fan == nil {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "fan controller unavailable")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, map[string]any{"ok": true, "fan": a.sub.fan.Read()})
		return
	}
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	if isFNOSPlatform(a.siteConfig()) && !a.sub.fan.Available() {
		writeUnsupportedPlatform(w, "当前主机未暴露风扇 PWM 控制接口")
		return
	}
	var req FanControlRequest
	if err := decodeJSONBody(w, r, &req, 4096); err != nil {
		writeDecodeJSONError(w, err, "invalid json")
		return
	}
	tel, err := a.sub.fan.Apply(req, true)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "风扇策略参数无效")
		return
	}
	a.recordAudit("operation", "info", "调整风扇控制策略", map[string]string{
		"mode":   req.Mode,
		"client": requestClientIP(r),
	})
	a.triggerTelemetryRefresh()
	writeJSON(w, map[string]any{"ok": true, "fan": tel})
}

func (h systemRoutes) handleWANReconnect(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	if isFNOSPlatform(a.siteConfig()) {
		writeUnsupportedPlatform(w, "当前主机不负责 WAN 拨号，请在主路由器操作")
		return
	}
	if !a.confirmed(r, "wan-reconnect", "wan") {
		writeAPIError(w, http.StatusPreconditionRequired, httpx.CodeConfirmRequired, "需要二次确认")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	out, err := systemExecCombined(ctx, "ifup", "wan")
	a.recordAudit("operation", "warn", "执行 WAN 重新拨号", map[string]string{
		"ok":     strconv.FormatBool(err == nil),
		"client": requestClientIP(r),
	})
	if err != nil {
		log.Printf("system: wan reconnect failed: %v (output=%q)", err, strings.TrimSpace(string(out)))
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "WAN 重新拨号失败")
		return
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		log.Printf("system: wan reconnect output: %q", s)
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (h systemRoutes) handleSystemBackup(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	if isFNOSPlatform(a.siteConfig()) {
		var buf bytes.Buffer
		if err := ops.BuildDataDirBackupArchive(&buf, a.life.cfg.DataDir, 32<<20); err != nil {
			writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "主机配置备份失败")
			return
		}
		raw := buf.Bytes()
		w.Header().Set("Cache-Control", "no-store")
		filename := fmt.Sprintf("eq13-homelab-backup-%s.tar.gz", time.Now().In(cstZone).Format("20060102-1504"))
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
		_, _ = w.Write(raw)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cmd := sysx.Command(ctx, "sysupgrade", "-b", "-")
	release, err := sysx.PrepareJob(cmd, "backup", installedRouter)
	if err != nil {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "备份任务不可用")
		return
	}
	defer release()
	file, err := os.CreateTemp(a.life.cfg.DataDir, ".backup-*")
	if err != nil {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "无法暂存备份")
		return
	}
	defer file.Close()
	// Unlink immediately. No archive survives a crash.
	if err = os.Remove(file.Name()); err != nil {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "无法保护临时文件")
		return
	}
	cmd.Stdout = &boundedOutput{w: file, left: 32 << 20}
	if err = cmd.Run(); err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "备份失败或超出大小限制")
		return
	}
	size, err := file.Seek(0, io.SeekCurrent)
	if err != nil || size < 1024 {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "备份不可用")
		return
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "备份不可读")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	filename := fmt.Sprintf("n150-backup-%s.tar.gz", time.Now().In(cstZone).Format("20060102-1504"))
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	_, _ = io.Copy(w, file)
}

func (h systemRoutes) handleSystemReboot(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	isFNOS := isFNOSPlatform(a.siteConfig())
	if isFNOS && !canExecFNOSReboot() {
		writeUnsupportedPlatform(w, "当前容器运行环境不支持直接重启宿主机")
		return
	}
	confirmed := a.confirmed(r, "reboot", "router")
	if isFNOS && !confirmed {
		confirmed = a.confirmed(r, "reboot", "host")
	}
	if !confirmed {
		writeAPIError(w, http.StatusPreconditionRequired, httpx.CodeConfirmRequired, "需要二次确认")
		return
	}
	summary := "触发主路由重启"
	if isFNOS {
		summary = "触发 NAS 主机重启"
	}
	a.recordAudit("operation", "warn", summary, map[string]string{"client": requestClientIP(r)})
	writeJSON(w, map[string]any{"ok": true, "accepted": true, "message": "rebooting in 2s"})
	baseCtx := a.agentBaseContext()
	delay := systemRebootDelay
	execReboot := systemRebootExec
	go func() {
		defer recoverTask("routes_system")
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-baseCtx.Done():
			return
		case <-timer.C:
		}
		ctx, cancel := context.WithTimeout(baseCtx, 8*time.Second)
		defer cancel()
		if err := execReboot(ctx); err != nil {
			log.Printf("system: reboot command failed: %v", err)
		}
	}()
}

type boundedOutput struct {
	w    io.Writer
	left int
}

func (b *boundedOutput) Write(data []byte) (int, error) {
	if len(data) > b.left {
		return 0, io.ErrShortWrite
	}
	n, err := b.w.Write(data)
	b.left -= n
	return n, err
}
