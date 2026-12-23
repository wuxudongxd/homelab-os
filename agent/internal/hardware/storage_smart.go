package hardware

import (
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
)

// SmartAttr is a single ATA or NVMe S.M.A.R.T. attribute row.
type SmartAttr struct {
	ID     int    `json:"id,omitempty"`
	Name   string `json:"name"`
	Value  string `json:"value,omitempty"` // normalized, ATA only
	Worst  string `json:"worst,omitempty"`
	Thresh string `json:"thresh,omitempty"`
	Raw    string `json:"raw"`
	Failed bool   `json:"failed,omitempty"`
}

// SmartReport is the JSON response served for a drive's S.M.A.R.T. query.
type SmartReport struct {
	Disk   string      `json:"disk"`
	State  string      `json:"state"` // active | standby | unknown
	Attrs  []SmartAttr `json:"attrs"`
	ReadAt int64       `json:"readAt,omitempty"`
}

// SmartCache stores the most recent S.M.A.R.T. reading per disk.
type SmartCache struct {
	mu   sync.Mutex
	last map[string]SmartReport
}

// SmartDevices maps the console's disk IDs to the physical devices configured for this site.
func SmartDevices(site *config.SiteConfig) map[string]string {
	return SmartDevicesWith(site, DefaultStorageResolver())
}

// SmartDevicesWith builds the SMART query map using the provided StorageResolver.
func SmartDevicesWith(site *config.SiteConfig, resolver StorageResolver) map[string]string {
	out := map[string]string{}
	primary, secondary := TrackedBlockDevices(site)
	if ctrl := nvmeControllerName(primary); ctrl != "" {
		out["nvme"] = "/dev/" + ctrl
	} else if primary != "" {
		out["nvme"] = "/dev/" + primary
	}
	if secondary != "" {
		if ctrl := nvmeControllerName(secondary); ctrl != "" {
			out["sata"] = "/dev/" + ctrl
		} else {
			out["sata"] = "/dev/" + secondary
		}
	}
	if site != nil && len(site.StorageVolumes) > 0 {
		mounts := resolver.parseMounts()
		for _, vol := range site.StorageVolumes {
			res := resolver.resolveMountWithMap(mounts, vol.Mount, vol.BlockDev)
			if res.SmartDev == "" {
				continue
			}
			key := vol.SmartID
			if key == "" {
				key = vol.ID
			}
			if key != "" {
				out[key] = res.SmartDev
			}
			if vol.ID != "" {
				if _, exists := out[vol.ID]; !exists {
					out[vol.ID] = res.SmartDev
				}
			}
			if res.DriveBus == "nvme" {
				if ctrl := nvmeControllerName(res.PhysicalDev); ctrl != "" {
					if _, exists := out[ctrl]; !exists {
						out[ctrl] = res.SmartDev
					}
				}
			}
		}
	}
	return out
}

func isNVMeSmartDevice(dev string) bool {
	return strings.HasPrefix(filepath.Base(strings.TrimSpace(dev)), "nvme")
}

func shouldCheckStandbyBeforeSmart(disk, dev string) bool {
	if isNVMeSmartDevice(dev) {
		return false
	}
	if disk == "sata" {
		return true
	}
	base := config.BlockBaseName(dev)
	return isBlockRotational("/sys", base, detectDriveBus("/sys", base))
}

// ParseSmartAttrs parses ATA table lines or NVMe health lines from smartctl output.
func ParseSmartAttrs(out string) []SmartAttr {
	attrs := []SmartAttr{}
	table, health := false, false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "ID#"):
			table = true
			continue
		case strings.HasPrefix(line, "SMART/Health Information"):
			health = true
			continue
		case line == "":
			table = false
			continue
		}
		if len(attrs) >= 96 {
			break
		}
		if table {
			f := strings.Fields(line)
			id, err := strconv.Atoi(f[0])
			if err != nil || len(f) < 10 {
				continue
			}
			attrs = append(attrs, SmartAttr{
				ID:     id,
				Name:   strings.ReplaceAll(f[1], "_", " "),
				Value:  f[3],
				Worst:  f[4],
				Thresh: f[5],
				Raw:    ClipText(strings.Join(f[9:], " "), 64),
				Failed: f[8] != "-",
			})
		} else if health {
			if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(v) != "" {
				attrs = append(attrs, SmartAttr{Name: ClipText(k, 48), Raw: ClipText(v, 64)})
			}
		}
	}
	return attrs
}

