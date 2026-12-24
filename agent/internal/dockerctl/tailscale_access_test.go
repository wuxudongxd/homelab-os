package dockerctl

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

func TestParseTailscaleStatusJSONWithSiteExtended(t *testing.T) {
	site := config.Default()
	site.LANSubnet = "192.0.2.0/24"
	site.GatewaySecurity.DerpPeerNames = []string{"custom-relay-1"}
	site.Normalize()

	raw := []byte(`{
		"Version": "1.82.0-t999",
		"BackendState": "Running",
		"MagicDNSSuffix": "example.ts.net",
		"Self": {
			"HostName": "nas-gateway",
			"Relay": "hkg",
			"TailscaleIPs": ["100.64.0.10", "fd7a:115c:a1e0::10"]
		},
		"Peer": {
			"p1": {
				"HostName": "lan-laptop",
				"OS": "macOS",
				"TailscaleIPs": ["100.64.0.11"],
				"Online": true,
				"Active": true,
				"CurAddr": "192.0.2.42:41641",
				"Relay": "hkg",
				"RxBytes": 123456,
				"TxBytes": 654321,
				"LastSeen": "0001-01-01T00:00:00Z"
			},
			"p2": {
				"HostName": "wan-phone",
				"OS": "iOS",
				"TailscaleIPs": ["100.64.0.12"],
				"Online": true,
				"Active": false,
				"CurAddr": "198.51.100.88:55123",
				"Relay": "sin",
				"RxBytes": 1000,
				"TxBytes": 2000
			},
			"p3": {
				"HostName": "custom-relay-1",
				"OS": "linux",
				"TailscaleIPs": ["100.64.0.13"],
				"Online": true,
				"Active": false,
				"CurAddr": "",
				"Relay": "custom"
			},
			"p4": {
				"HostName": "localhost",
				"DNSName": "tablet-air.example.ts.net.",
				"OS": "iPadOS",
				"TailscaleIPs": ["100.64.0.14"],
				"Online": false,
				"CurAddr": "",
				"LastSeen": "2026-06-01T12:00:00Z"
			}
		}
	}`)

	ts, ok := ParseTailscaleStatusJSONWithSite(raw, site)
	if !ok {
		t.Fatal("expected ParseTailscaleStatusJSONWithSite ok")
	}
	if ts.IP != "100.64.0.10" || ts.IPv6 != "fd7a:115c:a1e0::10" || ts.MagicDNSSuffix != "example.ts.net" {
		t.Fatalf("unexpected self fields: %+v", ts)
	}
	// DERP relay peer (custom-relay-1) must be excluded from user RelayPeers count.
	if ts.DirectPeers != 2 || ts.RelayPeers != 0 || len(ts.Peers) != 4 {
		t.Fatalf("unexpected peer counts: direct=%d relay=%d len=%d (want 2/0/4)", ts.DirectPeers, ts.RelayPeers, len(ts.Peers))
	}

	byHost := map[string]int{}
	for i, p := range ts.Peers {
		byHost[p.HostName] = i
	}
	lanPeer := ts.Peers[byHost["lan-laptop"]]
	if lanPeer.LinkType != "lan-direct" || lanPeer.RxBytes != 123456 || lanPeer.TxBytes != 654321 || lanPeer.CurAddr != "192.0.2.42:41641" || lanPeer.Relay != "" || lanPeer.HomeRelay != "hkg" {
		t.Fatalf("unexpected lanPeer: %+v", lanPeer)
	}
	wanPeer := ts.Peers[byHost["wan-phone"]]
	if wanPeer.LinkType != "wan-direct" || wanPeer.IsDerpNode || wanPeer.Relay != "" || wanPeer.HomeRelay != "sin" {
		t.Fatalf("unexpected wanPeer: %+v", wanPeer)
	}
	derpPeer := ts.Peers[byHost["custom-relay-1"]]
	if derpPeer.LinkType != "derp" || !derpPeer.IsDerpNode || derpPeer.Relay != "custom" || derpPeer.HomeRelay != "custom" {
		t.Fatalf("unexpected derpPeer: %+v", derpPeer)
	}
	offIdx, hasTablet := byHost["tablet-air"]
	if !hasTablet {
		t.Fatalf("expected localhost peer to fall back to DNSName label 'tablet-air', got peers=%+v", ts.Peers)
	}
	offPeer := ts.Peers[offIdx]
	if offPeer.LinkType != "offline" || offPeer.LastSeen != "2026-06-01T12:00:00Z" {
		t.Fatalf("unexpected offPeer: %+v", offPeer)
	}

	// Parsing without site counts custom-relay-1 as relayed; ApplyTailscaleSiteHints must recompute to 2/0.
	tsNoSite, ok := ParseTailscaleStatusJSON(raw)
	if !ok || tsNoSite.DirectPeers != 2 || tsNoSite.RelayPeers != 1 {
		t.Fatalf("expected 2/1 before site hints, got %d/%d", tsNoSite.DirectPeers, tsNoSite.RelayPeers)
	}
	ApplyTailscaleSiteHints(&tsNoSite, site)
	if tsNoSite.DirectPeers != 2 || tsNoSite.RelayPeers != 0 {
		t.Fatalf("expected 2/0 after ApplyTailscaleSiteHints, got %d/%d", tsNoSite.DirectPeers, tsNoSite.RelayPeers)
	}
}

