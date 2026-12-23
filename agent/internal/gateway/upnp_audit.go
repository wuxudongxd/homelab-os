package gateway

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/miwifi"
	"homelab-agent/internal/sysx"
)

// UPnP audit reads miniupnpd's own lease file. Revoking a mapping follows the
// vendor console: drop the lease line, then let miniupnpd rebuild its rules.
const upnpMaxLeases = 256

type UPnPLease struct {
	Proto   string `json:"proto"`
	ExtPort int    `json:"extPort"`
	IntAddr string `json:"intAddr"`
	IntPort int    `json:"intPort"`
	Expires int64  `json:"expires,omitempty"` // unix seconds, 0 never
	Desc    string `json:"desc,omitempty"`
	Name    string `json:"name,omitempty"`
	MAC     string `json:"mac,omitempty"`
}

type UPnPStatus struct {
	Known   bool        `json:"known"`
	Enabled bool        `json:"enabled"`
	Leases  []UPnPLease `json:"leases"`
}

type UPnPDeps struct {
	UCI     func(key string) string
	Read    func(path string) ([]byte, error)
	Write   func(path string, data []byte) error
	Restart func(ctx context.Context) error
	// Check metadata as well as the bytes, including same-size updates.
	Version      func(path string) (string, error)
	AuditOutcome func(ctx context.Context, suffix, level string)
}

var UPnPMu sync.Mutex

func ReadRuntimeLeases(path string) ([]byte, error) {
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil || !(IsSubpath("/tmp", parent) || IsSubpath("/var/run", parent) || IsSubpath("/run", parent)) {
		return nil, errors.New("租约文件位置异常")
	}
	return ReadFixedFile(filepath.Join(parent, filepath.Base(path)), 1<<20)
}

func SystemUPnP(auditOutcome func(ctx context.Context, suffix, level string)) UPnPDeps {
	return UPnPDeps{
		UCI: func(key string) string {
			out, err := CmdOutputTimeout(2*time.Second, "uci", "-q", "get", key)
			if err != nil {
				return ""
			}
			return strings.TrimSpace(string(out))
		},
		Read:  ReadRuntimeLeases,
		Write: func(path string, data []byte) error { return sysx.Replace(path, data, 0644, false) },
		Restart: func(ctx context.Context) error {
			return sysx.Command(ctx, "/etc/init.d/miniupnpd", "restart").Run()
		},
		Version: func(path string) (string, error) {
			fi, err := os.Stat(path)
			if err != nil {
				return "", err
			}
			return strconv.FormatInt(fi.ModTime().UnixNano(), 10) + ":" + strconv.FormatInt(fi.Size(), 10), nil
		},
		AuditOutcome: auditOutcome,
	}
}

func parseUPnPLeases(data []byte) []UPnPLease {
	out := []UPnPLease{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.SplitN(strings.TrimSpace(line), ":", 6)
		if len(f) < 5 || len(out) >= upnpMaxLeases {
			continue
		}
		proto := strings.ToUpper(f[0])
		ext, e1 := strconv.Atoi(f[1])
		in, e2 := strconv.Atoi(f[3])
		ip := net.ParseIP(f[2]).To4()
		if (proto != "TCP" && proto != "UDP") || e1 != nil || e2 != nil || ip == nil || ext < 1 || ext > 65535 || in < 1 || in > 65535 {
			continue
		}
		l := UPnPLease{Proto: proto, ExtPort: ext, IntAddr: ip.String(), IntPort: in}
		expires, err := strconv.ParseInt(f[4], 10, 64)
		if err != nil || expires < 0 {
			continue
		}
		l.Expires = expires
		if len(f) == 6 {
			l.Desc = strings.TrimSpace(f[5])
			if len(l.Desc) > 80 {
				l.Desc = l.Desc[:80]
			}
		}
		out = append(out, l)
	}
	return out
}

// The lease file is named by UCI. Only volatile runtime locations are accepted.
func (d UPnPDeps) leaseFile() (string, error) {
	path := d.UCI("upnpd.config.upnp_lease_file")
	if path == "" {
		path = "/var/run/miniupnpd.leases"
	}
	if strings.Contains(path, "..") || !(strings.HasPrefix(path, "/var/run/") || strings.HasPrefix(path, "/tmp/")) {
		return "", errors.New("租约文件位置异常")
	}
	return path, nil
}

func (d UPnPDeps) Status() UPnPStatus {
	st := UPnPStatus{Enabled: d.UCI("upnpd.config.enabled") == "1", Leases: []UPnPLease{}}
	if path, err := d.leaseFile(); err == nil {
		if data, err := d.Read(path); err == nil && len(data) < 1<<20 {
			st.Leases = parseUPnPLeases(data)
			st.Known = true
			lines := 0
			for _, line := range strings.Split(string(data), "\n") {
				if strings.TrimSpace(line) != "" {
					lines++
				}
			}
			if lines != len(st.Leases) {
				st.Known = false
			}
		} else if !st.Enabled && errors.Is(err, os.ErrNotExist) {
			// A disabled daemon never creates its tmpfs lease file: that is a known empty list.
			st.Known = true
		}
	}
	return st
}

func upnpHasLease(data []byte, prefix string) bool {
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(line)), prefix) {
			return true
		}
	}
	return false
}

func (d UPnPDeps) audit(ctx context.Context, suffix, level string) {
	if d.AuditOutcome != nil {
		d.AuditOutcome(ctx, suffix, level)
	}
}

