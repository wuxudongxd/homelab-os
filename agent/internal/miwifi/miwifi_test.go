package miwifi

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestEncryptPasswordAndNonce(t *testing.T) {
	nonce := BuildNonce("02:00:00:00:01:02", 1700000000, 4321)
	if nonce != "0_02:00:00:00:01:02_1700000000_4321" {
		t.Fatalf("unexpected nonce: %q", nonce)
	}

	// Verify exact SHA-256 vector (newEncryptMode = 1) matching MiWiFi Encrypt.oldPwd.
	inner256 := sha256.Sum256([]byte("secret-pass" + defaultLoginKey))
	want256 := sha256.Sum256([]byte(nonce + hex.EncodeToString(inner256[:])))
	got256 := EncryptPassword("secret-pass", nonce, 1)
	if got256 != hex.EncodeToString(want256[:]) {
		t.Fatalf("SHA-256 digest mismatch:\n got: %s\nwant: %s", got256, hex.EncodeToString(want256[:]))
	}

	// Verify exact SHA-1 vector (newEncryptMode = 0) legacy fallback.
	inner1 := sha1.Sum([]byte("secret-pass" + defaultLoginKey))
	want1 := sha1.Sum([]byte(nonce + hex.EncodeToString(inner1[:])))
	got1 := EncryptPassword("secret-pass", nonce, 0)
	if got1 != hex.EncodeToString(want1[:]) {
		t.Fatalf("SHA-1 digest mismatch:\n got: %s\nwant: %s", got1, hex.EncodeToString(want1[:]))
	}
}

func TestConfigStringRedactsPassword(t *testing.T) {
	cfg := Config{
		BaseURL:  "http://192.0.2.1",
		Username: "admin",
		Password: "super-secret-value-999",
	}
	rendered := fmt.Sprint(cfg)
	if strings.Contains(rendered, "super-secret-value-999") {
		t.Fatalf("Config.String leaked password: %q", rendered)
	}
	if !strings.Contains(rendered, "redacted") {
		t.Fatalf("Config.String missing redacted marker: %q", rendered)
	}
}

