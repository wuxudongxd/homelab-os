package hardware

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
)

const (
	// DefaultHwmonRoot is the Linux sysfs hwmon directory.
	DefaultHwmonRoot     = "/sys/class/hwmon"
	fanThermalGuardTempC = 75.0
)

// FanControlRequest specifies a fan operating mode and optional SmartGuardian curve.
type FanControlRequest struct {
	Mode         string `json:"mode"` // "auto" | "manual" | "full"
	DutyPct      *int   `json:"dutyPct,omitempty"`
	AutoStartC   *int   `json:"autoStartC,omitempty"`
	AutoRampC    *int   `json:"autoRampC,omitempty"`
	AutoFullC    *int   `json:"autoFullC,omitempty"`
	AutoStartPct *int   `json:"autoStartPct,omitempty"`
}

type persistedFanConfig struct {
	// it8728 aliases manual PWM and SmartGuardian's start register.
	BIOSStartPWM *int   `json:"biosStartPwm,omitempty"`
	Mode         string `json:"mode"`
	DutyPct      int    `json:"dutyPct,omitempty"`
	AutoStartC   int    `json:"autoStartC,omitempty"`
	AutoRampC    int    `json:"autoRampC,omitempty"`
	AutoFullC    int    `json:"autoFullC,omitempty"`
	AutoStartPct int    `json:"autoStartPct,omitempty"`
}

// FanGuardianHooks decouples FanController from the installed guardian watchdog
// and allows tests to override the hwmon root directory.
type FanGuardianHooks struct {
	Enabled    func() bool
	HwmonRoot  func() string
	RuntimeDir string
	Lock       func() (func(), error)
	Alive      func() bool
	CachePWM   func(int) error
}

// FanController manages IT87 hwmon PWM fan telemetry and thermal-safe control.
type FanController struct {
	mu           sync.Mutex
	hwmonRoot    string
	configPath   string
	hooks        FanGuardianHooks
	cachedDir    string
	cachedChip   string
	cachedName   string
	thermalGuard bool
	biosStartPWM *int
}

// NewFanController constructs a FanController persisting state under dataDir.
func NewFanController(dataDir string, hooks FanGuardianHooks) *FanController {
	cfgPath := ""
	if dataDir != "" {
		cfgPath = filepath.Join(dataDir, "fan-config.json")
	}
	return &FanController{
		hwmonRoot:  DefaultHwmonRoot,
		configPath: cfgPath,
		hooks:      hooks,
	}
}

func (fc *FanController) guardianEnabled() bool {
	return fc.hooks.Enabled != nil && fc.hooks.Enabled()
}

func (fc *FanController) rootDir() string {
	if fc.hooks.HwmonRoot != nil {
		if r := fc.hooks.HwmonRoot(); r != "" {
			return r
		}
	}
	if fc.hwmonRoot != "" {
		return fc.hwmonRoot
	}
	return DefaultHwmonRoot
}

func (fc *FanController) resolveDirLocked() (string, string) {
	root := fc.rootDir()
	if fc.cachedDir != "" && strings.HasPrefix(fc.cachedDir, root) {
		if name := ReadAttr(filepath.Join(fc.cachedDir, "name")); name == fc.cachedName {
			return fc.cachedDir, fc.cachedChip
		}
		fc.cachedDir = ""
		fc.cachedChip = ""
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", ""
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "hwmon") {
			continue
		}
		dir := filepath.Join(root, e.Name())
		name := strings.TrimSpace(ReadTrim(filepath.Join(dir, "name")))
		if name == "" {
			continue
		}
		low := strings.ToLower(name)
		if !strings.HasPrefix(low, "it87") {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "fan1_input")); err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "pwm1")); err != nil {
			continue
		}
		chip := name
		if low == "it8728" {
			chip = "ITE IT8784E (it8728)"
		} else if strings.HasPrefix(low, "it87") {
			chip = "ITE " + strings.ToUpper(name)
		}
		fc.cachedDir = dir
		fc.cachedName = name
		fc.cachedChip = chip
		return dir, chip
	}
	return "", ""
}

