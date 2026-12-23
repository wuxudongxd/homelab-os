package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/ops"
	"homelab-agent/internal/sysx"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// =============================================================================
// 5. Crontab Management (/api/v1/system/crontab)
// =============================================================================

type cronJob struct {
	ID       string `json:"id"`
	LineNo   int    `json:"lineNo"`
	Schedule string `json:"schedule"`
	Command  string `json:"command"`
	Comment  string `json:"comment,omitempty"`
	Enabled  bool   `json:"enabled"`
	System   bool   `json:"system"`
}

type cronWriteReq struct {
	Action   string `json:"action"` // create, toggle, delete
	ID       string `json:"id"`
	Schedule string `json:"schedule"`
	Command  string `json:"command"`
	Comment  string `json:"comment"`
}

func cronJobID(lineNo int, schedule, command string) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%d|%s|%s", lineNo, schedule, command)))
	return hex.EncodeToString(h[:6])
}

func isSystemCronCommand(cmd string) bool {
	low := strings.ToLower(cmd)
	protected := []string{
		"dnsmasq-queries.log",
		"/etc/init.d/nikki",
		"homelab-",
		"acme.sh",
		"sysupgrade",
	}
	for _, p := range protected {
		if strings.Contains(low, p) {
			return true
		}
	}
	return false
}

func validateCronField(field string, minVal, maxVal int) bool {
	if !cronFieldRe.MatchString(field) {
		return false
	}
	for _, part := range strings.Split(field, ",") {
		rng, stepStr, hasStep := strings.Cut(part, "/")
		if hasStep {
			step, err := strconv.Atoi(stepStr)
			if err != nil || step < 1 || step > maxVal {
				return false
			}
		}
		if rng == "*" {
			continue
		}
		if aStr, bStr, isRange := strings.Cut(rng, "-"); isRange {
			a, err1 := strconv.Atoi(aStr)
			b, err2 := strconv.Atoi(bStr)
			if err1 != nil || err2 != nil || a < minVal || b > maxVal || a >= b {
				return false
			}
		} else {
			v, err := strconv.Atoi(rng)
			if err != nil || v < minVal || v > maxVal {
				return false
			}
		}
	}
	return true
}

func validateCronSchedule(raw string) (string, error) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) != 5 {
		return "", errors.New("cron 表达式需为标准 5 段（分 时 日 月 周）")
	}
	bounds := [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	for i, f := range fields {
		if !validateCronField(f, bounds[i][0], bounds[i][1]) {
			return "", fmt.Errorf("第 %d 段表达式 %q 无效", i+1, f)
		}
	}
	return strings.Join(fields, " "), nil
}

func splitCronLine(line string) (schedule, cmd, comment string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", "", "", false
	}
	// Consume exactly 5 whitespace-delimited fields while preserving command text.
	rest := trimmed
	parts := make([]string, 0, 5)
	for range 5 {
		rest = strings.TrimLeft(rest, " \t")
		idx := strings.IndexAny(rest, " \t")
		if idx <= 0 {
			return "", "", "", false
		}
		parts = append(parts, rest[:idx])
		rest = rest[idx:]
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", "", "", false
	}
	sched := strings.Join(parts, " ")
	if _, err := validateCronSchedule(sched); err != nil {
		return "", "", "", false
	}
	// Extract trailing inline comment if preceded by space + #.
	if idx := strings.Index(rest, " #"); idx > 0 {
		comment = strings.TrimSpace(rest[idx+2:])
		rest = strings.TrimSpace(rest[:idx])
	}
	return sched, rest, comment, true
}

func parseCrontab(raw []byte) ([]string, []cronJob) {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	jobs := make([]cronJob, 0)
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		enabled := true
		body := trimmed
		if strings.HasPrefix(trimmed, disabledPref) {
			enabled = false
			body = strings.TrimSpace(strings.TrimPrefix(trimmed, disabledPref))
		}
		sched, cmd, comment, ok := splitCronLine(body)
		if !ok {
			continue
		}
		jobs = append(jobs, cronJob{
			ID:       cronJobID(i, sched, cmd),
			LineNo:   i,
			Schedule: sched,
			Command:  cmd,
			Comment:  comment,
			Enabled:  enabled,
			System:   isSystemCronCommand(cmd),
		})
	}
	return lines, jobs
}