func TestUnconfiguredDegradedMode(t *testing.T) {
	var loginCalls atomic.Int32
	var initCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/api/xqsystem/init_info"):
			initCalls.Add(1)
			_, _ = w.Write([]byte(`{"code":0,"hardware":"TESTHW","romversion":"1.0.87","displayName":"Router-Test","routername":"MainRouter","newEncryptMode":1}`))
		case strings.HasSuffix(r.URL.Path, "/api/xqsystem/login"):
			loginCalls.Add(1)
			http.Error(w, "should not login", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(Config{BaseURL: srv.URL, Password: ""})
	if h := c.Health(); h.Configured || h.AuthState != AuthUnconfigured {
		t.Fatalf("expected unconfigured health, got %+v", h)
	}
	if _, err := c.FetchStatus(context.Background()); !errors.Is(err, ErrUnconfigured) {
		t.Fatalf("expected ErrUnconfigured, got %v", err)
	}
	if loginCalls.Load() != 0 {
		t.Fatalf("expected 0 login calls in unconfigured mode, got %d", loginCalls.Load())
	}
	info, err := c.FetchInitInfo(context.Background())
	if err != nil {
		t.Fatalf("FetchInitInfo failed in degraded mode: %v", err)
	}
	if info.DisplayName != "Router-Test" || info.NewEncryptMode != 1 || initCalls.Load() != 1 {
		t.Fatalf("unexpected init info: %+v", info)
	}
	if h := c.Health(); !h.Reachable || h.AuthState != AuthUnconfigured || h.RouterModel != "Router-Test" {
		t.Fatalf("unexpected degraded health after init_info: %+v", h)
	}
}

func TestSingleflightLoginAndHTTP200Code401Retry(t *testing.T) {
	const (
		validPass   = "admin-pass-1"
		expiredStok = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		freshStok   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)

	var loginCalls atomic.Int32
	var statusCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/api/xqsystem/init_info"):
			_, _ = w.Write([]byte(`{"code":0,"newEncryptMode":1,"hardware":"TESTHW","displayName":"Router-Test","romversion":"1.0.87"}`))
		case strings.HasSuffix(r.URL.Path, "/api/xqsystem/login"):
			loginCalls.Add(1)
			time.Sleep(35 * time.Millisecond) // widen window so all 10 goroutines coalesce
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse login form: %v", err)
			}
			nonce := r.FormValue("nonce")
			want := EncryptPassword(validPass, nonce, 1)
			if r.FormValue("username") != "admin" || r.FormValue("logtype") != "2" || r.FormValue("password") != want {
				_, _ = w.Write([]byte(`{"code":401,"msg":"bad credentials"}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"token":"` + freshStok + `"}`))
		case strings.Contains(r.URL.Path, "/api/misystem/status"):
			statusCalls.Add(1)
			if strings.Contains(r.URL.Path, ";stok="+expiredStok+"/") {
				// Exact MiWiFi quirk: HTTP 200 OK + text/html + JSON code:401!
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"code":401,"msg":"Invalid token"}`))
				return
			}
			if strings.Contains(r.URL.Path, ";stok="+freshStok+"/") {
				_, _ = w.Write([]byte(`{"code":0,"cpu":{"core":4,"hz":"1000MHz","load":0.15},"mem":{"usage":0.61,"total":"512MB","type":"DDR3","hz":"1333MHz"},"temperature":0,"upTime":"12345.5","count":{"online":2,"all":5},"wan":{"downspeed":"125000","upspeed":"25000","download":"1000","upload":"500"}}`))
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(Config{
		BaseURL:   srv.URL,
		Password:  validPass,
		ClientMAC: "02:00:00:00:01:09",
	})
	// Seed an expired stok to force simultaneous HTTP 200 + code:401 across 10 concurrent callers.
	c.mu.Lock()
	c.stok = expiredStok
	c.encryptKnown = true
	c.encryptMode = 1
	c.mu.Unlock()

	const workers = 10
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, err := c.FetchStatus(context.Background())
			if err != nil {
				errs <- err
				return
			}
			if st.WANDownBytesSec != 125000 || st.TempC != nil || st.MemTotalMB != 512 {
				errs <- fmt.Errorf("unexpected status: %+v", st)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent FetchStatus failed: %v", err)
	}
	if got := loginCalls.Load(); got != 1 {
		t.Fatalf("expected exactly 1 coalesced singleflight login, got %d", got)
	}
	if h := c.Health(); h.AuthState != AuthOK || !h.Reachable {
		t.Fatalf("expected AuthOK after refresh, got %+v", h)
	}
}

func TestLockoutCircuitBreaker(t *testing.T) {
	var loginCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/api/xqsystem/init_info"):
			_, _ = w.Write([]byte(`{"code":0,"newEncryptMode":1,"hardware":"TESTHW"}`))
		case strings.HasSuffix(r.URL.Path, "/api/xqsystem/login"):
			loginCalls.Add(1)
			if err := r.ParseForm(); err == nil {
				nonce := r.FormValue("nonce")
				if r.FormValue("password") == EncryptPassword("right-pass", nonce, 1) {
					_, _ = w.Write([]byte(`{"code":0,"token":"cccccccccccccccccccccccccccccccc"}`))
					return
				}
			}
			_, _ = w.Write([]byte(`{"code":401,"msg":"wrong password"}`))
		case strings.Contains(r.URL.Path, "/api/misystem/status"):
			_, _ = w.Write([]byte(`{"code":0,"wan":{"downspeed":"10","upspeed":"5","download":"1","upload":"1"}}`))
		}
	}))
	defer srv.Close()

	c := NewClient(Config{BaseURL: srv.URL, Password: "wrong-pass", ClientMAC: "02:00:00:00:01:09"})
	if _, err := c.FetchStatus(context.Background()); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("expected ErrAuthFailed on first bad password, got %v", err)
	}
	for i := 0; i < 5; i++ {
		if _, err := c.FetchStatus(context.Background()); !errors.Is(err, ErrAuthLatched) {
			t.Fatalf("call %d: expected ErrAuthLatched, got %v", i, err)
		}
	}
	if got := loginCalls.Load(); got != 1 {
		t.Fatalf("1-strike lockout breaker failed: expected 1 login POST, got %d", got)
	}
	if h := c.Health(); h.AuthState != AuthFailed {
		t.Fatalf("expected AuthFailed state, got %+v", h)
	}

	// Updating password automatically clears latch and succeeds.
	c.SetPassword("right-pass")
	if _, err := c.FetchStatus(context.Background()); err != nil {
		t.Fatalf("expected success after updating password, got %v", err)
	}
	if got := loginCalls.Load(); got != 2 {
		t.Fatalf("expected 2 total login POSTs after password fix, got %d", got)
	}
}

func TestFlexDecodersAndMixedWireTypes(t *testing.T) {
	payload := `{
		"items": [
			{"upload": "70345320509", "upspeed": "1712", "uptime": "2556935.26", "srcport": 6881},
			{"upload": 52271397, "upspeed": 0, "uptime": 120.5, "srcport": {"f": 7000, "t": 7010}},
			{"upload": "", "upspeed": null, "uptime": "", "srcport": "8080"}
		]
	}`
	var out struct {
		Items []struct {
			Upload  FlexUint64  `json:"upload"`
			UpSpeed FlexInt64   `json:"upspeed"`
			UpTime  FlexFloat64 `json:"uptime"`
			SrcPort FlexString  `json:"srcport"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(payload), &out); err != nil {
		t.Fatalf("Flex unmarshal failed: %v", err)
	}
	if len(out.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(out.Items))
	}
	if out.Items[0].Upload != 70345320509 || out.Items[0].UpSpeed != 1712 || out.Items[0].SrcPort != "6881" {
		t.Fatalf("item 0 mismatch: %+v", out.Items[0])
	}
	if out.Items[1].Upload != 52271397 || out.Items[1].UpSpeed != 0 || out.Items[1].SrcPort != "7000-7010" {
		t.Fatalf("item 1 mismatch: %+v", out.Items[1])
	}
	if out.Items[2].Upload != 0 || out.Items[2].UpSpeed != 0 || out.Items[2].SrcPort != "8080" {
		t.Fatalf("item 2 mismatch: %+v", out.Items[2])
	}
}