// Guard runs on the existing 15s tick. Do not poll other sensors at idle.
func (fc *FanController) Guard() {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	if fc.guardianEnabled() && fc.hooks.Lock != nil {
		release, err := fc.hooks.Lock()
		if err != nil {
			return
		}
		defer release()
		if fc.hooks.RuntimeDir != "" {
			if _, err = os.Stat(fc.hooks.RuntimeDir + "/thermal"); err == nil {
				fc.thermalGuard = true
				if err = fc.saveConfigLocked(persistedFanConfig{Mode: "auto"}); err == nil {
					_ = os.Remove(fc.hooks.RuntimeDir + "/thermal")
				}
			}
		}
	}
	if dir, _ := fc.resolveDirLocked(); dir != "" {
		fc.guardLocked(dir)
	}
}

func (fc *FanController) rememberStartLocked(dir string) error {
	if fc.biosStartPWM != nil {
		if fc.guardianEnabled() && fc.hooks.CachePWM != nil {
			return fc.hooks.CachePWM(*fc.biosStartPWM)
		}
		return nil
	}
	v, ok := ReadSysfsInt(dir + "/pwm1_auto_start")
	if !ok || v < 0 || v > 255 {
		return errors.New("无法备份 BIOS 起步 PWM")
	}
	if fc.guardianEnabled() && fc.hooks.CachePWM != nil {
		if err := fc.hooks.CachePWM(v); err != nil {
			return err
		}
	}
	fc.biosStartPWM = &v
	return nil
}

// Restore the exact byte, not a rounded percentage. Never enable auto
// with a manual stop value in the shared register.
func (fc *FanController) enableAutoLocked(dir string, restore bool) error {
	if restore && fc.biosStartPWM != nil {
		target := *fc.biosStartPWM
		if err := WriteSysfsInt(dir+"/pwm1_auto_start", target); err != nil {
			_ = WriteSysfsInt(dir+"/pwm1", 255)
			return fmt.Errorf("恢复 BIOS 起步 PWM 失败: %w", err)
		}
		if v, ok := ReadSysfsInt(dir + "/pwm1_auto_start"); !ok || v != target {
			_ = WriteSysfsInt(dir+"/pwm1", 255)
			return errors.New("BIOS 起步 PWM 回读失败")
		}
	}
	if err := WriteSysfsInt(dir+"/pwm1_enable", 2); err != nil {
		_ = WriteSysfsInt(dir+"/pwm1", 255)
		return err
	}
	fc.biosStartPWM = nil
	return nil
}

func (fc *FanController) guardLocked(dir string) {
	enable, ok := ReadSysfsInt(dir + "/pwm1_enable")
	if !ok || enable != 1 {
		return
	}
	if pwm, ok := ReadSysfsInt(dir + "/pwm1"); ok && pwm >= 253 {
		return
	}
	if cpu, ok := ReadSysfsInt(dir + "/temp3_input"); ok && cpu > 0 && cpu < fanThermalGuardTempC*1000 {
		return
	}
	if err := fc.enableAutoLocked(dir, true); err != nil {
		log.Printf("fan thermal protection: %v", err)
	} else {
		fc.thermalGuard = true
		// Never restore a thermally overridden manual stop on restart.
		if fc.configPath != "" {
			if err := fc.saveConfigLocked(persistedFanConfig{Mode: "auto"}); err != nil {
				log.Printf("fan guard persistence: %v", err)
			}
		}
	}
}

// Available reports whether a controllable hwmon PWM fan chip is present.
// When no fan*_input/pwm* controller exists (e.g. BIOS-managed fanless-hwmon hosts),
// callers must report FanRPM = nil rather than fabricating 0 RPM.
func (fc *FanController) Available() bool {
	if fc == nil {
		return false
	}
	fc.mu.Lock()
	defer fc.mu.Unlock()
	dir, _ := fc.resolveDirLocked()
	return dir != ""
}

// Read returns current fan telemetry from sysfs.
func (fc *FanController) Read() *model.FanTelemetry {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	return fc.readLocked()
}

