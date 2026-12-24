package insights

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/config"
)

// SpatialDeviceStatus is the read-only floorplan spatial status for a configured HA entity group.
type SpatialDeviceStatus struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Kind         string   `json:"kind"` // "door" | "light" | "climate" | "power-plug" | "appliance" | "speaker" | "router-led"
	RoomID       string   `json:"roomId,omitempty"`
	XMm          int      `json:"xMm,omitempty"`
	YMm          int      `json:"yMm,omitempty"`
	State        string   `json:"state"`
	Active       bool     `json:"active"`
	PowerW       *float64 `json:"powerW,omitempty"`
	EnergyKwh    *float64 `json:"energyKwh,omitempty"`
	TempC        *float64 `json:"tempC,omitempty"`
	BatteryPct   *int     `json:"batteryPct,omitempty"`
	Illumination string   `json:"illumination,omitempty"`
	LeftTime     string   `json:"leftTime,omitempty"`
	WarnPower    bool     `json:"warnPower,omitempty"`
	WarnTemp     bool     `json:"warnTemp,omitempty"`
	UpdatedAt    int64    `json:"updatedAt,omitempty"`
}

// SpatialBatteryItem represents a single Home Assistant battery sensor reading.
type SpatialBatteryItem struct {
	ID         string `json:"id"`
	EntityID   string `json:"entityId"`
	Name       string `json:"name"`
	BatteryPct int    `json:"batteryPct"`
	Low        bool   `json:"low"`
	UpdatedAt  int64  `json:"updatedAt,omitempty"`
}

// FloorplanSpatialPayload is returned by GET /api/v1/floorplan/spatial.
type FloorplanSpatialPayload struct {
	OK          bool                  `json:"ok"`
	Source      string                `json:"source"`
	UpdatedAt   int64                 `json:"updatedAt"`
	HAURL       string                `json:"haUrl,omitempty"`
	Devices     []SpatialDeviceStatus `json:"devices"`
	Batteries   []SpatialBatteryItem  `json:"batteries"`
	RouterLedOn *bool                 `json:"routerLedOn,omitempty"`
}

type haLatestRow struct {
	state string
	attrs map[string]any
	ts    int64
}

func readLatestHAStateWithAttrs(ctx context.Context, db *sql.DB, metaID int64) (haLatestRow, bool) {
	var st, rawAttrs sql.NullString
	var chg, upd sql.NullFloat64
	err := db.QueryRowContext(ctx, `
		SELECT s.state, s.last_changed_ts, s.last_updated_ts, sa.shared_attrs
		FROM states s
		LEFT JOIN state_attributes sa ON s.attributes_id = sa.attributes_id
		WHERE s.metadata_id = ?
		ORDER BY s.state_id DESC
		LIMIT 1
	`, metaID).Scan(&st, &chg, &upd, &rawAttrs)
	if err != nil {
		// Fallback for minimal recorder schemas without state_attributes.
		state, ts, ok := readLatestHAState(ctx, db, metaID)
		if !ok {
			return haLatestRow{}, false
		}
		return haLatestRow{state: state, ts: ts}, true
	}
	if !st.Valid {
		return haLatestRow{}, false
	}
	tsF := upd.Float64
	if chg.Valid && chg.Float64 > 0 && tsF <= 0 {
		tsF = chg.Float64
	}
	row := haLatestRow{
		state: strings.TrimSpace(st.String),
		ts:    int64(math.Round(tsF)),
	}
	if rawAttrs.Valid && strings.TrimSpace(rawAttrs.String) != "" {
		var parsed map[string]any
		if uerr := json.Unmarshal([]byte(rawAttrs.String), &parsed); uerr == nil {
			row.attrs = parsed
		}
	}
	return row, true
}

func parseHAFloat(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	low := strings.ToLower(s)
	if low == "unknown" || low == "unavailable" || low == "none" || low == "null" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func attrFloat(attrs map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		val, ok := attrs[k]
		if !ok || val == nil {
			continue
		}
		switch t := val.(type) {
		case float64:
			if !math.IsNaN(t) && !math.IsInf(t, 0) {
				return t, true
			}
		case string:
			if f, ok := parseHAFloat(t); ok {
				return f, true
			}
		}
	}
	return 0, false
}

