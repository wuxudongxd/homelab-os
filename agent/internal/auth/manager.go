package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/sysx"
)

const (
	SessionCookieName   = "hl_session"
	ProxyHeaderName     = "X-HL-Proxy"
	SessionTTL          = 24 * time.Hour
	WhitelistSessionTTL = 15 * 24 * time.Hour
	MaxSessionTTL       = 30 * 24 * time.Hour
	DefaultIterations   = 210_000
	RateLimitWindow     = 5 * time.Minute
	RateLimitMaxFails   = 10
	RateLimitCooldown   = 60 * time.Second
	ReloadCheckInterval = 2 * time.Second
)

var (
	ErrUnavailable      = errors.New("鉴权配置不可用")
	ErrEmptyPassword    = errors.New("新密码不能为空")
	ErrPasswordTooShort = errors.New("新密码长度至少 8 位")
	ErrDisabled         = errors.New("鉴权未启用或配置异常")
	ErrWrongPassword    = errors.New("当前密码错误")
	ErrConflict         = errors.New("鉴权配置已被并发修改，请重试")
)

type WhitelistEntry struct {
	MAC   string `json:"mac"`
	Label string `json:"label,omitempty"`
}

type WhitelistTailscaleEntry struct {
	IP    string `json:"ip"`
	Label string `json:"label,omitempty"`
}

type Config struct {
	Enabled                  bool                      `json:"enabled"`
	PasswordAlgo             string                    `json:"passwordAlgo"`
	Iterations               int                       `json:"iterations"`
	SaltHex                  string                    `json:"saltHex"`
	HashHex                  string                    `json:"hashHex"`
	SessionSecretHex         string                    `json:"sessionSecretHex"`
	SessionVersion           int                       `json:"sessionVersion,omitempty"`
	ProxySecretHex           string                    `json:"proxySecretHex,omitempty"`
	WhitelistMACs            []WhitelistEntry          `json:"whitelistMacs"`
	WhitelistTailscaleIPs    []WhitelistTailscaleEntry `json:"whitelistTailscaleIps,omitempty"`
	SessionTTLHours          int                       `json:"sessionTtlHours,omitempty"`
	WhitelistSessionTTLHours int                       `json:"whitelistSessionTtlHours,omitempty"`
}

type ParsedConfig struct {
	enabled             bool
	failClosed          bool
	needsSetup          bool
	iterations          int
	sessionVersion      int
	salt                []byte
	hash                []byte
	sessionSecret       []byte
	proxySecret         []byte
	whitelist           map[string]string // UPPER MAC -> label
	whitelistTailscale  map[string]string // Tailscale CGNAT IPv4 -> label
	sessionTTL          time.Duration
	whitelistSessionTTL time.Duration
}

type rateBucket struct {
	fails       []time.Time
	lockedUntil time.Time
}

type Manager struct {
	path                       string
	mu                         sync.Mutex
	lastChecked                time.Time
	lastModTime                time.Time
	lastSize                   int64
	hasFile                    bool
	missingReported            bool
	proxySecretMissingReported bool
	onAuthMissing              func(path string)
	cfg                        *ParsedConfig
	rateBuckets                map[string]*rateBucket
	loginSem                   chan struct{}
}

func NewManager(dataDir string) *Manager {
	m := &Manager{
		rateBuckets: make(map[string]*rateBucket),
		loginSem:    make(chan struct{}, 2),
	}
	if strings.TrimSpace(dataDir) != "" {
		m.path = filepath.Join(dataDir, "auth.json")
	}
	return m
}

func (m *Manager) SetOnAuthMissing(fn func(path string)) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.onAuthMissing = fn
	m.mu.Unlock()
}

func NormalizeMAC(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(raw, "-", ":")))
	if len(s) != 17 {
		return ""
	}
	if _, err := net.ParseMAC(s); err != nil {
		return ""
	}
	return s
}

// NormalizeTailscaleIP validates and normalizes an IPv4 address strictly inside
// Tailscale's CGNAT range (100.64.0.0/10). Non-Tailscale IPs return "".
func NormalizeTailscaleIP(raw string) string {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return ""
	}
	ip4 := ip.To4()
	if ip4 == nil || ip4[0] != 100 || ip4[1] < 64 || ip4[1] > 127 {
		return ""
	}
	return ip4.String()
}