func TestCollectorsFusedClientsPortsRadiosWAN(t *testing.T) {
	const stok = "dddddddddddddddddddddddddddddddd"
	srv := newMockRouterServer(t, stok, nil)
	defer srv.Close()

	c := NewClient(Config{BaseURL: srv.URL, Password: "ok", ClientMAC: "02:00:00:00:01:09"})
	ctx := context.Background()

	// 1. Clients fused from devicelist?online=0 + macbind_info
	clients, bindings, err := c.FetchClients(ctx)
	if err != nil {
		t.Fatalf("FetchClients failed: %v", err)
	}
	if len(clients) != 3 || len(bindings) != 1 {
		t.Fatalf("expected 3 clients and 1 static binding, got %d clients / %d bindings", len(clients), len(bindings))
	}
	byMAC := map[string]RouterClient{}
	for _, cl := range clients {
		byMAC[cl.MAC] = cl
	}
	nas := byMAC["02:00:00:00:01:01"]
	if !nas.Online || !nas.FixedIP || nas.Band != "wired" || nas.Iface != "eth" || !nas.HasCumulative || nas.TotalDownBytes != 184348808998 {
		t.Fatalf("unexpected wired NAS client fusion: %+v", nas)
	}
	phone := byMAC["02:00:00:00:01:02"]
	if !phone.Online || phone.Band != "5g" || phone.Iface != "wl0" || phone.WANAllowed {
		t.Fatalf("unexpected 5G paused client fusion: %+v", phone)
	}
	offline := byMAC["02:00:00:00:01:03"]
	if offline.Online || !offline.FamilyProtected || offline.Band != "" || offline.Iface != "" {
		t.Fatalf("unexpected offline protected client fusion: %+v", offline)
	}

	// 2. Ports from get_ps_map + lan_info + wan_link
	ports, lanIP, lanMAC, err := c.FetchPorts(ctx)
	if err != nil {
		t.Fatalf("FetchPorts failed: %v", err)
	}
	if lanIP != "192.0.2.1" || lanMAC != "02:00:00:00:00:AA" || len(ports) != 4 {
		t.Fatalf("unexpected ports summary: ip=%q mac=%q len=%d", lanIP, lanMAC, len(ports))
	}
	if ports[0].Role != "wan" || !ports[0].LinkUp || ports[0].MaxSpeedMbps != 1000 {
		t.Fatalf("port 1 mismatch: %+v", ports[0])
	}
	if ports[1].LinkUp || ports[2].LinkUp {
		t.Fatalf("ports 2/3 should be down: %+v %+v", ports[1], ports[2])
	}
	if ports[3].Role != "lan" || !ports[3].LinkUp || ports[3].MaxSpeedMbps != 2500 {
		t.Fatalf("port 4 (2.5G) mismatch: %+v", ports[3])
	}

	// 3. Radios + MLO + noise floor + txPowerMode
	radios, mloSup, mloEn, err := c.FetchRadios(ctx)
	if err != nil {
		t.Fatalf("FetchRadios failed: %v", err)
	}
	if len(radios) != 2 || !mloSup || mloEn {
		t.Fatalf("unexpected radios/MLO: len=%d sup=%v en=%v", len(radios), mloSup, mloEn)
	}
	if radios[0].Band != "2.4 GHz" || radios[0].Channel != 6 || radios[0].WidthMHz != 20 || radios[0].TxPowerMode != "max" || radios[0].NoiseFloorDbm == nil || *radios[0].NoiseFloorDbm != -94 || radios[0].ClientsCount != 6 {
		t.Fatalf("2.4G radio mismatch: %+v", radios[0])
	}
	if radios[1].Band != "5 GHz" || radios[1].Channel != 40 || radios[1].WidthMHz != 80 || radios[1].NoiseFloorDbm == nil || *radios[1].NoiseFloorDbm != -97 || radios[1].ClientsCount != 5 {
		t.Fatalf("5G radio mismatch: %+v", radios[1])
	}

	// 4. WAN + DHCP pool + PortForwards + UPnP + QoS + Topo
	wan, err := c.FetchWAN(ctx)
	if err != nil || !wan.LinkUp || wan.Proto != "dhcp" || wan.IPv4 != "198.51.100.2" || wan.Gateway != "198.51.100.1" || wan.IPv6Enabled {
		t.Fatalf("WAN mismatch: err=%v wan=%+v", err, wan)
	}
	pool, err := c.FetchDHCPPool(ctx)
	if err != nil || !pool.Enabled || pool.StartIP != "192.0.2.5" || pool.EndIP != "192.0.2.254" {
		t.Fatalf("DHCP pool mismatch: err=%v pool=%+v", err, pool)
	}
	pfs, dmzOn, err := c.FetchPortForwards(ctx)
	if err != nil || dmzOn == nil || *dmzOn || len(pfs) != 2 || pfs[0].Proto != "TCP" || pfs[0].SrcPort != "6881" || pfs[1].Proto != "UDP" {
		t.Fatalf("port forwards mismatch: err=%v dmz=%v pfs=%+v", err, dmzOn, pfs)
	}
	upnp, err := c.FetchUPnP(ctx)
	if err != nil || !upnp.Known || upnp.Enabled || len(upnp.Leases) != 0 {
		t.Fatalf("UPnP mismatch: err=%v upnp=%+v", err, upnp)
	}
	qos, err := c.FetchQoS(ctx)
	if err != nil || !qos.Known || qos.Enabled || qos.DownBandMbps != 10000 {
		t.Fatalf("QoS mismatch: err=%v qos=%+v", err, qos)
	}
	topo, err := c.FetchTopo(ctx)
	if err != nil || topo.Name != "MainRouter" || topo.Online != 13 {
		t.Fatalf("Topo mismatch: err=%v topo=%+v", err, topo)
	}
}