// ParseDrivePower interprets hdparm -C output into active, standby, or unknown.
func ParseDrivePower(out string) string {
	low := strings.ToLower(out)
	switch {
	case strings.Contains(low, "active/idle"):
		return "active"
	case strings.Contains(low, "standby"), strings.Contains(low, "sleeping"):
		return "standby"
	}
	return "unknown"
}

// SmartDeps supplies runtime dependencies for HandleSmart.
type SmartDeps struct {
	Cache           *SmartCache
	Devices         map[string]string // see SmartDevices
	ProbeSlot       chan struct{}
	Run             ToolExecFunc
	ObserveSATAHeat func(temp float64)
}

// HandleSmart serves on-demand S.M.A.R.T. attributes without waking a sleeping SATA disk.
// Full attributes for a spinning disk are read only while it is already spinning.
func HandleSmart(w http.ResponseWriter, r *http.Request, deps SmartDeps) {
	if r.Method != http.MethodGet {
		httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	disk := r.URL.Query().Get("disk")
	dev, ok := deps.Devices[disk]
	if !ok {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid disk")
		return
	}
	deps.Cache.mu.Lock()
	cached, hit := deps.Cache.last[disk]
	deps.Cache.mu.Unlock()
	checkStandby := shouldCheckStandbyBeforeSmart(disk, dev)
	fresh := hit && time.Since(time.UnixMilli(cached.ReadAt)) < 5*time.Minute
	if fresh && !checkStandby {
		httpx.WriteJSON(w, cached)
		return
	}
	if !TrySlot(deps.ProbeSlot) {
		WriteBusy(w, "已有检测在进行")
		return
	}
	defer func() { <-deps.ProbeSlot }()
	rep := SmartReport{Disk: disk, State: "active", Attrs: []SmartAttr{}}
	if checkStandby {
		out, err := deps.Run(r.Context(), ToolCmd{Class: "probe", Name: "hdparm", Args: []string{"-C", dev}, Timeout: 3 * time.Second, MaxOut: 4096})
		rep.State = "unknown"
		if err == nil {
			rep.State = ParseDrivePower(string(out))
		}
		if rep.State != "active" {
			if hit {
				cached.State = rep.State
				httpx.WriteJSON(w, cached) // the last reading taken while it was spinning
				return
			}
			httpx.WriteJSON(w, rep)
			return
		}
		if fresh {
			cached.State = rep.State
			httpx.WriteJSON(w, cached)
			return
		}
	}
	args := []string{"-A", dev}
	if checkStandby {
		args = []string{"-n", "standby", "-A", dev}
	}
	out, err := deps.Run(r.Context(), ToolCmd{Class: "probe", Name: "smartctl", Args: args, Timeout: 10 * time.Second, MaxOut: 64 << 10})
	if r.Context().Err() != nil {
		return
	}
	// smartctl's exit status is a bit mask: the table can be valid on a non-zero exit.
	rep.Attrs = ParseSmartAttrs(string(out))
	if len(rep.Attrs) == 0 {
		if errors.Is(err, ErrToolBusy) {
			WriteBusy(w, "已有检测在进行")
			return
		}
		httpx.WriteAPIError(w, http.StatusBadGateway, httpx.CodeBadGateway, "未读到 S.M.A.R.T. 属性")
		return
	}
	if checkStandby && deps.ObserveSATAHeat != nil {
		// Use only an already requested reading from an awake disk.
		for _, attr := range rep.Attrs {
			if attr.ID == 194 {
				fields := strings.Fields(attr.Raw)
				if len(fields) > 0 {
					if temp, e := strconv.ParseFloat(fields[0], 64); e == nil {
						deps.ObserveSATAHeat(temp)
					}
				}
				break
			}
		}
	}
	rep.ReadAt = time.Now().UnixMilli()
	deps.Cache.mu.Lock()
	if deps.Cache.last == nil {
		deps.Cache.last = map[string]SmartReport{}
	}
	deps.Cache.last[disk] = rep
	deps.Cache.mu.Unlock()
	httpx.WriteJSON(w, rep)
}
