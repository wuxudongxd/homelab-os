package dockerctl

import (
	"bufio"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"homelab-agent/internal/model"
)

const (
	maxCertFilesScan   = 32
	maxCertFileBytes   = 64 << 10
	maxAutheliaLogSize = 256 << 10
	maxCronicleFiles   = 256
	maxCronicleBytes   = 512 << 10
)

// TLSCertInfo holds read-only certificate metadata parsed from Caddy's TLS store.
type TLSCertInfo struct {
	Domain    string `json:"domain"`
	Issuer    string `json:"issuer"`
	NotBefore int64  `json:"notBefore"`
	NotAfter  int64  `json:"notAfter"`
	DaysLeft  int    `json:"daysLeft"`
	Status    string `json:"status"` // "ok" | "warn" | "expired"
}

// Authelia24hSummary holds read-only 24-hour SSO authentication statistics from Authelia logs.
type Authelia24hSummary struct {
	Configured      bool   `json:"configured"`
	ContainerName   string `json:"containerName,omitempty"`
	Running         bool   `json:"running"`
	Health          string `json:"health,omitempty"`
	LoginSuccess24h int    `json:"loginSuccess24h"`
	LoginFailed24h  int    `json:"loginFailed24h"`
	Blocked24h      int    `json:"blocked24h"`
	UpdatedAt       int64  `json:"updatedAt"`
}

// SplitDNSSummary holds read-only Split DNS container status.
type SplitDNSSummary struct {
	Configured    bool   `json:"configured"`
	ContainerName string `json:"containerName,omitempty"`
	Running       bool   `json:"running"`
	Health        string `json:"health,omitempty"`
	Domain        string `json:"domain,omitempty"`
	TargetIP      string `json:"targetIp,omitempty"`
}

// CronicleFailure captures one recent non-zero job failure read from Cronicle's data directory.
type CronicleFailure struct {
	JobID       string `json:"jobId"`
	Title       string `json:"title"`
	Code        int    `json:"code"`
	Description string `json:"description,omitempty"`
	FinishedAt  int64  `json:"finishedAt"`
}

// ReadCaddyCerts scans dir for .crt/.pem TLS certificates (strictly skipping .key files and symlinks),
// capped at 32 files, and computes expiration windows relative to time.Now().
func ReadCaddyCerts(dir string, warnDays int) []TLSCertInfo {
	return ReadCaddyCertsAt(dir, warnDays, time.Now())
}

// ReadCaddyCertsAt is the deterministic clock variant of ReadCaddyCerts.
func ReadCaddyCertsAt(dir string, warnDays int, now time.Time) []TLSCertInfo {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return []TLSCertInfo{}
	}
	if warnDays <= 0 {
		warnDays = 21
	}
	baseDepth := strings.Count(filepath.Clean(dir), string(filepath.Separator))
	byDomain := make(map[string]TLSCertInfo)
	scanned := 0

	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			depth := strings.Count(filepath.Clean(path), string(filepath.Separator)) - baseDepth
			if depth > 6 {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext == ".key" || (ext != ".crt" && ext != ".pem") {
			return nil
		}
		if scanned >= maxCertFilesScan {
			return fs.SkipAll
		}
		scanned++
		if info, ok := parseLeafCertFile(path, warnDays, now); ok {
			key := strings.ToLower(info.Domain)
			if prev, exists := byDomain[key]; !exists || info.NotAfter > prev.NotAfter {
				byDomain[key] = info
			}
		}
		return nil
	})

	out := make([]TLSCertInfo, 0, len(byDomain))
	for _, c := range byDomain {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DaysLeft != out[j].DaysLeft {
			return out[i].DaysLeft < out[j].DaysLeft
		}
		return out[i].Domain < out[j].Domain
	})
	return out
}

