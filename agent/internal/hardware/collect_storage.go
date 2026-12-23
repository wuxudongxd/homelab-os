package hardware

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
)

// DiskIOSample stores one /proc/diskstats sector counter snapshot.
type DiskIOSample struct {
	ReadSectors  uint64
	WriteSectors uint64
	At           time.Time
}

// DiskIORate holds computed read/write throughput in MB/s.
type DiskIORate struct {
	ReadMBs  float64
	WriteMBs float64
}

// TrackedBlockDevices returns the kernel block basenames for primary and secondary storage.
func TrackedBlockDevices(site *config.SiteConfig) (primary, secondary string) {
	if site == nil {
		return "", ""
	}
	return config.BlockBaseName(site.PrimaryBlockDevice()), config.BlockBaseName(site.SecondaryBlockDevice())
}

// AllTrackedBlockDevices returns unique physical block basenames across StorageVolumes
// and legacy StorageMounts so multi-NVMe hosts get live diskstats for every physical drive.
func AllTrackedBlockDevices(site *config.SiteConfig) []string {
	return allTrackedBlockDevicesWith(site, DefaultStorageResolver())
}

func allTrackedBlockDevicesWith(site *config.SiteConfig, resolver StorageResolver) []string {
	if site == nil {
		return nil
	}
	seen := make(map[string]bool, 4)
	out := make([]string, 0, 4)
	add := func(dev string) {
		dev = strings.TrimSpace(dev)
		if dev == "" || seen[dev] {
			return
		}
		seen[dev] = true
		out = append(out, dev)
	}
	if len(site.StorageVolumes) > 0 {
		mounts := resolver.parseMounts()
		for _, vol := range site.StorageVolumes {
			res := resolver.resolveMountWithMap(mounts, vol.Mount, vol.BlockDev)
			add(res.PhysicalDev)
		}
	}
	pri, sec := TrackedBlockDevices(site)
	add(pri)
	add(sec)
	return out
}

// ReadBlockDiskStats reads /proc/diskstats (pure kernel RAM, never wakes sleeping HDDs).
func ReadBlockDiskStats(site *config.SiteConfig) map[string][2]uint64 {
	res := make(map[string][2]uint64, 4)
	tracked := AllTrackedBlockDevices(site)
	if len(tracked) == 0 {
		return res
	}
	want := make(map[string]bool, len(tracked))
	for _, dev := range tracked {
		want[dev] = true
	}
	b, err := os.ReadFile("/proc/diskstats")
	if err != nil {
		return res
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		dev := f[2]
		if !want[dev] {
			continue
		}
		rSec, err1 := strconv.ParseUint(f[5], 10, 64)
		wSec, err2 := strconv.ParseUint(f[9], 10, 64)
		if err1 == nil && err2 == nil {
			res[dev] = [2]uint64{rSec, wSec}
		}
	}
	return res
}

// ReadSataDriveTempC reads the kernel drivetemp hwmon temperature of block device base in Celsius.
func ReadSataDriveTempC(base string) float64 { return readDriveTempC("/sys/class/hwmon", base) }

func readDriveTempC(root, base string) float64 {
	if base == "" {
		return 0
	}
	paths, _ := filepath.Glob(filepath.Join(root, "hwmon*/name"))
	for _, p := range paths {
		if ReadTrim(p) != "drivetemp" {
			continue
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(p), "device/block", base)); err != nil {
			continue // another disk's sensor
		}
		tempPath := filepath.Join(filepath.Dir(p), "temp1_input")
		if v, err := strconv.ParseFloat(ReadTrim(tempPath), 64); err == nil && v > 0 {
			return sysx.Round1(v / 1000.0)
		}
	}
	return 0
}

// BlockKeyForDevice returns the normalized block device basename for dev.
func BlockKeyForDevice(dev string) string {
	return config.BlockBaseName(dev)
}

