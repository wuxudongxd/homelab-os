package ops

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"homelab-agent/internal/httpx"
)

func TestFnOSSnapshotResources(t *testing.T) {
	res := FnOSSnapshotResources("/opt/homelab/data", "/vol1/docker/caddy/Caddyfile", "/vol1/docker/mihomo/config.yaml")
	if len(res) != 3 {
		t.Fatalf("expected 3 snapshot resources, got %d", len(res))
	}
	for _, r := range res {
		if r.ID == "network" || r.ID == "dhcp" || r.ID == "firewall" {
			t.Fatalf("OpenWrt resource %q must not appear in fnOS resources", r.ID)
		}
	}
}

func TestBuildDataDirBackupArchiveExcludesSecrets(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"site.json":             `{"platform":"fnos-linux"}`,
		"aliases.json":          `{"02:00:00:00:00:01":"HostA"}`,
		"control-devices.json":  `{}`,
		"floorplan-layout.json": `{"rooms":[]}`,
		"agent.env":             `HOMELAB_SECRET=super-secret-value`,
		"auth.json":             `{"hash":"secret-hash"}`,
		"notify.json":           `{"webhook":"https://example.invalid/hook"}`,
		"private.key":           `PRIVATE KEY`,
		"sub/nested.json":       `{"ok":true}`,
	}
	for rel, body := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := BuildDataDirBackupArchive(&buf, dir, 32<<20); err != nil {
		t.Fatalf("BuildDataDirBackupArchive error: %v", err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("gzip reader error: %v", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	got := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar next error: %v", err)
		}
		got[hdr.Name] = true
	}
	for _, want := range []string{"site.json", "aliases.json", "control-devices.json", "floorplan-layout.json"} {
		if !got[want] {
			t.Fatalf("expected %q in archive, got %v", want, got)
		}
	}
	for _, forbidden := range []string{"agent.env", "auth.json", "notify.json", "private.key", "sub/nested.json"} {
		if got[forbidden] {
			t.Fatalf("secret or non-allowlisted file %q must be excluded from backup archive", forbidden)
		}
	}

	// Verify RedactConfig strips Caddy secret header directives & inline localStorage token injections.
	caddyRaw := []byte("\t\theader_up Cookie \"auth=SECRET-COOKIE\"\n\t\theader_up Authorization \"Bearer SECRET-BEARER\"\n\t\theader_up X-HL-Proxy \"SECRET-PROXY\"\n\t\trespond @r `localStorage.setItem('token','SECRET-JS-TOKEN')` 200\n")
	redacted := string(RedactConfig(caddyRaw))
	for _, leak := range []string{"SECRET-COOKIE", "SECRET-BEARER", "SECRET-PROXY", "SECRET-JS-TOKEN"} {
		if bytes.Contains([]byte(redacted), []byte(leak)) {
			t.Fatalf("RedactConfig leaked %q in %q", leak, redacted)
		}
	}
}

func TestReadFnOSSambaShares(t *testing.T) {
	dir := t.TempDir()
	smbConf := filepath.Join(dir, "smb.conf")
	usersDir := filepath.Join(dir, "users")
	if err := os.MkdirAll(usersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(smbConf, []byte(`
[global]
  workgroup = WORKGROUP

[homes]
  browseable = no

[PublicMedia]
  path = /vol2/media
  read only = yes
  guest ok = yes
  browseable = yes
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(usersDir, "1000.share.conf"), []byte(`
[Archive]
  path = /vol1/1000/archive
  valid users = alice
  writable = yes
  guest ok = no
  browseable = no
`), 0o644); err != nil {
		t.Fatal(err)
	}
	shares := ReadFnOSSambaShares(smbConf, filepath.Join(usersDir, "*.share.conf"))
	if len(shares) != 2 {
		t.Fatalf("expected 2 shares, got %+v", shares)
	}
	if shares[0].Name != "Archive" || shares[0].Path != "/vol1/1000/archive" || shares[0].ReadOnly || shares[0].Browseable || shares[0].Users != "alice" {
		t.Fatalf("unexpected Archive share: %+v", shares[0])
	}
	if shares[1].Name != "PublicMedia" || shares[1].Path != "/vol2/media" || !shares[1].ReadOnly || !shares[1].GuestOk || !shares[1].Browseable {
		t.Fatalf("unexpected PublicMedia share: %+v", shares[1])
	}
}

func TestReadDebianCrontabFiles(t *testing.T) {
	dir := t.TempDir()
	rootTab := filepath.Join(dir, "root")
	cronDir := filepath.Join(dir, "cron.d")
	if err := os.MkdirAll(cronDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rootTab, []byte("# root tab\n*/5 * * * * /usr/local/bin/check.sh # health\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cronDir, "trim"), []byte("PATH=/usr/sbin:/usr/bin\n0 3 * * 0 root /sbin/fstrim -av\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Debian cron(8) ignores dot-containing backup files in /etc/cron.d.
	if err := os.WriteFile(filepath.Join(cronDir, "job.backup-20260101"), []byte("0 4 * * * root /usr/local/bin/stale.sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	raw := string(ReadDebianCrontabFiles(rootTab, cronDir))
	if !bytes.Contains([]byte(raw), []byte("*/5 * * * * /usr/local/bin/check.sh # health")) {
		t.Fatalf("missing root crontab line in %q", raw)
	}
	if !bytes.Contains([]byte(raw), []byte("0 3 * * 0 /sbin/fstrim -av # cron.d/trim (root)")) {
		t.Fatalf("missing normalized cron.d line in %q", raw)
	}
	if bytes.Contains([]byte(raw), []byte("stale.sh")) {
		t.Fatalf("dot-containing backup file in /etc/cron.d must be ignored, got %q", raw)
	}
}

func TestRecoveryFnOSBehavior(t *testing.T) {
	hooks := ConfigHooks{IsFNOS: func() bool { return true }}
	mux := http.NewServeMux()
	RegisterRecoveryRoutes(mux, func() ConfigHooks { return hooks })

	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/api/v1/recovery", nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/recovery status = %d, want 200", getRec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(getRec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["pending"] != false || payload["supported"] != false {
		t.Fatalf("unexpected fnOS recovery GET body: %+v", payload)
	}

	postRec := httptest.NewRecorder()
	mux.ServeHTTP(postRec, httptest.NewRequest(http.MethodPost, "/api/v1/recovery", nil))
	if postRec.Code != http.StatusNotImplemented {
		t.Fatalf("POST /api/v1/recovery status = %d, want 501", postRec.Code)
	}
	if !bytes.Contains(postRec.Body.Bytes(), []byte(httpx.CodeUnsupportedPlatform)) {
		t.Fatalf("expected unsupported_platform error code, got %s", postRec.Body.String())
	}
}

func TestHandleConntrackEmitsScope(t *testing.T) {
	slot := make(chan struct{}, 1)
	rec := httptest.NewRecorder()
	HandleConntrack(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tools/conntrack", nil), ConntrackDeps{
		Slot:  slot,
		Scope: "host",
		Scan: func(context.Context, bool) (*ConntrackSnapshot, error) {
			return &ConntrackSnapshot{}, nil
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["scope"] != "host" {
		t.Fatalf("expected scope=host, got %+v", body)
	}
}
