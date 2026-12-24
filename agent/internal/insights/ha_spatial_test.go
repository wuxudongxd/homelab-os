package insights

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"homelab-agent/internal/config"
	_ "modernc.org/sqlite"
)

func createTestHARecorderDB(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "home-assistant_v2.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	schema := `
	CREATE TABLE states_meta (metadata_id INTEGER PRIMARY KEY, entity_id TEXT UNIQUE);
	CREATE TABLE state_attributes (attributes_id INTEGER PRIMARY KEY, shared_attrs TEXT);
	CREATE TABLE states (
		state_id INTEGER PRIMARY KEY,
		metadata_id INTEGER,
		state TEXT,
		attributes_id INTEGER,
		last_changed_ts REAL,
		last_updated_ts REAL
	);
	`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}

	metas := []struct {
		id  int
		eid string
	}{
		{1, "binary_sensor.entry_door_1"},
		{2, "sensor.entry_door_1_lux"},
		{3, "light.room_a_ceiling"},
		{4, "switch.room_b_heater_plug"},
		{5, "sensor.room_b_heater_power"},
		{6, "sensor.room_b_heater_energy"},
		{7, "sensor.room_b_heater_temp"},
		{8, "switch.gateway_led"},
		{9, "sensor.door_lock_1_battery"},
		{10, "sensor.room_a_sensor_batt"},
		{11, "sensor.room_a_temp"},
		{12, "sensor.door_lock_1_battery_charging"},
		{13, "sensor.kitchen_fryer_status"},
		{14, "sensor.kitchen_fryer_left_time"},
		{15, "sensor.kitchen_cooker_status"},
		{16, "sensor.kitchen_cooker_left_time"},
	}
	for _, m := range metas {
		if _, err := db.Exec(`INSERT INTO states_meta(metadata_id, entity_id) VALUES(?, ?)`, m.id, m.eid); err != nil {
			t.Fatal(err)
		}
	}

	attrs := []struct {
		id   int
		json string
	}{
		{1, `{"friendly_name":"Door Lock Battery","device_class":"battery","unit_of_measurement":"%"}`},
		{2, `{"friendly_name":"Room A Sensor","device_class":"battery","unit_of_measurement":"%"}`},
		{3, `{"friendly_name":"Room A Temperature","device_class":"temperature","unit_of_measurement":"°C"}`},
		{4, `{"unit_of_measurement":"min"}`},
	}
	for _, a := range attrs {
		if _, err := db.Exec(`INSERT INTO state_attributes(attributes_id, shared_attrs) VALUES(?, ?)`, a.id, a.json); err != nil {
			t.Fatal(err)
		}
	}

	rows := []struct {
		sid, mid int
		state    string
		aid      any
		ts       float64
	}{
		{1, 1, "on", nil, 1700000100},
		{2, 2, "120", nil, 1700000105},
		{3, 3, "on", nil, 1700000110},
		{4, 4, "on", nil, 1700000120},
		{5, 5, "1850.4", nil, 1700000125},
		{6, 6, "4.25", nil, 1700000126},
		{7, 7, "62.5", nil, 1700000127},
		{8, 8, "off", nil, 1700000130},
		{9, 9, "12", 1, 1700000140},
		{10, 10, "84", 2, 1700000141},
		{11, 11, "23.5", 3, 1700000142},
		{12, 12, "off", nil, 1700000143},
		{13, 13, "关机中", nil, 1700000144},
		{14, 14, "29", 4, 1700000144},
		{15, 15, "烹饪中", nil, 1700000145},
		{16, 16, "15", 4, 1700000145},
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO states(state_id, metadata_id, state, attributes_id, last_changed_ts, last_updated_ts) VALUES(?,?,?,?,?,?)`,
			r.sid, r.mid, r.state, r.aid, r.ts, r.ts); err != nil {
			t.Fatal(err)
		}
	}
	return dbPath
}