// Revoke either removes the mapping and proves it, or says exactly how far it
// got. Anything short of a clean refusal is also noted for the audit trail.
func (d UPnPDeps) Revoke(ctx context.Context, proto string, extPort int) error {
	proto = strings.ToUpper(proto)
	if (proto != "TCP" && proto != "UDP") || extPort < 1 || extPort > 65535 {
		return errors.New("无效参数")
	}
	path, err := d.leaseFile()
	if err != nil {
		return err
	}
	version := func() (string, error) {
		if d.Version == nil {
			return "", nil
		}
		return d.Version(path)
	}
	seen, err := version()
	if err != nil {
		return errors.New("租约不可读")
	}
	data, err := d.Read(path)
	if err != nil || len(data) >= 1<<20 {
		return errors.New("租约不可读")
	}
	prefix := proto + ":" + strconv.Itoa(extPort) + ":"
	var kept []string
	found := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(line)), prefix) {
			found = true
			continue
		}
		if strings.TrimSpace(line) != "" {
			kept = append(kept, line)
		}
	}
	if !found {
		return errors.New("映射已不存在")
	}
	body := strings.Join(kept, "\n")
	if body != "" {
		body += "\n"
	}
	// miniupnpd appends to this file whenever a device asks for a port.
	current, readErr := d.Read(path)
	if now, err := version(); err != nil || now != seen || readErr != nil || !bytes.Equal(current, data) {
		return errors.New("租约刚被更新，未改动，请重试")
	}
	if err = d.Write(path, []byte(body)); err != nil {
		return errors.New("租约写入失败，未改动")
	}
	if err = d.Restart(ctx); err != nil {
		return d.recoverFailedRestart(ctx, path, data, []byte(body))
	}
	after, err := d.Read(path)
	switch {
	case err != nil:
		d.audit(ctx, "已执行，结果未能复核", "warn")
		return errors.New("服务已重启，但无法复核映射是否消失")
	case upnpHasLease(after, prefix):
		d.audit(ctx, "部分失败：服务已重启，映射仍然存在", "warn")
		return errors.New("服务已重启，但映射仍然存在")
	}
	return nil
}

func (d UPnPDeps) recoverFailedRestart(ctx context.Context, path string, orig, body []byte) error {
	// A failing restart can still have changed the service or its leases.
	// Never replace newer data with our old snapshot.
	current, readErr := d.Read(path)
	var err error
	switch {
	case readErr != nil || !bytes.Equal(current, body) && !bytes.Equal(current, orig):
		d.audit(ctx, "部分失败，服务重启失败，租约已变更或不可读，未覆盖", "critical")
		return errors.New("服务重启失败，无法安全还原租约，请检查 miniupnpd")
	case !bytes.Equal(current, orig):
		err = d.Write(path, orig)
	}
	restored, readErr := d.Read(path)
	if err != nil || readErr != nil || !bytes.Equal(restored, orig) {
		d.audit(ctx, "部分失败，租约文件还原未确认", "critical")
		return errors.New("服务重启失败，租约还原未确认，请检查 miniupnpd")
	}
	d.audit(ctx, "失败，租约文件已还原，服务状态待核对", "warn")
	return errors.New("服务重启失败，租约文件已还原，请核对服务和映射状态")
}

// BuildMiWiFiUPnPStatus projects a MiWiFi Snapshot into a UPnPStatus.
func BuildMiWiFiUPnPStatus(snap miwifi.Snapshot) UPnPStatus {
	if snap.Health.AuthState != miwifi.AuthOK {
		return UPnPStatus{Known: false, Enabled: false, Leases: []UPnPLease{}}
	}
	leases := make([]UPnPLease, 0, len(snap.UPnP.Leases))
	for _, l := range snap.UPnP.Leases {
		leases = append(leases, UPnPLease{
			Proto:   strings.ToUpper(l.Proto),
			ExtPort: l.ExtPort,
			IntAddr: l.IntAddr,
			IntPort: l.IntPort,
			Desc:    l.Desc,
		})
	}
	return UPnPStatus{
		Known:   snap.UPnP.Known,
		Enabled: snap.UPnP.Enabled,
		Leases:  leases,
	}
}

// CollectUPnPStatus reads UPnP UCI config + leases (or MiWiFi snapshot on fnOS) and enriches them from ClientMaps.
func CollectUPnPStatus(
	ctx context.Context,
	readUCI func(ctx context.Context, pkg string) ([]InventorySection, error),
	readLeases func(path string) ([]byte, error),
	clients ClientMaps,
	auditOutcome func(ctx context.Context, suffix, level string),
) UPnPStatus {
	var st UPnPStatus
	if fn, _ := activeMiWiFiSource(); fn != nil {
		snap, _ := fn()
		st = BuildMiWiFiUPnPStatus(snap)
	} else {
		secs, err := readUCI(ctx, "upnpd")
		if err != nil {
			return UPnPStatus{Leases: []UPnPLease{}}
		}
		d := SystemUPnP(auditOutcome)
		d.Read = readLeases
		d.UCI = func(k string) string {
			for _, s := range secs {
				if s.ID == "config" {
					return s.Options[strings.TrimPrefix(k, "upnpd.config.")]
				}
			}
			return ""
		}
		st = d.Status()
	}
	if clients.Mu != nil && clients.IPToMAC != nil && clients.IPToName != nil {
		clients.Mu.Lock()
		for i := range st.Leases {
			l := &st.Leases[i]
			l.MAC, l.Name = (*clients.IPToMAC)[l.IntAddr], (*clients.IPToName)[l.IntAddr]
		}
		clients.Mu.Unlock()
	}
	return st
}