func attrString(attrs map[string]any, key string) string {
	if attrs == nil {
		return ""
	}
	if s, ok := attrs[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func roundSpatial1(v float64) float64 {
	return math.Round(v*10) / 10
}

func roundSpatial2(v float64) float64 {
	return math.Round(v*100) / 100
}

func isSpatialActive(kind, state string, powerW *float64) bool {
	low := strings.ToLower(strings.TrimSpace(state))
	if low == "" || low == "unavailable" || low == "unknown" {
		return false
	}
	switch kind {
	case "door":
		return low == "on" || low == "open"
	case "light", "router-led":
		return low == "on"
	case "power-plug":
		return low == "on" || (powerW != nil && *powerW >= 5)
	case "climate":
		return low != "off" || (powerW != nil && *powerW >= 15)
	case "speaker":
		return low == "playing" || low == "buffering"
	case "appliance":
		switch low {
		case "off", "idle", "standby", "paused", "completed", "finish", "finished", "stop", "stopped", "0":
			return powerW != nil && *powerW >= 10
		default:
			for _, idleToken := range []string{"待机", "关机", "空闲", "关闭", "休眠", "已停止", "已完成"} {
				if strings.Contains(low, idleToken) {
					return powerW != nil && *powerW >= 10
				}
			}
			return true
		}
	default:
		return low == "on"
	}
}

func loadSpatialMetadata(ctx context.Context, db *sql.DB, wanted map[string]bool) (map[string]int64, []haMetaEntry) {
	metaByEntity := make(map[string]int64, len(wanted))
	sensorMetas := make([]haMetaEntry, 0, 128)

	rows, err := db.QueryContext(ctx, `SELECT metadata_id, entity_id FROM states_meta`)
	if err != nil {
		return metaByEntity, sensorMetas
	}
	defer rows.Close()
	for rows.Next() {
		var m haMetaEntry
		if err := rows.Scan(&m.id, &m.entityID); err != nil {
			continue
		}
		if wanted[m.entityID] {
			metaByEntity[m.entityID] = m.id
		}
		if strings.HasPrefix(m.entityID, "sensor.") {
			sensorMetas = append(sensorMetas, m)
		}
	}
	return metaByEntity, sensorMetas
}

func collectSpatialWantedEntities(devs []config.SpatialDeviceConfig) map[string]bool {
	wanted := make(map[string]bool, len(devs)*3)
	add := func(e string) {
		if e != "" {
			wanted[e] = true
		}
	}
	for _, d := range devs {
		add(d.StateEntity)
		add(d.PowerEntity)
		add(d.EnergyEntity)
		add(d.TempEntity)
		add(d.BatteryEntity)
		add(d.LuxEntity)
		add(d.LeftTimeEntity)
	}
	return wanted
}

func buildSpatialDevice(
	cfg config.SpatialDeviceConfig,
	readEntity func(entityID string) (haLatestRow, bool),
) (SpatialDeviceStatus, *bool) {
	stRow, stOK := readEntity(cfg.StateEntity)
	state := "unknown"
	var latestTS int64
	if stOK && stRow.state != "" {
		state = stRow.state
		latestTS = stRow.ts
	}
	bumpTS := func(ts int64) {
		if ts > latestTS {
			latestTS = ts
		}
	}

	dev := SpatialDeviceStatus{
		ID:     cfg.ID,
		Name:   cfg.Name,
		Kind:   cfg.Kind,
		RoomID: cfg.RoomID,
		XMm:    cfg.XMm,
		YMm:    cfg.YMm,
		State:  state,
	}

	if cfg.PowerEntity != "" {
		if r, ok := readEntity(cfg.PowerEntity); ok {
			bumpTS(r.ts)
			if f, fok := parseHAFloat(r.state); fok && f >= 0 {
				v := roundSpatial1(f)
				dev.PowerW = &v
			}
		}
	} else if stOK {
		if f, fok := attrFloat(stRow.attrs, "current_power_w", "power"); fok && f >= 0 {
			v := roundSpatial1(f)
			dev.PowerW = &v
		}
	}

	if cfg.EnergyEntity != "" {
		if r, ok := readEntity(cfg.EnergyEntity); ok {
			bumpTS(r.ts)
			if f, fok := parseHAFloat(r.state); fok && f >= 0 {
				v := roundSpatial2(f)
				dev.EnergyKwh = &v
			}
		}
	}

	if cfg.TempEntity != "" {
		if r, ok := readEntity(cfg.TempEntity); ok {
			bumpTS(r.ts)
			if f, fok := parseHAFloat(r.state); fok {
				v := roundSpatial1(f)
				dev.TempC = &v
			}
		}
	} else if stOK {
		if f, fok := attrFloat(stRow.attrs, "current_temperature", "temperature"); fok {
			v := roundSpatial1(f)
			dev.TempC = &v
		}
	}

	if cfg.BatteryEntity != "" {
		if r, ok := readEntity(cfg.BatteryEntity); ok {
			bumpTS(r.ts)
			if f, fok := parseHAFloat(r.state); fok && f >= 0 && f <= 100 {
				iv := int(math.Round(f))
				dev.BatteryPct = &iv
			}
		}
	}

	if cfg.LuxEntity != "" {
		if r, ok := readEntity(cfg.LuxEntity); ok {
			bumpTS(r.ts)
			low := strings.ToLower(r.state)
			if low != "" && low != "unknown" && low != "unavailable" {
				if f, fok := parseHAFloat(r.state); fok && f >= 0 {
					dev.Illumination = fmt.Sprintf("%d lx", int(math.Round(f)))
				} else {
					dev.Illumination = r.state
				}
			}
		}
	}

	dev.Active = isSpatialActive(cfg.Kind, dev.State, dev.PowerW)
	if cfg.LeftTimeEntity != "" {
		if r, ok := readEntity(cfg.LeftTimeEntity); ok {
			bumpTS(r.ts)
			low := strings.ToLower(r.state)
			if dev.Active && low != "" && low != "unknown" && low != "unavailable" && low != "0" && low != "0:00" {
				if _, fok := parseHAFloat(r.state); fok {
					if unit := attrString(r.attrs, "unit_of_measurement"); unit != "" {
						dev.LeftTime = r.state + " " + unit
					} else {
						dev.LeftTime = r.state
					}
				} else {
					dev.LeftTime = r.state
				}
			}
		}
	}
	if cfg.WarnPowerW > 0 && dev.PowerW != nil && *dev.PowerW >= cfg.WarnPowerW {
		dev.WarnPower = true
	}
	if cfg.WarnTempC > 0 && dev.TempC != nil && *dev.TempC >= cfg.WarnTempC {
		dev.WarnTemp = true
	}
	dev.UpdatedAt = latestTS

	var routerLed *bool
	if cfg.Kind == "router-led" {
		low := strings.ToLower(dev.State)
		if low == "on" || low == "off" {
			v := low == "on"
			routerLed = &v
		}
	}
	return dev, routerLed
}

func isBatteryMetadataNoise(entityID string) bool {
	low := strings.ToLower(entityID)
	for _, bad := range []string{"_charging", "_charge_state", "_state", "_health", "_voltage", "_temperature", "_low", "_power"} {
		if strings.HasSuffix(low, bad) {
			return true
		}
	}
	return false
}

func scanHABatteries(
	ctx context.Context,
	db *sql.DB,
	sensorMetas []haMetaEntry,
	configured map[string]string,
	lowPct int,
	rowCache map[int64]haLatestRow,
) []SpatialBatteryItem {
	// Prioritize configured battery entities and obvious battery entity names before scanning general sensors.
	prioritized := make([]haMetaEntry, 0, len(sensorMetas))
	rest := make([]haMetaEntry, 0, len(sensorMetas))
	for _, m := range sensorMetas {
		low := strings.ToLower(m.entityID)
		if _, isCfg := configured[m.entityID]; isCfg || strings.Contains(low, "battery") || strings.Contains(low, "_bat_") {
			prioritized = append(prioritized, m)
		} else {
			rest = append(rest, m)
		}
	}
	const maxGeneralSensorScan = 300
	if len(rest) > maxGeneralSensorScan {
		rest = rest[:maxGeneralSensorScan]
	}
	ordered := append(prioritized, rest...)

	items := make([]SpatialBatteryItem, 0, 16)
	seen := make(map[string]bool)
	for _, m := range ordered {
		if ctx.Err() != nil {
			break
		}
		if seen[m.entityID] || isBatteryMetadataNoise(m.entityID) {
			continue
		}
		row, ok := rowCache[m.id]
		if !ok {
			row, ok = readLatestHAStateWithAttrs(ctx, db, m.id)
			if ok {
				rowCache[m.id] = row
			}
		}
		if !ok {
			continue
		}
		dc := strings.ToLower(attrString(row.attrs, "device_class"))
		unit := strings.TrimSpace(attrString(row.attrs, "unit_of_measurement"))
		_, isCfg := configured[m.entityID]
		nameMatch := strings.Contains(strings.ToLower(m.entityID), "battery")
		if dc != "battery" && !isCfg && !(nameMatch && (unit == "%" || unit == "")) {
			continue
		}
		f, fok := parseHAFloat(row.state)
		if !fok || f < 0 || f > 100 {
			continue
		}
		pct := int(math.Round(f))
		name := configured[m.entityID]
		if name == "" {
			name = cleanBatteryDisplayName(sanitizeRegistryLabel(attrString(row.attrs, "friendly_name")))
		}
		if name == "" {
			name = strings.TrimPrefix(m.entityID, "sensor.")
		}
		seen[m.entityID] = true
		items = append(items, SpatialBatteryItem{
			ID:         strings.TrimPrefix(m.entityID, "sensor."),
			EntityID:   m.entityID,
			Name:       name,
			BatteryPct: pct,
			Low:        pct < lowPct,
			UpdatedAt:  row.ts,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].BatteryPct != items[j].BatteryPct {
			return items[i].BatteryPct < items[j].BatteryPct
		}
		return items[i].Name < items[j].Name
	})
	return items
}

func cleanBatteryDisplayName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	for _, marker := range []string{" 电池", " 电量"} {
		if idx := strings.Index(s, marker); idx > 0 {
			s = strings.TrimSpace(s[:idx])
		}
	}
	return s
}

// QueryHASpatial performs a read-only SQLite query against Home Assistant recorder DB
// to resolve configured spatial devices, battery levels, and router LED status.
func QueryHASpatial(ctx context.Context, dbPath, storageDir string, site *config.SiteConfig) FloorplanSpatialPayload {
	if site == nil {
		site = config.Default()
	}
	now := time.Now().Unix()
	empty := FloorplanSpatialPayload{
		OK:        false,
		Source:    "ha-recorder",
		UpdatedAt: now,
		HAURL:     site.GatewaySecurity.HAWebURL,
		Devices:   []SpatialDeviceStatus{},
		Batteries: []SpatialBatteryItem{},
	}
	if strings.TrimSpace(dbPath) == "" {
		return empty
	}
	if _, err := os.Stat(dbPath); err != nil {
		return empty
	}

	db, err := openHARecorderDB(dbPath)
	if err != nil {
		return empty
	}
	defer db.Close()

	qctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()

	wanted := collectSpatialWantedEntities(site.SpatialDevices)
	metaByEntity, sensorMetas := loadSpatialMetadata(qctx, db, wanted)
	rowCache := make(map[int64]haLatestRow, len(metaByEntity)+32)
	readEntity := func(entityID string) (haLatestRow, bool) {
		if entityID == "" {
			return haLatestRow{}, false
		}
		mid, ok := metaByEntity[entityID]
		if !ok {
			return haLatestRow{}, false
		}
		if cached, exists := rowCache[mid]; exists {
			return cached, true
		}
		row, ok := readLatestHAStateWithAttrs(qctx, db, mid)
		if ok {
			rowCache[mid] = row
		}
		return row, ok
	}

	configuredBat := make(map[string]string)
	devices := make([]SpatialDeviceStatus, 0, len(site.SpatialDevices))
	var routerLedOn *bool
	for _, cfg := range site.SpatialDevices {
		if cfg.BatteryEntity != "" {
			configuredBat[cfg.BatteryEntity] = cfg.Name
		}
		dev, led := buildSpatialDevice(cfg, readEntity)
		if led != nil {
			routerLedOn = led
		}
		devices = append(devices, dev)
	}

	// Best-effort HA device label lookup only when storageDir exists (non-fatal).
	_ = storageDir
	batteries := scanHABatteries(qctx, db, sensorMetas, configuredBat, site.EffectiveLowBatteryPct(), rowCache)

	return FloorplanSpatialPayload{
		OK:          true,
		Source:      "ha-recorder",
		UpdatedAt:   now,
		HAURL:       site.GatewaySecurity.HAWebURL,
		Devices:     devices,
		Batteries:   batteries,
		RouterLedOn: routerLedOn,
	}
}