func TestQueryHASpatialDevicesBatteriesAndRouterLed(t *testing.T) {
	dbPath := createTestHARecorderDB(t)
	site := config.Default()
	site.GatewaySecurity.HAWebURL = "https://ha.example.com"
	site.GatewaySecurity.LowBatteryPct = 20
	site.SpatialDevices = []config.SpatialDeviceConfig{
		{
			ID:          "door-entry",
			Name:        "Entry Door",
			Kind:        "door",
			RoomID:      "entry",
			XMm:         1000,
			YMm:         2000,
			StateEntity: "binary_sensor.entry_door_1",
			LuxEntity:   "sensor.entry_door_1_lux",
		},
		{
			ID:          "light-a",
			Name:        "Room A Light",
			Kind:        "light",
			RoomID:      "room-a",
			StateEntity: "light.room_a_ceiling",
		},
		{
			ID:           "heater-b",
			Name:         "Room B Heater",
			Kind:         "power-plug",
			RoomID:       "room-b",
			StateEntity:  "switch.room_b_heater_plug",
			PowerEntity:  "sensor.room_b_heater_power",
			EnergyEntity: "sensor.room_b_heater_energy",
			TempEntity:   "sensor.room_b_heater_temp",
			WarnPowerW:   1500,
			WarnTempC:    55,
		},
		{
			ID:          "router-led",
			Name:        "Router LED",
			Kind:        "router-led",
			StateEntity: "switch.gateway_led",
		},
		{
			ID:             "fryer-off",
			Name:           "Air Fryer",
			Kind:           "appliance",
			StateEntity:    "sensor.kitchen_fryer_status",
			LeftTimeEntity: "sensor.kitchen_fryer_left_time",
		},
		{
			ID:             "cooker-on",
			Name:           "Rice Cooker",
			Kind:           "appliance",
			StateEntity:    "sensor.kitchen_cooker_status",
			LeftTimeEntity: "sensor.kitchen_cooker_left_time",
		},
	}
	site.Normalize()

	got := QueryHASpatial(context.Background(), dbPath, "", site)
	if !got.OK {
		t.Fatalf("expected OK=true, got %+v", got)
	}
	if got.HAURL != "https://ha.example.com" {
		t.Fatalf("expected HAURL, got %q", got.HAURL)
	}
	if got.RouterLedOn == nil || *got.RouterLedOn != false {
		t.Fatalf("expected RouterLedOn=false, got %v", got.RouterLedOn)
	}
	if len(got.Devices) != 6 {
		t.Fatalf("expected 6 spatial devices, got %d", len(got.Devices))
	}
	if got.Devices[4].Active || got.Devices[4].LeftTime != "" {
		t.Fatalf("inactive appliance must omit stale leftTime, got %+v", got.Devices[4])
	}
	if !got.Devices[5].Active || got.Devices[5].LeftTime != "15 min" {
		t.Fatalf("active appliance must include leftTime unit, got %+v", got.Devices[5])
	}
	if !got.Devices[0].Active || got.Devices[0].Illumination != "120 lx" {
		t.Fatalf("unexpected door status: %+v", got.Devices[0])
	}
	heater := got.Devices[2]
	if !heater.Active || !heater.WarnPower || !heater.WarnTemp || heater.PowerW == nil || *heater.PowerW != 1850.4 || heater.EnergyKwh == nil || *heater.EnergyKwh != 4.25 || heater.TempC == nil || *heater.TempC != 62.5 {
		t.Fatalf("unexpected heater plug status: %+v", heater)
	}

	if len(got.Batteries) != 2 {
		t.Fatalf("expected 2 batteries (excluding temp & charging noise), got %+v", got.Batteries)
	}
	if got.Batteries[0].BatteryPct != 12 || !got.Batteries[0].Low || got.Batteries[0].Name != "Door Lock Battery" {
		t.Fatalf("unexpected lowest battery: %+v", got.Batteries[0])
	}
	if got.Batteries[1].BatteryPct != 84 || got.Batteries[1].Low {
		t.Fatalf("unexpected second battery: %+v", got.Batteries[1])
	}
}

func TestQueryHASpatialMissingDBGraceful(t *testing.T) {
	got := QueryHASpatial(context.Background(), "/nonexistent/path/ha.db", "", config.Default())
	if got.OK || got.Devices == nil || got.Batteries == nil {
		t.Fatalf("expected non-nil empty slices and OK=false, got %+v", got)
	}
}
