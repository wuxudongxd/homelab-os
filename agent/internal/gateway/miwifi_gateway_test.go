package gateway

import (
	"context"
	"errors"
	"sync"
	"testing"

	"homelab-agent/internal/miwifi"
)

func TestMiWiFiGatewayAdapters(t *testing.T) {
	snap := miwifi.Snapshot{
		Health: miwifi.HealthStatus{Configured: true, Reachable: true, AuthState: miwifi.AuthOK},
		DHCPPool: &miwifi.DHCPPoolInfo{
			Enabled:   true,
			LANIP:     "192.0.2.1",
			StartIP:   "192.0.2.10",
			EndIP:     "192.0.2.250",
			LeaseTime: "720m",
		},
		LANIP:  "192.0.2.1",
		LANMAC: "02:00:00:00:00:AA",
		DHCPBindings: []miwifi.DHCPBinding{
			{MAC: "02:00:00:00:01:01", IP: "192.0.2.201", Name: "LabNAS"},
		},
		Clients: []miwifi.RouterClient{
			{MAC: "02:00:00:00:01:01", IP: "192.0.2.201", Name: "LabNAS", Online: true, FixedIP: true},
			{MAC: "02:00:00:00:01:02", IP: "192.0.2.112", Name: "Phone", Online: true, FixedIP: false},
			{MAC: "02:00:00:00:01:99", IP: "0.0.0.0", Name: "ZeroIP", Online: false, FixedIP: false},
		},
		PortForwards: []miwifi.PortForwardRule{
			{Name: "Sync", Proto: "TCP/UDP", SrcPort: "6881", DestIP: "192.0.2.201", DestPort: "6881"},
		},
		UPnP: miwifi.UPnPInfo{
			Known:   true,
			Enabled: true,
			Leases: []miwifi.UPnPLeaseInfo{
				{Proto: "UDP", ExtPort: 51820, IntAddr: "192.0.2.112", IntPort: 51820, Desc: "Tunnel"},
			},
		},
		WAN: &miwifi.RouterWAN{
			LinkUp:     true,
			Proto:      "dhcp",
			IPv4:       "198.51.100.2",
			IPv6Prefix: "2001:db8:42::/60",
			UptimeSec:  1000,
		},
	}

	SetMiWiFiSource(func() (miwifi.Snapshot, bool) { return snap, true }, "enp2s0")
	defer SetMiWiFiSource(nil, "")

	var mu sync.Mutex
	ipToName := map[string]string{"192.0.2.201": "LabNAS", "192.0.2.112": "Phone"}
	ipToMAC := map[string]string{"192.0.2.201": "02:00:00:00:01:01", "192.0.2.112": "02:00:00:00:01:02"}
	macToIP := map[string]string{"02:00:00:00:01:01": "192.0.2.201", "02:00:00:00:01:02": "192.0.2.112"}
	aliases := map[string]string{}
	clientsMap := ClientMaps{Mu: &mu, Aliases: &aliases, IPToName: &ipToName, IPToMAC: &ipToMAC, MACToIPv4: &macToIP}

	ctx := context.Background()
	forbidden := func(context.Context, string, ...string) ([]byte, error) {
		return nil, errors.New("unexpected OpenWrt command")
	}

	// 1. ReadLedger must never invoke ubus or /tmp/dhcp.leases, and should query configured LAN iface.
	var gotIface string
	ledger := ReadLedger(ctx, nil, false, true, LedgerDeps{
		RunCmd: func(_ context.Context, name string, args ...string) ([]byte, error) {
			if name == "ubus" {
				t.Fatal("ReadLedger called ubus while MiWiFi source was active")
			}
			if name == "ip" && len(args) >= 5 {
				gotIface = args[4]
			}
			return []byte("192.0.2.1 lladdr 02:00:00:00:00:AA REACHABLE\n192.0.2.112 lladdr 02:00:00:00:01:02 REACHABLE\n"), nil
		},
		ReadLeases: func(string) ([]byte, error) {
			t.Fatal("ReadLedger read /tmp/dhcp.leases while MiWiFi source was active")
			return nil, nil
		},
		Clients: clientsMap,
	})
	if gotIface != "enp2s0" {
		t.Fatalf("expected ip neigh on enp2s0, got %q", gotIface)
	}
	if !ledger.Sources["config"] || !ledger.Sources["leases"] || len(ledger.Pools) != 1 || len(ledger.Entries) != 2 {
		t.Fatalf("unexpected MiWiFi ledger: %+v", ledger)
	}

	// 2. CollectUPnPStatus must never call UCI and enriches MAC/Name from ClientMaps.
	upnp := CollectUPnPStatus(ctx, func(context.Context, string) ([]InventorySection, error) {
		t.Fatal("CollectUPnPStatus called UCI while MiWiFi source was active")
		return nil, nil
	}, nil, clientsMap, nil)
	if !upnp.Known || !upnp.Enabled || len(upnp.Leases) != 1 || upnp.Leases[0].MAC != "02:00:00:00:01:02" {
		t.Fatalf("unexpected MiWiFi UPnP status: %+v", upnp)
	}

	// 3. CollectExposure must never call UCI or nft and sets kernel=false honestly.
	exp := CollectExposure(ctx, ExposureDeps{
		ReadUCI: func(context.Context, string) ([]InventorySection, error) {
			t.Fatal("CollectExposure called UCI while MiWiFi source was active")
			return nil, nil
		},
		RunCmd:  forbidden,
		Clients: clientsMap,
	})
	if !exp.Sources["static"] || !exp.Sources["upnp"] || exp.Sources["kernel"] {
		t.Fatalf("unexpected exposure sources: %+v", exp.Sources)
	}
	if len(exp.Entries) != 3 { // 2 from TCP/UDP static rule + 1 from UPnP
		t.Fatalf("expected 3 exposure entries, got %d: %+v", len(exp.Entries), exp.Entries)
	}

	// 4. WANAssignmentFromMiWiFi tracks stable session and detects redial on uptime drop.
	a1, up1, ep1 := WANAssignmentFromMiWiFi(snap, 0, 0, 5000)
	if a1.IP != "198.51.100.2" || a1.Prefix != "2001:db8:42::/60" || a1.Session == "" {
		t.Fatalf("unexpected WAN assignment 1: %+v", a1)
	}
	snap.WAN.UptimeSec = 1030
	a2, up2, ep2 := WANAssignmentFromMiWiFi(snap, up1, ep1, 5030)
	if a2.Session != a1.Session {
		t.Fatalf("steady WAN uptime must not alter session: %q vs %q", a1.Session, a2.Session)
	}
	snap.WAN.UptimeSec = 15 // redial reset
	a3, _, _ := WANAssignmentFromMiWiFi(snap, up2, ep2, 5060)
	if a3.Session == a2.Session {
		t.Fatalf("uptime drop must bump WAN session for redial tracking: %q", a3.Session)
	}

	// 5. DiagnoseConnectivity uses MiWiFi WAN online state and marks router-managed DNS cleanly.
	report := DiagnoseConnectivity(ctx, DiagDeps{
		Domain:  "example.com",
		Clients: clientsMap,
	})
	if len(report.Steps) == 0 || report.Steps[0].ID != "dns" || report.Steps[0].Status != "none" {
		t.Fatalf("unexpected DNS step in MiWiFi diag: %+v", report)
	}
	foundEgressOK := false
	for _, st := range report.Steps {
		if st.ID == "egress" && st.Status == "ok" {
			foundEgressOK = true
		}
	}
	if !foundEgressOK {
		t.Fatalf("expected egress step ok from MiWiFi WAN state, got %+v", report.Steps)
	}
}
