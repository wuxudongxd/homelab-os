package dockerctl

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
)

var (
	// ContainerNameRE validates Docker container names accepted by query parameters.
	ContainerNameRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	// ContainerIDRE validates 12..64 lowercase hexadecimal Docker container IDs.
	ContainerIDRE = regexp.MustCompile("^[a-f0-9]{12,64}$")
)

// Protection classifies safety restrictions for a container name using neutral defaults.
// locked: the console's own entry point (stop/restart/remove refused).
// guarded: household services (stop/restart need a server-issued confirmation).
func Protection(name string) string {
	return ProtectionForSite(nil, name)
}

// ProtectionForSite classifies safety restrictions using site.DockerProtection merged with defaults.
func ProtectionForSite(site *config.SiteConfig, name string) string {
	return site.DockerContainerProtection(name)
}

// ActionGuard returns a non-zero HTTP status and reason when a container action must not proceed.
func ActionGuard(r *http.Request, name, action string, confirmed func(r *http.Request, op, target string) bool) (int, string) {
	return ActionGuardForSite(r, nil, name, action, confirmed)
}

// ActionGuardForSite enforces server-side locked/guarded lifecycle protection from site.json.
func ActionGuardForSite(r *http.Request, site *config.SiteConfig, name, action string, confirmed func(r *http.Request, op, target string) bool) (int, string) {
	if action == "start" {
		return 0, ""
	}
	switch ProtectionForSite(site, name) {
	case "locked":
		return http.StatusForbidden, "管理入口受保护"
	case "guarded":
		if confirmed == nil || !confirmed(r, "docker."+action, name) {
			return http.StatusPreconditionRequired, "受保护的容器，需要再次确认"
		}
	}
	return 0, ""
}

// AuditAction records a manual container lifecycle action and notes it to avoid duplicate alerts.
func AuditAction(r *http.Request, name, action string, status int, noteAction func(string), recordAudit AuditFunc) {
	AuditActionForSite(r, nil, name, action, status, noteAction, recordAudit)
}

// AuditActionForSite records a container lifecycle action using site-configured protection levels.
func AuditActionForSite(r *http.Request, site *config.SiteConfig, name, action string, status int, noteAction func(string), recordAudit AuditFunc) {
	if noteAction != nil {
		noteAction(name)
	}
	if recordAudit == nil {
		return
	}
	verb := map[string]string{"start": "启动", "stop": "停止", "restart": "重启", "remove": "移除"}[action]
	if verb == "" {
		verb = action
	}
	level, summary := "notice", verb+"容器 "+name
	if ProtectionForSite(site, name) != "" && action != "start" {
		level = "warn"
	}
	if status >= 400 {
		summary += " 失败"
	}
	recordAudit("operation", level, summary, map[string]string{
		"container": name, "action": action, "status": http.StatusText(status), "client": httpx.ClientIP(r),
	})
}

func clipText(s string, limit int) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit])
}

// EnvKeys strips values from KEY=VALUE environment entries so secrets never leave the router.
func EnvKeys(env []string) []string {
	keys := make([]string, 0, len(env))
	seen := map[string]bool{}
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		k = clipText(k, 96)
		if k != "" && !seen[k] && len(keys) < 256 {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// HandleInspect returns sanitized container metadata without exposing environment variable values.
func HandleInspect(w http.ResponseWriter, r *http.Request, client *http.Client) {
	HandleInspectForSite(w, r, client, nil)
}

// HandleInspectForSite returns sanitized container metadata using site-configured protection levels.
func HandleInspectForSite(w http.ResponseWriter, r *http.Request, client *http.Client, site *config.SiteConfig) {
	if r.Method != http.MethodGet {
		httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	who, ok := Identify(ctx, client, r.URL.Query().Get("id"))
	if !ok {
		httpx.WriteAPIError(w, http.StatusBadGateway, httpx.CodeBadGateway, "无法确认容器")
		return
	}
	var item struct {
		RestartCount int
		Config       struct{ Env []string }
		State        struct {
			StartedAt string
			Health    *struct{ Status string }
		}
		HostConfig struct {
			RestartPolicy struct{ Name string }
			Privileged    bool
		}
	}
	if err := json.Unmarshal(who.Raw, &item); err != nil {
		httpx.WriteAPIError(w, http.StatusBadGateway, httpx.CodeBadGateway, "容器元数据解析失败")
		return
	}
	out := map[string]any{
		"name": who.Name, "protection": ProtectionForSite(site, who.Name), "envKeys": EnvKeys(item.Config.Env),
		"restartPolicy": item.HostConfig.RestartPolicy.Name, "restartCount": item.RestartCount,
		"startedAt": item.State.StartedAt, "privileged": item.HostConfig.Privileged,
	}
	if item.State.Health != nil {
		out["health"] = item.State.Health.Status
	}
	httpx.WriteJSON(w, out)
}
