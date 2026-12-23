package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"homelab-agent/internal/httpx"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/store"
)

type floorplanRoutes struct{ a *Agent }

func (h floorplanRoutes) readFloorplanPins() (FloorplanPins, bool) {
	a := h.a
	defaultPins := FloorplanPins{
		Living:  FloorplanPoint{X: 3580, Y: 9650},
		Bedroom: FloorplanPoint{X: 8050, Y: 3150},
	}
	a.ops.mu.Lock()
	b, err := os.ReadFile(floorplanPinsFilePath(a.life.cfg.DataDir))
	a.ops.mu.Unlock()
	if err != nil {
		return defaultPins, true
	}
	var saved FloorplanPins
	if jsonErr := json.Unmarshal(b, &saved); jsonErr != nil ||
		saved.Living.X <= 0 || saved.Living.Y <= 0 || saved.Bedroom.X <= 0 || saved.Bedroom.Y <= 0 {
		return defaultPins, true
	}
	return saved, false
}

func (h floorplanRoutes) currentRadioTxPowers() (tx5g int, tx24g int) {
	a := h.a
	tx5g, tx24g = 31, 28
	a.wireless.mu.Lock()
	defer a.wireless.mu.Unlock()
	for _, r := range a.wireless.cachedRadios {
		if r.TxPowerDbm <= 0 {
			continue
		}
		if r.Iface == "wl0" || strings.Contains(r.Band, "5") {
			tx5g = r.TxPowerDbm
		} else if r.Iface == "wl1" || strings.Contains(r.Band, "2.4") {
			tx24g = r.TxPowerDbm
		}
	}
	return tx5g, tx24g
}

func randomSurveyID(now time.Time) string {
	var buf [4]byte
	_, _ = rand.Read(buf[:])
	return fmt.Sprintf("sv_%d_%s", now.UnixMilli(), hex.EncodeToString(buf[:]))
}

func medianInt(vals []int) int {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]int(nil), vals...)
	sort.Ints(cp)
	return cp[len(cp)/2]
}

