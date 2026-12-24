package hardware

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"homelab-agent/internal/config"
	"homelab-agent/internal/sysx"
)

// ResolvedStorageDevice holds the physical backing block device resolved for a mount point.
type ResolvedStorageDevice struct {
	SourceDev    string
	PhysicalDev  string
	SmartDev     string
	DriveBus     string // "nvme" | "sata" | "usb"
	BackingChain []string
	Rotational   bool
	Model        string
	Filesystem   string
}

type procMountEntry struct {
	source string
	fsType string
}

// StorageResolver resolves Linux mount points through dm-crypt/LVM/mdadm/partitions
// to their underlying physical block device using pure /proc and /sys reads.
type StorageResolver struct {
	ProcMounts   string
	SysRoot      string
	EvalSymlinks func(string) (string, error)
}

// DefaultStorageResolver returns a StorageResolver wired to live Linux /proc and /sys.
func DefaultStorageResolver() StorageResolver {
	return StorageResolver{
		ProcMounts:   "/proc/mounts",
		SysRoot:      "/sys",
		EvalSymlinks: filepath.EvalSymlinks,
	}
}

func (r StorageResolver) sysRoot() string {
	if r.SysRoot != "" {
		return r.SysRoot
	}
	return "/sys"
}

func (r StorageResolver) procMountsPath() string {
	if r.ProcMounts != "" {
		return r.ProcMounts
	}
	return "/proc/mounts"
}

func (r StorageResolver) evalSymlink(path string) string {
	if path == "" {
		return ""
	}
	fn := r.EvalSymlinks
	if fn == nil {
		fn = filepath.EvalSymlinks
	}
	if resolved, err := fn(path); err == nil && resolved != "" {
		return resolved
	}
	return path
}

func (r StorageResolver) parseMounts() map[string]procMountEntry {
	res := make(map[string]procMountEntry)
	b, err := os.ReadFile(r.procMountsPath())
	if err != nil {
		return res
	}
	unescape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, "\\")
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		target := filepath.Clean(unescape.Replace(f[1]))
		res[target] = procMountEntry{
			source: unescape.Replace(f[0]),
			fsType: f[2],
		}
	}
	return res
}

// ResolveMount resolves mountPoint (and an optional blockDev override) to its physical block device.
func (r StorageResolver) ResolveMount(mountPoint, blockDevOverride string) ResolvedStorageDevice {
	mounts := r.parseMounts()
	return r.resolveMountWithMap(mounts, mountPoint, blockDevOverride)
}

func resolveDMNameToBlock(sysRoot, dmName string) string {
	dmName = strings.TrimSpace(dmName)
	if dmName == "" {
		return ""
	}
	matches, err := filepath.Glob(filepath.Join(sysRoot, "block", "dm-*"))
	if err != nil {
		return ""
	}
	sort.Strings(matches)
	for _, dir := range matches {
		if ReadTrim(filepath.Join(dir, "dm", "name")) == dmName {
			return filepath.Base(dir)
		}
	}
	return ""
}

func (r StorageResolver) resolveSourceBlock(sysRoot, source string) string {
	source = strings.TrimSpace(source)
	if source == "" {
		return ""
	}
	resolved := r.evalSymlink(source)
	cur := filepath.Base(resolved)
	if cur != "" && cur != "." && cur != "/" {
		if _, err := os.Stat(filepath.Join(sysRoot, "block", cur)); err == nil {
			return cur
		}
		if base := config.BlockBaseName(cur); base != "" && base != cur {
			if _, err := os.Stat(filepath.Join(sysRoot, "block", base)); err == nil {
				return cur
			}
		}
	}
	if strings.Contains(source, "/mapper/") {
		if dm := resolveDMNameToBlock(sysRoot, filepath.Base(source)); dm != "" {
			return dm
		}
	}
	return cur
}

