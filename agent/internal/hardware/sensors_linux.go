package hardware

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
)

// ReadThermalSensors collects Linux hwmon temperature sensors (coretemp, i915,
// spd5118, iwlwifi, nvme, acpitz) in deterministic display order.
// Sensors with unreadable or <= 0 readings are omitted rather than fabricating 0.
func ReadThermalSensors(sysRoot string) []model.ThermalSensor {
	if sysRoot == "" {
		sysRoot = "/sys"
	}
	hwmonRoot := filepath.Join(sysRoot, "class", "hwmon")
	entries, err := os.ReadDir(hwmonRoot)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "hwmon") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	var out []model.ThermalSensor
	counts := map[string]int{}
	for _, hm := range names {
		dir := filepath.Join(hwmonRoot, hm)
		driver := strings.TrimSpace(ReadTrim(filepath.Join(dir, "name")))
		if driver == "" {
			continue
		}
		sensor, ok := parseHwmonThermalSensor(dir, driver, counts)
		if !ok {
			continue
		}
		out = append(out, sensor)
	}
	sort.SliceStable(out, func(i, j int) bool {
		pi, pj := thermalSensorOrder(out[i].ID), thermalSensorOrder(out[j].ID)
		if pi != pj {
			return pi < pj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func parseHwmonThermalSensor(dir, driver string, counts map[string]int) (model.ThermalSensor, bool) {
	primary, subs := readOrderedHwmonTemps(dir)
	if primary <= 0 {
		return model.ThermalSensor{}, false
	}
	maxC := readOptionalMilliC(filepath.Join(dir, "temp1_max"))
	critC := readOptionalMilliC(filepath.Join(dir, "temp1_crit"))

	low := strings.ToLower(driver)
	switch {
	case low == "coretemp":
		return model.ThermalSensor{
			ID:       uniqueSensorID("cpu-pkg", counts),
			Label:    "CPU 封装",
			Driver:   driver,
			TempC:    primary,
			MaxC:     maxC,
			CritC:    critC,
			SubTemps: subs,
		}, true
	case low == "i915":
		return model.ThermalSensor{
			ID:     uniqueSensorID("gpu-i915", counts),
			Label:  "核显 (i915)",
			Driver: driver,
			TempC:  primary,
			MaxC:   maxC,
			CritC:  critC,
		}, true
	case low == "spd5118":
		return model.ThermalSensor{
			ID:     uniqueSensorID("ram-spd5118", counts),
			Label:  "DDR5 内存",
			Driver: driver,
			TempC:  primary,
			MaxC:   maxC,
			CritC:  critC,
		}, true
	case strings.HasPrefix(low, "iwlwifi"):
		return model.ThermalSensor{
			ID:     uniqueSensorID("wifi-ax201", counts),
			Label:  "无线网卡",
			Driver: driver,
			TempC:  primary,
			MaxC:   maxC,
			CritC:  critC,
		}, true
	case low == "nvme":
		id := nvmeHwmonID(dir, counts)
		label := strings.TrimSpace(ReadTrim(filepath.Join(dir, "device", "model")))
		if label == "" {
			label = strings.ToUpper(id) + " SSD"
		}
		return model.ThermalSensor{
			ID:       id,
			Label:    label,
			Driver:   driver,
			TempC:    primary,
			MaxC:     maxC,
			CritC:    critC,
			SubTemps: subs,
		}, true
	case low == "acpitz":
		return model.ThermalSensor{
			ID:     uniqueSensorID("board-acpitz", counts),
			Label:  "主板 ACPI",
			Driver: driver,
			TempC:  primary,
			MaxC:   maxC,
			CritC:  critC,
		}, true
	default:
		return model.ThermalSensor{}, false
	}
}

func uniqueSensorID(base string, counts map[string]int) string {
	n := counts[base]
	counts[base] = n + 1
	if n == 0 {
		return base
	}
	return base + "-" + strconv.Itoa(n+1)
}

func nvmeHwmonID(dir string, counts map[string]int) string {
	if link, err := os.Readlink(filepath.Join(dir, "device")); err == nil {
		base := filepath.Base(link)
		if strings.HasPrefix(base, "nvme") {
			return base
		}
	}
	idx := counts["nvme"]
	counts["nvme"] = idx + 1
	return "nvme" + strconv.Itoa(idx)
}

func readOptionalMilliC(path string) *float64 {
	raw := ReadTrim(path)
	if raw == "" {
		return nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 || v > 200000 {
		return nil
	}
	c := sysx.Round1(v / 1000.0)
	return &c
}

func thermalSensorOrder(id string) int {
	switch {
	case strings.HasPrefix(id, "cpu-pkg"):
		return 1
	case strings.HasPrefix(id, "gpu-"):
		return 2
	case strings.HasPrefix(id, "ram-"):
		return 3
	case strings.HasPrefix(id, "wifi-"):
		return 4
	case strings.HasPrefix(id, "nvme"):
		return 5
	case strings.HasPrefix(id, "board-"):
		return 6
	default:
		return 9
	}
}

// ReadHostHardwareIdentity reads DMI product model and /proc/cpuinfo CPU model name.
func ReadHostHardwareIdentity(sysRoot, procCPUInfo string) (modelName, cpuModel string) {
	if sysRoot == "" {
		sysRoot = "/sys"
	}
	if procCPUInfo == "" {
		procCPUInfo = "/proc/cpuinfo"
	}
	vendor := strings.TrimSpace(ReadTrim(filepath.Join(sysRoot, "class", "dmi", "id", "sys_vendor")))
	product := strings.TrimSpace(ReadTrim(filepath.Join(sysRoot, "class", "dmi", "id", "product_name")))
	if isPlaceholderDMI(product) {
		product = ""
	}
	if isPlaceholderDMI(vendor) {
		vendor = ""
	}
	switch {
	case product != "" && strings.EqualFold(vendor, "AZW") && strings.HasPrefix(strings.ToUpper(product), "EQ"):
		modelName = "Beelink " + product
	case product != "":
		modelName = product
	case vendor != "":
		modelName = vendor
	}

	if raw, err := os.ReadFile(procCPUInfo); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(k), "model name") {
				cpuModel = strings.Join(strings.Fields(strings.TrimSpace(v)), " ")
				if cpuModel != "" {
					break
				}
			}
		}
	}
	return modelName, cpuModel
}

func isPlaceholderDMI(v string) bool {
	low := strings.ToLower(strings.TrimSpace(v))
	return low == "" || low == "to be filled by o.e.m." || low == "default string" || low == "system product name" || low == "none"
}

// HasAnyFanHwmon reports whether any hwmon device under hwmonRoot exposes fan*_input or pwm*.
func HasAnyFanHwmon(hwmonRoot string) bool {
	if hwmonRoot == "" {
		hwmonRoot = DefaultHwmonRoot
	}
	entries, err := os.ReadDir(hwmonRoot)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "hwmon") {
			continue
		}
		dir := filepath.Join(hwmonRoot, e.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, f := range files {
			name := f.Name()
			if (strings.HasPrefix(name, "fan") && strings.HasSuffix(name, "_input")) ||
				(strings.HasPrefix(name, "pwm") && !strings.Contains(name, "_")) {
				return true
			}
		}
	}
	return false
}

