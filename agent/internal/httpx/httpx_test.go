package httpx

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestWriteJSONHelpers(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, map[string]any{"ok": true})
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json; charset=utf-8" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("WriteJSON headers/status mismatch: code=%d ct=%q cc=%q", rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"))
	}

	recErr := httptest.NewRecorder()
	WriteAPIError(recErr, http.StatusConflict, CodeConflict, "already exists")
	if recErr.Code != http.StatusConflict {
		t.Fatalf("WriteAPIError status=%d, want 409", recErr.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(recErr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["ok"] != false || body["code"] != "conflict" || body["error"] != "already exists" {
		t.Fatalf("unexpected API error payload: %+v", body)
	}
}

func TestDecodeJSONBody(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}

	t.Run("valid", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"router"}`))
		var dst payload
		if err := DecodeJSONBody(rec, req, &dst, 1024); err != nil || dst.Name != "router" {
			t.Fatalf("valid decode failed: dst=%+v err=%v", dst, err)
		}
	})

	t.Run("rejects unknown field", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"router","extra":1}`))
		var dst payload
		if err := DecodeJSONBody(rec, req, &dst, 1024); err == nil {
			t.Fatal("expected error for unknown field")
		}
	})

	t.Run("rejects trailing data", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"router"}{"name":"two"}`))
		var dst payload
		if err := DecodeJSONBody(rec, req, &dst, 1024); err == nil {
			t.Fatal("expected error for trailing JSON object")
		}
	})

	t.Run("rejects oversize body", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"`+strings.Repeat("a", 200)+`"}`))
		var dst payload
		if err := DecodeJSONBody(rec, req, &dst, 64); err == nil {
			t.Fatal("expected error for oversized body")
		}
	})
}

func TestClientIPAndDirectPeerIP(t *testing.T) {
	// Non-loopback peer ignores X-Forwarded-For completely.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.0.2.42:54321"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := ClientIP(req); got != "192.0.2.42" {
		t.Fatalf("non-loopback ClientIP=%q, want 192.0.2.42", got)
	}
	if peer, ip := DirectPeerIP(req); peer != "192.0.2.42" || ip == nil {
		t.Fatalf("DirectPeerIP=%q (%v)", peer, ip)
	}

	// Loopback proxy uses rightmost valid IP in X-Forwarded-For.
	reqProxy := httptest.NewRequest(http.MethodGet, "/", nil)
	reqProxy.RemoteAddr = "127.0.0.1:12345"
	reqProxy.Header.Set("X-Forwarded-For", "198.51.100.99, 100.64.0.5, not-an-ip")
	ipStr, directLoopback := ClientIPHop(reqProxy)
	if ipStr != "100.64.0.5" || directLoopback {
		t.Fatalf("proxy ClientIPHop=(%q, %v), want (100.64.0.5, false)", ipStr, directLoopback)
	}

	// Direct loopback without valid XFF stays loopback.
	reqLoop := httptest.NewRequest(http.MethodGet, "/", nil)
	reqLoop.RemoteAddr = "[::1]:8080"
	reqLoop.Header.Set("X-Forwarded-For", "garbage")
	ipStr, directLoopback = ClientIPHop(reqLoop)
	if ipStr != "::1" || !directLoopback {
		t.Fatalf("direct loopback ClientIPHop=(%q, %v), want (::1, true)", ipStr, directLoopback)
	}

	// Invalid RemoteAddr yields empty string and nil IP.
	reqBad := httptest.NewRequest(http.MethodGet, "/", nil)
	reqBad.RemoteAddr = "not-a-valid-ip"
	if peer, ip := DirectPeerIP(reqBad); peer != "" || ip != nil {
		t.Fatalf("invalid RemoteAddr DirectPeerIP=(%q, %v), want empty/nil", peer, ip)
	}
}

