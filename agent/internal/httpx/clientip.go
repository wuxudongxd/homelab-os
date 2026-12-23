package httpx

import (
	"net"
	"net/http"
	"strings"
	"sync/atomic"
)

var trustedProxyMatcher atomic.Pointer[func(net.IP) bool]

// SetTrustedProxyMatcher configures the process-wide predicate identifying reverse-proxy
// direct TCP peers allowed to supply X-Forwarded-For / X-Forwarded-Proto headers.
// Passing nil restores strict loopback-only behavior.
func SetTrustedProxyMatcher(fn func(net.IP) bool) {
	if fn == nil {
		trustedProxyMatcher.Store(nil)
		return
	}
	f := fn
	trustedProxyMatcher.Store(&f)
}

func activeTrustedProxyMatcher() func(net.IP) bool {
	if ptr := trustedProxyMatcher.Load(); ptr != nil {
		return *ptr
	}
	return nil
}

// IsTrustedProxyPeer reports whether the direct TCP peer of r is loopback or matches the
// active trusted-proxy predicate configured via SetTrustedProxyMatcher.
func IsTrustedProxyPeer(r *http.Request) bool {
	return IsTrustedProxyPeerWith(r, activeTrustedProxyMatcher())
}

// IsTrustedProxyPeerWith reports whether the direct TCP peer of r is loopback or satisfies
// isTrustedProxy.
func IsTrustedProxyPeerWith(r *http.Request, isTrustedProxy func(net.IP) bool) bool {
	_, peerIP := DirectPeerIP(r)
	if peerIP == nil {
		return false
	}
	if peerIP.IsLoopback() {
		return true
	}
	return isTrustedProxy != nil && isTrustedProxy(peerIP)
}

// DirectPeerIP extracts and validates the direct TCP peer IP from r.RemoteAddr.
func DirectPeerIP(r *http.Request) (string, net.IP) {
	raw := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	raw = strings.Trim(raw, "[]")
	if ip := net.ParseIP(raw); ip != nil {
		return ip.String(), ip
	}
	return "", nil
}

// ClientIPHopTrusted returns the canonical validated client IP and whether the request
// arrived directly from a trusted peer without a valid X-Forwarded-For hop.
func ClientIPHopTrusted(r *http.Request, isTrustedProxy func(net.IP) bool) (string, bool) {
	peerStr, peerIP := DirectPeerIP(r)
	if peerIP != nil && (peerIP.IsLoopback() || (isTrustedProxy != nil && isTrustedProxy(peerIP))) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			// Use rightmost valid IP (closest hop appended by trusted reverse proxy, never client-spoofed leftmost).
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				cand := strings.Trim(strings.TrimSpace(parts[i]), "[]")
				if ip := net.ParseIP(cand); ip != nil {
					return ip.String(), false
				}
			}
		}
		return peerStr, true
	}
	return peerStr, false
}

// ClientIPHop returns the canonical validated client IP and whether the request
// arrived directly from a trusted proxy/loopback peer without a valid X-Forwarded-For hop.
func ClientIPHop(r *http.Request) (string, bool) {
	return ClientIPHopTrusted(r, activeTrustedProxyMatcher())
}

// ClientIP is the single canonical validated client IP extractor.
func ClientIP(r *http.Request) string {
	ip, _ := ClientIPHop(r)
	return ip
}