func (fc *FanController) readLocked() *model.FanTelemetry {
	dir, chip := fc.resolveDirLocked()
	if dir == "" {
		return &model.FanTelemetry{Available: false}
	}

	if !fc.guardianEnabled() {
		fc.guardLocked(dir)
	}
	rpm, okRPM := ReadSysfsInt(filepath.Join(dir, "fan1_input"))
	pwm, okPWM := ReadSysfsInt(filepath.Join(dir, "pwm1"))
	pwmEnable, okEnable := ReadSysfsInt(filepath.Join(dir, "pwm1_enable"))
	if !okRPM || rpm < 0 || !okEnable || !okPWM || pwmEnable < 0 || pwmEnable > 2 {
		return &model.FanTelemetry{Available: false}
	}

	t1, okT1 := ReadSysfsInt(filepath.Join(dir, "temp1_input"))
	t2, okT2 := ReadSysfsInt(filepath.Join(dir, "temp2_input"))
	t3, okT3 := ReadSysfsInt(filepath.Join(dir, "temp3_input"))
	p1, okP1 := ReadSysfsInt(filepath.Join(dir, "pwm1_auto_point1_temp"))
	p1h, okP1h := ReadSysfsInt(filepath.Join(dir, "pwm1_auto_point1_temp_hyst"))
	p2, okP2 := ReadSysfsInt(filepath.Join(dir, "pwm1_auto_point2_temp"))
	p3, okP3 := ReadSysfsInt(filepath.Join(dir, "pwm1_auto_point3_temp"))
	autoStartRaw, okAS := ReadSysfsInt(filepath.Join(dir, "pwm1_auto_start"))

	if !okT1 || !okT2 || !okT3 || !okP1 || !okP1h || !okP2 || !okP3 || !okAS || t3 <= 0 {
		return &model.FanTelemetry{Available: false}
	}
	startC, stopC, rampC, fullC := p1/1000, p1h/1000, p2/1000, p3/1000
	startPct := int(math.Round(float64(autoStartRaw) * 100 / 255))
	cpuPeciC := sysx.Round1(float64(t3) / 1000.0)
	boardC := sysx.Round1(float64(t1) / 1000.0)
	vrmC := sysx.Round1(float64(t2) / 1000.0)

	mode := "auto"
	dutyPct := 0
	switch pwmEnable {
	case 0:
		mode = "full"
		dutyPct = 100
		pwm = 255
	case 1:
		dutyPct = int(math.Round(float64(pwm) * 100.0 / 255.0))
		if pwm >= 253 {
			mode = "full"
			dutyPct = 100
		} else {
			mode = "manual"
		}
	default:
		mode = "auto"
		// The auto register is not a tachometer. Do not synthesize PWM from temperature.
		if rpm > 0 {
			dutyPct = int(math.Round(float64(pwm) * 100 / 255))
		}
	}

	return &model.FanTelemetry{
		Available:    true,
		Chip:         chip,
		HwmonName:    filepath.Base(dir),
		RPM:          rpm,
		Mode:         mode,
		DutyPct:      dutyPct,
		PWM:          pwm,
		CPUPeciC:     cpuPeciC,
		BoardTempC:   boardC,
		VrmTempC:     vrmC,
		AutoStartC:   startC,
		AutoStopC:    stopC,
		AutoRampC:    rampC,
		AutoFullC:    fullC,
		AutoStartPct: startPct,
		ThermalGuard: fc.thermalGuard,
	}
}

