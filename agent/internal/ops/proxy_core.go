package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
	"homelab-agent/internal/traffic"
)

type MihomoClientConfig struct {
	BaseURL    string
	Secret     string
	HTTPClient *http.Client
}

func MihomoReqCtx(ctx context.Context, cfg MihomoClientConfig, method, path string, body io.Reader) (*http.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(cfg.BaseURL, "/")+path, body)
	if err != nil {
		return nil, err
	}
	if cfg.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.Secret)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return cfg.HTTPClient.Do(req)
}

func NikkiPendingRollbackPath(dataDir string) string {
	return filepath.Join(dataDir, "nikki-mixin.pending-rollback.yaml")
}

func WaitMihomoHealthyDetached(cfg MihomoClientConfig, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		reqCtx, reqCancel := context.WithTimeout(context.Background(), 2*time.Second)
		resp, err := MihomoReqCtx(reqCtx, cfg, "GET", "/version", nil)
		reqCancel()
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode < 400 {
				return true
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return false
}

// RecoverPendingNikkiRollback restores /etc/nikki/mixin.yaml if a previous agent process died mid-transaction.
func RecoverPendingNikkiRollback(dataDir string, cfg MihomoClientConfig) {
	if dataDir == "" {
		return
	}
	if _, err := os.Stat("/etc/init.d/nikki"); err != nil {
		return
	}
	marker := NikkiPendingRollbackPath(dataDir)
	origBytes, err := os.ReadFile(marker)
	if err != nil || len(origBytes) == 0 {
		return
	}
	log.Printf("detected unfinished Nikki rules transaction marker %s; restoring backup", marker)
	if err := sysx.Replace("/etc/nikki/mixin.yaml", origBytes, 0o644, true); err != nil {
		log.Printf("failed to restore /etc/nikki/mixin.yaml on startup: %v", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	restartErr := sysx.Command(ctx, "/etc/init.d/nikki", "restart").Run()
	cancel()
	if restartErr != nil || !WaitMihomoHealthyDetached(cfg, 8*time.Second) {
		log.Printf("Nikki rollback recovery did not confirm healthy (restartErr=%v); keeping marker %s", restartErr, marker)
		return
	}
	_ = os.Remove(marker)
}

func FetchMihomoRuleProviders(ctx context.Context, cfg MihomoClientConfig) ([]model.MihomoRuleProvider, error) {
	resp, err := MihomoReqCtx(ctx, cfg, "GET", "/providers/rules", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("mihomo /providers/rules HTTP %d", resp.StatusCode)
	}
	var p struct {
		Providers map[string]struct {
			Name      string `json:"name"`
			Behavior  string `json:"behavior"`
			RuleCount int    `json:"ruleCount"`
			UpdatedAt string `json:"updatedAt"`
		} `json:"providers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		return nil, err
	}
	var list []model.MihomoRuleProvider
	for name, info := range p.Providers {
		updated := info.UpdatedAt
		if len(updated) >= 16 {
			updated = strings.Replace(updated[:16], "T", " ", 1)
		}
		list = append(list, model.MihomoRuleProvider{
			Name:      name,
			Behavior:  info.Behavior,
			RuleCount: info.RuleCount,
			UpdatedAt: updated,
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].RuleCount > list[j].RuleCount })
	return list, nil
}

type MihomoMetaResult struct {
	Version    string
	Mode       string
	Proxies    map[string]json.RawMessage
	Selections map[string]string
	RSSMB      float64
	Refreshed  bool
}

type MihomoMetaDeps struct {
	MetaMu          *sync.Mutex
	StateMu         *sync.Mutex
	CurrentVersion  func() string
	LastMetaTime    func() time.Time
	MihomoRSS       func() float64
	GroupSelections func(map[string]json.RawMessage) map[string]string
	Apply           func(MihomoMetaResult)
}

func RefreshMihomoMeta(ctx context.Context, cfg MihomoClientConfig, force bool, d MihomoMetaDeps) {
	d.MetaMu.Lock()
	defer d.MetaMu.Unlock()
	d.StateMu.Lock()
	ver := d.CurrentVersion()
	last := d.LastMetaTime()
	stale := force || last.IsZero() || time.Since(last) >= 12*time.Second
	d.StateMu.Unlock()
	if !stale && ver != "" {
		return
	}

	if resp, err := MihomoReqCtx(ctx, cfg, "GET", "/version", nil); err == nil {
		defer resp.Body.Close()
		var v struct {
			Version string `json:"version"`
		}
		if json.NewDecoder(resp.Body).Decode(&v) == nil && v.Version != "" {
			ver = v.Version
		}
	}

	var mode string
	if resp, err := MihomoReqCtx(ctx, cfg, "GET", "/configs", nil); err == nil {
		defer resp.Body.Close()
		var c struct {
			Mode string `json:"mode"`
		}
		if json.NewDecoder(resp.Body).Decode(&c) == nil && c.Mode != "" {
			mode = strings.ToLower(c.Mode)
		}
	}

	var proxies map[string]json.RawMessage
	if resp, err := MihomoReqCtx(ctx, cfg, "GET", "/proxies", nil); err == nil {
		defer resp.Body.Close()
		var p struct {
			Proxies map[string]json.RawMessage `json:"proxies"`
		}
		if json.NewDecoder(resp.Body).Decode(&p) == nil && len(p.Proxies) > 0 {
			proxies = p.Proxies
		}
	}
	if resp, err := MihomoReqCtx(ctx, cfg, "GET", "/providers/proxies", nil); err == nil {
		defer resp.Body.Close()
		var pp struct {
			Providers map[string]struct {
				VehicleType string            `json:"vehicleType"`
				Proxies     []json.RawMessage `json:"proxies"`
			} `json:"providers"`
		}
		if json.NewDecoder(resp.Body).Decode(&pp) == nil {
			if proxies == nil {
				proxies = make(map[string]json.RawMessage)
			}
			for _, prov := range pp.Providers {
				if strings.EqualFold(prov.VehicleType, "Compatible") {
					continue
				}
				for _, rawNode := range prov.Proxies {
					var hdr struct {
						Name string `json:"name"`
					}
					if json.Unmarshal(rawNode, &hdr) == nil && hdr.Name != "" {
						if _, exists := proxies[hdr.Name]; !exists {
							proxies[hdr.Name] = rawNode
						}
					}
				}
			}
		}
	}

	var rss float64
	if d.MihomoRSS != nil {
		rss = d.MihomoRSS()
	}
	var selections map[string]string
	if d.GroupSelections != nil {
		selections = d.GroupSelections(proxies)
	}
	d.StateMu.Lock()
	d.Apply(MihomoMetaResult{
		Version:    ver,
		Mode:       mode,
		Proxies:    proxies,
		Selections: selections,
		RSSMB:      rss,
		Refreshed:  true,
	})
	d.StateMu.Unlock()
}

type MihomoCachedSnapshot struct {
	Version       string
	Mode          string
	Proxies       map[string]json.RawMessage
	Selections    map[string]string
	RSSMB         float64
	RuleProviders []model.MihomoRuleProvider
}

func BuildMihomoTelemetry(sum *traffic.LiveMihomoConnSummary, snap MihomoCachedSnapshot) model.MihomoTelemetry {
	if sum == nil {
		sum = &traffic.LiveMihomoConnSummary{}
	}
	memory, source := sum.MemoryMB, "core"
	if memory <= 0 && sum.Online {
		memory, source = snap.RSSMB, "rss"
	}
	mode := snap.Mode
	if mode == "" {
		mode = "rule"
	}
	return model.MihomoTelemetry{
		Online:           sum.Online,
		Version:          snap.Version,
		Mode:             mode,
		MemoryMB:         memory,
		MemorySource:     source,
		Rates:            sum.Rates,
		ProxyRates:       sum.ProxyRates,
		ProxyRatePending: sum.ProxyRatePending,
		Selections:       snap.Selections,
		Connections:      sum.Connections,
		ProxyTrafficGB:   sysx.Round2(sum.ProxyBytes / (1024 * 1024 * 1024)),
		DirectTrafficGB:  sysx.Round2(sum.DirectBytes / (1024 * 1024 * 1024)),
		ProxyRateMbps:    sum.ProxyRateMbps,
		DirectRateMbps:   sum.DirectRateMbps,
		Proxies:          snap.Proxies,
		Flows:            sum.Flows,
		DomainStats:      sum.DomainStats,
		RuleProviders:    snap.RuleProviders,
	}
}