func TestDMZStatusSemanticsAndWifiDiagGuestAndOfflineHygiene(t *testing.T) {
	const stok = "12121212121212121212121212121212"
	var dmzStatus atomic.Int32
	var dmzFail atomic.Bool

	srv := newMockRouterServer(t, stok, func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case strings.Contains(r.URL.Path, "/api/xqsystem/dmz"), strings.Contains(r.URL.Path, "/api/xqnetwork/dmz"):
			if dmzFail.Load() {
				http.NotFound(w, r)
				return true
			}
			_, _ = fmt.Fprintf(w, `{"code":0,"status":%d}`, dmzStatus.Load())
			return true
		case strings.Contains(r.URL.Path, "/api/xqnetwork/wifi_diag_detail_all"):
			_, _ = w.Write([]byte(`{"code":0,"info":[
				{"ifname":"wl1","iftype":1,"ssid":"Router24","status":"1","ax":"1","bandwidth":"20","channel":"6","txpwr":"max","hidden":"0","signal":-94,"channelInfo":{"channel":6,"bandwidth":"20"}},
				{"ifname":"wl0","iftype":2,"ssid":"Router5G","status":"1","ax":"1","bandwidth":"80","channel":"40","txpwr":"max","hidden":"0","signal":-97,"channelInfo":{"channel":40,"bandwidth":"80"}},
				{"ifname":"wl14","iftype":3,"enabled":"1","status":"0","ssid":"  LabGuest_0907","hidden":"0"}
			]}`))
			return true
		case strings.Contains(r.URL.Path, "/api/xqnetwork/macbind_info"):
			_, _ = w.Write([]byte(`{"code":0,"devicelist":[
				{"mac":"02:00:00:00:01:01","ip":"192.0.2.201","name":"NAS","online":1,"port":0,"tag":2,"authority":{"wan":1},"statistics":{"dev":"eth","upload":"100","download":"200","upspeed":"1","downspeed":"2","online":"100"}},
				{"mac":"02:00:00:00:01:99","ip":"0.0.0.0","name":"OldServer","online":0,"port":1,"tag":0,"authority":{"wan":1},"statistics":{"dev":"","upload":"0","download":"0","upspeed":"0","downspeed":"0","online":"0"}}
			],"list":[]}`))
			return true
		}
		return false
	})
	defer srv.Close()

	c := NewClient(Config{BaseURL: srv.URL, Password: "ok", ClientMAC: "02:00:00:00:01:09"})
	ctx := context.Background()

	// DMZ semantics: 0 => false (OFF), 2 => false (blocked by port forwards), 1 => true (ON), error => nil (unknown).
	for _, tc := range []struct {
		status int32
		want   bool
	}{
		{0, false},
		{2, false},
		{1, true},
	} {
		dmzStatus.Store(tc.status)
		_, dmzOn, err := c.FetchPortForwards(ctx)
		if err != nil || dmzOn == nil || *dmzOn != tc.want {
			t.Fatalf("dmz status=%d: got dmzOn=%v err=%v, want %v", tc.status, dmzOn, err, tc.want)
		}
	}
	dmzFail.Store(true)
	if _, dmzOn, err := c.FetchPortForwards(ctx); err != nil || dmzOn != nil {
		t.Fatalf("dmz endpoint failure must return nil unknown, got dmzOn=%v err=%v", dmzOn, err)
	}

	// wifi_diag_detail_all exposes integer iftype=3 guest radio wl14 with status="0" (OFF) & trimmed SSID.
	radios, _, _, err := c.FetchRadios(ctx)
	if err != nil || len(radios) != 3 {
		t.Fatalf("expected 3 radios from wifi_diag_detail_all, got len=%d err=%v", len(radios), err)
	}
	if radios[0].WiFiMode != "11ax" || radios[0].IsGuest || radios[1].WiFiMode != "11ax" || radios[1].IsGuest {
		t.Fatalf("unexpected primary radios from wifi_diag_detail_all: %+v", radios[:2])
	}
	guest := radios[2]
	if !guest.IsGuest || guest.Iface != "wl14" || guest.Enabled || guest.SSID != "LabGuest_0907" {
		t.Fatalf("unexpected guest radio: %+v", guest)
	}

	// Historical offline macbind_info client with ip="0.0.0.0" & port=1 must not fabricate IP or 2.4g band.
	clients, _, err := c.FetchClients(ctx)
	if err != nil {
		t.Fatalf("FetchClients failed: %v", err)
	}
	var oldSrv *RouterClient
	for i := range clients {
		if clients[i].MAC == "02:00:00:00:01:99" {
			oldSrv = &clients[i]
		}
	}
	if oldSrv == nil {
		t.Fatalf("expected historical offline client in FetchClients result")
	}
	if oldSrv.IP != "" || oldSrv.Band != "" || oldSrv.Iface != "" || oldSrv.Online {
		t.Fatalf("offline macbind client must omit 0.0.0.0/band/iface, got %+v", *oldSrv)
	}
}

