package dockerctl

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// AutheliaSQLiteStats holds read-only authentication counts and latest login time from Authelia's db.sqlite3.
type AutheliaSQLiteStats struct {
	Success24h  int
	Failed24h   int
	Banned24h   int
	ActiveBans  int
	LastLoginAt int64
}

func parseSQLiteTime(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func countActiveAutheliaBans(ctx context.Context, db *sql.DB, table string, now time.Time) int {
	var cols []string
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return 0
	}
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk) == nil {
			cols = append(cols, strings.ToLower(name))
		}
	}
	_ = rows.Close()
	if len(cols) == 0 {
		return 0
	}
	hasRevoked := false
	hasExpires := false
	for _, c := range cols {
		if c == "revoked" {
			hasRevoked = true
		} else if c == "expires" {
			hasExpires = true
		}
	}
	query := "SELECT COUNT(*) FROM " + table
	if !hasRevoked && !hasExpires {
		var cnt int
		if db.QueryRowContext(ctx, query).Scan(&cnt) == nil && cnt > 0 {
			return cnt
		}
		return 0
	}
	selCols := "0, ''"
	switch {
	case hasRevoked && hasExpires:
		selCols = "COALESCE(revoked, 0), COALESCE(expires, '')"
	case hasRevoked:
		selCols = "COALESCE(revoked, 0), ''"
	case hasExpires:
		selCols = "0, COALESCE(expires, '')"
	}
	bRows, err := db.QueryContext(ctx, "SELECT "+selCols+" FROM "+table)
	if err != nil {
		return 0
	}
	defer bRows.Close()
	active := 0
	for bRows.Next() {
		var revoked int
		var expStr string
		if bRows.Scan(&revoked, &expStr) != nil {
			continue
		}
		if revoked != 0 {
			continue
		}
		if expStr != "" {
			if expT, ok := parseSQLiteTime(expStr); ok && !expT.After(now) {
				continue
			}
		}
		active++
	}
	return active
}

// ReadAutheliaSQLiteStats opens Authelia's SQLite storage in strict read-only mode to read
// 24h login successes/failures, latest successful login timestamp, and active bans.
func ReadAutheliaSQLiteStats(ctx context.Context, dbPath string, now time.Time) (AutheliaSQLiteStats, bool) {
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" {
		return AutheliaSQLiteStats{}, false
	}
	if _, err := os.Stat(dbPath); err != nil {
		return AutheliaSQLiteStats{}, false
	}
	u := &url.URL{Scheme: "file", Path: dbPath}
	q := u.Query()
	q.Set("mode", "ro")
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "busy_timeout(1500)")
	u.RawQuery = q.Encode()

	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return AutheliaSQLiteStats{}, false
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	if ctx == nil {
		ctx = context.Background()
	}
	qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	var stats AutheliaSQLiteStats
	cutoff := now.Add(-24 * time.Hour)
	rows, err := db.QueryContext(qctx, `
		SELECT time, successful, banned
		FROM authentication_logs
		ORDER BY id DESC
		LIMIT 500
	`)
	if err != nil {
		return AutheliaSQLiteStats{}, false
	}
	for rows.Next() {
		var rawTime string
		var successful, banned int
		if rows.Scan(&rawTime, &successful, &banned) != nil {
			continue
		}
		ts, ok := parseSQLiteTime(rawTime)
		if !ok {
			continue
		}
		if successful != 0 && ts.Unix() > stats.LastLoginAt {
			stats.LastLoginAt = ts.Unix()
		}
		if ts.Before(cutoff) {
			continue
		}
		if successful != 0 {
			stats.Success24h++
		} else {
			stats.Failed24h++
		}
		if banned != 0 {
			stats.Banned24h++
		}
	}
	_ = rows.Close()
	stats.ActiveBans = countActiveAutheliaBans(qctx, db, "banned_user", now) +
		countActiveAutheliaBans(qctx, db, "banned_ip", now)
	return stats, true
}

