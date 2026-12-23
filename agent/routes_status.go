package main

import (
	"encoding/json"
	"homelab-agent/internal/httpx"
	"log"
	"net/http"
	"os"
	"time"
)

type statusRoutes struct{ a *Agent }

func (h statusRoutes) register(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/health", h.handleHealth)
	mux.HandleFunc("/api/v1/capabilities", h.handleCapabilities)
	mux.HandleFunc("/api/v1/floorplan/pins", h.handleFloorplanPins)
	mux.HandleFunc("/api/v1/ports/history", h.handlePortsHistory)
	mux.HandleFunc("/api/v1/radios", h.handleRadios)
	// Render each requested representation once per snapshot.
	mux.HandleFunc("/api/v1/telemetry", h.handleTelemetry)
}

func (h statusRoutes) handleHealth(w http.ResponseWriter, _ *http.Request) {
	site := h.a.siteConfig()
	caps := buildAgentCapabilities(h.a)
	writeJSON(w, map[string]any{
		"ok":           true,
		"mode":         "live",
		"host":         site.HostDisplayName(),
		"version":      AgentVersion,
		"platformMode": caps.PlatformMode,
		"authMode":     site.EffectiveAuthMode(),
	})
}

func (h statusRoutes) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, buildAgentCapabilities(h.a))
}

func (h statusRoutes) handleFloorplanPins(w http.ResponseWriter, r *http.Request) {
	a := h.a
	defaultPins := FloorplanPins{
		Living:  FloorplanPoint{X: 3580, Y: 9650},
		Bedroom: FloorplanPoint{X: 8050, Y: 3150},
	}
	switch r.Method {
	case http.MethodGet:
		a.ops.mu.Lock()
		b, err := os.ReadFile(floorplanPinsFilePath(a.life.cfg.DataDir))
		a.ops.mu.Unlock()
		if err != nil {
			writeJSON(w, map[string]any{"ok": true, "pins": defaultPins, "isDefault": true})
			return
		}
		var saved FloorplanPins
		if jsonErr := json.Unmarshal(b, &saved); jsonErr != nil ||
			saved.Living.X <= 0 || saved.Living.Y <= 0 || saved.Bedroom.X <= 0 || saved.Bedroom.Y <= 0 {
			writeJSON(w, map[string]any{"ok": true, "pins": defaultPins, "isDefault": true})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "pins": saved, "isDefault": false})
	case http.MethodPost:
		var rawPins map[string]FloorplanPoint
		if err := decodeJSONBody(w, r, &rawPins, 4096); err != nil {
			writeDecodeJSONError(w, err, "bad json")
			return
		}
		clamp := func(v, lo, hi int) int {
			if v < lo {
				return lo
			}
			if v > hi {
				return hi
			}
			return v
		}
		clampPt := func(p FloorplanPoint) FloorplanPoint {
			return FloorplanPoint{
				X: clamp(p.X, 150, 10500),
				Y: clamp(p.Y, 150, 13050),
			}
		}
		body := defaultPins
		a.ops.mu.Lock()
		if prevRaw, err := os.ReadFile(floorplanPinsFilePath(a.life.cfg.DataDir)); err == nil {
			var prev FloorplanPins
			if json.Unmarshal(prevRaw, &prev) == nil && prev.Living.X > 0 && prev.Living.Y > 0 {
				body = prev
			}
		}
		a.ops.mu.Unlock()
		if pt, ok := rawPins["living"]; ok {
			body.Living = clampPt(pt)
		} else {
			for k, pt := range rawPins {
				if k != "bedroom" && k != "host" && k != "modem" && (pt.X > 0 || pt.Y > 0) {
					body.Living = clampPt(pt)
					break
				}
			}
		}
		if pt, ok := rawPins["bedroom"]; ok {
			body.Bedroom = clampPt(pt)
		} else if body.Bedroom.X <= 0 || body.Bedroom.Y <= 0 {
			body.Bedroom = body.Living
		}
		if pt, ok := rawPins["host"]; ok && (pt.X > 0 || pt.Y > 0) {
			clamped := clampPt(pt)
			body.Host = &clamped
		}
		if pt, ok := rawPins["modem"]; ok && (pt.X > 0 || pt.Y > 0) {
			clamped := clampPt(pt)
			body.Modem = &clamped
		}
		raw, _ := json.MarshalIndent(body, "", "  ")
		a.ops.mu.Lock()
		saveErr := atomicWriteFile(floorplanPinsFilePath(a.life.cfg.DataDir), raw, 0o644)
		a.ops.mu.Unlock()
		if saveErr != nil {
			log.Printf("floorplan: save pins failed: %v", saveErr)
			writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "保存点位失败")
			return
		}
		writeJSON(w, map[string]any{"ok": true, "pins": body})
	default:
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
	}
}