func resolveSessionTTLs(sessionHours, whitelistHours int) (time.Duration, time.Duration) {
	nonWL := SessionTTL
	if sessionHours > 0 {
		d := time.Duration(sessionHours) * time.Hour
		if d < time.Hour {
			d = time.Hour
		}
		if d > SessionTTL {
			d = SessionTTL
		}
		nonWL = d
	}
	wl := WhitelistSessionTTL
	if whitelistHours > 0 {
		d := time.Duration(whitelistHours) * time.Hour
		if d < time.Hour {
			d = time.Hour
		}
		if d > MaxSessionTTL {
			d = MaxSessionTTL
		}
		wl = d
	}
	if wl < nonWL {
		wl = nonWL
	}
	return nonWL, wl
}

// EffectiveSessionTTL returns the session lifetime for whitelisted vs. regular devices.
func (c *ParsedConfig) EffectiveSessionTTL(whitelisted bool) time.Duration {
	if whitelisted {
		if c != nil && c.whitelistSessionTTL > 0 {
			return c.whitelistSessionTTL
		}
		return WhitelistSessionTTL
	}
	if c != nil && c.sessionTTL > 0 {
		return c.sessionTTL
	}
	return SessionTTL
}

func ParseConfigBytes(raw []byte) (*ParsedConfig, error) {
	var c Config
	var state struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, err
	}
	if state.Enabled == nil {
		return nil, errors.New("missing enabled; only an explicit false turns authentication off")
	}
	if !c.Enabled {
		return &ParsedConfig{enabled: false}, nil
	}
	if c.PasswordAlgo != "" && c.PasswordAlgo != "pbkdf2-sha256" {
		return nil, fmt.Errorf("unsupported passwordAlgo %q", c.PasswordAlgo)
	}
	salt, err := hex.DecodeString(strings.TrimSpace(c.SaltHex))
	if err != nil || len(salt) < 8 {
		return nil, errors.New("invalid saltHex")
	}
	hash, err := hex.DecodeString(strings.TrimSpace(c.HashHex))
	if err != nil || len(hash) != 32 {
		return nil, errors.New("invalid hashHex")
	}
	secret, err := hex.DecodeString(strings.TrimSpace(c.SessionSecretHex))
	if err != nil || len(secret) < 16 {
		return nil, errors.New("invalid sessionSecretHex")
	}
	var proxySecret []byte
	if rawPS := strings.TrimSpace(c.ProxySecretHex); rawPS != "" {
		ps, err := hex.DecodeString(rawPS)
		if err != nil || len(ps) < 16 {
			return nil, errors.New("invalid proxySecretHex")
		}
		proxySecret = ps
	}
	iters := c.Iterations
	if iters < 10_000 {
		iters = DefaultIterations
	}
	wl := make(map[string]string, len(c.WhitelistMACs))
	for _, entry := range c.WhitelistMACs {
		if m := NormalizeMAC(entry.MAC); m != "" {
			wl[m] = strings.TrimSpace(entry.Label)
		}
	}
	wlTS := make(map[string]string, len(c.WhitelistTailscaleIPs))
	for _, entry := range c.WhitelistTailscaleIPs {
		if ip := NormalizeTailscaleIP(entry.IP); ip != "" {
			wlTS[ip] = strings.TrimSpace(entry.Label)
		}
	}
	sessionTTL, whitelistTTL := resolveSessionTTLs(c.SessionTTLHours, c.WhitelistSessionTTLHours)
	return &ParsedConfig{
		enabled:             true,
		iterations:          iters,
		sessionVersion:      c.SessionVersion,
		salt:                salt,
		hash:                hash,
		sessionSecret:       secret,
		proxySecret:         proxySecret,
		whitelist:           wl,
		whitelistTailscale:  wlTS,
		sessionTTL:          sessionTTL,
		whitelistSessionTTL: whitelistTTL,
	}, nil
}

// failClosedLocked keeps the last good login, or refuses everyone. A file that used to say
// "disabled" and is now unreadable is no permission to stay open. The result is stored:
// requests inside ReloadCheckInterval read m.cfg, where nil would mean "no authentication".
func (m *Manager) failClosedLocked() *ParsedConfig {
	if m.cfg == nil || !m.cfg.enabled {
		m.cfg = &ParsedConfig{enabled: true, failClosed: true}
	}
	return m.cfg
}

