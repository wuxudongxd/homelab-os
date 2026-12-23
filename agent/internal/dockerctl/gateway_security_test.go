package dockerctl

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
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
	if !got.Configured || !got.Running || got.Health != "healthy" {
		t.Fatalf("unexpected authelia health: %+v", got)
	}
	if got.LoginSuccess24h != 1 || got.LoginFailed24h != 1 || got.Blocked24h != 1 {
		t.Fatalf("expected 1/1/1 (excluding HEAD probes), got succ=%d fail=%d blocked=%d",
			got.LoginSuccess24h, got.LoginFailed24h, got.Blocked24h)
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

	got := ReadCronicleFailures(dir, now)
	if len(got) != 1 || got[0].JobID != "fail-1" || got[0].Title != "Nightly Backup" || got[0].Code != 1 {
		t.Fatalf("unexpected cronicle failures: %+v", got)
	}
	if missing := ReadCronicleFailures("/nonexistent/cronicle", now); len(missing) != 0 {
		t.Fatalf("missing dir must return empty slice, got %+v", missing)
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