var (
	reCorefileZone   = regexp.MustCompile(`^([A-Za-z0-9*._-]+)(?::\d+)?\s*\{$`)
	reCorefileAnswer = regexp.MustCompile(`(?i)\bIN\s+A\s+([0-9]+\.[0-9]+\.[0-9]+\.[0-9]+)\b`)
)

// ParseCorefileSplitDNS extracts the primary Split DNS wildcard zone and target IPv4 from a CoreDNS Corefile.
func ParseCorefileSplitDNS(raw string) (domain, targetIP string, ok bool) {
	depth := 0
	curZone := ""
	for _, lineRaw := range strings.Split(raw, "\n") {
		line := strings.TrimSpace(lineRaw)
		if idx := strings.Index(line, "#"); idx == 0 || (idx > 0 && (line[idx-1] == ' ' || line[idx-1] == '\t')) {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" {
			continue
		}
		if depth == 0 {
			if m := reCorefileZone.FindStringSubmatch(line); len(m) == 2 {
				z := strings.TrimSuffix(strings.TrimSpace(m[1]), ".")
				if z != "" && z != "." {
					curZone = z
				}
			}
		} else if curZone != "" {
			if m := reCorefileAnswer.FindStringSubmatch(line); len(m) == 2 {
				if ip := net.ParseIP(m[1]); ip != nil && ip.To4() != nil {
					dom := curZone
					if !strings.HasPrefix(dom, "*.") {
						dom = "*." + dom
					}
					return dom, ip.To4().String(), true
				}
			}
		}
		depth += strings.Count(line, "{") - strings.Count(line, "}")
		if depth <= 0 {
			depth = 0
			curZone = ""
		}
	}
	return "", "", false
}

// ReadCorefileSplitDNS reads and parses a CoreDNS Corefile from disk safely without following symlinks.
func ReadCorefileSplitDNS(path string) (domain, targetIP string, ok bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", "", false
	}
	raw, err := ReadFixedFile(path, 64<<10)
	if err != nil {
		return "", "", false
	}
	return ParseCorefileSplitDNS(string(raw))
}

// ParseInboundRelayConfig extracts ONLY non-secret protocol, listen port, and target summary
// from a sing-box JSON config (never reads or retains UUIDs, keys, short IDs, or server names).
func ParseInboundRelayConfig(raw []byte) (proto string, ok bool) {
	var parsed struct {
		Inbounds []struct {
			Type       string `json:"type"`
			ListenPort int    `json:"listen_port"`
			TLS        *struct {
				Enabled bool `json:"enabled"`
				Reality *struct {
					Enabled bool `json:"enabled"`
				} `json:"reality"`
			} `json:"tls"`
		} `json:"inbounds"`
		Outbounds []struct {
			Tag string `json:"tag"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Inbounds) == 0 {
		return "", false
	}
	inb := parsed.Inbounds[0]
	kind := strings.ToUpper(strings.TrimSpace(inb.Type))
	if kind == "" {
		return "", false
	}
	if inb.TLS != nil && inb.TLS.Reality != nil && inb.TLS.Reality.Enabled {
		kind += "-Reality"
	} else if inb.TLS != nil && inb.TLS.Enabled {
		kind += "-TLS"
	}
	label := kind
	if inb.ListenPort > 0 && inb.ListenPort <= 65535 {
		label = fmt.Sprintf("%s :%d", label, inb.ListenPort)
	}
	for _, out := range parsed.Outbounds {
		if strings.Contains(strings.ToLower(out.Tag), "caddy") {
			label += " → Caddy"
			break
		}
	}
	return label, true
}

// ReadInboundRelayProto reads a sing-box inbound relay config safely and returns a secret-free protocol summary.
func ReadInboundRelayProto(path string) (string, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", false
	}
	raw, err := ReadFixedFile(path, 64<<10)
	if err != nil {
		return "", false
	}
	return ParseInboundRelayConfig(raw)
}