// UpdateDiskIORates folds current /proc/diskstats sector counts into prev/rates maps.
// A device without a valid interval (first sample, long pause, counter reset, removed)
// loses its rate instead of keeping an old one. It reports whether secondary SATA storage had non-zero I/O in this interval.
func UpdateDiskIORates(site *config.SiteConfig, now time.Time, cur map[string][2]uint64, prev map[string]DiskIOSample, rates map[string]DiskIORate) bool {
	_, secondary := TrackedBlockDevices(site)
	sataActive := false
	for dev := range prev {
		if _, ok := cur[dev]; !ok {
			delete(prev, dev)
			delete(rates, dev)
		}
	}
	for dev, sec := range cur {
		p, ok := prev[dev]
		dt := now.Sub(p.At).Seconds()
		if ok && dt <= 0.1 {
			continue // too short to measure; the previous sample is still the baseline
		}
		prev[dev] = DiskIOSample{ReadSectors: sec[0], WriteSectors: sec[1], At: now}
		if !ok || dt > 30 || sec[0] < p.ReadSectors || sec[1] < p.WriteSectors {
			delete(rates, dev)
			continue
		}
		dRead, dWrite := sec[0]-p.ReadSectors, sec[1]-p.WriteSectors
		rMBs := math.Round(float64(dRead)*512.0/(1024.0*1024.0)/dt*10000) / 10000
		wMBs := math.Round(float64(dWrite)*512.0/(1024.0*1024.0)/dt*10000) / 10000
		rates[dev] = DiskIORate{ReadMBs: rMBs, WriteMBs: wMBs}
		if secondary != "" && !strings.HasPrefix(secondary, "nvme") && dev == secondary && (dRead > 0 || dWrite > 0) {
			sataActive = true
		}
	}
	return sataActive
}

func nvmeControllerName(base string) string {
	if !strings.HasPrefix(base, "nvme") {
		return ""
	}
	if idx := strings.LastIndexByte(base, 'n'); idx > 4 {
		return base[:idx]
	}
	return base
}

// ReadNVMeTempC reads the primary NVMe controller hwmon temperature in Celsius.
func ReadNVMeTempC(primaryBase string) float64 {
	tempC, _ := readNVMeTempsAt("/sys", primaryBase)
	return tempC
}

// MountedPaths parses /proc/mounts and returns the set of mounted target paths.
func MountedPaths() map[string]bool {
	res := make(map[string]bool)
	b, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return res
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 {
			res[strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, "\\").Replace(f[1])] = true
		}
	}
	return res
}

func readBlockModel(base, fallback string) string {
	if base != "" {
		if m := ReadTrim(filepath.Join("/sys/block", base, "device/model")); m != "" {
			return m
		}
	}
	return fallback
}