func clampFloorplanCoord(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (h floorplanRoutes) sampleStationSignal(ctx context.Context, ifname, mac string) (apStationSample, bool) {
	if h.a.wireless.sampleAPStation != nil {
		return h.a.wireless.sampleAPStation(ctx, ifname, mac)
	}
	return fetchXiaomiAPSingleIfaceSample(ctx, ifname, mac)
}

func (h floorplanRoutes) register(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/floorplan/config", h.handleFloorplanConfig)
	mux.HandleFunc("/api/v1/floorplan/surveys/capture", h.handleFloorplanSurveyCapture)
	mux.HandleFunc("/api/v1/floorplan/surveys", h.handleFloorplanSurveys)
	mux.HandleFunc("/api/v1/floorplan/presence", h.handleFloorplanPresence)
	mux.HandleFunc("/api/v1/floorplan/surveys/mark-moved", h.handleFloorplanSurveysMarkMoved)
}

func (h floorplanRoutes) handleFloorplanConfig(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	pins, isDefault := h.readFloorplanPins()
	tx5g, tx24g := h.currentRadioTxPowers()
	var surveys []store.FloorplanSurveyRow
	if a.sub.db != nil {
		if list, err := a.sub.db.ListFloorplanSurveys(r.Context()); err == nil {
			surveys = list
		}
	}
	if surveys == nil {
		surveys = []store.FloorplanSurveyRow{}
	}
	writeJSON(w, map[string]any{
		"ok":            true,
		"pins":          pins,
		"isDefault":     isDefault,
		"txPower5gDbm":  tx5g,
		"txPower24gDbm": tx24g,
		"surveys":       surveys,
	})
}

func (h floorplanRoutes) resolveFloorplanSurveyTarget(w http.ResponseWriter, r *http.Request, reqClientMAC string) (target *ClientTelemetry, mac, ifname, band string, ok bool) {
	a := h.a
	// Resolve target client either by explicit MAC or by caller LAN IP.
	reqMAC := strings.ToUpper(strings.TrimSpace(reqClientMAC))
	callerIP := clientIP(r)

	a.cache.mu.RLock()
	clients := append([]ClientTelemetry(nil), a.cache.cachedClients...)
	a.cache.mu.RUnlock()

	a.wireless.mu.Lock()
	apMap := make(map[string]apClientInfo, len(a.wireless.apClients))
	for k, v := range a.wireless.apClients {
		apMap[k] = v
	}
	a.wireless.mu.Unlock()

	if reqMAC != "" {
		for i := range clients {
			if strings.ToUpper(clients[i].MAC) == reqMAC {
				target = &clients[i]
				break
			}
		}
	} else if callerIP != "" {
		for i := range clients {
			if clients[i].IP == callerIP {
				target = &clients[i]
				break
			}
		}
	}

	if target == nil || target.MAC == "" || target.Band == "wired" {
		writeAPIError(w, http.StatusConflict, httpx.CodeSelectClient, "未能自动匹配当前无线手机（可能经由 Tailscale 或代理访问），请先在上方选择你的测试手机")
		return nil, "", "", "", false
	}

	mac = strings.ToUpper(strings.TrimSpace(target.MAC))
	site := a.siteConfig()
	// Never treat configured infrastructure / AP nodes as a user Walk-Test device.
	if site.IsInfraMAC(mac) {
		writeAPIError(w, http.StatusConflict, httpx.CodeInvalidDevice, "不能选择路由器节点自身作为点测终端")
		return nil, "", "", "", false
	}

	apInfo, hasAP := apMap[mac]
	isMeshSat := site.IsMeshUplinkNode(target.UplinkNode) || (hasAP && site.IsMeshUplinkNode(apInfo.UplinkNode))
	if isMeshSat {
		writeAPIError(w, http.StatusConflict, httpx.CodeBedroomAP, "当前设备连在副节点 Mesh AP，暂无法读取单机实时信号，请靠近主 AP 或稍后重试")
		return nil, "", "", "", false
	}

	if hasAP {
		ifname = apInfo.Ifname
	}
	if ifname == "" {
		if configured := site.FindRadioIfaceBySSID(target.SSID); configured != "" {
			ifname = configured
		} else {
			switch target.Band {
			case "5g":
				ifname = "wl0"
			case "2.4g":
				ifname = "wl1"
			}
		}
	}
	switch ifname {
	case "wl0", "wl16":
		band = "5g"
	case "wl1", "wl17":
		band = "2.4g"
	default:
		writeAPIError(w, http.StatusConflict, httpx.CodeUnsupportedIface, "未检测到该设备在主 AP 的无线关联，请确认已连上家庭 Wi-Fi 后重试")
		return nil, "", "", "", false
	}
	return target, mac, ifname, band, true
}

func (h floorplanRoutes) sampleFloorplanStation(ctx context.Context, ifname, mac, fallbackSSID string) (rssiVals, noiseVals, snrVals []int, txPower int, liveSSID string, canceled bool) {
	// Take 3 quick samples over ~0.9s to suppress single-tick jitter and detect mid-sample roaming.
	const sampleCount = 3
	rssiVals = make([]int, 0, sampleCount)
	noiseVals = make([]int, 0, sampleCount)
	snrVals = make([]int, 0, sampleCount)
	liveSSID = fallbackSSID

	for i := 0; i < sampleCount; i++ {
		if i > 0 {
			delay := 420 * time.Millisecond
			if h.a.wireless.sampleAPStation != nil {
				delay = 5 * time.Millisecond
			}
			select {
			case <-ctx.Done():
				return nil, nil, nil, 0, "", true
			case <-time.After(delay):
			}
		}
		s, ok := h.sampleStationSignal(ctx, ifname, mac)
		if !ok {
			continue
		}
		rssiVals = append(rssiVals, s.RSSIDbm)
		if s.NoiseDbm < 0 {
			noiseVals = append(noiseVals, s.NoiseDbm)
		}
		if s.SNRDb > 0 {
			snrVals = append(snrVals, s.SNRDb)
		}
		if s.TxPowerDbm > 0 {
			txPower = s.TxPowerDbm
		}
		if s.SSID != "" {
			liveSSID = s.SSID
		}
	}
	return rssiVals, noiseVals, snrVals, txPower, liveSSID, false
}

func (h floorplanRoutes) handleFloorplanSurveyCapture(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	if isFNOSPlatform(a.siteConfig()) {
		writeUnsupportedPlatform(w, "当前主路由未暴露单机实时 Wi-Fi 信号接口，不支持走点采样")
		return
	}
	var req struct {
		X         int    `json:"x"`
		Y         int    `json:"y"`
		ClientMAC string `json:"clientMac"`
	}
	if err := decodeJSONBody(w, r, &req, 4096); err != nil {
		writeDecodeJSONError(w, err, "bad json")
		return
	}
	xMm := clampFloorplanCoord(req.X, 150, 10500)
	yMm := clampFloorplanCoord(req.Y, 150, 13050)

	// Serialize Walk-Test SSH sampling and rate-limit to protect the primary AP SSH daemon.
	a.wireless.surveyMu.Lock()
	defer a.wireless.surveyMu.Unlock()
	if !a.wireless.lastSurveyAt.IsZero() && time.Since(a.wireless.lastSurveyAt) < 1800*time.Millisecond {
		writeAPIError(w, http.StatusTooManyRequests, httpx.CodeRateLimited, "采样过于频繁，请间隔 2 秒再点测")
		return
	}

	target, mac, ifname, band, ok := h.resolveFloorplanSurveyTarget(w, r, req.ClientMAC)
	if !ok {
		return
	}

	rssiVals, noiseVals, snrVals, txPower, liveSSID, canceled := h.sampleFloorplanStation(r.Context(), ifname, mac, target.SSID)
	if canceled {
		return
	}

	a.wireless.lastSurveyAt = time.Now()
	if len(rssiVals) < 2 {
		writeAPIError(w, http.StatusConflict, httpx.CodeRoamed, "采样期间设备不在主 AP 关联表内（可能刚漫游到副节点 Mesh AP 或断开），请原地重试")
		return
	}

	if txPower == 0 {
		tx5g, tx24g := h.currentRadioTxPowers()
		if band == "5g" {
			txPower = tx5g
		} else {
			txPower = tx24g
		}
	}

	pins, _ := h.readFloorplanPins()
	now := time.Now()
	samplesJSON, _ := json.Marshal(rssiVals)
	name := target.Alias
	if name == "" {
		name = target.Hostname
	}
	if name == "" {
		name = target.IP
	}

	uplinkNode := ""
	if ap, ok := a.siteConfig().PrimaryAP(); ok {
		uplinkNode = ap.ID
	}
	row := store.FloorplanSurveyRow{
		ID:          randomSurveyID(now),
		XMm:         xMm,
		YMm:         yMm,
		Band:        band,
		UplinkNode:  uplinkNode,
		Ifname:      ifname,
		SSID:        liveSSID,
		RSSIDbm:     medianInt(rssiVals),
		NoiseDbm:    medianInt(noiseVals),
		SNRDb:       medianInt(snrVals),
		TxPowerDbm:  txPower,
		ClientMAC:   mac,
		ClientName:  name,
		SamplesJSON: string(samplesJSON),
		APXMm:       pins.Living.X,
		APYMm:       pins.Living.Y,
		Stale:       false,
		MeasuredAt:  now.Unix(),
	}

	if a.sub.db != nil {
		if err := a.sub.db.InsertFloorplanSurvey(r.Context(), row); err != nil {
			log.Printf("floorplan: insert survey failed: %v", err)
			writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "保存点测记录失败")
			return
		}
	}
	a.recordAudit("operation", "info", "采集平面图信号点测", map[string]string{
		"id": row.ID, "band": band, "mac": mac, "client": requestClientIP(r),
	})
	writeJSON(w, map[string]any{"ok": true, "survey": row})
}

