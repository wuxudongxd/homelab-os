package dockerctl

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/binary"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeSelfSignedCert(t *testing.T, path, cn string, dnsNames []string, notBefore, notAfter time.Time) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: cn, Organization: []string{"Test CA"}},
		Issuer:       pkix.Name{CommonName: "Test Let's Encrypt"},
		DNSNames:     dnsNames,
		NotBefore:    notBefore,
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadCaddyCertsSkipsKeysAndComputesStatus(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

	writeSelfSignedCert(t, filepath.Join(dir, "acme", "ok.crt"), "*.lab.example.com", []string{"*.lab.example.com"},
		now.Add(-10*24*time.Hour), now.Add(60*24*time.Hour))
	writeSelfSignedCert(t, filepath.Join(dir, "acme", "warn.pem"), "app.example.com", []string{"app.example.com"},
		now.Add(-80*24*time.Hour), now.Add(10*24*time.Hour))
	writeSelfSignedCert(t, filepath.Join(dir, "acme", "old.crt"), "expired.example.com", []string{"expired.example.com"},
		now.Add(-100*24*time.Hour), now.Add(-2*24*time.Hour))
	// Private key must strictly be skipped.
	_ = os.WriteFile(filepath.Join(dir, "acme", "ok.key"), []byte("-----BEGIN PRIVATE KEY-----\nSECRET\n-----END PRIVATE KEY-----\n"), 0o600)

	certs := ReadCaddyCertsAt(dir, 21, now)
	if len(certs) != 3 {
		t.Fatalf("expected 3 certs, got %+v", certs)
	}
	if certs[0].Domain != "expired.example.com" || certs[0].Status != "expired" || certs[0].DaysLeft != 0 {
		t.Fatalf("unexpected expired cert: %+v", certs[0])
	}
	if certs[1].Domain != "app.example.com" || certs[1].Status != "warn" || certs[1].DaysLeft != 10 {
		t.Fatalf("unexpected warn cert: %+v", certs[1])
	}
	if certs[2].Domain != "*.lab.example.com" || certs[2].Status != "ok" || certs[2].DaysLeft != 60 {
		t.Fatalf("unexpected ok cert: %+v", certs[2])
	}

	marked := MarkOrphanedCaddyCerts(certs, []string{"dash.lab.example.com", "app.example.com"})
	if !marked[0].Orphaned || marked[1].Orphaned || marked[2].Orphaned {
		t.Fatalf("expected only expired.example.com orphaned, got %+v", marked)
	}
}

type secRoundTripFunc func(*http.Request) (*http.Response, error)

