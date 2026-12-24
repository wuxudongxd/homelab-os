package main

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/config"
	dc "homelab-agent/internal/dockerctl"
	"homelab-agent/internal/insights"
)

// AttentionItem represents one read-only threshold alert in the unified top attention strip.
type AttentionItem struct {
	ID           string `json:"id"`
	Category     string `json:"category"` // "battery" | "power" | "thermal" | "storage" | "container" | "cert" | "cron"
	Severity     string `json:"severity"` // "warn" | "bad"
	Title        string `json:"title"`
	Detail       string `json:"detail"`
	TargetTab    string `json:"targetTab,omitempty"`
	TargetSubTab string `json:"targetSubTab,omitempty"`
}

// AttentionAlertsPayload is returned by GET /api/v1/alerts.
type AttentionAlertsPayload struct {
	OK        bool            `json:"ok"`
	UpdatedAt int64           `json:"updatedAt"`
	Items     []AttentionItem `json:"items"`
}

type alertsInput struct {
	Site          *config.SiteConfig
	System        SystemTelemetry
	Disks         []DiskTelemetry
	Dockers       []DockerTelemetry
	Restarted24h  map[string]int
	Spatial       insights.FloorplanSpatialPayload
	Certs         []dc.TLSCertInfo
	CronFailures  []dc.CronicleFailure
	Now           time.Time
}

var reDockerExitedCode = regexp.MustCompile(`(?i)\bexited\s*\((\d+)\)`)

func isNVMeDisk(d DiskTelemetry) bool {
	return strings.EqualFold(d.DriveBus, "nvme") ||
		strings.Contains(strings.ToLower(d.PhysicalDev), "nvme") ||
		strings.Contains(strings.ToLower(d.Device), "nvme") ||
		strings.EqualFold(d.ID, "vol1") ||
		strings.EqualFold(d.ID, "vol2") ||
		strings.EqualFold(d.ID, "nvme")
}

func appendBatteryAndPowerAlerts(items *[]AttentionItem, in alertsInput) {
	lowPct := in.Site.EffectiveLowBatteryPct()
	for _, b := range in.Spatial.Batteries {
		if b.BatteryPct >= lowPct {
			continue
		}
		sev := "warn"
		if b.BatteryPct < 10 {
			sev = "bad"
		}
		*items = append(*items, AttentionItem{
			ID:           "battery:" + b.ID,
			Category:     "battery",
			Severity:     sev,
			Title:        fmt.Sprintf("%s 电量偏低", b.Name),
			Detail:       fmt.Sprintf("剩余 %d%%（阈值 <%d%%）", b.BatteryPct, lowPct),
			TargetTab:    "topology",
			TargetSubTab: "floorplan",
		})
	}

	warnTempByID := make(map[string]float64, len(in.Site.SpatialDevices))
	for _, cfg := range in.Site.SpatialDevices {
		if cfg.WarnTempC > 0 {
			warnTempByID[cfg.ID] = cfg.WarnTempC
		}
	}
	for _, d := range in.Spatial.Devices {
		if (d.Kind != "power-plug" && d.Kind != "climate") || (!d.WarnPower && !d.WarnTemp) {
			continue
		}
		sev := "warn"
		if d.WarnTemp && d.TempC != nil {
			wt := warnTempByID[d.ID]
			if (wt > 0 && *d.TempC >= wt+10) || *d.TempC >= 70 {
				sev = "bad"
			}
		}
		var parts []string
		if d.WarnPower && d.PowerW != nil {
			parts = append(parts, fmt.Sprintf("功率 %.0fW", *d.PowerW))
		}
		if d.WarnTemp && d.TempC != nil {
			parts = append(parts, fmt.Sprintf("温度 %.1f°C", *d.TempC))
		}
		*items = append(*items, AttentionItem{
			ID:           "power:" + d.ID,
			Category:     "power",
			Severity:     sev,
			Title:        fmt.Sprintf("%s 用电/温升提醒", d.Name),
			Detail:       strings.Join(parts, " · "),
			TargetTab:    "topology",
			TargetSubTab: "floorplan",
		})
	}
}

func appendThermalAndStorageAlerts(items *[]AttentionItem, in alertsInput) {
	if in.System.TempC != nil && *in.System.TempC >= 82 {
		sev := "warn"
		if *in.System.TempC >= 90 {
			sev = "bad"
		}
		*items = append(*items, AttentionItem{
			ID:        "thermal:cpu",
			Category:  "thermal",
			Severity:  sev,
			Title:     "主机 CPU 温度偏高",
			Detail:    fmt.Sprintf("当前 %.1f°C", *in.System.TempC),
			TargetTab: "hardware",
		})
	}
	diskWarnPct := float64(in.Site.EffectiveDiskWarnPct())
	seenThermal := make(map[string]bool)
	for _, d := range in.Disks {
		if isNVMeDisk(d) && d.TempC >= 68 {
			key := d.PhysicalDev
			if key == "" {
				key = d.ID
			}
			if !seenThermal[key] {
				seenThermal[key] = true
				sev := "warn"
				if d.TempC >= 75 {
					sev = "bad"
				}
				label := d.Name
				if label == "" {
					label = key
				}
				*items = append(*items, AttentionItem{
					ID:        "thermal:nvme:" + key,
					Category:  "thermal",
					Severity:  sev,
					Title:     fmt.Sprintf("NVMe %s 温度偏高", label),
					Detail:    fmt.Sprintf("当前 %.1f°C", d.TempC),
					TargetTab: "hardware",
				})
			}
		}
		if d.TotalGB > 0 {
			pct := (d.UsedGB / d.TotalGB) * 100.0
			if pct >= diskWarnPct {
				sev := "warn"
				if pct >= 90 {
					sev = "bad"
				}
				label := d.Name
				if label == "" {
					label = d.Mount
				}
				*items = append(*items, AttentionItem{
					ID:        "storage:" + d.ID,
					Category:  "storage",
					Severity:  sev,
					Title:     fmt.Sprintf("存储卷 %s 空间紧张", label),
					Detail:    fmt.Sprintf("已用 %d%%（%.1f / %.1f GB）", int(math.Round(pct)), d.UsedGB, d.TotalGB),
					TargetTab: "hardware",
				})
			}
		}
	}
}