func TestParseTailscaleNetcheckJSONAndMasking(t *testing.T) {
	if got := MaskPublicEndpoint("198.51.100.42:3755"); got != "198.51.*.*:3755" {
		t.Fatalf("MaskPublicEndpoint v4 = %q", got)
	}
	if got := MaskPublicEndpoint("[2001:db8:abcd::1]:41641"); got != "[2001:db8::*]:41641" {
		t.Fatalf("MaskPublicEndpoint v6 = %q", got)
	}

	raw := []byte("# Warning: unstable json\n" + `{
		"UDP": true,
		"IPv4": true,
		"IPv6": false,
		"MappingVariesByDestIP": false,
		"PreferredDERP": 901,
		"GlobalV4": "198.51.100.42:3755",
		"RegionLatency": {
			"901": 18400000,
			"20": 46200000,
			"26": 81500000,
			"13": 95000000,
			"902": 32100000
		}
	}`)
	now := time.Unix(1700000000, 0)
	nc, ok := ParseTailscaleNetcheckJSON(raw, map[string]string{"901": "自建节点 A"}, now)
	if !ok || !nc.Available || !nc.UDP || !nc.IPv4 || nc.IPv6 {
		t.Fatalf("unexpected netcheck status: %+v", nc)
	}
	if nc.NATType != "cone" || nc.PreferredDERP != 901 || nc.PreferredDERPName != "自建节点 A" {
		t.Fatalf("unexpected preferred DERP/NAT: %+v", nc)
	}
	if nc.PreferredLatencyMs == nil || *nc.PreferredLatencyMs != 18.4 {
		t.Fatalf("expected 18.4ms preferred latency, got %v", nc.PreferredLatencyMs)
	}
	if nc.PublicEndpoint != "198.51.100.42:3755" || nc.PublicEndpointMasked != "198.51.*.*:3755" {
		t.Fatalf("unexpected public endpoints: %q / %q", nc.PublicEndpoint, nc.PublicEndpointMasked)
	}
	if len(nc.Regions) != 5 || nc.Regions[0].ID != 901 || !nc.Regions[0].Preferred || !nc.Regions[0].Custom {
		t.Fatalf("unexpected sorted regions: %+v", nc.Regions)
	}
	if nc.Regions[1].ID != 902 || nc.Regions[1].Name != "自建 DERP #902" || !nc.Regions[1].Custom {
		t.Fatalf("unexpected fallback custom region: %+v", nc.Regions[1])
	}
	if nc.Regions[2].ID != 20 || nc.Regions[2].Name != "香港" || nc.Regions[2].Custom {
		t.Fatalf("unexpected public region 20: %+v", nc.Regions[2])
	}
	if nc.Regions[3].ID != 26 || nc.Regions[3].Name != "纽伦堡" {
		t.Fatalf("unexpected public region 26: %+v", nc.Regions[3])
	}
	if nc.Regions[4].ID != 13 || nc.Regions[4].Name != "丹佛" {
		t.Fatalf("unexpected public region 13: %+v", nc.Regions[4])
	}

	// Verify live derp-map parsing, override precedence, lock status, and subnet prefs.
	derpMapRaw := []byte(`{"Regions":{"6":{"RegionID":6,"RegionCode":"bom","RegionName":"Mumbai"},"26":{"RegionID":26,"RegionCode":"nue","RegionName":"Nuremberg"},"27":{"RegionID":27,"RegionCode":"iad","RegionName":"Ashburn"},"901":{"RegionID":901,"RegionCode":"edge","RegionName":"Cloud Edge"}}}`)
	dm := ParseTailscaleDerpMapJSON(derpMapRaw)
	if dm["6"] != "孟买" || dm["26"] != "纽伦堡" || dm["27"] != "阿什本" || dm["901"] != "Cloud Edge" {
		t.Fatalf("unexpected parsed derp-map: %+v", dm)
	}
	merged := MergeDerpRegionNames(dm, map[string]string{"901": "自建节点 A"})
	if merged["901"] != "自建节点 A" || merged["26"] != "纽伦堡" {
		t.Fatalf("unexpected merged derp names: %+v", merged)
	}
	lk, ok := ParseTailscaleLockStatusJSON([]byte(`{"Enabled":true,"NodeKeySigned":true,"TrustedKeys":[{},{},{}],"FilteredPeers":[]}`))
	if !ok || !lk.Known || !lk.Enabled || !lk.NodeKeySigned || lk.TrustedKeys != 3 || lk.FilteredPeers != 0 {
		t.Fatalf("unexpected lock status: %+v", lk)
	}
	if sub, ok := ParseTailscaleSubnetPrefsJSON([]byte(`{"AdvertiseRoutes":null,"RouteAll":false}`)); !ok || sub {
		t.Fatalf("expected subnetRouting=false, got (%v,%v)", sub, ok)
	}
	if sub, ok := ParseTailscaleSubnetPrefsJSON([]byte(`{"AdvertiseRoutes":["192.0.2.0/24"]}`)); !ok || !sub {
		t.Fatalf("expected subnetRouting=true, got (%v,%v)", sub, ok)
	}

	// Symmetric NAT & unknown NAT checks
	symRaw := []byte(`{"UDP":true,"IPv4":true,"MappingVariesByDestIP":true,"RegionLatency":{}}`)
	sym, ok := ParseTailscaleNetcheckJSON(symRaw, nil, now)
	if !ok || sym.NATType != "symmetric" {
		t.Fatalf("expected symmetric NAT, got %+v", sym)
	}
	unkRaw := []byte(`{"UDP":false,"IPv4":false,"RegionLatency":{}}`)
	unk, ok := ParseTailscaleNetcheckJSON(unkRaw, nil, now)
	if !ok || unk.NATType != "unknown" {
		t.Fatalf("expected unknown NAT, got %+v", unk)
	}
}

