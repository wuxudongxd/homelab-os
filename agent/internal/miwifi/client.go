package miwifi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	defaultRequestTimeout = 4 * time.Second
	maxResponseBytes      = 2 << 20
	maxConcurrentRequests = 2
)

// HTTPClient is the concurrency-safe MiWiFi HTTP client implementing Client.
type HTTPClient struct {
	baseURL    string
	username   string
	httpClient *http.Client
	sem        chan struct{}
	flight     loginFlight
	nowFunc    func() time.Time
	randFunc   func(int) int

	mu              sync.RWMutex
	password        string
	passwordHash    [32]byte
	authLatched     bool
	authLatchedHash [32]byte
	stok            string
	stokAt          time.Time
	encryptKnown    bool
	encryptMode     int
	clientMAC       string
	health          HealthStatus
}

// NewClient creates a concurrency-safe MiWiFi HTTP client.
// When cfg.Password is empty, the client starts in AuthUnconfigured degraded mode.
func NewClient(cfg Config) *HTTPClient {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	user := strings.TrimSpace(cfg.Username)
	if user == "" {
		user = "admin"
	}
	timeout := cfg.RequestTimeout
	if timeout <= 0 {
		timeout = defaultRequestTimeout
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				DialContext:         (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
				MaxIdleConns:        4,
				MaxIdleConnsPerHost: maxConcurrentRequests,
				IdleConnTimeout:     60 * time.Second,
			},
		}
	}
	c := &HTTPClient{
		baseURL:    base,
		username:   user,
		httpClient: hc,
		sem:        make(chan struct{}, maxConcurrentRequests),
		nowFunc:    time.Now,
		randFunc:   cryptoRandInt,
		clientMAC:  strings.ToLower(strings.TrimSpace(cfg.ClientMAC)),
	}
	c.SetPassword(cfg.Password)
	return c
}

// Health returns a snapshot of current router connectivity and authentication state.
func (c *HTTPClient) Health() HealthStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.health
}

// SetPassword updates the router password at runtime. Changing the password clears
// any latched lockout circuit breaker and invalidates the old session token.
func (c *HTTPClient) SetPassword(password string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	hash := sha256.Sum256([]byte(password))
	changed := password != c.password
	c.password = password
	c.passwordHash = hash
	if password == "" {
		c.stok = ""
		c.authLatched = false
		c.health.Configured = false
		c.health.AuthState = AuthUnconfigured
		c.health.LastError = ""
		return
	}
	c.health.Configured = true
	if changed {
		c.stok = ""
		if c.authLatched && c.authLatchedHash != hash {
			c.authLatched = false
		}
		if !c.authLatched && c.health.AuthState == AuthUnconfigured {
			c.health.AuthState = AuthUnreachable
		}
	}
}

// ResetAuthFailure manually clears a latched authentication failure so the next call retries login.
func (c *HTTPClient) ResetAuthFailure() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.authLatched = false
	c.stok = ""
	if c.password == "" {
		c.health.AuthState = AuthUnconfigured
	} else {
		c.health.AuthState = AuthUnreachable
	}
	c.health.LastError = ""
}

func (c *HTTPClient) acquireSem(ctx context.Context) error {
	select {
	case c.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *HTTPClient) releaseSem() {
	<-c.sem
}

func (c *HTTPClient) recordUnreachable(reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.health.Reachable = false
	if c.password == "" {
		c.health.AuthState = AuthUnconfigured
	} else if !c.authLatched {
		c.health.AuthState = AuthUnreachable
	}
	c.health.LastError = reason
}

func (c *HTTPClient) recordAuthSuccess() {
	now := c.nowFunc()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.health.Reachable = true
	c.health.AuthState = AuthOK
	c.health.LastError = ""
	c.health.LastOKAt = now
}

func (c *HTTPClient) invalidateStok(usedStok string) {
	c.mu.Lock()
	if c.stok == usedStok {
		c.stok = ""
	}
	c.mu.Unlock()
}

// doPublicGet executes an unauthenticated GET against /cgi-bin/luci/api/<apiPath>.
func (c *HTTPClient) doPublicGet(ctx context.Context, apiPath string, out any) error {
	if c.baseURL == "" {
		return errors.New("miwifi: base URL is empty")
	}
	endpoint := c.baseURL + "/cgi-bin/luci/api/" + strings.TrimLeft(apiPath, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	if err := c.acquireSem(ctx); err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	c.releaseSem()
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("miwifi %s: HTTP %d", apiPath, resp.StatusCode)
	}
	if err := checkJSONEnvelope(apiPath, body); err != nil {
		return err
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("miwifi %s: decode JSON: %w", apiPath, err)
		}
	}
	return nil
}

