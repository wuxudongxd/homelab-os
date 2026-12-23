package dockerctl

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"homelab-agent/internal/config"
)

func TestParseWildcardCaddyfileZeroSecretLeakage(t *testing.T) {
	src := `
(authelia) {
	forward_auth authelia:9091 {
		uri /api/authz/forward-auth
		copy_headers Remote-User Remote-Groups
	}
}

*.example.com {
	import tls_cf
	@homelab host homelab.example.com
	handle @homelab {
		route {
			request_header -X-HL-Proxy
			import authelia
			reverse_proxy 192.0.2.10:4180 {
				header_up X-HL-Proxy "{env.HOMELAB_PROXY_SECRET}"
				header_up Authorization "Bearer super-secret-token"
				header_up Cookie "session=leaked-cookie"
				flush_interval -1
			}
		}
	}
	@nas host nas.example.com files.example.com
	handle @nas {
		reverse_proxy 192.0.2.10:5666
	}
	@static host docs.example.com
	handle @static {
		root * /srv/docs
		file_server
	}
	handle {
		abort
	}
}
`
	routes, snippets := ParseCaddyfile([]byte(src))
	if !reflect.DeepEqual(snippets, []string{"authelia"}) {
		t.Fatalf("snippets = %v", snippets)
	}
	if len(routes) != 3 {
		t.Fatalf("got %d routes, want 3: %+v", len(routes), routes)
	}
	if !reflect.DeepEqual(routes[0].Hosts, []string{"homelab.example.com"}) ||
		!reflect.DeepEqual(routes[0].Upstreams, []string{"192.0.2.10:4180"}) ||
		!reflect.DeepEqual(routes[0].Imports, []string{"authelia"}) ||
		!routes[0].Streaming || routes[0].Kind != "proxy" {
		t.Fatalf("route[0] = %+v", routes[0])
	}
	if !reflect.DeepEqual(routes[1].Hosts, []string{"nas.example.com", "files.example.com"}) ||
		!reflect.DeepEqual(routes[1].Upstreams, []string{"192.0.2.10:5666"}) {
		t.Fatalf("route[1] = %+v", routes[1])
	}
	if routes[2].Kind != "static" || !reflect.DeepEqual(routes[2].Hosts, []string{"docs.example.com"}) {
		t.Fatalf("route[2] = %+v", routes[2])
	}
	raw, _ := json.Marshal(routes)
	for _, secret := range []string{"HOMELAB_PROXY_SECRET", "super-secret-token", "leaked-cookie", "X-HL-Proxy", "Authorization", "Cookie"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("secret %q leaked into CaddyRoute JSON: %s", secret, string(raw))
		}
	}
}

func TestSiteDockerProtectionLockedAndGuarded(t *testing.T) {
	rawSite := `{"dockerProtection":{"locked":["gateway-caddy","gateway-tailscale"],"guarded":["homeassistant","mihomo"]}}`
	siteLoaded := config.Default()
	if err := json.Unmarshal([]byte(rawSite), siteLoaded); err != nil {
		t.Fatal(err)
	}
	siteLoaded.Normalize()

	for _, name := range []string{"gateway-caddy", "gateway-tailscale", "caddy-tls"} {
		if got := ProtectionForSite(siteLoaded, name); got != "locked" {
			t.Fatalf("ProtectionForSite(%s) = %q, want locked", name, got)
		}
		for _, act := range []string{"stop", "restart", "remove"} {
			if code, _ := ActionGuardForSite(nil, siteLoaded, name, act, nil); code != http.StatusForbidden {
				t.Fatalf("ActionGuardForSite(%s, %s) = %d, want 403", name, act, code)
			}
		}
	}
	if got := ProtectionForSite(siteLoaded, "mihomo"); got != "guarded" {
		t.Fatalf("mihomo protection = %q, want guarded", got)
	}
	if code, _ := ActionGuardForSite(nil, siteLoaded, "mihomo", "restart", func(*http.Request, string, string) bool { return false }); code != http.StatusPreconditionRequired {
		t.Fatalf("unconfirmed guarded restart = %d, want 428", code)
	}
	if code, _ := ActionGuardForSite(nil, siteLoaded, "mihomo", "restart", func(*http.Request, string, string) bool { return true }); code != 0 {
		t.Fatalf("confirmed guarded restart = %d, want 0", code)
	}

	id64 := strings.Repeat("b", 64)
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.HasSuffix(r.URL.Path, "/containers/json") {
				body := `[{"Id":"` + id64 + `","Names":["/gateway-caddy"],"Image":"caddy:2","State":"running","Status":"Up 1h"}]`
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			}
			body := `{"Id":"` + id64 + `","Name":"/gateway-caddy","Config":{"Env":["TOKEN=secret"]},"HostConfig":{"RestartPolicy":{"Name":"always"}}}`
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
		}),
	}
	list := ReadContainersForSite(client, nil, siteLoaded)
	if len(list) != 1 || list[0].Protection != "locked" {
		t.Fatalf("ReadContainersForSite = %+v", list)
	}
	rec := httptest.NewRecorder()
	HandleInspectForSite(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tools/docker/inspect?id="+id64[:12], nil), client, siteLoaded)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"protection":"locked"`) || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("HandleInspectForSite = %d %s", rec.Code, rec.Body.String())
	}
}

func TestReadTailscaleViaExecMuxedStream(t *testing.T) {
	execID := strings.Repeat("c", 64)
	payload := `{"Version":"1.82.0","BackendState":"Running","Self":{"TailscaleIPs":["100.64.0.19"]},"Peer":{"a":{"Online":true,"CurAddr":"198.51.100.5:41641"},"b":{"Online":true,"CurAddr":""},"c":{"Online":false,"CurAddr":"198.51.100.6:41641"}}}`
	var framed bytes.Buffer
	// Write a stderr frame (stream 2) followed by stdout JSON frame (stream 1).
	writeFrame := func(stream byte, s string) {
		var hdr [8]byte
		hdr[0] = stream
		binary.BigEndian.PutUint32(hdr[4:], uint32(len(s)))
		framed.Write(hdr[:])
		framed.WriteString(s)
	}
	writeFrame(2, "warning: noisy stderr\n")
	writeFrame(1, payload[:40])
	writeFrame(1, payload[40:])

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/containers/gateway-tailscale/exec":
				return &http.Response{StatusCode: http.StatusCreated, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"Id":"` + execID + `"}`))}, nil
			case "/exec/" + execID + "/start":
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(framed.Bytes()))}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
			}
		}),
	}
	ts, ok := ReadTailscaleViaExec(context.Background(), client, "gateway-tailscale")
	if !ok || !ts.Online || ts.IP != "100.64.0.19" || ts.Version != "1.82.0" || ts.DirectPeers != 1 || ts.RelayPeers != 1 {
		t.Fatalf("ReadTailscaleViaExec = %+v ok=%v", ts, ok)
	}
	if _, ok := ReadTailscaleViaExec(context.Background(), client, "../evil"); ok {
		t.Fatal("invalid container name must be rejected")
	}
}