func (r StorageResolver) resolveMountWithMap(mounts map[string]procMountEntry, mountPoint, blockDevOverride string) ResolvedStorageDevice {
	var out ResolvedStorageDevice
	cleanMount := ""
	if strings.TrimSpace(mountPoint) != "" {
		cleanMount = filepath.Clean(mountPoint)
	}
	if m, ok := mounts[cleanMount]; ok {
		out.SourceDev = m.source
		out.Filesystem = m.fsType
	}
	sysRoot := r.sysRoot()
	var cur string
	// Prefer live /proc/mounts resolution (including /dev/mapper -> /sys/block/dm-*/dm/name)
	// so static blockDev hints cannot drift if dm-0/dm-1 swap across reboots.
	if out.SourceDev != "" {
		cand := r.resolveSourceBlock(sysRoot, out.SourceDev)
		if cand != "" {
			if _, err := os.Stat(filepath.Join(sysRoot, "block", cand)); err == nil {
				cur = cand
			} else if base := config.BlockBaseName(cand); base != "" {
				if _, err2 := os.Stat(filepath.Join(sysRoot, "block", base)); err2 == nil {
					cur = cand
				}
			}
		}
	}
	if cur == "" {
		source := strings.TrimSpace(blockDevOverride)
		if source == "" {
			source = out.SourceDev
		}
		if source == "" {
			return out
		}
		if out.SourceDev == "" {
			out.SourceDev = source
		}
		cur = r.resolveSourceBlock(sysRoot, source)
	}
	if cur == "" || cur == "." || cur == "/" {
		return out
	}
	chain, phys := r.walkBlockSlaves(sysRoot, cur)
	if phys == "" {
		phys = config.BlockBaseName(cur)
	}
	out.PhysicalDev = phys
	out.BackingChain = chain
	out.DriveBus = detectDriveBus(sysRoot, phys)
	out.Rotational = isBlockRotational(sysRoot, phys, out.DriveBus)
	out.Model = readBlockModelAt(sysRoot, phys)
	out.SmartDev = smartDevForPhysical(phys, out.DriveBus)
	return out
}

func (r StorageResolver) walkBlockSlaves(sysRoot, start string) ([]string, string) {
	const maxDepth = 6
	visited := make(map[string]bool, maxDepth+2)
	chain := make([]string, 0, maxDepth+1)
	cur := start

	for depth := 0; depth <= maxDepth && cur != ""; depth++ {
		if visited[cur] {
			break
		}
		visited[cur] = true
		blockDir := filepath.Join(sysRoot, "block", cur)
		if _, err := os.Stat(blockDir); err != nil {
			chain = append(chain, cur)
			parent := config.BlockBaseName(cur)
			if parent == "" || parent == cur {
				return chain, cur
			}
			cur = parent
			continue
		}
		chain = append(chain, cur)
		slavesDir := filepath.Join(blockDir, "slaves")
		entries, err := os.ReadDir(slavesDir)
		if err != nil || len(entries) == 0 {
			return chain, cur
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if n := e.Name(); n != "" && !visited[n] {
				names = append(names, n)
			}
		}
		if len(names) == 0 {
			return chain, cur
		}
		sort.Strings(names)
		cur = names[0]
	}
	if len(chain) == 0 {
		return nil, config.BlockBaseName(start)
	}
	last := chain[len(chain)-1]
	if base := config.BlockBaseName(last); base != "" && base != last {
		if _, err := os.Stat(filepath.Join(sysRoot, "block", base)); err == nil {
			chain = append(chain, base)
			return chain, base
		}
		return chain, base
	}
	return chain, last
}

func detectDriveBus(sysRoot, phys string) string {
	if phys == "" {
		return ""
	}
	if strings.HasPrefix(phys, "nvme") {
		return "nvme"
	}
	for _, p := range []string{
		filepath.Join(sysRoot, "block", phys),
		filepath.Join(sysRoot, "block", phys, "device"),
	} {
		if link, err := os.Readlink(p); err == nil && strings.Contains(link, "/usb") {
			return "usb"
		}
	}
	return "sata"
}