// doAuthGet performs an authenticated GET with singleflight login and at most 1 retry on 401/403.
func (c *HTTPClient) doAuthGet(ctx context.Context, apiPath string, query url.Values, out any) error {
	return c.doAuthRequest(ctx, http.MethodGet, apiPath, query, nil, out)
}

// doAuthPost performs an authenticated form POST with singleflight login and at most 1 retry on 401/403.
func (c *HTTPClient) doAuthPost(ctx context.Context, apiPath string, form url.Values, out any) error {
	return c.doAuthRequest(ctx, http.MethodPost, apiPath, nil, form, out)
}

func (c *HTTPClient) doAuthRequest(
	ctx context.Context,
	method, apiPath string,
	query, form url.Values,
	out any,
) error {
	if c.baseURL == "" {
		return errors.New("miwifi: base URL is empty")
	}
	stok, err := c.ensureToken(ctx)
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 2; attempt++ {
		body, err := c.execAuthedHTTP(ctx, method, stok, apiPath, query, form)
		if errors.Is(err, ErrUnauthorized) && attempt == 0 {
			c.invalidateStok(stok)
			nextStok, refErr := c.refreshToken(ctx, stok)
			if refErr != nil {
				return refErr
			}
			stok = nextStok
			continue
		}
		if err != nil {
			return err
		}
		if out != nil {
			if err := json.Unmarshal(body, out); err != nil {
				return fmt.Errorf("miwifi %s: decode JSON: %w", apiPath, err)
			}
		}
		c.recordAuthSuccess()
		return nil
	}
	return ErrUnauthorized
}

func (c *HTTPClient) execAuthedHTTP(
	ctx context.Context,
	method, stok, apiPath string,
	query, form url.Values,
) ([]byte, error) {
	cleanPath := strings.TrimLeft(apiPath, "/")
	endpoint := c.baseURL + "/cgi-bin/luci/;stok=" + url.PathEscape(stok) + "/api/" + cleanPath
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var bodyReader io.Reader
	if method == http.MethodPost && len(form) > 0 {
		bodyReader = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("miwifi %s: build request", cleanPath)
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	if err := c.acquireSem(ctx); err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	c.releaseSem()
	if err != nil {
		c.recordUnreachable("request_failed")
		return nil, fmt.Errorf("miwifi %s: request failed: %w", cleanPath, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("miwifi %s: read response: %w", cleanPath, err)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, ErrUnauthorized
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("miwifi %s: HTTP %d", cleanPath, resp.StatusCode)
	}
	if looksLikeHTML(body) {
		return nil, ErrUnauthorized
	}
	if err := checkJSONEnvelope(cleanPath, body); err != nil {
		return nil, err
	}
	return body, nil
}

func looksLikeHTML(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '<' {
		return false
	}
	head := strings.ToLower(string(trimmed[:min(len(trimmed), 64)]))
	return strings.HasPrefix(head, "<!doctype") || strings.HasPrefix(head, "<html")
}

// checkJSONEnvelope catches MiWiFi's HTTP 200 OK + {"code":401,"msg":"Invalid token"} pattern.
func checkJSONEnvelope(apiPath string, body []byte) error {
	var env struct {
		Code FlexInt64 `json:"code"`
		Msg  string    `json:"msg"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return fmt.Errorf("miwifi %s: invalid JSON envelope", apiPath)
	}
	if env.Code == 401 || env.Code == 403 {
		return ErrUnauthorized
	}
	if env.Code != 0 {
		return &RouterError{Path: apiPath, Code: int(env.Code), Msg: env.Msg}
	}
	return nil
}
