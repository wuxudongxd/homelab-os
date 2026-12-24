package ops

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SambaShareItem mirrors the JSON wire shape of /api/v1/system/samba-shares.
type SambaShareItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	Users      string `json:"users"`
	ReadOnly   bool   `json:"readOnly"`
	GuestOk    bool   `json:"guestOk"`
	Browseable bool   `json:"browseable"`
}

var sambaIgnoredSections = map[string]bool{
	"global":   true,
	"homes":    true,
	"printers": true,
	"print$":   true,
	"ipc$":     true,
}

func parseSambaBool(v string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "yes", "true", "1", "on":
		return true
	case "no", "false", "0", "off":
		return false
	default:
		return fallback
	}
}

// ParseSambaINIShares parses standard Samba INI configuration sections into read-only share items.
func ParseSambaINIShares(raw []byte, sourcePrefix string) []SambaShareItem {
	out := make([]SambaShareItem, 0)
	var cur *SambaShareItem
	flush := func() {
		if cur == nil {
			return
		}
		if strings.TrimSpace(cur.Path) != "" {
			out = append(out, *cur)
		}
		cur = nil
	}

	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 16*1024), 256*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			flush()
			name := strings.TrimSpace(line[1 : len(line)-1])
			if name == "" || sambaIgnoredSections[strings.ToLower(name)] {
				continue
			}
			id := name
			if sourcePrefix != "" {
				id = sourcePrefix + ":" + name
			}
			cur = &SambaShareItem{
				ID:         id,
				Name:       name,
				Browseable: true,
			}
			continue
		}
		if cur == nil {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.Join(strings.Fields(k), " "))
		val := strings.TrimSpace(v)
		switch key {
		case "path":
			cur.Path = val
		case "valid users":
			cur.Users = val
		case "write list":
			if cur.Users == "" {
				cur.Users = val
			}
		case "read only":
			cur.ReadOnly = parseSambaBool(val, cur.ReadOnly)
		case "writable", "writeable":
			cur.ReadOnly = !parseSambaBool(val, !cur.ReadOnly)
		case "guest ok", "public":
			cur.GuestOk = parseSambaBool(val, cur.GuestOk)
		case "browseable", "browsable":
			cur.Browseable = parseSambaBool(val, cur.Browseable)
		}
	}
	flush()
	return out
}

// ReadFnOSSambaShares reads Samba shares from /etc/samba/smb.conf and /etc/samba/users/*.share.conf
// in read-only mode (fnOS manages its own Samba configuration).
func ReadFnOSSambaShares(mainPath, usersGlob string) []SambaShareItem {
	if strings.TrimSpace(mainPath) == "" {
		mainPath = "/etc/samba/smb.conf"
	}
	if strings.TrimSpace(usersGlob) == "" {
		usersGlob = "/etc/samba/users/*.share.conf"
	}
	byName := make(map[string]SambaShareItem)
	addFrom := func(path, prefix string) {
		raw, err := os.ReadFile(path)
		if err != nil {
			return
		}
		for _, item := range ParseSambaINIShares(raw, prefix) {
			byName[strings.ToLower(item.Name)] = item
		}
	}
	addFrom(mainPath, "smb")
	if matches, err := filepath.Glob(usersGlob); err == nil {
		sort.Strings(matches)
		for _, m := range matches {
			base := strings.TrimSuffix(filepath.Base(m), ".share.conf")
			addFrom(m, "fnos-"+base)
		}
	}
	out := make([]SambaShareItem, 0, len(byName))
	for _, item := range byName {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// ReadDebianCrontabFiles reads Debian root crontab and /etc/cron.d/* files, normalizing
// 6-field /etc/cron.d lines (dropping the user column) into standard 5-field crontab text.
func ReadDebianCrontabFiles(rootTabPath, cronDir string) []byte {
	if strings.TrimSpace(rootTabPath) == "" {
		rootTabPath = "/var/spool/cron/crontabs/root"
	}
	if strings.TrimSpace(cronDir) == "" {
		cronDir = "/etc/cron.d"
	}
	var out strings.Builder
	if raw, err := os.ReadFile(rootTabPath); err == nil && len(raw) > 0 {
		out.Write(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")))
		if !strings.HasSuffix(out.String(), "\n") {
			out.WriteByte('\n')
		}
	}
	entries, err := os.ReadDir(cronDir)
	if err != nil {
		return []byte(out.String())
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		// Debian cron(8) / run-parts ignores directories, hidden files, backup files, and any filename containing '.'.
		if e.IsDir() || strings.HasPrefix(name, ".") || strings.HasSuffix(name, "~") || strings.Contains(name, ".") {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(cronDir, name))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(bytes.NewReader(raw))
		for sc.Scan() {
			if norm, ok := normalizeCronDLine(sc.Text(), name); ok {
				out.WriteString(norm)
				out.WriteByte('\n')
			}
		}
	}
	return []byte(out.String())
}

// normalizeCronDLine converts a Debian /etc/cron.d 6-field line (`m h dom mon dow user cmd`)
// into a standard 5-field crontab line (`m h dom mon dow cmd # cron.d/<name> (user)`).
func normalizeCronDLine(line, fileName string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "@") {
		return "", false
	}
	// Skip environment assignments like PATH=... or SHELL=...
	if eq := strings.IndexByte(trimmed, '='); eq > 0 && !strings.ContainsAny(trimmed[:eq], " \t") {
		return "", false
	}
	rest := trimmed
	fields := make([]string, 0, 6)
	for range 6 {
		rest = strings.TrimLeft(rest, " \t")
		idx := strings.IndexAny(rest, " \t")
		if idx <= 0 {
			return "", false
		}
		fields = append(fields, rest[:idx])
		rest = rest[idx:]
	}
	cmd := strings.TrimSpace(rest)
	if cmd == "" {
		return "", false
	}
	sched := strings.Join(fields[:5], " ")
	user := fields[5]
	if strings.Contains(cmd, " #") {
		return sched + " " + cmd, true
	}
	return sched + " " + cmd + " # cron.d/" + fileName + " (" + user + ")", true
}