func isBlockRotational(sysRoot, phys, bus string) bool {
	if phys == "" || bus == "nvme" {
		return false
	}
	return ReadAttr(filepath.Join(sysRoot, "block", phys, "queue", "rotational")) == "1"
}

func readBlockModelAt(sysRoot, phys string) string {
	if phys == "" {
		return ""
	}
	if m := ReadTrim(filepath.Join(sysRoot, "block", phys, "device", "model")); m != "" {
		return m
	}
	if ctrl := nvmeControllerName(phys); ctrl != "" {
		if m := ReadTrim(filepath.Join(sysRoot, "class", "nvme", ctrl, "model")); m != "" {
			return m
		}
	}
	return ""
}

func smartDevForPhysical(phys, bus string) string {
	if phys == "" {
		return ""
	}
	if bus == "nvme" {
		if ctrl := nvmeControllerName(phys); ctrl != "" {
			return "/dev/" + ctrl
		}
	}
	return "/dev/" + phys
}

func readNVMeTempsAt(sysRoot, physBase string) (composite float64, sensorTemps []float64) {
	ctrl := nvmeControllerName(physBase)
	if ctrl == "" {
		return 0, nil
	}
	hwmons, _ := filepath.Glob(filepath.Join(sysRoot, "class", "nvme", ctrl, "hwmon*"))
	sort.Strings(hwmons)
	for _, dir := range hwmons {
		comp, subs := readOrderedHwmonTemps(dir)
		if comp > 0 {
			return comp, subs
		}
	}
	return 0, nil
}

func readOrderedHwmonTemps(hwmonDir string) (primary float64, subTemps []float64) {
	entries, err := os.ReadDir(hwmonDir)
	if err != nil {
		return 0, nil
	}
	type tempItem struct {
		idx int
		val float64
	}
	var items []tempItem
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "temp") || !strings.HasSuffix(name, "_input") {
			continue
		}
		numStr := strings.TrimSuffix(strings.TrimPrefix(name, "temp"), "_input")
		idx, err := strconv.Atoi(numStr)
		if err != nil || idx < 1 {
			continue
		}
		raw, err := strconv.ParseFloat(ReadTrim(filepath.Join(hwmonDir, name)), 64)
		if err != nil || raw <= 0 {
			continue
		}
		items = append(items, tempItem{idx: idx, val: sysx.Round1(raw / 1000.0)})
	}
	if len(items) == 0 {
		return 0, nil
	}
	sort.Slice(items, func(i, j int) bool { return items[i].idx < items[j].idx })
	primary = items[0].val
	if len(items) > 1 {
		subTemps = make([]float64, 0, len(items)-1)
		for _, it := range items[1:] {
			subTemps = append(subTemps, it.val)
		}
	}
	return primary, subTemps
}

// HasAnyRotationalDisk reports whether any configured storage volume resolves to a spinning disk.
func HasAnyRotationalDisk(site *config.SiteConfig) bool {
	return HasAnyRotationalDiskWith(site, DefaultStorageResolver())
}

// HasAnyRotationalDiskWith evaluates rotational disks using the provided StorageResolver.
func HasAnyRotationalDiskWith(site *config.SiteConfig, resolver StorageResolver) bool {
	if site == nil {
		return false
	}
	mounts := resolver.parseMounts()
	if len(site.StorageVolumes) > 0 {
		for _, vol := range site.StorageVolumes {
			res := resolver.resolveMountWithMap(mounts, vol.Mount, vol.BlockDev)
			if res.Rotational {
				return true
			}
		}
		return false
	}
	for _, pair := range [][2]string{
		{site.PrimaryStorageMount(), site.PrimaryBlockDevice()},
		{site.SecondaryStorageMount(), site.SecondaryBlockDevice()},
	} {
		if pair[0] == "" && pair[1] == "" {
			continue
		}
		res := resolver.resolveMountWithMap(mounts, pair[0], pair[1])
		if res.Rotational {
			return true
		}
	}
	return false
}