func (f secRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func muxDockerFrames(lines ...string) []byte {
	var buf bytes.Buffer
	for _, l := range lines {
		b := []byte(l + "\n")
		var hdr [8]byte
		hdr[0] = 1
		binary.BigEndian.PutUint32(hdr[4:8], uint32(len(b)))
		buf.Write(hdr[:])
		buf.Write(b)
	}
	return buf.Bytes()
}

func TestReadAuthelia24hAndContainerHealth(t *testing.T) {
	client := &http.Client{
		Transport: secRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch {
			case r.URL.Path == "/containers/authelia/json":
				return &http.Response{
					StatusCode: 200,
					Body:       io.NopCloser(strings.NewReader(`{"State":{"Running":true,"Status":"running","Health":{"Status":"healthy"}}}`)),
				}, nil
			case r.URL.Path == "/containers/authelia/logs":
				frames := muxDockerFrames(
					`time="2026-06-01T01:00:00Z" level=info msg="Successful 1FA authentication attempt made by user 'alice'"`,
					`time="2026-06-01T01:05:00Z" level=error msg="Unsuccessful 1FA authentication attempt by user 'bob'"`,
					`time="2026-06-01T01:05:30Z" level=info msg="Access to 'https://denied.example.com/' is forbidden to user '<anonymous>'" method=GET`,
					`time="2026-06-01T01:06:00Z" level=info msg="Access to https://app.example.com/ is not authorized to user <anonymous>, responding with status code 302" method=GET`,
					`time="2026-06-01T01:07:00Z" level=info msg="Access to https://app.example.com/ is not authorized to user <anonymous>" method=HEAD`,
					`{"level":"info","msg":"Access to /api/health is not authorized","method":"HEAD"}`,
				)
				return &http.Response{
					StatusCode: 200,
					Body:       io.NopCloser(bytes.NewReader(frames)),
				}, nil
			default:
				return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			}
		}),
	}

	got := ReadAuthelia24h(context.Background(), client, "authelia")
	if !got.Configured || !got.Running || got.Health != "healthy" || got.Source != "logs" {
		t.Fatalf("unexpected authelia health: %+v", got)
	}
	if got.LoginSuccess24h != 1 || got.LoginFailed24h != 1 || got.Blocked24h != 1 || got.UnauthRedirects24h != 1 {
		t.Fatalf("expected 1/1/1/1 (excluding HEAD probes), got %+v", got)
	}

	// Verify SQLite read-only integration overrides log-only 0 logins and includes active bans + lastLoginAt.
	dbPath := filepath.Join(t.TempDir(), "authelia.sqlite3")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	recentT := now.Add(-2 * time.Hour).Format("2006-01-02 15:04:05+00:00")
	oldT := now.Add(-72 * time.Hour).Format("2006-01-02 15:04:05+00:00")
	futureExp := now.Add(2 * time.Hour).Format("2006-01-02 15:04:05+00:00")
	_, err = db.Exec(`
		CREATE TABLE authentication_logs (id INTEGER PRIMARY KEY, time TEXT, successful INTEGER, banned INTEGER);
		CREATE TABLE banned_user (id INTEGER PRIMARY KEY, revoked INTEGER, expires TEXT);
		CREATE TABLE banned_ip (id INTEGER PRIMARY KEY, revoked INTEGER, expires TEXT);
	`)
	if err == nil {
		_, err = db.Exec(`INSERT INTO authentication_logs(time, successful, banned) VALUES (?, 1, 0), (?, 1, 0), (?, 0, 0), (?, 1, 0)`, recentT, recentT, recentT, oldT)
	}
	if err == nil {
		_, err = db.Exec(`INSERT INTO banned_user(revoked, expires) VALUES (0, ?), (1, ?)`, futureExp, futureExp)
	}
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}
	gotDB := ReadAuthelia24hWithDB(context.Background(), client, "authelia", dbPath)
	if gotDB.Source != "sqlite+logs" || gotDB.LoginSuccess24h != 2 || gotDB.LoginFailed24h != 1 || gotDB.Blocked24h != 2 || gotDB.UnauthRedirects24h != 1 || gotDB.LastLoginAt <= 0 {
		t.Fatalf("unexpected sqlite+logs authelia summary: %+v", gotDB)
	}
}