func (h statusRoutes) handlePortsHistory(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	if a.sub.portHistory == nil {
		writeJSON(w, PortHistoryResponse{OK: false, StepSec: portHistoryStepSec, Ports: []PortHistorySeries{}})
		return
	}
	writeJSON(w, a.sub.portHistory.Snapshot())
}

func (h statusRoutes) handleRadios(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	// Overview reads the last successful background sample only. Never
	// query the AP or load radio history on behalf of a dashboard.
	if r.URL.Query().Get("cached") == "1" {
		radios := []RadioTelemetry{}
		a.wireless.mu.Lock()
		if time.Since(a.wireless.radiosSampled) < 10*time.Minute {
			radios = append(radios, a.wireless.cachedRadios...)
		}
		a.wireless.mu.Unlock()
		writeJSON(w, map[string]any{"ok": len(radios) > 0, "radios": radios})
		return
	}
	force := r.URL.Query().Get("refresh") == "1"
	radios, updatedAt := a.refreshRadios(force)
	if radios == nil {
		radios = []RadioTelemetry{}
	}
	var history []RadioHistoryPoint
	if a.sub.radioHistory != nil {
		history = a.sub.radioHistory.Snapshot()
	}
	if history == nil {
		history = []RadioHistoryPoint{}
	}
	site := a.siteConfig()
	source := site.PrimaryAPSourceLabel()
	if isFNOSPlatform(site) && site.MiWiFi.Enabled {
		name := site.MiWiFi.RouterName
		if name == "" {
			name = "Gateway Router"
		}
		if site.GatewayIP != "" {
			source = name + " (" + site.GatewayIP + ") / MiWiFi API"
		} else {
			source = name + " / MiWiFi API"
		}
	}
	writeJSON(w, map[string]any{
		"ok":        len(radios) > 0,
		"source":    source,
		"updatedAt": updatedAt,
		"radios":    radios,
		"history":   history,
	})
}

func (h statusRoutes) handleTelemetry(w http.ResponseWriter, r *http.Request) {
	cached := h.a.ensureTelemetryCached()
	if cached == nil {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "telemetry unavailable")
		return
	}
	compact := r.URL.Query().Get("compact") == "1"
	wantGzip := r.Method != http.MethodHead && r.Header.Get("Range") == "" && acceptsGzip(r)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "Accept-Encoding")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.URL.Query().Get("history") == "1" && cached.history != nil {
		snap := *cached.history
		if compact {
			snap = compactTelemetry(snap)
		}
		payload := marshalTelemetry(snap)
		if wantGzip {
			w.Header().Set("Content-Encoding", "gzip")
			payload = gzipBytes(payload)
		}
		_, _ = w.Write(payload)
		return
	}
	payload := cached.render(compact, wantGzip)
	if len(payload) == 0 {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "telemetry unavailable")
		return
	}
	if wantGzip {
		w.Header().Set("Content-Encoding", "gzip")
	}
	_, _ = w.Write(payload)
}