func appendContainerCertCronAlerts(items *[]AttentionItem, in alertsInput) {
	for _, c := range in.Dockers {
		lowUp := strings.ToLower(c.Uptime)
		switch {
		case strings.Contains(lowUp, "(unhealthy)"):
			*items = append(*items, AttentionItem{
				ID:        "container:unhealthy:" + c.Name,
				Category:  "container",
				Severity:  "bad",
				Title:     fmt.Sprintf("容器 %s 健康检查异常", c.Name),
				Detail:    c.Uptime,
				TargetTab: "docker",
			})
		case strings.HasPrefix(lowUp, "restarting"):
			*items = append(*items, AttentionItem{
				ID:        "container:restarting:" + c.Name,
				Category:  "container",
				Severity:  "bad",
				Title:     fmt.Sprintf("容器 %s 正在循环重启", c.Name),
				Detail:    c.Uptime,
				TargetTab: "docker",
			})
		default:
			if m := reDockerExitedCode.FindStringSubmatch(c.Uptime); len(m) == 2 {
				if code, err := strconv.Atoi(m[1]); err == nil && code != 0 {
					*items = append(*items, AttentionItem{
						ID:        "container:exited:" + c.Name,
						Category:  "container",
						Severity:  "warn",
						Title:     fmt.Sprintf("容器 %s 非正常退出", c.Name),
						Detail:    fmt.Sprintf("退出码 %d · %s", code, c.Uptime),
						TargetTab: "docker",
					})
					continue
				}
			}
			if rc := in.Restarted24h[c.Name]; rc > 0 {
				*items = append(*items, AttentionItem{
					ID:        "container:restarted:" + c.Name,
					Category:  "container",
					Severity:  "warn",
					Title:     fmt.Sprintf("容器 %s 24h 内发生重启", c.Name),
					Detail:    fmt.Sprintf("累计重启 %d 次 · %s", rc, c.Uptime),
					TargetTab: "docker",
				})
			}
		}
	}

	certWarnDays := in.Site.EffectiveCertWarnDays()
	for _, cert := range in.Certs {
		if cert.Orphaned {
			continue
		}
		if cert.Status != "expired" && cert.Status != "warn" && cert.DaysLeft >= certWarnDays {
			continue
		}
		sev := "warn"
		title := fmt.Sprintf("TLS 证书 %s 即将到期", cert.Domain)
		detail := fmt.Sprintf("剩余 %d 天", cert.DaysLeft)
		if cert.Status == "expired" || cert.DaysLeft < 7 {
			sev = "bad"
			if cert.Status == "expired" || cert.DaysLeft <= 0 {
				title = fmt.Sprintf("TLS 证书 %s 已过期", cert.Domain)
				detail = "证书已失效，请检查自动续签"
			}
		}
		*items = append(*items, AttentionItem{
			ID:           "cert:" + strings.ToLower(cert.Domain),
			Category:     "cert",
			Severity:     sev,
			Title:        title,
			Detail:       detail,
			TargetTab:    "topology",
			TargetSubTab: "access",
		})
	}

	for _, f := range in.CronFailures {
		detail := fmt.Sprintf("退出码 %d", f.Code)
		if f.Description != "" {
			detail += " · " + f.Description
		}
		*items = append(*items, AttentionItem{
			ID:        "cron:" + f.JobID,
			Category:  "cron",
			Severity:  "warn",
			Title:     fmt.Sprintf("定时任务 %s 执行失败", f.Title),
			Detail:    detail,
			TargetTab: "settings",
		})
	}
}

func buildAttentionAlerts(in alertsInput) []AttentionItem {
	if in.Site == nil {
		in.Site = config.Default()
	}
	items := make([]AttentionItem, 0)
	appendBatteryAndPowerAlerts(&items, in)
	appendThermalAndStorageAlerts(&items, in)
	appendContainerCertCronAlerts(&items, in)

	catRank := map[string]int{
		"thermal": 1, "power": 2, "storage": 3, "container": 4, "cert": 5, "battery": 6, "cron": 7,
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Severity != items[j].Severity {
			return items[i].Severity == "bad"
		}
		if catRank[items[i].Category] != catRank[items[j].Category] {
			return catRank[items[i].Category] < catRank[items[j].Category]
		}
		return items[i].ID < items[j].ID
	})
	return items
}