func stringOrDefault(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

type diskTargetSpec struct {
	id, smartID, name, model, mount, dev, physDev, driveBus, fs, role string
	backingChain                                                      []string
	system                                                            bool
	tempC                                                             float64
	sensorTemps                                                       []float64
	state                                                             string
}

func defaultModelForBus(bus string) string {
	switch bus {
	case "nvme":
		return "NVMe SSD"
	case "usb":
		return "USB Storage"
	default:
		return "SATA Drive"
	}
}

func buildVolumeTargets(site *config.SiteConfig, resolver StorageResolver, sataState string, onNVMeTemp func(float64)) []diskTargetSpec {
	mounts := resolver.parseMounts()
	sysRoot := resolver.sysRoot()
	hwmonRoot := filepath.Join(sysRoot, "class", "hwmon")
	targets := make([]diskTargetSpec, 0, len(site.StorageVolumes))
	for _, vol := range site.StorageVolumes {
		if strings.TrimSpace(vol.Mount) == "" {
			continue
		}
		res := resolver.resolveMountWithMap(mounts, vol.Mount, vol.BlockDev)
		tempC := 0.0
		var sensorTemps []float64
		state := "active"
		switch res.DriveBus {
		case "nvme":
			tempC, sensorTemps = readNVMeTempsAt(sysRoot, res.PhysicalDev)
			if tempC > 0 && onNVMeTemp != nil {
				onNVMeTemp(tempC)
			}
		case "sata":
			if res.Rotational {
				state = sataState
				if state == "active" {
					tempC = readDriveTempC(hwmonRoot, res.PhysicalDev)
				}
			} else {
				tempC = readDriveTempC(hwmonRoot, res.PhysicalDev)
			}
		}
		smartID := vol.SmartID
		if smartID == "" {
			smartID = vol.ID
		}
		dev := res.SourceDev
		if dev == "" {
			dev = vol.BlockDev
		}
		targets = append(targets, diskTargetSpec{
			id:           vol.ID,
			smartID:      smartID,
			name:         stringOrDefault(vol.Label, vol.ID),
			model:        stringOrDefault(res.Model, defaultModelForBus(res.DriveBus)),
			mount:        vol.Mount,
			dev:          dev,
			physDev:      res.PhysicalDev,
			driveBus:     res.DriveBus,
			backingChain: res.BackingChain,
			system:       vol.System,
			fs:           stringOrDefault(vol.Filesystem, res.Filesystem),
			role:         vol.Role,
			tempC:        tempC,
			sensorTemps:  sensorTemps,
			state:        state,
		})
	}
	return targets
}

func buildDiskTargets(site *config.SiteConfig, nvmeTemp, sataTemp float64, sataState string) []diskTargetSpec {
	priMount := site.PrimaryStorageMount()
	secMount := site.SecondaryStorageMount()
	ovlMount := site.OverlayStorageMount()
	if priMount == "" && secMount == "" && ovlMount == "" {
		return nil
	}
	priDev := site.PrimaryBlockDevice()
	secDev := site.SecondaryBlockDevice()
	ovlDev := site.OverlayBlockDevice()
	priBase := config.BlockBaseName(priDev)
	secBase := config.BlockBaseName(secDev)
	nvmeModel := readBlockModel(priBase, "NVMe SSD")
	secBus := detectDriveBus("/sys", secBase)
	secModel := readBlockModel(secBase, defaultModelForBus(secBus))

	var targets []diskTargetSpec
	if priMount != "" {
		priBus := detectDriveBus("/sys", priBase)
		_, priSensors := readNVMeTempsAt("/sys", priBase)
		targets = append(targets, diskTargetSpec{
			id: "nvme-docker", smartID: "nvme", name: stringOrDefault(site.StorageMounts.PrimaryLabel, "主应用数据盘"), model: nvmeModel,
			mount: priMount, dev: priDev, physDev: priBase, driveBus: priBus, fs: stringOrDefault(site.StorageMounts.PrimaryFS, "ext4"),
			role: site.StorageMounts.PrimaryRole, tempC: nvmeTemp, sensorTemps: priSensors, state: "active",
		})
	}
	if secMount != "" {
		secState := sataState
		var secSensors []float64
		if secBus == "nvme" {
			secState = "active"
			sataTemp, secSensors = readNVMeTempsAt("/sys", secBase)
		}
		targets = append(targets, diskTargetSpec{
			id: "sata-data", smartID: "sata", name: stringOrDefault(site.StorageMounts.SecondaryLabel, "辅助数据盘"), model: secModel,
			mount: secMount, dev: secDev, physDev: secBase, driveBus: secBus, fs: stringOrDefault(site.StorageMounts.SecondaryFS, "exFAT"),
			role: site.StorageMounts.SecondaryRole, tempC: sataTemp, sensorTemps: secSensors, state: secState,
		})
	}
	if ovlMount != "" {
		ovlBase := config.BlockBaseName(ovlDev)
		if ovlBase == "" {
			ovlBase = priBase
		}
		targets = append(targets, diskTargetSpec{
			id: "nvme-overlay", smartID: "nvme", name: stringOrDefault(site.StorageMounts.OverlayLabel, "系统 Overlay"), model: nvmeModel,
			mount: ovlMount, dev: ovlDev, physDev: ovlBase, driveBus: detectDriveBus("/sys", ovlBase), system: true,
			fs: stringOrDefault(site.StorageMounts.OverlayFS, "ext4"), role: site.StorageMounts.OverlayRole, tempC: nvmeTemp, state: "active",
		})
	}
	return targets
}

// SampleDiskIO reads /proc/diskstats and folds it into prev and rates, which the caller
// keeps under its lock. It returns whether SATA is currently active/awake.
func SampleDiskIO(site *config.SiteConfig, now time.Time, prev map[string]DiskIOSample, rates map[string]DiskIORate, sataState *string, sataLastIO *time.Time) bool {
	if UpdateDiskIORates(site, now, ReadBlockDiskStats(site), prev, rates) {
		*sataLastIO, *sataState = now, "active"
	}
	return *sataState == "active" || (!sataLastIO.IsZero() && now.Sub(*sataLastIO) < 45*time.Second)
}

// ReadDisks collects capacity, temperature, and I/O telemetry for configured disks.
func ReadDisks(site *config.SiteConfig, sataState string, sataLastIO time.Time, rates map[string]DiskIORate, onNVMeTemp func(float64)) []model.DiskTelemetry {
	if site == nil {
		return nil
	}
	if !sataLastIO.IsZero() && time.Since(sataLastIO) < 45*time.Second {
		sataState = "active"
	}
	if sataState == "" {
		sataState = "standby"
	}
	var targets []diskTargetSpec
	if len(site.StorageVolumes) > 0 {
		targets = buildVolumeTargets(site, DefaultStorageResolver(), sataState, onNVMeTemp)
	} else {
		priBase := config.BlockBaseName(site.PrimaryBlockDevice())
		nvmeTemp := ReadNVMeTempC(priBase)
		if nvmeTemp > 0 && onNVMeTemp != nil {
			onNVMeTemp(nvmeTemp)
		}
		sataTemp := 0.0
		secBase := config.BlockBaseName(site.SecondaryBlockDevice())
		if sataState == "active" && site.SecondaryStorageMount() != "" && !strings.HasPrefix(secBase, "nvme") {
			sataTemp = ReadSataDriveTempC(secBase)
		}
		targets = buildDiskTargets(site, nvmeTemp, sataTemp, sataState)
	}
	if len(targets) == 0 {
		return nil
	}
	mounts := MountedPaths()

	var disks []model.DiskTelemetry
	for _, t := range targets {
		if len(mounts) > 0 && !mounts[t.mount] {
			continue
		}
		var st syscall.Statfs_t
		if err := syscall.Statfs(t.mount, &st); err != nil || st.Blocks == 0 {
			continue
		}
		totalBytes := float64(st.Blocks) * float64(st.Bsize)
		freeBytes := float64(st.Bfree) * float64(st.Bsize)
		usedBytes := totalBytes - freeBytes
		if usedBytes < 0 {
			usedBytes = 0
		}
		var readMBs, writeMBs *float64
		rateKey := t.physDev
		if rateKey == "" {
			rateKey = BlockKeyForDevice(t.dev)
		}
		if r, ok := rates[rateKey]; ok {
			readMBs, writeMBs = &r.ReadMBs, &r.WriteMBs
		}
		disks = append(disks, model.DiskTelemetry{
			ID:           t.id,
			SmartID:      t.smartID,
			Name:         t.name,
			Model:        t.model,
			Mount:        t.mount,
			Device:       t.dev,
			PhysicalDev:  t.physDev,
			DriveBus:     t.driveBus,
			BackingChain: t.backingChain,
			System:       t.system,
			Filesystem:   t.fs,
			Role:         t.role,
			TotalGB:      sysx.Round1(totalBytes / (1024 * 1024 * 1024)),
			UsedGB:       sysx.Round1(usedBytes / (1024 * 1024 * 1024)),
			TempC:        t.tempC,
			SensorTemps:  t.sensorTemps,
			ReadMBs:      readMBs,
			WriteMBs:     writeMBs,
			State:        t.state,
		})
	}
	return disks
}

// ReadSataPowerState queries hdparm -C for the configured secondary spinning block device.
// Never invokes hdparm -C on NVMe devices or dual-NVMe hosts without rotational disks.
func ReadSataPowerState(site *config.SiteConfig) string {
	if site != nil && len(site.StorageVolumes) > 0 && !HasAnyRotationalDisk(site) {
		return "active"
	}
	secBase := config.BlockBaseName(site.SecondaryBlockDevice())
	if secBase == "" || strings.HasPrefix(secBase, "nvme") {
		return "unknown"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := sysx.Command(ctx, "hdparm", "-C", "/dev/"+secBase).CombinedOutput()
	if err != nil {
		return "unknown"
	}
	return ParseDrivePower(string(out))
}