// ReadRAPLPackageUJ reads Intel RAPL package-0 energy counter in microjoules.
// When reading from default /sys inside containers where OCI maskedPaths hides
// /sys/devices/virtual/powercap, it checks HOMELAB_POWERCAP_DIR and /host-powercap first.
func ReadRAPLPackageUJ(sysRoot string) (uint64, bool) {
	candidates := make([]string, 0, 6)
	if sysRoot == "" || sysRoot == "/sys" {
		if customDir := strings.TrimSpace(os.Getenv("HOMELAB_POWERCAP_DIR")); customDir != "" {
			candidates = append(candidates,
				filepath.Join(customDir, "intel-rapl", "intel-rapl:0", "energy_uj"),
				filepath.Join(customDir, "intel-rapl:0", "energy_uj"),
			)
		}
		candidates = append(candidates,
			"/host-powercap/intel-rapl/intel-rapl:0/energy_uj",
			"/host-powercap/intel-rapl:0/energy_uj",
		)
	}
	if sysRoot == "" {
		sysRoot = "/sys"
	}
	candidates = append(candidates,
		filepath.Join(sysRoot, "class", "powercap", "intel-rapl:0", "energy_uj"),
		filepath.Join(sysRoot, "devices", "virtual", "powercap", "intel-rapl", "intel-rapl:0", "energy_uj"),
	)
	for _, p := range candidates {
		raw := ReadTrim(p)
		if raw == "" {
			continue
		}
		uj, err := strconv.ParseUint(raw, 10, 64)
		if err == nil {
			return uj, true
		}
	}
	return 0, false
}

func readWiFiTempAt(sysRoot string) *float64 {
	hwmonRoot := filepath.Join(sysRoot, "class", "hwmon")
	entries, err := os.ReadDir(hwmonRoot)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "hwmon") {
			continue
		}
		dir := filepath.Join(hwmonRoot, e.Name())
		name := strings.ToLower(strings.TrimSpace(ReadTrim(filepath.Join(dir, "name"))))
		if !strings.HasPrefix(name, "iwlwifi") {
			continue
		}
		if c := readOptionalMilliC(filepath.Join(dir, "temp1_input")); c != nil {
			return c
		}
	}
	return nil
}