func (m *Manager) CurrentConfig(now time.Time) *ParsedConfig {
	if m == nil || m.path == "" {
		return nil
	}
	var notifyMissing func(string)
	var missingPath string
	m.mu.Lock()
	if !m.lastChecked.IsZero() && now.Sub(m.lastChecked) < ReloadCheckInterval {
		cfg := m.cfg
		m.mu.Unlock()
		return cfg
	}
	m.lastChecked = now
	fi, err := os.Stat(m.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Not initialized yet, or removed. Nobody gets in until --init-auth has run.
			m.hasFile = false
			m.cfg = &ParsedConfig{enabled: true, failClosed: true, needsSetup: true}
			cfg := m.cfg
			m.lastModTime = time.Time{}
			m.lastSize = 0
			if !m.missingReported {
				m.missingReported = true
				notifyMissing = m.onAuthMissing
				missingPath = m.path
				log.Printf("WARN: auth config %s missing; management is locked until homelab-agent --init-auth creates it", m.path)
			}
			m.mu.Unlock()
			if notifyMissing != nil {
				notifyMissing(missingPath)
			}
			return cfg
		}
		cfg := m.failClosedLocked()
		m.mu.Unlock()
		return cfg
	}
	if m.hasFile && fi.ModTime().Equal(m.lastModTime) && fi.Size() == m.lastSize {
		cfg := m.cfg
		m.mu.Unlock()
		return cfg
	}
	raw, err := os.ReadFile(m.path)
	if err != nil {
		cfg := m.failClosedLocked()
		m.mu.Unlock()
		return cfg
	}
	parsed, err := ParseConfigBytes(raw)
	if err != nil {
		// Corrupted JSON: never silently open the router to the LAN.
		cfg := m.failClosedLocked()
		m.mu.Unlock()
		return cfg
	}
	m.hasFile = true
	m.missingReported = false
	m.lastModTime = fi.ModTime()
	m.lastSize = fi.Size()
	m.cfg = parsed
	m.mu.Unlock()
	return parsed
}

func (m *Manager) writeConfigLocked(cfg Config) error {
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	if err := sysx.Replace(m.path, out, 0o600, true); err != nil {
		return err
	}
	parsed, err := ParseConfigBytes(out)
	if err != nil {
		return err
	}
	if fi, statErr := os.Stat(m.path); statErr == nil {
		m.lastModTime = fi.ModTime()
		m.lastSize = fi.Size()
	}
	m.hasFile = true
	m.lastChecked = time.Now()
	m.cfg = parsed
	return nil
}