func TestTrustedProxyMatcherUnwrapAndFailClosed(t *testing.T) {
	t.Cleanup(func() { SetTrustedProxyMatcher(nil) })

	trustedIP := net.ParseIP("198.51.100.2")
	SetTrustedProxyMatcher(func(ip net.IP) bool {
		return ip != nil && ip.Equal(trustedIP)
	})

	// Trusted non-loopback proxy unwraps rightmost valid X-Forwarded-For hop across ClientIP/ClientIPHop.
	reqTrusted := httptest.NewRequest(http.MethodGet, "/", nil)
	reqTrusted.RemoteAddr = "198.51.100.2:41234"
	reqTrusted.Header.Set("X-Forwarded-For", "203.0.113.99, 192.0.2.45")
	if !IsTrustedProxyPeer(reqTrusted) {
		t.Fatal("expected 198.51.100.2 to match IsTrustedProxyPeer")
	}
	if ipStr, direct := ClientIPHop(reqTrusted); ipStr != "192.0.2.45" || direct {
		t.Fatalf("trusted proxy ClientIPHop=(%q, %v), want (192.0.2.45, false)", ipStr, direct)
	}
	if got := ClientIP(reqTrusted); got != "192.0.2.45" {
		t.Fatalf("trusted proxy ClientIP=%q, want 192.0.2.45", got)
	}

	// Untrusted sibling peer cannot spoof X-Forwarded-For.
	reqUntrusted := httptest.NewRequest(http.MethodGet, "/", nil)
	reqUntrusted.RemoteAddr = "198.51.100.9:51234"
	reqUntrusted.Header.Set("X-Forwarded-For", "192.0.2.45")
	if IsTrustedProxyPeer(reqUntrusted) {
		t.Fatal("untrusted sibling peer must not match IsTrustedProxyPeer")
	}
	if ipStr, direct := ClientIPHop(reqUntrusted); ipStr != "198.51.100.9" || direct {
		t.Fatalf("untrusted peer ClientIPHop=(%q, %v), want (198.51.100.9, false)", ipStr, direct)
	}

	// Resetting matcher to nil restores loopback-only behavior.
	SetTrustedProxyMatcher(nil)
	if IsTrustedProxyPeer(reqTrusted) {
		t.Fatal("resetting matcher to nil must restore loopback-only trust")
	}
	if got := ClientIP(reqTrusted); got != "198.51.100.2" {
		t.Fatalf("after nil reset ClientIP=%q, want direct peer 198.51.100.2", got)
	}
}

func TestErrorCodesContract(t *testing.T) {
	snakeCase := regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)*$`)
	codes := AllErrorCodes()
	if len(codes) < 40 {
		t.Fatalf("expected at least 40 canonical error codes, got %d", len(codes))
	}
	seen := make(map[string]bool, len(codes))
	for _, code := range codes {
		if !snakeCase.MatchString(code) {
			t.Fatalf("error code %q is not valid snake_case", code)
		}
		if seen[code] {
			t.Fatalf("duplicate error code %q", code)
		}
		seen[code] = true
	}

	// Mutating the returned slice must not alter canonicalErrorCodes.
	codes[0] = "tampered"
	if AllErrorCodes()[0] == "tampered" {
		t.Fatal("AllErrorCodes returned mutable backing slice")
	}

	statusCases := []struct {
		status int
		want   string
	}{
		{http.StatusBadRequest, CodeBadRequest},
		{http.StatusUnauthorized, CodeUnauthorized},
		{http.StatusForbidden, CodeForbidden},
		{http.StatusNotFound, CodeNotFound},
		{http.StatusMethodNotAllowed, CodeMethodNotAllowed},
		{http.StatusConflict, CodeConflict},
		{http.StatusGone, CodeGone},
		{http.StatusRequestEntityTooLarge, CodePayloadTooLarge},
		{http.StatusPreconditionRequired, CodePreconditionRequired},
		{http.StatusTooManyRequests, CodeRateLimited},
		{http.StatusBadGateway, CodeBadGateway},
		{http.StatusNotImplemented, CodeUnsupportedPlatform},
		{http.StatusServiceUnavailable, CodeServiceUnavailable},
		{http.StatusGatewayTimeout, CodeGatewayTimeout},
		{http.StatusInternalServerError, CodeInternalError},
		{http.StatusTeapot, CodeBadRequest},
	}
	for _, tc := range statusCases {
		if got := CodeForStatus(tc.status); got != tc.want {
			t.Fatalf("CodeForStatus(%d) = %q, want %q", tc.status, got, tc.want)
		}
		rec := httptest.NewRecorder()
		WriteAPIError(rec, tc.status, "", "test error")
		if rec.Code != tc.status {
			t.Fatalf("WriteAPIError status=%d, want %d", rec.Code, tc.status)
		}
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("unmarshal error body: %v", err)
		}
		if len(payload) != 3 || payload["ok"] != false || payload["code"] != tc.want || payload["error"] != "test error" {
			t.Fatalf("unexpected WriteAPIError payload for %d: %+v", tc.status, payload)
		}
	}
}