func TestReadCronicleFailures(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	recentTS := now.Add(-2 * time.Hour).Unix()
	oldTS := now.Add(-30 * time.Hour).Unix()

	jsonl := strings.Join([]string{
		`{"id":"ok-1","event_title":"Hourly Sync","code":0,"time_end":` + timeStr(recentTS) + `}`,
		`{"id":"fail-1","event_title":"Nightly Backup","code":1,"description":"rsync timeout","time_end":` + timeStr(recentTS) + `}`,
		`{"id":"old-fail","event_title":"Old Job","code":2,"description":"expired","time_end":` + timeStr(oldTS) + `}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(dir, "completed.jsonl"), []byte(jsonl), 0o600); err != nil {
		t.Fatal(err)
	}
	// Also test real Cronicle data/logs/<xx>/<yy>/<zz> list_page items schema with time_start + elapsed.
	listPageDir := filepath.Join(dir, "logs", "65", "ba", "e7")
	if err := os.MkdirAll(listPageDir, 0o755); err != nil {
		t.Fatal(err)
	}
	listPage := `{"type":"list_page","items":[{"id":"job-page-1","code":500,"event":"sync_evt","time_start":` + timeStr(recentTS) + `,"elapsed":1.5},{"hostname":"main","action":"server_master","epoch":` + timeStr(recentTS) + `}]}`
	if err := os.WriteFile(filepath.Join(listPageDir, "page.json"), []byte(listPage), 0o600); err != nil {
		t.Fatal(err)
	}

	got := ReadCronicleFailures(dir, now)
	if len(got) != 2 {
		t.Fatalf("expected 2 cronicle failures (jsonl + list_page), got %+v", got)
	}
	if missing := ReadCronicleFailures("/nonexistent/cronicle", now); len(missing) != 0 {
		t.Fatalf("missing dir must return empty slice, got %+v", missing)
	}

	// Verify Corefile and Inbound Relay secret-safe parsers.
	corefile := "lab.example.com {\n\ttemplate IN A {\n\t\tanswer \"{{ .Name }} 10 IN A 100.64.0.10\"\n\t}\n}\n"
	if dom, ip, ok := ParseCorefileSplitDNS(corefile); !ok || dom != "*.lab.example.com" || ip != "100.64.0.10" {
		t.Fatalf("ParseCorefileSplitDNS = (%q, %q, %v)", dom, ip, ok)
	}
	relayCfg := []byte(`{"inbounds":[{"type":"vless","listen_port":2443,"users":[{"uuid":"SECRET-UUID-DO-NOT-LEAK"}],"tls":{"enabled":true,"reality":{"enabled":true,"private_key":"SECRET-KEY"}}}],"outbounds":[{"type":"direct","tag":"to-caddy"}]}`)
	if proto, ok := ParseInboundRelayConfig(relayCfg); !ok || proto != "VLESS-Reality :2443 → Caddy" || strings.Contains(proto, "SECRET") {
		t.Fatalf("ParseInboundRelayConfig = (%q, %v)", proto, ok)
	}
}

func timeStr(v int64) string {
	return big.NewInt(v).String()
}

func TestParseTailscaleStatusJSONPeersAndSelf(t *testing.T) {
	raw := []byte(`{
		"Version": "1.82.0-t1234",
		"BackendState": "Running",
		"Self": {
			"HostName": "nas-host",
			"Relay": "hkg",
			"TailscaleIPs": ["100.64.0.10", "fd7a:115c::10"]
		},
		"Peer": {
			"k1": {
				"HostName": "laptop-pro",
				"OS": "macOS",
				"TailscaleIPs": ["100.64.0.11"],
				"Online": true,
				"Active": true,
				"CurAddr": "198.51.100.20:41641",
				"Relay": "hkg",
				"LastSeen": "2026-06-01T01:00:00Z"
			},
			"k2": {
				"HostName": "phone-1",
				"OS": "iOS",
				"TailscaleIPs": ["100.64.0.12"],
				"Online": true,
				"Active": false,
				"CurAddr": "",
				"Relay": "sin",
				"LastSeen": "2026-06-01T00:55:00Z"
			},
			"k3": {
				"HostName": "tablet-off",
				"OS": "iPadOS",
				"TailscaleIPs": ["100.64.0.13"],
				"Online": false,
				"CurAddr": "",
				"LastSeen": "0001-01-01T00:00:00Z"
			}
		}
	}`)
	ts, ok := ParseTailscaleStatusJSON(raw)
	if !ok || !ts.Online || ts.SelfHostName != "nas-host" || ts.SelfRelay != "hkg" || ts.DirectPeers != 1 || ts.RelayPeers != 1 {
		t.Fatalf("unexpected tailscale summary: %+v", ts)
	}
	if len(ts.Peers) != 3 {
		t.Fatalf("expected 3 peers, got %+v", ts.Peers)
	}
	if ts.Peers[0].HostName != "laptop-pro" || !ts.Peers[0].Direct || !ts.Peers[0].Active || ts.Peers[0].IP != "100.64.0.11" {
		t.Fatalf("unexpected peer[0]: %+v", ts.Peers[0])
	}
	if ts.Peers[1].HostName != "phone-1" || ts.Peers[1].Direct || ts.Peers[1].Relay != "sin" {
		t.Fatalf("unexpected peer[1]: %+v", ts.Peers[1])
	}
	if ts.Peers[2].HostName != "tablet-off" || ts.Peers[2].Online || ts.Peers[2].LastSeen != "" {
		t.Fatalf("unexpected peer[2]: %+v", ts.Peers[2])
	}
}
