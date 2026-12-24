package hardware

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

func writeFixtureFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStorageResolverRecursiveLVMAndMdadmToNVMe(t *testing.T) {
	tmp := t.TempDir()
	sysRoot := filepath.Join(tmp, "sys")
	devRoot := filepath.Join(tmp, "dev")

	// Simulate /vol1 -> /dev/mapper/pool1-0 -> /dev/dm-0 -> md0 -> nvme0n1p3 -> nvme0n1
	// and /vol2 -> /dev/mapper/pool2-0 -> /dev/dm-1 -> md1 -> nvme1n1p1 -> nvme1n1
	if err := os.MkdirAll(filepath.Join(devRoot, "mapper"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"dm-0", "dm-1"} {
		writeFixtureFile(t, devRoot, f, "")
	}
	if err := os.Symlink(filepath.Join(devRoot, "dm-0"), filepath.Join(devRoot, "mapper", "pool1-0")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(devRoot, "dm-1"), filepath.Join(devRoot, "mapper", "pool2-0")); err != nil {
		t.Fatal(err)
	}

	writeFixtureFile(t, sysRoot, "block/dm-0/slaves/md0", "")
	writeFixtureFile(t, sysRoot, "block/md0/slaves/nvme0n1p3", "")
	writeFixtureFile(t, sysRoot, "block/nvme0n1/queue/rotational", "0\n")
	writeFixtureFile(t, sysRoot, "block/nvme0n1/device/model", "NVMe Model A 512GB\n")
	writeFixtureFile(t, sysRoot, "class/nvme/nvme0/hwmon2/temp1_input", "43000\n")
	writeFixtureFile(t, sysRoot, "class/nvme/nvme0/hwmon2/temp2_input", "46500\n")

	writeFixtureFile(t, sysRoot, "block/dm-1/slaves/md1", "")
	writeFixtureFile(t, sysRoot, "block/md1/slaves/nvme1n1p1", "")
	writeFixtureFile(t, sysRoot, "block/nvme1n1/queue/rotational", "0\n")
	writeFixtureFile(t, sysRoot, "block/nvme1n1/device/model", "NVMe Model B 1TB\n")
	writeFixtureFile(t, sysRoot, "class/nvme/nvme1/hwmon1/temp1_input", "38000\n")
	writeFixtureFile(t, sysRoot, "class/nvme/nvme1/hwmon1/temp2_input", "39500\n")
	writeFixtureFile(t, sysRoot, "class/nvme/nvme1/hwmon1/temp3_input", "41000\n")

	mountsPath := filepath.Join(tmp, "mounts")
	mountsText := strings.Join([]string{
		"/dev/nvme0n1p2 / ext4 rw 0 0",
		filepath.Join(devRoot, "mapper", "pool1-0") + " /vol1 btrfs rw 0 0",
		filepath.Join(devRoot, "mapper", "pool2-0") + " /vol2 btrfs rw 0 0",
	}, "\n") + "\n"
	if err := os.WriteFile(mountsPath, []byte(mountsText), 0o600); err != nil {
		t.Fatal(err)
	}

	resolver := StorageResolver{ProcMounts: mountsPath, SysRoot: sysRoot}
	r1 := resolver.ResolveMount("/vol1", "")
	if r1.PhysicalDev != "nvme0n1" || r1.SmartDev != "/dev/nvme0" || r1.DriveBus != "nvme" || r1.Rotational {
		t.Fatalf("vol1 resolved = %+v", r1)
	}
	if !slices.Equal(r1.BackingChain, []string{"dm-0", "md0", "nvme0n1p3", "nvme0n1"}) {
		t.Fatalf("vol1 chain = %v", r1.BackingChain)
	}
	if r1.Model != "NVMe Model A 512GB" || r1.Filesystem != "btrfs" {
		t.Fatalf("vol1 metadata = %+v", r1)
	}

	r2 := resolver.ResolveMount("/vol2", "")
	if r2.PhysicalDev != "nvme1n1" || r2.SmartDev != "/dev/nvme1" || r2.DriveBus != "nvme" || r2.Rotational {
		t.Fatalf("vol2 resolved = %+v", r2)
	}
	if !slices.Equal(r2.BackingChain, []string{"dm-1", "md1", "nvme1n1p1", "nvme1n1"}) {
		t.Fatalf("vol2 chain = %v", r2.BackingChain)
	}

	rRoot := resolver.ResolveMount("/", "")
	if rRoot.PhysicalDev != "nvme0n1" || rRoot.SmartDev != "/dev/nvme0" || rRoot.DriveBus != "nvme" {
		t.Fatalf("root resolved = %+v", rRoot)
	}

	comp, subs := readNVMeTempsAt(sysRoot, "nvme1n1")
	if comp != 38.0 || !slices.Equal(subs, []float64{39.5, 41.0}) {
		t.Fatalf("nvme1 temps = %.1f %v", comp, subs)
	}

	site := &config.SiteConfig{
		PlatformMode: "fnos-linux",
		StorageVolumes: []config.StorageVolumeCfg{
			{ID: "vol1", SmartID: "vol1", Label: "Vol 1", Mount: "/vol1"},
			{ID: "vol2", SmartID: "vol2", Label: "Vol 2", Mount: "/vol2"},
			{ID: "sys", SmartID: "vol1", Label: "System", Mount: "/", System: true},
		},
	}
	if HasAnyRotationalDiskWith(site, resolver) {
		t.Fatal("dual NVMe host must not report rotational disks")
	}
	smartMap := SmartDevicesWith(site, resolver)
	if smartMap["vol1"] != "/dev/nvme0" || smartMap["vol2"] != "/dev/nvme1" || smartMap["nvme0"] != "/dev/nvme0" || smartMap["nvme1"] != "/dev/nvme1" {
		t.Fatalf("unexpected SmartDevicesWith: %+v", smartMap)
	}

	// Container scenario: /dev/mapper symlink absent inside container, but /sys/block/dm-*/dm/name resolves live
	// and must override a stale static blockDev hint.
	writeFixtureFile(t, sysRoot, "block/dm-0/dm/name", "trim_pool_a-0\n")
	writeFixtureFile(t, sysRoot, "block/dm-1/dm/name", "trim_pool_b-0\n")
	containerMounts := filepath.Join(tmp, "mounts-container")
	_ = os.WriteFile(containerMounts, []byte("/dev/mapper/trim_pool_b-0 /vol2/1000 btrfs rw 0 0\n"), 0o600)
	cRes := (StorageResolver{ProcMounts: containerMounts, SysRoot: sysRoot}).ResolveMount("/vol2/1000", "/dev/dm-0")
	if cRes.PhysicalDev != "nvme1n1" || cRes.SmartDev != "/dev/nvme1" {
		t.Fatalf("dm/name container resolution should resolve trim_pool_b-0 -> dm-1 -> nvme1n1, got %+v", cRes)
	}

	// RAPL unmasked powercap path override via HOMELAB_POWERCAP_DIR.
	pcDir := t.TempDir()
	writeFixtureFile(t, pcDir, "intel-rapl/intel-rapl:0/energy_uj", "987654321\n")
	t.Setenv("HOMELAB_POWERCAP_DIR", pcDir)
	if uj, ok := ReadRAPLPackageUJ("/sys"); !ok || uj != 987654321 {
		t.Fatalf("ReadRAPLPackageUJ via HOMELAB_POWERCAP_DIR = (%d, %v), want (987654321, true)", uj, ok)
	}
}

func TestHandleSmartNeverInvokesHdparmOnNVMe(t *testing.T) {
	var ran []string
	deps := SmartDeps{
		Cache:     &SmartCache{},
		Devices:   map[string]string{"vol1": "/dev/nvme0", "vol2": "/dev/nvme1"},
		ProbeSlot: make(chan struct{}, 1),
		Run: func(_ context.Context, cmd ToolCmd) ([]byte, error) {
			ran = append(ran, cmd.Name+" "+strings.Join(cmd.Args, " "))
			if cmd.Name == "hdparm" {
				t.Fatalf("hdparm must NEVER be called for NVMe devices: %v", cmd.Args)
			}
			return []byte("SMART/Health Information (NVMe Log 0x02)\nTemperature: 41 Celsius\nAvailable Spare: 100%\n"), nil
		},
	}
	rec := httptest.NewRecorder()
	HandleSmart(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tools/storage/smart?disk=vol2", nil), deps)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var rep SmartReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Disk != "vol2" || rep.State != "active" || len(rep.Attrs) != 2 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if !slices.Equal(ran, []string{"smartctl -A /dev/nvme1"}) {
		t.Fatalf("unexpected commands: %v", ran)
	}
}

func TestSensorsLinuxEQ13AllHwmonAndFanHonesty(t *testing.T) {
	tmp := t.TempDir()
	sysRoot := filepath.Join(tmp, "sys")

	// Build 7 hwmon sensors matching EQ13 Linux sysfs (ZERO fan*_input / pwm*)
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon0/name", "acpitz\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon0/temp1_input", "27800\n")

	nvme1Dev := filepath.Join(sysRoot, "class/nvme/nvme1")
	writeFixtureFile(t, nvme1Dev, "model", "NVMe Secondary 1TB\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon1/name", "nvme\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon1/temp1_input", "39000\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon1/temp2_input", "40000\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon1/temp3_input", "42000\n")
	if err := os.Symlink(nvme1Dev, filepath.Join(sysRoot, "class/hwmon/hwmon1/device")); err != nil {
		t.Fatal(err)
	}

	nvme0Dev := filepath.Join(sysRoot, "class/nvme/nvme0")
	writeFixtureFile(t, nvme0Dev, "model", "NVMe Primary 512GB\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon2/name", "nvme\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon2/temp1_input", "44000\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon2/temp2_input", "47000\n")
	if err := os.Symlink(nvme0Dev, filepath.Join(sysRoot, "class/hwmon/hwmon2/device")); err != nil {
		t.Fatal(err)
	}

	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon3/name", "i915\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon3/temp1_input", "45000\n")

	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon4/name", "spd5118\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon4/temp1_input", "41250\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon4/temp1_max", "55000\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon4/temp1_crit", "85000\n")

	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon5/name", "coretemp\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon5/temp1_input", "48000\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon5/temp2_input", "46000\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon5/temp3_input", "47000\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon5/temp4_input", "45000\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon5/temp5_input", "46000\n")

	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon6/name", "iwlwifi_1\n")
	writeFixtureFile(t, sysRoot, "class/hwmon/hwmon6/temp1_input", "51000\n")

	sensors := ReadThermalSensors(sysRoot)
	if len(sensors) != 7 {
		t.Fatalf("got %d sensors, want 7: %+v", len(sensors), sensors)
	}
	if sensors[0].ID != "cpu-pkg" || len(sensors[0].SubTemps) != 4 {
		t.Fatalf("unexpected cpu sensor: %+v", sensors[0])
	}
	if sensors[1].ID != "gpu-i915" || sensors[2].ID != "ram-spd5118" || sensors[2].MaxC == nil || *sensors[2].MaxC != 55.0 {
		t.Fatalf("unexpected gpu/ram sensors: %+v %+v", sensors[1], sensors[2])
	}
	if sensors[3].ID != "wifi-ax201" || sensors[3].TempC != 51.0 {
		t.Fatalf("unexpected wifi sensor: %+v", sensors[3])
	}
	if HasAnyFanHwmon(filepath.Join(sysRoot, "class/hwmon")) {
		t.Fatal("fanless hwmon must report HasAnyFanHwmon=false")
	}
	fc := NewFanController("", FanGuardianHooks{HwmonRoot: func() string { return filepath.Join(sysRoot, "class/hwmon") }})
	if fc.Available() || fc.Read().Available {
		t.Fatal("fanless hwmon must report FanController unavailable")
	}

	writeFixtureFile(t, sysRoot, "class/dmi/id/sys_vendor", "AZW\n")
	writeFixtureFile(t, sysRoot, "class/dmi/id/product_name", "EQ13\n")
	cpuinfo := filepath.Join(tmp, "cpuinfo")
	if err := os.WriteFile(cpuinfo, []byte("processor\t: 0\nmodel name\t: Intel(R)   N100\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	modelName, cpuModel := ReadHostHardwareIdentity(sysRoot, cpuinfo)
	if modelName != "Beelink EQ13" || cpuModel != "Intel(R) N100" {
		t.Fatalf("identity = (%q, %q)", modelName, cpuModel)
	}
}

func TestHardwareIOEQ13HDMI2BluetoothWiFiAndUSBSlots(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, "class/drm/card0-HDMI-A-1/status", "disconnected\n")
	writeFixtureFile(t, root, "class/drm/card0-HDMI-A-2/status", "connected\n")
	writeFixtureFile(t, root, "class/bluetooth/hci0/rfkill0/soft", "0\n")
	writeFixtureFile(t, root, "class/net/wlo1/operstate", "down\n")
	if err := os.MkdirAll(filepath.Join(root, "class/net/wlo1/phy80211"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "class/net/wlo1/device"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/bus/pci/drivers/iwlwifi", filepath.Join(root, "class/net/wlo1/device/driver")); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, root, "class/hwmon/hwmon6/name", "iwlwifi_1\n")
	writeFixtureFile(t, root, "class/hwmon/hwmon6/temp1_input", "51000\n")
	writeFixtureFile(t, root, "bus/usb/devices/usb1/product", "xHCI Host Controller\n")
	writeFixtureFile(t, root, "bus/usb/devices/1-10/speed", "12\n")
	writeFixtureFile(t, root, "bus/usb/devices/1-10/idVendor", "8087\n")
	writeFixtureFile(t, root, "bus/usb/devices/1-10/idProduct", "0026\n")
	writeFixtureFile(t, root, "bus/usb/devices/1-10/devnum", "3\n")
	if err := os.MkdirAll(filepath.Join(root, "bus/usb/devices/1-10/1-10:1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/bus/usb/drivers/btusb", filepath.Join(root, "bus/usb/devices/1-10/1-10:1.0/driver")); err != nil {
		t.Fatal(err)
	}

	var c IOCollector
	c.root = root
	ioSnap := c.Sample(&config.SiteConfig{PlatformMode: "fnos-linux"}, time.Now())
	if ioSnap.HDMI != "disconnected" || ioSnap.HDMI2 != "connected" {
		t.Fatalf("HDMI = (%q, %q)", ioSnap.HDMI, ioSnap.HDMI2)
	}
	if ioSnap.Bluetooth == nil || !ioSnap.Bluetooth.Present || ioSnap.Bluetooth.HCI != "hci0" || ioSnap.Bluetooth.VendorID != "8087" || !ioSnap.Bluetooth.Powered {
		t.Fatalf("Bluetooth = %+v", ioSnap.Bluetooth)
	}
	if ioSnap.WiFiAdapter == nil || ioSnap.WiFiAdapter.Iface != "wlo1" || ioSnap.WiFiAdapter.Driver != "iwlwifi" || ioSnap.WiFiAdapter.TempC == nil || *ioSnap.WiFiAdapter.TempC != 51.0 {
		t.Fatalf("WiFiAdapter = %+v", ioSnap.WiFiAdapter)
	}
	if len(ioSnap.USBSlots) != 4 {
		t.Fatalf("expected 4 base USB slots (internal M.2 BT must not add/occupy external slots): %+v", ioSnap.USBSlots)
	}
	for _, sl := range ioSnap.USB2Slots {
		if sl.State != "empty" {
			t.Fatalf("internal Bluetooth 8087:0026 must not occupy external USB 2.0 slot: %+v", ioSnap.USB2Slots)
		}
	}
}

func TestReadHABluetoothInventoryModernAreaID(t *testing.T) {
	haDir := t.TempDir()
	sysRoot := t.TempDir()
	writeFixtureFile(t, sysRoot, "class/bluetooth/hci0/rfkill0/soft", "0\n")
	writeFixtureFile(t, haDir, "core.area_registry", `{"data":{"areas":[{"id":"zone_a","name":"Room Alpha"}]}}`)
	writeFixtureFile(t, haDir, "core.device_registry", `{"data":{"devices":[
		{"identifiers":[["xiaomi_home","cn_blt_3_demo01"]],"connections":[["bluetooth","02:00:00:00:00:11"]],"name":"Sensor A","area_id":"zone_a","model":"sensor.v1"},
		{"identifiers":[["xiaomi_home","cn_12345678"]],"name":"Plug B","name_by_user":"Desk Plug","area_id":"zone_a","model":"plug.v2"}
	]}}`)
	snap := ReadHABluetoothInventory(haDir, sysRoot)
	if !snap.Available || snap.Source != "ha-registry" || snap.Adapter == nil || snap.Adapter.HCI != "hci0" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if len(snap.Devices) != 2 {
		t.Fatalf("got %d devices, want 2: %+v", len(snap.Devices), snap.Devices)
	}
	for _, d := range snap.Devices {
		if d.RSSI != nil || d.Hops != nil {
			t.Fatalf("HA registry mode must never fabricate RSSI/Hops: %+v", d)
		}
		if d.Room != "Room Alpha" {
			t.Fatalf("expected Room Alpha from modern 'id' key, got %+v", d)
		}
	}
}