func TestSetDeviceWANAccessAndControlBackend(t *testing.T) {
	const (
		stok         = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
		immuneMAC    = "02:00:00:00:01:01"
		targetMAC    = "02:00:00:00:01:02"
		protectedMAC = "02:00:00:00:01:03"
	)

	var (
		mu             sync.Mutex
		targetWAN      = 1
		lastQuery      string
		rejectReadback bool
	)
	srv := newMockRouterServer(t, stok, func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case strings.Contains(r.URL.Path, "/api/xqsystem/set_mac_filter"):
			mu.Lock()
			lastQuery = r.URL.RawQuery
			q := r.URL.Query()
			if q.Has("lan") {
				mu.Unlock()
				t.Errorf("set_mac_filter must NEVER send 'lan' parameter; query=%q", r.URL.RawQuery)
				_, _ = w.Write([]byte(`{"code":1523}`))
				return true
			}
			if strings.EqualFold(q.Get("mac"), targetMAC) && !rejectReadback {
				if q.Get("wan") == "0" {
					targetWAN = 0
				} else if q.Get("wan") == "1" {
					targetWAN = 1
				}
			}
			mu.Unlock()
			_, _ = w.Write([]byte(`{"code":0}`))
			return true
		case strings.Contains(r.URL.Path, "/api/misystem/devicelist"):
			mu.Lock()
			tw := targetWAN
			mu.Unlock()
			_, _ = fmt.Fprintf(w, `{"code":0,"list":[
				{"mac":"%s","name":"NAS","online":1,"type":0,"pctlv2":0,"authority":{"wan":1},"ip":[{"ip":"192.0.2.201","active":1}]},
				{"mac":"%s","name":"Phone","online":1,"type":2,"pctlv2":0,"authority":{"wan":%d},"ip":[{"ip":"192.0.2.112","active":1}]},
				{"mac":"%s","name":"KidTablet","online":1,"type":2,"pctlv2":1,"authority":{"wan":1},"ip":[{"ip":"192.0.2.113","active":1}]}
			]}`, immuneMAC, targetMAC, tw, protectedMAC)
			return true
		}
		return false
	})
	defer srv.Close()

	c := NewClient(Config{BaseURL: srv.URL, Password: "ok", ClientMAC: "02:00:00:00:01:09"})
	backend := NewControlBackend(c, []string{immuneMAC}, nil)
	ctx := context.Background()

	// Must reject immune MAC before touching router.
	if err := backend.PauseWAN(ctx, immuneMAC); !errors.Is(err, ErrImmuneDevice) {
		t.Fatalf("expected ErrImmuneDevice, got %v", err)
	}
	// Must reject parental-control device (pctlv2 == 1).
	if err := backend.PauseWAN(ctx, protectedMAC); !errors.Is(err, ErrFamilyProtected) {
		t.Fatalf("expected ErrFamilyProtected, got %v", err)
	}
	// Real pause succeeds, omits 'lan', and verifies read-back.
	if err := backend.PauseWAN(ctx, targetMAC); err != nil {
		t.Fatalf("PauseWAN failed: %v", err)
	}
	mu.Lock()
	qPaused := lastQuery
	mu.Unlock()
	if !strings.Contains(qPaused, "wan=0") || strings.Contains(qPaused, "lan=") {
		t.Fatalf("unexpected set_mac_filter query: %q", qPaused)
	}
	if !backend.Available() {
		t.Fatalf("expected backend.Available()==true after authenticated call")
	}
	externallyPaused, err := backend.ListExternallyPaused(ctx)
	if err != nil || len(externallyPaused) != 1 || externallyPaused[0] != targetMAC {
		t.Fatalf("ListExternallyPaused mismatch: err=%v list=%v", err, externallyPaused)
	}
	// Resume succeeds and clears paused list.
	if err := backend.ResumeWAN(ctx, targetMAC); err != nil {
		t.Fatalf("ResumeWAN failed: %v", err)
	}
	paused, err := backend.VerifyPaused(ctx, targetMAC)
	if err != nil || paused {
		t.Fatalf("expected unpaused after ResumeWAN, got paused=%v err=%v", paused, err)
	}
	// Read-back mismatch must be caught.
	mu.Lock()
	rejectReadback = true
	mu.Unlock()
	if err := backend.PauseWAN(ctx, targetMAC); !errors.Is(err, ErrReadbackMismatch) {
		t.Fatalf("expected ErrReadbackMismatch when router ignores toggle, got %v", err)
	}
}