// Apply updates the hardware fan mode and optionally persists the configuration.
func (fc *FanController) Apply(req FanControlRequest, persist bool) (*model.FanTelemetry, error) {
	fc.mu.Lock()
	defer fc.mu.Unlock()

	dir, _ := fc.resolveDirLocked()
	if dir == "" {
		return nil, errors.New("未检测到主板风扇控制器（请确认 it87 驱动已加载）")
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "auto"
	}

	if fc.guardianEnabled() {
		if fc.hooks.Lock != nil {
			release, err := fc.hooks.Lock()
			if err != nil {
				return nil, errors.New("风扇保护繁忙")
			}
			defer release()
		}
		if mode == "manual" && (fc.hooks.Alive == nil || !fc.hooks.Alive()) {
			return nil, errors.New("独立保护不可用，保留自动散热")
		}
	}
	var saved persistedFanConfig
	var undoCurve func() error
	// A partially applied command must not leave a low manual duty active.
	armed := false
	defer func() {
		if armed {
			if undoCurve != nil {
				if err := undoCurve(); err != nil {
					log.Printf("fan curve rollback: %v", err)
				}
			}
			if err := fc.enableAutoLocked(dir, true); err != nil {
				log.Printf("fan auto rollback: %v", err)
			}
		}
	}()
	saved.Mode = mode

	var err error
	switch mode {
	case "auto":
		err = fc.applyAutoModeLocked(dir, req, &saved, &armed, &undoCurve)
	case "manual":
		err = fc.applyManualModeLocked(dir, req, &saved, &armed)
	case "full":
		err = fc.applyFullModeLocked(dir, &saved, &armed)
	default:
		return nil, fmt.Errorf("不支持的风扇模式: %s", mode)
	}
	if err != nil {
		return nil, err
	}

	tel := fc.readLocked()
	if !verifyAppliedFanTelemetry(tel, mode, saved) {
		return nil, errors.New("风扇控制器回读不一致，请检查硬件状态")
	}
	if persist && fc.configPath != "" {
		if err := fc.saveConfigLocked(saved); err != nil {
			return nil, fmt.Errorf("保存风扇配置失败: %w", err)
		}
	}
	armed = false
	return tel, nil
}

func (fc *FanController) saveConfigLocked(cfg persistedFanConfig) error {
	// Keep an explicit preset across manual/full mode changes without
	// inventing a preset for untouched BIOS defaults.
	if cfg.AutoStartC == 0 {
		var prior persistedFanConfig
		if data, err := os.ReadFile(fc.configPath); err == nil && json.Unmarshal(data, &prior) == nil && prior.AutoStartC > 0 {
			cfg.AutoStartC, cfg.AutoRampC, cfg.AutoFullC, cfg.AutoStartPct = prior.AutoStartC, prior.AutoRampC, prior.AutoFullC, prior.AutoStartPct
		}
	}

	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return sysx.Replace(fc.configPath, b, 0o600, false)
}

// RestorePersisted reapplies saved fan settings at agent startup (falls back to auto if CPU is hot).
func (fc *FanController) RestorePersisted() {
	if fc.configPath == "" || !fc.Available() {
		return
	}
	raw, err := os.ReadFile(fc.configPath)
	if err != nil {
		return
	}
	var cfg persistedFanConfig
	if json.Unmarshal(raw, &cfg) != nil || cfg.Mode == "" {
		return
	}
	if fc.guardianEnabled() && fc.hooks.RuntimeDir != "" {
		if _, err = os.Stat(fc.hooks.RuntimeDir + "/thermal"); err == nil {
			cfg.Mode = "auto"
		}
	}
	if cfg.Mode == "manual" && cfg.DutyPct < 45 {
		cfg.Mode = "auto"
	}
	req := FanControlRequest{Mode: cfg.Mode}
	if cfg.Mode == "manual" {
		p := cfg.DutyPct
		req.DutyPct = &p
	}
	if cfg.AutoStartC > 0 {
		v := cfg.AutoStartC
		req.AutoStartC = &v
	}
	if cfg.AutoRampC > 0 {
		v := cfg.AutoRampC
		req.AutoRampC = &v
	}
	if cfg.AutoFullC > 0 {
		v := cfg.AutoFullC
		req.AutoFullC = &v
	}
	if cfg.AutoStartPct > 0 {
		v := cfg.AutoStartPct
		req.AutoStartPct = &v
	}
	if cfg.Mode != "auto" && cfg.AutoStartC > 0 {
		curve := req
		curve.Mode = "auto"
		if _, err := fc.Apply(curve, false); err != nil {
			_, _ = fc.Apply(FanControlRequest{Mode: "auto"}, false)
			return
		}
	}
	if cfg.Mode != "auto" && cfg.BIOSStartPWM != nil && *cfg.BIOSStartPWM >= 0 && *cfg.BIOSStartPWM <= 255 {
		fc.mu.Lock()
		fc.biosStartPWM = cfg.BIOSStartPWM
		fc.mu.Unlock()
	}
	if _, err := fc.Apply(req, false); err != nil {
		_, _ = fc.Apply(FanControlRequest{Mode: "auto"}, false)
	}
}