func (h floorplanRoutes) handleFloorplanSurveys(w http.ResponseWriter, r *http.Request) {
	a := h.a
	switch r.Method {
	case http.MethodGet:
		var surveys []store.FloorplanSurveyRow
		if a.sub.db != nil {
			if list, err := a.sub.db.ListFloorplanSurveys(r.Context()); err == nil {
				surveys = list
			}
		}
		if surveys == nil {
			surveys = []store.FloorplanSurveyRow{}
		}
		writeJSON(w, map[string]any{"ok": true, "surveys": surveys})
	case http.MethodDelete:
		if a.sub.db == nil {
			writeJSON(w, map[string]any{"ok": true, "deleted": 0})
			return
		}
		if r.URL.Query().Get("all") == "1" {
			n, err := a.sub.db.ClearFloorplanSurveys(r.Context())
			if err != nil {
				log.Printf("floorplan: clear surveys failed: %v", err)
				writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "清空点测记录失败")
				return
			}
			a.recordAudit("operation", "info", "清空平面图点测记录", map[string]string{
				"deleted": fmt.Sprintf("%d", n), "client": requestClientIP(r),
			})
			writeJSON(w, map[string]any{"ok": true, "deleted": n})
			return
		}
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "missing id")
			return
		}
		n, err := a.sub.db.DeleteFloorplanSurvey(r.Context(), id)
		if err != nil {
			log.Printf("floorplan: delete survey %s failed: %v", id, err)
			writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "删除点测记录失败")
			return
		}
		a.recordAudit("operation", "info", "删除平面图点测记录", map[string]string{
			"id": id, "deleted": fmt.Sprintf("%d", n), "client": requestClientIP(r),
		})
		writeJSON(w, map[string]any{"ok": true, "deleted": n})
	default:
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
	}
}

func (h floorplanRoutes) handleFloorplanPresence(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, readFloorplanPresence(r.Context(), h.a))
}

func (h floorplanRoutes) handleFloorplanSurveysMarkMoved(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var n int64
	if a.sub.db != nil {
		var err error
		n, err = a.sub.db.MarkFloorplanSurveysStale(r.Context())
		if err != nil {
			log.Printf("floorplan: mark surveys stale failed: %v", err)
			writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "标记点测记录过期失败")
			return
		}
	}
	a.recordAudit("operation", "info", "标记平面图点测记录过期", map[string]string{
		"marked": fmt.Sprintf("%d", n), "client": requestClientIP(r),
	})
	writeJSON(w, map[string]any{"ok": true, "marked": n})
}