func TestWANTrafficRing24hAndRebootReset(t *testing.T) {
	ring := NewWANTrafficRing()
	t0 := time.Now().UTC().Truncate(time.Minute).Add(-10 * time.Minute)

	// Baseline observation must not emit historic uptime bytes.
	ring.Observe(t0, 10000, 5000)
	if _, _, ok := ring.Total24h(t0); ok {
		t.Fatalf("baseline alone should not produce 24h buckets")
	}

	// Positive deltas across two minutes.
	ring.Observe(t0.Add(10*time.Second), 11500, 5400) // +1500 rx, +400 tx
	ring.Observe(t0.Add(70*time.Second), 12000, 5600) // +500 rx, +200 tx

	// Router reboot resets counters to small numbers -> must re-baseline without adding spike.
	ring.Observe(t0.Add(80*time.Second), 200, 100)
	ring.Observe(t0.Add(90*time.Second), 500, 250) // +300 rx, +150 tx

	rx, tx, ok := ring.Total24h(t0.Add(2 * time.Minute))
	if !ok || rx != 2300 || tx != 750 {
		t.Fatalf("unexpected 24h totals after reboot reset: ok=%v rx=%d tx=%d (want 2300/750)", ok, rx, tx)
	}

	// Save & reload round-trip.
	path := filepath.Join(t.TempDir(), "wan-traffic-24h.json")
	if err := ring.Save(path); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	reloaded := NewWANTrafficRing()
	if err := reloaded.Load(path, t0.Add(2*time.Minute)); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	rx2, tx2, ok2 := reloaded.Total24h(t0.Add(2 * time.Minute))
	if !ok2 || rx2 != 2300 || tx2 != 750 {
		t.Fatalf("reloaded totals mismatch: ok=%v rx=%d tx=%d", ok2, rx2, tx2)
	}

	// Buckets older than 24h must expire.
	if _, _, okOld := reloaded.Total24h(t0.Add(25 * time.Hour)); okOld {
		t.Fatalf("expected buckets older than 24h to expire")
	}
}