func parseLeafCertFile(path string, warnDays int, now time.Time) (TLSCertInfo, bool) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return TLSCertInfo{}, false
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxCertFileBytes))
	if err != nil || len(raw) == 0 {
		return TLSCertInfo{}, false
	}

	var leaf *x509.Certificate
	rest := raw
	for {
		var blk *pem.Block
		blk, rest = pem.Decode(rest)
		if blk == nil {
			break
		}
		if blk.Type != "CERTIFICATE" {
			continue
		}
		cert, perr := x509.ParseCertificate(blk.Bytes)
		if perr != nil {
			continue
		}
		if !cert.IsCA {
			leaf = cert
			break
		}
		if leaf == nil {
			leaf = cert
		}
	}
	if leaf == nil {
		return TLSCertInfo{}, false
	}

	domain := strings.TrimSpace(leaf.Subject.CommonName)
	if len(leaf.DNSNames) > 0 && strings.TrimSpace(leaf.DNSNames[0]) != "" {
		domain = strings.TrimSpace(leaf.DNSNames[0])
	}
	if domain == "" {
		return TLSCertInfo{}, false
	}
	cn := strings.TrimSpace(leaf.Issuer.CommonName)
	org := ""
	if len(leaf.Issuer.Organization) > 0 {
		org = strings.TrimSpace(leaf.Issuer.Organization[0])
	}
	issuer := org
	switch {
	case org != "" && cn != "" && !strings.EqualFold(org, cn):
		issuer = org + " (" + cn + ")"
	case issuer == "":
		issuer = cn
	}
	daysLeft := int(math.Floor(leaf.NotAfter.Sub(now).Hours() / 24.0))
	status := "ok"
	if now.After(leaf.NotAfter) || daysLeft <= 0 {
		status = "expired"
		if daysLeft < 0 {
			daysLeft = 0
		}
	} else if daysLeft < warnDays {
		status = "warn"
	}
	return TLSCertInfo{
		Domain:    domain,
		Issuer:    issuer,
		NotBefore: leaf.NotBefore.Unix(),
		NotAfter:  leaf.NotAfter.Unix(),
		DaysLeft:  daysLeft,
		Status:    status,
	}, true
}

