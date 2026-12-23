package hardware

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAddBluetoothNamesModernAndLegacyAreaID(t *testing.T) {
	cases := []struct {
		name      string
		areaJSON  string
		wantRoom1 string
		wantRoom2 string
	}{
		{
			name:      "modern id field",
			areaJSON:  `{"data":{"areas":[{"id":"zone_a","name":"Zone-A"},{"id":"zone_b","name":"Zone-B"}]}}`,
			wantRoom1: "Zone-A",
			wantRoom2: "Zone-B",
		},
		{
			name:      "legacy area_id field",
			areaJSON:  `{"data":{"areas":[{"area_id":"zone_a","name":"Zone-A"},{"area_id":"zone_b","name":"Zone-B"}]}}`,
			wantRoom1: "Zone-A",
			wantRoom2: "Zone-B",
		},
		{
			name:      "mixed id preferred over area_id",
			areaJSON:  `{"data":{"areas":[{"id":"zone_a","area_id":"old_a","name":"Zone-A"},{"area_id":"zone_b","name":"Zone-B"}]}}`,
			wantRoom1: "Zone-A",
			wantRoom2: "Zone-B",
		},
	}

	devicesJSON := `{"data":{"devices":[
		{"identifiers":[["xiaomi_home","cn_900000902"]],"name":"Plug","area_id":"zone_a","model":"plug.test"},
		{"identifiers":[["xiaomi_home","cn_blt_fixture01"]],"name":"Sensor","area_id":"zone_b"}
	]}}`

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "core.device_registry"), []byte(devicesJSON), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "core.area_registry"), []byte(tc.areaJSON), 0o600); err != nil {
				t.Fatal(err)
			}
			snap := BTSnapshot{
				Available: true,
				Devices: []BTDevice{
					{DID: "900000902"},
					{DID: "blt.fixture01"},
				},
			}
			AddBluetoothNames(&snap, dir)
			if snap.Devices[0].Room != tc.wantRoom1 || snap.Devices[0].Name != "Plug" {
				t.Fatalf("device 0 mismatch: %+v", snap.Devices[0])
			}
			if snap.Devices[1].Room != tc.wantRoom2 || snap.Devices[1].Name != "Sensor" {
				t.Fatalf("device 1 mismatch: %+v", snap.Devices[1])
			}
		})
	}
}
