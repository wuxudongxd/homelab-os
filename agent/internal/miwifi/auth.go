package miwifi

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// defaultLoginKey is the static public salt embedded in the MiWiFi LuCI login page JS.
const defaultLoginKey = "a2ffa5c9be07488bbb04a3a47d3c5f6a"

const fallbackSyntheticMAC = "02:00:00:00:00:01"

// BuildNonce builds a MiWiFi login nonce in the exact format "0_<mac>_<unix>_<rand>".
func BuildNonce(deviceID string, unixSec int64, randNum int) string {
	mac := strings.ToLower(strings.TrimSpace(deviceID))
	if mac == "" {
		mac = fallbackSyntheticMAC
	}
	if randNum < 0 {
		randNum = -randNum
	}
	randNum = randNum % 10000
	return fmt.Sprintf("0_%s_%d_%d", mac, unixSec, randNum)
}

// EncryptPassword computes the MiWiFi login password digest:
//   - newEncryptMode == 1: hex(SHA256(nonce + hex(SHA256(plain + key))))
//   - newEncryptMode == 0: hex(SHA1(nonce + hex(SHA1(plain + key))))
func EncryptPassword(plain, nonce string, newEncryptMode int) string {
	if newEncryptMode == 1 {
		inner := sha256Hex(plain + defaultLoginKey)
		return sha256Hex(nonce + inner)
	}
	inner := sha1Hex(plain + defaultLoginKey)
	return sha1Hex(nonce + inner)
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func sha1Hex(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func cryptoRandInt(maxExclusive int) int {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(maxExclusive)))
	if err != nil {
		return int(time.Now().UnixNano() % int64(maxExclusive))
	}
	return int(n.Int64())
}

func detectLocalMACForURL(rawBaseURL string) string {
	u, err := url.Parse(rawBaseURL)
	if err != nil || u.Hostname() == "" {
		return fallbackSyntheticMAC
	}
	port := u.Port()
	if port == "" {
		if strings.EqualFold(u.Scheme, "https") {
			port = "443"
		} else {
			port = "80"
		}
	}
	conn, err := net.DialTimeout("udp", net.JoinHostPort(u.Hostname(), port), 500*time.Millisecond)
	if err != nil {
		return fallbackSyntheticMAC
	}
	defer conn.Close()
	localAddr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || localAddr.IP == nil {
		return fallbackSyntheticMAC
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return fallbackSyntheticMAC
	}
	for _, iface := range ifaces {
		if len(iface.HardwareAddr) != 6 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipNet, ok := a.(*net.IPNet); ok && ipNet.IP != nil && ipNet.IP.Equal(localAddr.IP) {
				return strings.ToLower(iface.HardwareAddr.String())
			}
		}
	}
	return fallbackSyntheticMAC
}

// loginFlight coalesces concurrent token refreshes into a single login RPC.
type loginFlight struct {
	mu   sync.Mutex
	call *flightCall
}

type flightCall struct {
	done chan struct{}
	stok string
	err  error
}

