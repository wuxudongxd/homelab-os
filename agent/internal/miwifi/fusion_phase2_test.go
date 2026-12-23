package miwifi

import (
	"testing"

	"homelab-agent/internal/config"
)

func TestBuildClientUptimeFallbackFromStatusDevAndGuestWifi(t *testing.T) {
	site := config.Default()
	site.MiWiFi = config.MiWiFiConfig{Enabled: true, BaseURL: "http://192.0.2.1"}
	site.Normalize()

	snapNoGuest := Snapshot{
		Health: HealthStatus{Configured: true, Reachable: true, AuthState: AuthOK},
		Status: &RouterStatus{
			DevOnlineSec: map[string]int64{
				"02:00:00:00:00:11": 86400,
			},
		},
		Clients: []RouterClient{
			{MAC: "02:00:00:00:00:11", IP: "192.0.2.11", Name: "IoT-Node", Online: true, Band: "2.4g", UptimeSec: 0},
			{MAC: "02:00:00:00:00:12", IP: "192.0.2.12", Name: "Laptop", Online: true, Band: "5g", UptimeSec: 3600},
		},
		Radios: []RouterRadio{
			{Iface: "wl0", SSID: "Lab5G", Band: "5 GHz", Enabled: true, Channel: 40, WidthMHz: 80},
		},
	}

	clients := BuildClientTelemetries(snapNoGuest, site, nil)
	if len(clients) != 2 {
		t.Fatalf("expected 2 clients, got %d", len(clients))
	}
	if clients[0].UptimeSec != 86400 {
		t.Fatalf("expected dev[].online fallback 86400s, got %d", clients[0].UptimeSec)
	}
	if clients[1].UptimeSec != 3600 {
		t.Fatalf("expected existing uptime 3600s preserved, got %d", clients[1].UptimeSec)
	}

	gwNoGuest := BuildGatewayRouterTelemetry(snapNoGuest, site, 2500)
	if gwNoGuest == nil || gwNoGuest.GuestWifiEnabled != nil || gwNoGuest.GuestWifiSsid != "" {
		t.Fatalf("expected nil GuestWifiEnabled when no guest radio reported, got %+v", gwNoGuest)
	}

	snapWithGuest := snapNoGuest
	snapWithGuest.Radios = append(append([]RouterRadio(nil), snapNoGuest.Radios...), RouterRadio{
		Iface:   "wl2",
		SSID:    "Lab-Guest",
		Band:    "2.4 GHz",
		Enabled: true,
		IsGuest: true,
	})
	gwWithGuest := BuildGatewayRouterTelemetry(snapWithGuest, site, 2500)
	if gwWithGuest == nil || gwWithGuest.GuestWifiEnabled == nil || !*gwWithGuest.GuestWifiEnabled || gwWithGuest.GuestWifiSsid != "Lab-Guest" {
		t.Fatalf("expected GuestWifiEnabled=true & SSID=Lab-Guest, got %+v", gwWithGuest)
	}
	radios := BuildRadioTelemetries(snapWithGuest)
	if len(radios) != 1 || radios[0].Iface != "wl0" {
		t.Fatalf("expected guest radio excluded from primary RF radio list, got %+v", radios)
	}
}