func TestPollerRefreshAndLifecycle(t *testing.T) {
	const stok = "ffffffffffffffffffffffffffffffff"
	var statusCalls atomic.Int32
	srv := newMockRouterServer(t, stok, func(w http.ResponseWriter, r *http.Request) bool {
		if strings.Contains(r.URL.Path, "/api/misystem/status") {
			n := statusCalls.Add(1)
			dl := 10000 + uint64(n)*500
			ul := 5000 + uint64(n)*200
			_, _ = fmt.Fprintf(w, `{"code":0,"cpu":{"core":4,"hz":"1000MHz","load":0.1},"mem":{"usage":0.6,"total":"512MB","type":"DDR3","hz":"1333MHz"},"temperature":0,"upTime":"1000.0","count":{"online":3,"all":3},"wan":{"downspeed":"5000","upspeed":"2000","download":"%d","upload":"%d"}}`, dl, ul)
			return true
		}
		return false
	})
	defer srv.Close()

	c := NewClient(Config{BaseURL: srv.URL, Password: "ok", ClientMAC: "02:00:00:00:01:09"})
	ringPath := filepath.Join(t.TempDir(), "wan-traffic-24h.json")
	var rateCount atomic.Int32
	p := NewPoller(c, PollerConfig{
		WANRingPath: ringPath,
		OnWANRate: func(_ time.Time, up, down int64) {
			if up == 2000 && down == 5000 {
				rateCount.Add(1)
			}
		},
	})
	p.SetUIActive(true)
	snap := p.RefreshNow(context.Background())
	if snap.Health.AuthState != AuthOK || snap.Status == nil || len(snap.Ports) != 4 || len(snap.Clients) != 3 || len(snap.Radios) != 2 {
		t.Fatalf("unexpected poller snapshot: %+v", snap)
	}
	// Second refresh produces a positive WAN delta into the 24h ring.
	p.RefreshNow(context.Background())
	rx, tx, ok := p.WANRing().Total24h(time.Now())
	if !ok || rx != 500 || tx != 200 {
		t.Fatalf("expected 500/200 delta in poller WAN ring, got ok=%v rx=%d tx=%d", ok, rx, tx)
	}
	if rateCount.Load() < 2 {
		t.Fatalf("expected OnWANRate callback at least twice, got %d", rateCount.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.Start(ctx)
	cancel()
	p.Stop()
}

func newMockRouterServer(t *testing.T, stok string, override func(http.ResponseWriter, *http.Request) bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if override != nil && override(w, r) {
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/api/xqsystem/init_info"):
			_, _ = w.Write([]byte(`{"code":0,"newEncryptMode":1,"hardware":"TESTHW","displayName":"Router-Test","romversion":"1.0.87","routername":"MainRouter"}`))
		case strings.HasSuffix(r.URL.Path, "/api/xqsystem/login"):
			_, _ = w.Write([]byte(`{"code":0,"token":"` + stok + `"}`))
		case strings.Contains(r.URL.Path, "/api/misystem/devicelist"):
			_, _ = w.Write([]byte(`{"code":0,"list":[
				{"mac":"02:00:00:00:01:01","name":"NAS","oname":"nas","online":1,"type":0,"isap":0,"pctlv2":0,"authority":{"wan":1},"ip":[{"ip":"192.0.2.201","active":1}],"statistics":{"downspeed":"2989","upspeed":"1712","online":"2556868"}},
				{"mac":"02:00:00:00:01:02","name":"Phone","oname":"phone","online":1,"type":2,"isap":0,"pctlv2":0,"authority":{"wan":0},"ip":[{"ip":"192.0.2.112","active":1}],"statistics":{"downspeed":"83","upspeed":"1066","online":"1540"}},
				{"mac":"02:00:00:00:01:03","name":"Tablet","oname":"tablet","online":0,"type":1,"isap":0,"pctlv2":1,"authority":{"wan":1},"ip":[{"ip":"192.0.2.113","active":0}],"statistics":{"downspeed":"0","upspeed":"0","online":"0"}}
			]}`))
		case strings.Contains(r.URL.Path, "/api/xqnetwork/macbind_info"):
			_, _ = w.Write([]byte(`{"code":0,"devicelist":[
				{"mac":"02:00:00:00:01:01","ip":"192.0.2.201","name":"NAS","online":1,"port":0,"tag":2,"authority":{"wan":1},"statistics":{"dev":"eth","upload":"70345334079","download":"184348808998","upspeed":"2714","downspeed":"1248","online":"2556869"}},
				{"mac":"02:00:00:00:01:02","ip":"192.0.2.112","name":"Phone","online":1,"port":2,"tag":0,"authority":{"wan":0},"statistics":{"dev":"wl0","upload":"5007558","download":"12375224","upspeed":"1810","downspeed":"1626","online":"1541"}}
			],"list":[
				{"mac":"02:00:00:00:01:01","ip":"192.0.2.201","name":"NAS","tag":2}
			]}`))
		case strings.Contains(r.URL.Path, "/api/misystem/get_ps_map"):
			_, _ = w.Write([]byte(`{"code":0,"ports":[
				{"port":"1","index":"1","label":"1","speed":"1G","service":"WAN"},
				{"port":"2","index":"2","label":"2","speed":"1G","service":"LAN"},
				{"port":"3","index":"3","label":"3","speed":"1G","service":"LAN"},
				{"port":"4","index":"4","label":"4(2.5G)","speed":"2.5G","service":"LAN"}
			]}`))
		case strings.Contains(r.URL.Path, "/api/xqnetwork/lan_info"):
			_, _ = w.Write([]byte(`{"code":0,"linkList":[null,0,0,1],"info":{"status":1,"mac":"02:00:00:00:00:AA","uptime":2556896,"ipv4":[{"ip":"192.0.2.1","mask":"255.255.255.0"}]}}`))
		case strings.Contains(r.URL.Path, "/api/xqnetwork/wan_link"):
			_, _ = w.Write([]byte(`{"code":0,"link":1}`))
		case strings.Contains(r.URL.Path, "/api/xqnetwork/wan_info"):
			_, _ = w.Write([]byte(`{"code":0,"info":{"mac":"02:00:00:00:00:BB","link":1,"status":1,"uptime":2556871,"mtu":"1500","gateWay":"198.51.100.1","dnsAddrs":"198.51.100.1","details":{"wanType":"dhcp"},"ipv4":[{"ip":"198.51.100.2","mask":"255.255.255.0"}],"ipv6_info":{"wanType":"off","ipv6_mode":"off","up":false}}}`))
		case strings.Contains(r.URL.Path, "/api/xqnetwork/wifi_detail_all"):
			_, _ = w.Write([]byte(`{"code":0,"bsd":0,"info":[
				{"ifname":"wl1","ssid":"Router24","status":"1","wifimode":"11ax","bandwidth":"20","channel":"6","txpwr":"max","hidden":"0","password":"ignored-secret-value","signal":-94,"channelInfo":{"channel":6,"bandwidth":"20"}},
				{"ifname":"wl0","ssid":"Router5G","status":"1","wifimode":"11ax","bandwidth":"80","channel":"40","txpwr":"max","hidden":"0","password":"ignored-secret-value","signal":-97,"channelInfo":{"channel":40,"bandwidth":"80"}}
			]}`))
		case strings.Contains(r.URL.Path, "/api/xqnetwork/get_hostap_mlo"):
			_, _ = w.Write([]byte(`{"code":0,"mlo_support":1,"mlo_enable":0}`))
		case strings.Contains(r.URL.Path, "/api/misystem/newstatus"):
			_, _ = w.Write([]byte(`{"code":0,"count":13,"bsd":"0","2g":{"online_sta_count":6,"ssid":"Router24","passwd":"ignored"},"5g":{"online_sta_count":5,"ssid":"Router5G","passwd":"ignored"}}`))
		case strings.Contains(r.URL.Path, "/api/xqnetwork/lan_dhcp"):
			_, _ = w.Write([]byte(`{"code":0,"info":{"start":"5","limit":"250","leasetime":"720m","ignore":"0","lanIp":[{"ip":"192.0.2.1","mask":"255.255.255.0"}]}}`))
		case strings.Contains(r.URL.Path, "/api/xqsystem/portforward"):
			if r.URL.Query().Get("ftype") == "1" {
				_, _ = w.Write([]byte(`{"code":0,"status":1,"list":[{"proto":1,"name":"App-TCP","ftype":1,"destport":"6881","srcport":6881,"destip":"192.0.2.201"},{"proto":2,"name":"App-UDP","ftype":1,"destport":"6881","srcport":6881,"destip":"192.0.2.201"}]}`))
			} else {
				_, _ = w.Write([]byte(`{"code":0,"status":1,"list":[]}`))
			}
		case strings.Contains(r.URL.Path, "/api/xqsystem/dmz"):
			_, _ = w.Write([]byte(`{"code":0,"status":2}`))
		case strings.Contains(r.URL.Path, "/api/xqsystem/upnp"):
			_, _ = w.Write([]byte(`{"code":0,"status":0,"list":[]}`))
		case strings.Contains(r.URL.Path, "/api/misystem/qos_info"):
			_, _ = w.Write([]byte(`{"code":0,"status":{"on":0,"mode":0},"band":{"upload":10000,"download":10000},"list":[]}`))
		case strings.Contains(r.URL.Path, "/api/misystem/topo_graph"):
			_, _ = w.Write([]byte(`{"code":0,"graph":{"name":"MainRouter","locale":"ZoneA","hardware":"TESTHW","ip":"192.0.2.1","ssid":"Router24","mode":0,"renumber":0,"onlines":"13"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
}