func TestParseTailscaleServeJSONAndTextFallback(t *testing.T) {
	jsonRaw := []byte(`{
		"TCP": {
			"8022": {"TCPForward": "192.0.2.10:8022"}
		},
		"Web": {
			"gateway.example.ts.net:443": {
				"Handlers": {
					"/": {"Proxy": "http://127.0.0.1:8080"}
				}
			}
		},
		"AllowFunnel": {
			"gateway.example.ts.net:443": true
		}
	}`)
	entries, ok := ParseTailscaleServeJSON(jsonRaw)
	if !ok || len(entries) != 2 {
		t.Fatalf("unexpected serve entries: ok=%v entries=%+v", ok, entries)
	}
	if entries[0].Proto != "https" || entries[0].ListenPort != 443 || entries[0].TailnetOnly {
		t.Fatalf("expected funnel https entry with tailnetOnly=false, got %+v", entries[0])
	}
	if entries[1].Proto != "tcp" || entries[1].ListenPort != 8022 || entries[1].Target != "192.0.2.10:8022" || !entries[1].TailnetOnly || entries[1].Label != "远程 SSH" {
		t.Fatalf("unexpected tcp ssh serve entry: %+v", entries[1])
	}

	textRaw := []byte(`
|-- tcp://nas-gateway.example.ts.net:8022 (tailnet only)
|-- tcp://100.64.0.10:8022
|--> tcp://192.0.2.10:8022
`)
	textEntries := ParseTailscaleServeText(textRaw)
	if len(textEntries) != 1 || textEntries[0].ListenPort != 8022 || textEntries[0].Target != "192.0.2.10:8022" || !textEntries[0].TailnetOnly || textEntries[0].Label != "远程 SSH" {
		t.Fatalf("unexpected text fallback serve entries: %+v", textEntries)
	}
}