func renderCrontab(lines []string) []byte {
	if len(lines) == 0 {
		return []byte("")
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

type gatewayCronRoutes struct{ deps gatewayRoutesDeps }

func (h gatewayCronRoutes) handleCrontabGet(w http.ResponseWriter, _ *http.Request) {
	if isFNOSPlatform(activeSite()) {
		_, jobs := parseCrontab(ops.ReadDebianCrontabFiles("", ""))
		writeJSON(w, map[string]any{"jobs": jobs, "readOnly": true})
		return
	}
	ops := h.deps.GatewayOps()
	ops.cronMu.Lock()
	raw, err := os.ReadFile(crontabFilePath)
	ops.cronMu.Unlock()
	if err != nil && !os.IsNotExist(err) {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "计划任务读取失败")
		return
	}
	_, jobs := parseCrontab(raw)
	writeJSON(w, map[string]any{"jobs": jobs})
}

func (h gatewayCronRoutes) handleCrontabPost(w http.ResponseWriter, r *http.Request) {
	if isFNOSPlatform(activeSite()) {
		writeUnsupportedPlatform(w, "当前主机平台不支持在线修改系统计划任务")
		return
	}
	var req cronWriteReq
	if err := decodeJSONBody(w, r, &req, 8192); err != nil {
		writeDecodeJSONError(w, err, "请求参数格式错误")
		return
	}
	auditTarget, ok := h.confirmCronWrite(w, r, req)
	if !ok {
		return
	}

	ops := h.deps.GatewayOps()
	ops.cronMu.Lock()
	defer ops.cronMu.Unlock()

	raw, err := os.ReadFile(crontabFilePath)
	if err != nil && !os.IsNotExist(err) {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "计划任务读取失败")
		return
	}
	lines, jobs := parseCrontab(raw)
	nextLines, status, errMsg := applyCronMutation(req, lines, jobs)
	if errMsg != "" {
		writeAPIError(w, status, apiErrorCodeForStatus(status), errMsg)
		return
	}

	nextRaw := renderCrontab(nextLines)
	if err := sysx.Replace(crontabFilePath, nextRaw, 0o600, true); err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "保存计划任务失败")
		return
	}
	if installedRouter {
		if err := cmdRunTimeout(5*time.Second, "/etc/init.d/cron", "reload"); err != nil {
			if rerr := cmdRunTimeout(8*time.Second, "/etc/init.d/cron", "restart"); rerr != nil {
				h.deps.RecordAudit("operation", "warn", "计划任务已写入但 cron 重载失败", map[string]string{
					"action": req.Action, "target": auditTarget, "client": requestClientIP(r),
				})
				writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "计划任务已写入文件，但 cron 服务重载失败，请检查服务状态")
				return
			}
		}
	}

	auditFields := map[string]string{
		"action": req.Action, "target": auditTarget, "client": requestClientIP(r),
	}
	if req.Action == "create" {
		auditFields["command"] = strings.TrimSpace(req.Command)
	}
	h.deps.RecordAudit("operation", "notice", "更新计划任务", auditFields)
	_, nextJobs := parseCrontab(nextRaw)
	writeJSON(w, map[string]any{"ok": true, "jobs": nextJobs})
}

func (h gatewayCronRoutes) confirmCronWrite(w http.ResponseWriter, r *http.Request, req cronWriteReq) (string, bool) {
	if req.Action == "create" {
		sched := strings.TrimSpace(req.Schedule)
		cmd := strings.TrimSpace(req.Command)
		if sched == "" || cmd == "" {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "缺少计划表达式或执行命令")
			return "", false
		}
		confirmTarget := cronCreateTarget(sched, cmd)
		if !h.deps.Confirmed(r, "cron.write", confirmTarget) {
			writeJSONStatus(w, http.StatusPreconditionRequired, map[string]any{
				"ok":            false,
				"code":          httpx.CodeConfirmRequired,
				"error":         "需要二次确认",
				"confirmOp":     "cron.write",
				"confirmTarget": confirmTarget,
				"schedule":      sched,
				"command":       cmd,
			})
			return "", false
		}
		return sched, true
	}
	confirmTarget := req.Action + ":" + req.ID
	if !h.deps.Confirmed(r, "cron.write", confirmTarget) {
		writeAPIError(w, http.StatusPreconditionRequired, httpx.CodeConfirmRequired, "需要二次确认")
		return "", false
	}
	return req.ID, true
}

func applyCronMutation(req cronWriteReq, lines []string, jobs []cronJob) ([]string, int, string) {
	switch req.Action {
	case "create":
		sched, err := validateCronSchedule(req.Schedule)
		if err != nil {
			return nil, http.StatusBadRequest, err.Error()
		}
		cmd := strings.TrimSpace(req.Command)
		if cmd == "" || len(cmd) > 256 || strings.ContainsAny(cmd, "\r\n\x00") {
			return nil, http.StatusBadRequest, "执行命令不能为空、不能换行且不超过 256 字符"
		}
		if strings.Contains(cmd, " #") {
			return nil, http.StatusBadRequest, "命令中请勿包含注释标记，请在备注栏填写"
		}
		comment := strings.TrimSpace(strings.ReplaceAll(req.Comment, "\n", " "))
		if len(comment) > 64 || strings.ContainsAny(comment, "\r\n\x00") {
			return nil, http.StatusBadRequest, "备注不超过 64 字符"
		}
		line := sched + " " + cmd
		if comment != "" {
			line += " #" + comment
		}
		return append(lines, line), http.StatusOK, ""

	case "toggle", "delete":
		idx := -1
		for i, j := range jobs {
			if j.ID == req.ID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return nil, http.StatusNotFound, "计划任务不存在或已变更，请刷新重试"
		}
		job := jobs[idx]
		if job.System {
			return nil, http.StatusForbidden, "系统保护任务不可修改或删除"
		}
		if req.Action == "delete" {
			return append(lines[:job.LineNo], lines[job.LineNo+1:]...), http.StatusOK, ""
		}
		curLine := strings.TrimSpace(lines[job.LineNo])
		if job.Enabled {
			lines[job.LineNo] = disabledPref + curLine
		} else {
			lines[job.LineNo] = strings.TrimSpace(strings.TrimPrefix(curLine, disabledPref))
		}
		return lines, http.StatusOK, ""

	default:
		return nil, http.StatusBadRequest, "无效操作类型"
	}
}