func (m *Manager) BumpSessionVersion() error {
	if m == nil || m.path == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, err := os.ReadFile(m.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	if !cfg.Enabled {
		return nil
	}
	cfg.SessionVersion++
	return m.writeConfigLocked(cfg)
}

func (m *Manager) ChangePassword(currentPassword, newPassword string) error {
	if m == nil {
		return ErrUnavailable
	}
	// Phase 1: snapshot auth configuration under lock, then immediately release
	// m.mu before running expensive PBKDF2 derivations.
	m.mu.Lock()
	authPath := m.path
	if authPath == "" {
		m.mu.Unlock()
		return ErrUnavailable
	}
	raw, err := os.ReadFile(authPath)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	parsedCur, err := ParseConfigBytes(raw)
	if err != nil || !parsedCur.enabled {
		m.mu.Unlock()
		return ErrDisabled
	}
	expectedVersion := parsedCur.sessionVersion
	iters := parsedCur.iterations
	snapSalt := append([]byte(nil), parsedCur.salt...)
	snapHash := append([]byte(nil), parsedCur.hash...)
	m.mu.Unlock()

	// Phase 2: perform PBKDF2 verification, validation, and new hash derivation
	// completely outside m.mu so concurrent requests are never stalled.
	if !m.VerifyPassword(parsedCur, currentPassword) {
		return ErrWrongPassword
	}
	if strings.TrimSpace(newPassword) == "" {
		return ErrEmptyPassword
	}
	if len(newPassword) < 8 {
		return ErrPasswordTooShort
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	if iters < 10_000 {
		iters = DefaultIterations
	}
	hash, err := pbkdf2.Key(sha256.New, newPassword, salt, iters, 32)
	if err != nil {
		return err
	}

	// Phase 3: re-acquire m.mu, re-verify enabled state and optimistic version
	// before atomically persisting the new credentials.
	m.mu.Lock()
	defer m.mu.Unlock()
	latestRaw, err := os.ReadFile(authPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrDisabled
		}
		return err
	}
	latestParsed, err := ParseConfigBytes(latestRaw)
	if err != nil || !latestParsed.enabled {
		return ErrDisabled
	}
	if latestParsed.sessionVersion != expectedVersion ||
		subtle.ConstantTimeCompare(latestParsed.hash, snapHash) != 1 ||
		subtle.ConstantTimeCompare(latestParsed.salt, snapSalt) != 1 {
		return ErrConflict
	}
	var cfg Config
	if err := json.Unmarshal(latestRaw, &cfg); err != nil {
		return err
	}
	cfg.PasswordAlgo = "pbkdf2-sha256"
	cfg.Iterations = iters
	cfg.SaltHex = hex.EncodeToString(salt)
	cfg.HashHex = hex.EncodeToString(hash)
	cfg.SessionVersion++
	return m.writeConfigLocked(cfg)
}

func (m *Manager) VerifyPassword(cfg *ParsedConfig, password string) bool {
	if cfg == nil || !cfg.enabled || cfg.failClosed || len(cfg.hash) == 0 || password == "" {
		return false
	}
	derived, err := pbkdf2.Key(sha256.New, password, cfg.salt, cfg.iterations, len(cfg.hash))
	if err != nil || len(derived) != len(cfg.hash) {
		return false
	}
	return subtle.ConstantTimeCompare(derived, cfg.hash) == 1
}

func BuildConfig(password string, whitelist []WhitelistEntry) (Config, error) {
	if strings.TrimSpace(password) == "" {
		return Config{}, errors.New("password cannot be empty")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return Config{}, err
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return Config{}, err
	}
	proxySecret := make([]byte, 32)
	if _, err := rand.Read(proxySecret); err != nil {
		return Config{}, err
	}
	hash, err := pbkdf2.Key(sha256.New, password, salt, DefaultIterations, 32)
	if err != nil {
		return Config{}, err
	}
	cleanWL := make([]WhitelistEntry, 0, len(whitelist))
	seen := make(map[string]bool)
	for _, e := range whitelist {
		m := NormalizeMAC(e.MAC)
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		cleanWL = append(cleanWL, WhitelistEntry{MAC: m, Label: strings.TrimSpace(e.Label)})
	}
	return Config{
		Enabled:          true,
		PasswordAlgo:     "pbkdf2-sha256",
		Iterations:       DefaultIterations,
		SaltHex:          hex.EncodeToString(salt),
		HashHex:          hex.EncodeToString(hash),
		SessionSecretHex: hex.EncodeToString(secret),
		SessionVersion:   1,
		ProxySecretHex:   hex.EncodeToString(proxySecret),
		WhitelistMACs:    cleanWL,
	}, nil
}

// RunInitCLI reads the password from stdin and atomically writes auth.json (0600).
func RunInitCLI(outPath string, whitelistSpec string) error {
	return RunInitFromReader(os.Stdin, outPath, whitelistSpec)
}

// RunInitFromReader reads the password from r and atomically writes auth.json (0600).
func RunInitFromReader(r io.Reader, outPath string, whitelistSpec string) error {
	rawPass, err := io.ReadAll(io.LimitReader(r, 4096))
	if err != nil {
		return err
	}
	password := strings.TrimRight(string(rawPass), "\r\n")
	var entries []WhitelistEntry
	for _, item := range strings.Split(whitelistSpec, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		mac, label, _ := strings.Cut(item, "=")
		if m := NormalizeMAC(mac); m != "" {
			entries = append(entries, WhitelistEntry{MAC: m, Label: strings.TrimSpace(label)})
		}
	}
	cfg, err := BuildConfig(password, entries)
	if err != nil {
		return err
	}
	if prevRaw, readErr := os.ReadFile(outPath); readErr == nil {
		var prev Config
		if json.Unmarshal(prevRaw, &prev) == nil && prev.SessionVersion >= 0 {
			cfg.SessionVersion = prev.SessionVersion + 1
		}
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	return sysx.Replace(outPath, data, 0o600, true)
}