func TestParseCaddyfileAccessRoutesSecretSafe(t *testing.T) {
	caddy := `
(authelia) {
	route {
		forward_auth authelia:9091 {
			uri /api/authz/forward-auth
		}
	}
}

*.lab.example.com {
	@auth host auth.lab.example.com
	handle @auth {
		reverse_proxy authelia:9091
	}

	@files host files.lab.example.com
	handle @files {
		route {
			@dl path /d/*
			reverse_proxy @dl openlist:5244
			import authelia
			reverse_proxy openlist:5244 {
				header_up Authorization "Bearer SUPER-SECRET-TOKEN-123"
			}
		}
	}

	@console host console.lab.example.com
	handle @console {
		route {
			request_header -X-HL-Proxy
			import authelia
			@healthcheck path /api/health
			respond @healthcheck "ok" 200
			reverse_proxy 192.0.2.10:4180 {
				header_up X-HL-Proxy "{env.SUPER_SECRET_PROXY_KEY}"
			}
		}
	}

	@appauth host app.lab.example.com
	handle @appauth {
		reverse_proxy native-app:5666
	}

	@vpnonly host vpn.lab.example.com
	handle @vpnonly {
		@ts remote_ip 100.64.0.0/10
		reverse_proxy @ts internal-ui:8080
	}

	handle {
		abort
	}
}

http://192.0.2.10 {
	redir http://192.0.2.10:5666{uri} 302
}
`
	routes := ParseCaddyfileAccessRoutes(caddy)
	if len(routes) != 5 {
		t.Fatalf("expected 5 host routes (skipping IP redirect), got %+v", routes)
	}
	byHost := map[string]int{}
	for i, r := range routes {
		byHost[r.Host] = i
	}
	if r := routes[byHost["auth.lab.example.com"]]; r.Auth != "sso-portal" || r.Upstream != "authelia:9091" {
		t.Fatalf("unexpected auth route: %+v", r)
	}
	if r := routes[byHost["app.lab.example.com"]]; r.Auth != "app-auth" || r.Upstream != "native-app:5666" {
		t.Fatalf("unexpected app-auth route: %+v", r)
	}
	if r := routes[byHost["files.lab.example.com"]]; r.Auth != "mixed" || r.Scope != "/d/*" || r.Upstream != "openlist:5244" {
		t.Fatalf("unexpected mixed route: %+v", r)
	}
	if r := routes[byHost["console.lab.example.com"]]; r.Auth != "sso" || r.Upstream != "192.0.2.10:4180" {
		t.Fatalf("unexpected sso route: %+v", r)
	}
	if r := routes[byHost["vpn.lab.example.com"]]; r.Auth != "tailnet" || r.Upstream != "internal-ui:8080" {
		t.Fatalf("unexpected tailnet route: %+v", r)
	}

	serialized, err := json.Marshal(routes)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(serialized), "SUPER-SECRET") || strings.Contains(string(serialized), "SUPER_SECRET") || strings.Contains(string(serialized), "X-HL-Proxy") {
		t.Fatalf("secret leaked in parsed Caddy routes: %s", string(serialized))
	}
}
