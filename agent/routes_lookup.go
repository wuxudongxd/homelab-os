package main

import (
	"context"
	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/sysx"
	"net"
	"net/http"

	"strings"
	"time"
)

type lookupRoutes struct{ a *Agent }

func (h lookupRoutes) register(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/dns/lookup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
			return
		}
		domain := strings.TrimSpace(r.URL.Query().Get("domain"))
		if domain == "" || len(domain) > 253 || strings.HasPrefix(domain, "-") || strings.ContainsAny(domain, " \t\r\n;/&|`$<>()\\\"'") {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid domain")
			return
		}
		start := time.Now()
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		var (
			ips []string
			raw string
			err error
		)
		if site := h.a.siteConfig(); isFNOSPlatform(site) {
			ips, raw, err = lookupDomainFNOS(ctx, site, domain)
		} else {
			var out []byte
			out, err = sysx.Command(ctx, "nslookup", domain, "127.0.0.1").CombinedOutput()
			raw = strings.TrimSpace(string(out))
			inAnswer := false
			for _, line := range strings.Split(string(out), "\n") {
				t := strings.TrimSpace(line)
				if strings.HasPrefix(t, "Name:") {
					inAnswer = true
					continue
				}
				if inAnswer && strings.HasPrefix(t, "Address") {
					parts := strings.SplitN(t, ":", 2)
					if len(parts) == 2 {
						ip := strings.Fields(strings.TrimSpace(parts[1]))
						if len(ip) > 0 && net.ParseIP(ip[0]) != nil {
							ips = append(ips, ip[0])
						}
					}
				}
			}
		}
		elapsedMs := round1(float64(time.Since(start).Microseconds()) / 1000.0)
		isFakeIP := false
		for _, ip := range ips {
			if strings.HasPrefix(ip, "198.18.") || strings.HasPrefix(ip, "198.19.") {
				isFakeIP = true
			}
		}
		writeJSON(w, map[string]any{
			"ok":        err == nil && len(ips) > 0,
			"domain":    domain,
			"ips":       ips,
			"isFakeIp":  isFakeIP,
			"elapsedMs": elapsedMs,
			"raw":       raw,
		})
	})

	// ==================== NATIVE 3-IN-1 SPEED LAB ====================
}

func lookupDomainFNOS(ctx context.Context, site *config.SiteConfig, domain string) ([]string, string, error) {
	target := strings.TrimSpace(site.ProbeTargets.LocalDNS)
	if target == "" {
		if gwIP := strings.TrimSpace(site.GatewayIP); gwIP != "" {
			target = net.JoinHostPort(gwIP, "53")
		}
	}
	res := net.DefaultResolver
	if target != "" {
		if _, _, err := net.SplitHostPort(target); err != nil {
			target = net.JoinHostPort(target, "53")
		}
		dialer := &net.Dialer{Timeout: 3 * time.Second}
		res = &net.Resolver{
			PreferGo: true,
			Dial: func(c context.Context, network, _ string) (net.Conn, error) {
				return dialer.DialContext(c, network, target)
			},
		}
	}
	addrs, err := res.LookupIPAddr(ctx, domain)
	if err != nil {
		return nil, err.Error(), err
	}
	ips := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if a.IP != nil {
			ips = append(ips, a.IP.String())
		}
	}
	raw := "Server: " + target + "\n" + strings.Join(ips, "\n")
	return ips, strings.TrimSpace(raw), nil
}