func (f *loginFlight) Do(ctx context.Context, fn func(context.Context) (string, error)) (string, error) {
	f.mu.Lock()
	if c := f.call; c != nil {
		f.mu.Unlock()
		select {
		case <-c.done:
			return c.stok, c.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	c := &flightCall{done: make(chan struct{})}
	f.call = c
	f.mu.Unlock()

	// Run login with a detached timeout so one caller cancelling doesn't abort
	// a shared singleflight refresh for other waiting callers.
	loginCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	stok, err := fn(loginCtx)
	cancel()

	c.stok = stok
	c.err = err
	close(c.done)

	f.mu.Lock()
	f.call = nil
	f.mu.Unlock()

	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return stok, err
}

func (c *HTTPClient) ensureToken(ctx context.Context) (string, error) {
	c.mu.RLock()
	pwd := c.password
	pwdHash := c.passwordHash
	latched := c.authLatched && c.authLatchedHash == pwdHash
	stok := c.stok
	c.mu.RUnlock()

	if pwd == "" {
		return "", ErrUnconfigured
	}
	if latched {
		return "", ErrAuthLatched
	}
	if stok != "" {
		return stok, nil
	}
	return c.refreshToken(ctx, "")
}

func (c *HTTPClient) refreshToken(ctx context.Context, failedStok string) (string, error) {
	return c.flight.Do(ctx, func(callCtx context.Context) (string, error) {
		c.mu.RLock()
		pwd := c.password
		pwdHash := c.passwordHash
		latched := c.authLatched && c.authLatchedHash == pwdHash
		curStok := c.stok
		c.mu.RUnlock()

		if pwd == "" {
			return "", ErrUnconfigured
		}
		if latched {
			return "", ErrAuthLatched
		}
		// Another caller already refreshed the token while we queued.
		if curStok != "" && curStok != failedStok {
			return curStok, nil
		}
		return c.loginOnce(callCtx)
	})
}

func (c *HTTPClient) loginOnce(ctx context.Context) (string, error) {
	c.mu.RLock()
	pwd := c.password
	pwdHash := c.passwordHash
	user := c.username
	encKnown := c.encryptKnown
	encMode := c.encryptMode
	clientMAC := c.clientMAC
	c.mu.RUnlock()

	if pwd == "" {
		return "", ErrUnconfigured
	}
	if !encKnown {
		if info, err := c.FetchInitInfo(ctx); err == nil && info != nil {
			encMode = info.NewEncryptMode
		} else if err != nil {
			c.recordUnreachable("init_info_failed")
			return "", err
		}
	}
	if clientMAC == "" {
		clientMAC = detectLocalMACForURL(c.baseURL)
		c.mu.Lock()
		c.clientMAC = clientMAC
		c.mu.Unlock()
	}

	// Retry once only on code == 403 (stale nonce); any wrong-password failure latches immediately.
	for attempt := 0; attempt < 2; attempt++ {
		token, code, err := c.postLogin(ctx, user, pwd, clientMAC, encMode)
		if err == nil && token != "" {
			now := c.nowFunc()
			c.mu.Lock()
			c.stok = token
			c.stokAt = now
			c.authLatched = false
			c.health.Configured = true
			c.health.Reachable = true
			c.health.AuthState = AuthOK
			c.health.LastError = ""
			c.health.LastOKAt = now
			c.mu.Unlock()
			return token, nil
		}
		if code == 403 && attempt == 0 {
			continue
		}
		if code != 0 {
			c.mu.Lock()
			c.stok = ""
			c.authLatched = true
			c.authLatchedHash = pwdHash
			c.health.Configured = true
			c.health.Reachable = true
			c.health.AuthState = AuthFailed
			c.health.LastError = fmt.Sprintf("login_rejected_code_%d", code)
			c.mu.Unlock()
			return "", fmt.Errorf("%w: router code %d", ErrAuthFailed, code)
		}
		c.recordUnreachable("login_unreachable")
		return "", err
	}
	return "", ErrAuthFailed
}

func (c *HTTPClient) postLogin(ctx context.Context, user, pwd, clientMAC string, encMode int) (string, int, error) {
	nonce := BuildNonce(clientMAC, c.nowFunc().Unix(), c.randFunc(10000))
	digest := EncryptPassword(pwd, nonce, encMode)

	form := url.Values{}
	form.Set("username", user)
	form.Set("password", digest)
	form.Set("logtype", "2")
	form.Set("nonce", nonce)

	loginURL := c.baseURL + "/cgi-bin/luci/api/xqsystem/login"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, loginURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	if err := c.acquireSem(ctx); err != nil {
		return "", 0, err
	}
	resp, err := c.httpClient.Do(req)
	c.releaseSem()
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return "", 0, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", resp.StatusCode, ErrAuthFailed
	}
	if resp.StatusCode >= 400 {
		return "", 0, fmt.Errorf("miwifi login: HTTP %d", resp.StatusCode)
	}

	var parsed struct {
		Code  FlexInt64 `json:"code"`
		Token string    `json:"token"`
		Msg   string    `json:"msg"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", 0, errors.New("miwifi login: invalid JSON response")
	}
	if parsed.Code != 0 {
		return "", int(parsed.Code), ErrAuthFailed
	}
	if strings.TrimSpace(parsed.Token) == "" {
		return "", 0, errors.New("miwifi login: empty session token")
	}
	return strings.TrimSpace(parsed.Token), 0, nil
}