// ReadContainerHealth inspects a single container's running state and Docker healthcheck status.
func ReadContainerHealth(ctx context.Context, client *http.Client, name string) (running bool, health string, ok bool) {
	if client == nil {
		return false, "", false
	}
	name = strings.TrimSpace(strings.TrimPrefix(name, "/"))
	if !ContainerNameRE.MatchString(name) {
		return false, "", false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(qctx, http.MethodGet, "http://docker/containers/"+url.PathEscape(name)+"/json", nil)
	if err != nil {
		return false, "", false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, "", false
	}
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	_ = resp.Body.Close()
	if readErr != nil || resp.StatusCode >= 400 {
		return false, "", false
	}
	var parsed struct {
		State struct {
			Running bool   `json:"Running"`
			Status  string `json:"Status"`
			Health  *struct {
				Status string `json:"Status"`
			} `json:"Health"`
		} `json:"State"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return false, "", false
	}
	h := ""
	if parsed.State.Health != nil {
		h = strings.ToLower(strings.TrimSpace(parsed.State.Health.Status))
	}
	return parsed.State.Running, h, true
}

// ReadAuthelia24h reads the last 24h of Authelia container logs via Docker Engine Socket and
// summarizes login successes, login failures/bans, and non-HEAD access-control redirects.
func ReadAuthelia24h(ctx context.Context, client *http.Client, container string) Authelia24hSummary {
	now := time.Now().Unix()
	container = strings.TrimSpace(strings.TrimPrefix(container, "/"))
	if container == "" {
		return Authelia24hSummary{Configured: false, UpdatedAt: now}
	}
	out := Authelia24hSummary{
		Configured:    true,
		ContainerName: container,
		UpdatedAt:     now,
	}
	if client == nil || !ContainerNameRE.MatchString(container) {
		return out
	}
	running, health, ok := ReadContainerHealth(ctx, client, container)
	if ok {
		out.Running = running
		out.Health = health
	}
	if ctx == nil {
		ctx = context.Background()
	}
	lctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	since := time.Now().Add(-24 * time.Hour).Unix()
	logURL := fmt.Sprintf("http://docker/containers/%s/logs?stdout=1&stderr=1&since=%d&tail=2000", url.PathEscape(container), since)
	req, err := http.NewRequestWithContext(lctx, http.MethodGet, logURL, nil)
	if err != nil {
		return out
	}
	resp, err := client.Do(req)
	if err != nil {
		return out
	}
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAutheliaLogSize))
	_ = resp.Body.Close()
	if readErr != nil || resp.StatusCode >= 400 {
		return out
	}
	succ, fail, blocked := ParseAutheliaLogLines(StripMuxHeaders(raw))
	out.LoginSuccess24h = succ
	out.LoginFailed24h = fail
	out.Blocked24h = blocked
	return out
}

// ParseAutheliaLogLines classifies Authelia log lines (logfmt or JSON), skipping HEAD health probes.
func ParseAutheliaLogLines(lines []string) (success, failed, blocked int) {
	for _, line := range lines {
		low := strings.ToLower(strings.TrimSpace(line))
		if low == "" {
			continue
		}
		if strings.Contains(low, "method=head") ||
			strings.Contains(low, `"method":"head"`) ||
			strings.Contains(low, "method head") ||
			strings.Contains(low, "/api/health") {
			continue
		}
		switch {
		case strings.Contains(low, "unsuccessful 1fa"),
			strings.Contains(low, "unsuccessful 2fa"),
			strings.Contains(low, "authentication failed"),
			strings.Contains(low, "incorrect password"),
			strings.Contains(low, "user is banned"),
			strings.Contains(low, "banned until"),
			strings.Contains(low, "maximum number of failed"):
			failed++
		case strings.Contains(low, "successful 1fa authentication"),
			strings.Contains(low, "successful 2fa authentication"),
			strings.Contains(low, "successfully authenticated"),
			strings.Contains(low, "authentication successful"),
			strings.Contains(low, "login successful"):
			success++
		case strings.Contains(low, "is not authorized"),
			strings.Contains(low, "access to ") && strings.Contains(low, "not authorized"),
			strings.Contains(low, "no session cookie"),
			strings.Contains(low, "returning 401"),
			strings.Contains(low, "returning 403"),
			strings.Contains(low, "redirecting to "):
			blocked++
		}
	}
	return success, failed, blocked
}

// ReadCronicleFailures scans Cronicle's data directory read-only for completed jobs in the last 24h
// that exited with a non-zero code. Missing or unreadable directories return an empty slice cleanly.
func ReadCronicleFailures(dir string, now time.Time) []CronicleFailure {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return []CronicleFailure{}
	}
	cutoff := now.Add(-24 * time.Hour).Unix()
	modCutoff := now.Add(-48 * time.Hour)
	baseDepth := strings.Count(filepath.Clean(dir), string(filepath.Separator))

	var out []CronicleFailure
	seen := make(map[string]bool)
	scanned := 0

	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if strings.Count(filepath.Clean(path), string(filepath.Separator))-baseDepth > 5 {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".json" && ext != ".jsonl" {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil || info.ModTime().Before(modCutoff) {
			return nil
		}
		if scanned >= maxCronicleFiles {
			return fs.SkipAll
		}
		scanned++
		parseCronicleFile(path, cutoff, seen, &out)
		return nil
	})

	sort.Slice(out, func(i, j int) bool {
		if out[i].FinishedAt != out[j].FinishedAt {
			return out[i].FinishedAt > out[j].FinishedAt
		}
		return out[i].JobID < out[j].JobID
	})
	if len(out) > 20 {
		out = out[:20]
	}
	if out == nil {
		return []CronicleFailure{}
	}
	return out
}

type cronicleRawJob struct {
	ID          string  `json:"id"`
	EventTitle  string  `json:"event_title"`
	Title       string  `json:"title"`
	Code        any     `json:"code"`
	Description string  `json:"description"`
	TimeEnd     float64 `json:"time_end"`
	Completed   float64 `json:"completed"`
}

func parseCronicleCode(v any) (int, bool) {
	switch t := v.(type) {
	case float64:
		return int(t), true
	case int:
		return t, true
	case string:
		if strings.TrimSpace(t) == "" || strings.TrimSpace(t) == "0" {
			return 0, true
		}
		return 1, true
	default:
		return 0, false
	}
}

func appendCronicleIfFailed(job cronicleRawJob, cutoff int64, seen map[string]bool, out *[]CronicleFailure) {
	code, ok := parseCronicleCode(job.Code)
	if !ok || code == 0 {
		return
	}
	ts := int64(job.TimeEnd)
	if ts <= 0 {
		ts = int64(job.Completed)
	}
	if ts < cutoff {
		return
	}
	id := strings.TrimSpace(job.ID)
	if id == "" {
		id = fmt.Sprintf("job-%d-%d", ts, code)
	}
	if seen[id] {
		return
	}
	seen[id] = true
	title := strings.TrimSpace(job.EventTitle)
	if title == "" {
		title = strings.TrimSpace(job.Title)
	}
	if title == "" {
		title = id
	}
	desc := strings.TrimSpace(job.Description)
	if len([]rune(desc)) > 120 {
		desc = string([]rune(desc)[:120])
	}
	*out = append(*out, CronicleFailure{
		JobID:       id,
		Title:       title,
		Code:        code,
		Description: desc,
		FinishedAt:  ts,
	})
}

func parseCronicleFile(path string, cutoff int64, seen map[string]bool, out *[]CronicleFailure) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxCronicleBytes))
	if err != nil || len(raw) == 0 {
		return
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return
	}
	// Try single JSON object or list wrapper first.
	var single cronicleRawJob
	if err := json.Unmarshal(trimmed, &single); err == nil && (single.ID != "" || single.Code != nil) {
		appendCronicleIfFailed(single, cutoff, seen, out)
		return
	}
	var wrapper struct {
		Rows []cronicleRawJob `json:"rows"`
		Jobs []cronicleRawJob `json:"jobs"`
	}
	if err := json.Unmarshal(trimmed, &wrapper); err == nil && (len(wrapper.Rows) > 0 || len(wrapper.Jobs) > 0) {
		for _, j := range wrapper.Rows {
			appendCronicleIfFailed(j, cutoff, seen, out)
		}
		for _, j := range wrapper.Jobs {
			appendCronicleIfFailed(j, cutoff, seen, out)
		}
		return
	}
	// Fallback: JSONL line-by-line (Cronicle list/event logs).
	sc := bufio.NewScanner(bytes.NewReader(trimmed))
	sc.Buffer(make([]byte, 0, 16<<10), 128<<10)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var j cronicleRawJob
		if err := json.Unmarshal(line, &j); err == nil {
			appendCronicleIfFailed(j, cutoff, seen, out)
		}
	}
}

func isRecentlyStartedUptime(uptime string) bool {
	low := strings.ToLower(strings.TrimSpace(uptime))
	if !strings.HasPrefix(low, "up ") {
		return false
	}
	return strings.Contains(low, "second") ||
		strings.Contains(low, "minute") ||
		strings.Contains(low, "hour")
}

// ReadRecentContainerRestarts inspects up to 8 running containers started within the last 24h
// and returns a map of containerName -> RestartCount for containers with RestartCount > 0.
func ReadRecentContainerRestarts(ctx context.Context, client *http.Client, list []model.DockerTelemetry) map[string]int {
	if client == nil || len(list) == 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	out := make(map[string]int)
	inspected := 0
	for _, c := range list {
		if inspected >= 8 || ctx.Err() != nil {
			break
		}
		if c.Status != "running" || !isRecentlyStartedUptime(c.Uptime) || !ContainerNameRE.MatchString(c.Name) {
			continue
		}
		inspected++
		qctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		req, err := http.NewRequestWithContext(qctx, http.MethodGet, "http://docker/containers/"+url.PathEscape(c.Name)+"/json", nil)
		if err != nil {
			cancel()
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil || resp.StatusCode >= 400 {
			continue
		}
		var parsed struct {
			RestartCount int `json:"RestartCount"`
		}
		if err := json.Unmarshal(raw, &parsed); err == nil && parsed.RestartCount > 0 {
			out[c.Name] = parsed.RestartCount
		}
	}
	return out
}

