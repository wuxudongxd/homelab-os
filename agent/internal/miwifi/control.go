package miwifi

import (
	"context"
	"net/url"
	"sort"
	"strings"

	"homelab-agent/internal/sysx"
)

// SetDeviceWANAccess toggles WAN internet access for a single MAC on the router via
// GET /api/xqsystem/set_mac_filter (encoding strictly mac & wan=0|1 via url.Values and
// omitting lan so LAN/storage access is never mutated).
// Before pausing (allow=false), it rejects devices governed by router parental control (pctlv2==1).
// After executing, it reads back /api/misystem/devicelist?online=0 to verify the new authority.wan state.
func (c *HTTPClient) SetDeviceWANAccess(ctx context.Context, mac string, allow bool) error {
	norm := strings.ToUpper(sysx.NormalizeMAC(mac))
	if norm == "" {
		return ErrInvalidMAC
	}
	if !allow {
		_, familyProtected, found, err := c.lookupDeviceWANState(ctx, norm)
		if err != nil {
			return err
		}
		if found && familyProtected {
			return ErrFamilyProtected
		}
	}

	q := url.Values{}
	q.Set("mac", norm)
	if allow {
		q.Set("wan", "1")
	} else {
		q.Set("wan", "0")
	}
	// Deliberately omit "lan" so local network / storage permissions are never touched.

	if err := c.doAuthGet(ctx, "xqsystem/set_mac_filter", q, nil); err != nil {
		return err
	}

	paused, familyProtected, found, err := c.lookupDeviceWANState(ctx, norm)
	if err != nil {
		return err
	}
	if !allow && found && familyProtected {
		return ErrFamilyProtected
	}
	wantPaused := !allow
	if found && paused != wantPaused {
		return ErrReadbackMismatch
	}
	return nil
}

func (c *HTTPClient) lookupDeviceWANState(ctx context.Context, upperMAC string) (paused bool, familyProtected bool, found bool, err error) {
	q := url.Values{}
	q.Set("online", "0")
	var raw rawDeviceList
	if err := c.doAuthGet(ctx, "misystem/devicelist", q, &raw); err != nil {
		return false, false, false, err
	}
	for _, item := range raw.List {
		if strings.ToUpper(sysx.NormalizeMAC(item.MAC)) == upperMAC {
			return item.Authority.WAN == 0, item.PctlV2 == 1, true, nil
		}
	}
	return false, false, false, nil
}

// ControlBackend wraps a Client with an immune MAC guard so it can back per-device WAN pause/resume.
type ControlBackend struct {
	client      Client
	immuneSet   map[string]bool
	immuneCheck func(mac string) bool
}

// NewControlBackend constructs a ControlBackend with static and/or dynamic immune MAC checks.
func NewControlBackend(client Client, immuneMACs []string, immuneCheck func(mac string) bool) *ControlBackend {
	set := make(map[string]bool, len(immuneMACs))
	for _, raw := range immuneMACs {
		if m := strings.ToUpper(sysx.NormalizeMAC(raw)); m != "" {
			set[m] = true
		}
	}
	return &ControlBackend{
		client:      client,
		immuneSet:   set,
		immuneCheck: immuneCheck,
	}
}

// Name identifies this device-control backend.
func (b *ControlBackend) Name() string {
	return "miwifi-mac-filter"
}

// Available reports whether the router is configured and currently authenticated.
func (b *ControlBackend) Available() bool {
	if b == nil || b.client == nil {
		return false
	}
	h := b.client.Health()
	return h.Configured && h.AuthState == AuthOK
}

// IsImmune reports whether mac is protected from WAN pause.
func (b *ControlBackend) IsImmune(mac string) bool {
	norm := strings.ToUpper(sysx.NormalizeMAC(mac))
	if norm == "" {
		return true
	}
	if b.immuneSet[norm] {
		return true
	}
	if b.immuneCheck != nil && b.immuneCheck(norm) {
		return true
	}
	return false
}

// PauseWAN pauses WAN access for mac after validating format and immunity.
func (b *ControlBackend) PauseWAN(ctx context.Context, mac string) error {
	if b == nil || b.client == nil {
		return ErrUnconfigured
	}
	norm := strings.ToUpper(sysx.NormalizeMAC(mac))
	if norm == "" {
		return ErrInvalidMAC
	}
	if b.IsImmune(norm) {
		return ErrImmuneDevice
	}
	return b.client.SetDeviceWANAccess(ctx, norm, false)
}

// ResumeWAN restores WAN access for mac. Releasing a pause is never blocked by immunity checks.
func (b *ControlBackend) ResumeWAN(ctx context.Context, mac string) error {
	if b == nil || b.client == nil {
		return ErrUnconfigured
	}
	norm := strings.ToUpper(sysx.NormalizeMAC(mac))
	if norm == "" {
		return ErrInvalidMAC
	}
	return b.client.SetDeviceWANAccess(ctx, norm, true)
}

// VerifyPaused checks whether mac is currently WAN-blocked on the router.
func (b *ControlBackend) VerifyPaused(ctx context.Context, mac string) (bool, error) {
	paused, _, err := b.VerifyDeviceState(ctx, mac)
	return paused, err
}

// VerifyDeviceState checks current router WAN pause and parental-control state for mac.
func (b *ControlBackend) VerifyDeviceState(ctx context.Context, mac string) (paused bool, familyProtected bool, err error) {
	if b == nil || b.client == nil {
		return false, false, ErrUnconfigured
	}
	norm := strings.ToUpper(sysx.NormalizeMAC(mac))
	if norm == "" {
		return false, false, ErrInvalidMAC
	}
	clients, _, err := b.client.FetchClients(ctx)
	if err != nil {
		return false, false, err
	}
	for _, cl := range clients {
		if cl.MAC == norm {
			return !cl.WANAllowed, cl.FamilyProtected, nil
		}
	}
	return false, false, nil
}

// ListExternallyPaused returns all MACs currently reported by the router as WAN-blocked (authority.wan==0).
func (b *ControlBackend) ListExternallyPaused(ctx context.Context) ([]string, error) {
	if b == nil || b.client == nil {
		return nil, ErrUnconfigured
	}
	clients, _, err := b.client.FetchClients(ctx)
	if err != nil {
		return nil, err
	}
	var paused []string
	for _, cl := range clients {
		if !cl.WANAllowed {
			paused = append(paused, cl.MAC)
		}
	}
	sort.Strings(paused)
	return paused, nil
}
