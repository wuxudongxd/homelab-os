package hardware

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
)

type diskSample struct {
	at          time.Time
	read, write uint64
}

// IOCollector gathers USB, display, serial console, bridge FDB, and disk I/O
// telemetry from Linux sysfs. Callers must serialize calls and never mutate
// a previously published snapshot.
type IOCollector struct {
	root    string
	disks   map[string]diskSample
	devices map[string]model.USBDevice
	slots   map[string]string
}

func (c *IOCollector) diskRates(name, key string, now time.Time, next map[string]diskSample) (*float64, *float64) {
	fields := strings.Fields(ReadAttr(c.root + "/block/" + name + "/stat"))
	if len(fields) < 7 {
		return nil, nil
	}
	r, e := strconv.ParseUint(fields[2], 10, 64)
	w, f := strconv.ParseUint(fields[6], 10, 64)
	if e != nil || f != nil {
		return nil, nil
	}
	prev, ok := c.disks[key]
	next[key] = diskSample{now, r, w}
	dt := now.Sub(prev.at).Seconds()
	if !ok || dt > 6 || r < prev.read || w < prev.write {
		return nil, nil
	}
	if dt < 0.2 {
		next[key] = prev
		return nil, nil
	}
	scale := 512.0 / 1e6 / dt
	rd, wr := float64(r-prev.read)*scale, float64(w-prev.write)*scale
	return &rd, &wr
}

func virtualBus(parent string) bool {
	product := strings.ToLower(ReadAttr(parent + "/product"))
	driver, _ := os.Readlink(parent + "/driver")
	path, _ := os.Readlink(parent)
	return strings.Contains(product, "virtual") || strings.Contains(product, "vhci") || strings.Contains(driver, "vhci_hcd") || strings.Contains(path, "vhci_hcd")
}

func describeUSB(path string, bus int, devPath string) model.USBDevice {
	get := func(field string) string { return ReadAttr(path + "/" + field) }
	d := model.USBDevice{
		Bus:         bus,
		DevPath:     devPath,
		Name:        strings.TrimSpace(get("manufacturer") + " " + get("product")),
		VendorID:    get("idVendor"),
		ProductID:   get("idProduct"),
		DeviceClass: "other",
	}
	d.SpeedMbps, _ = strconv.ParseFloat(get("speed"), 64)
	if ma, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(get("bMaxPower"), "mA"))); err == nil {
		d.MaxPowerMa = &ma
	}
	classes := " " + get("bDeviceClass") + " "
	var drivers string
	interfaces, _ := filepath.Glob(path + "/*:*")
	for _, iface := range interfaces {
		classes += ReadAttr(iface+"/bInterfaceClass") + " "
		link, _ := os.Readlink(iface + "/driver")
		drivers += " " + filepath.Base(link)
	}
	classes = strings.ToLower(classes)
	blocks, _ := filepath.Glob(path + "/*/host*/target*/*/block/*")
	switch {
	case len(blocks) > 0 || strings.Contains(classes, " 08 "):
		d.DeviceClass = "storage"
		if len(blocks) > 0 {
			d.BlockDevice = filepath.Base(blocks[0])
		}
	case strings.Contains(drivers, "option") || strings.Contains(drivers, "qmi_wwan") || strings.Contains(drivers, "cdc_mbim") || strings.Contains(drivers, "sierra"):
		d.DeviceClass = "modem"
	case strings.Contains(drivers, "cdc_acm") || strings.Contains(drivers, "serial") || strings.Contains(drivers, "ftdi") || strings.Contains(drivers, "cp210") || strings.Contains(drivers, "ch341") || strings.Contains(drivers, "pl2303"):
		d.DeviceClass = "serial"
	case strings.Contains(drivers, "btusb"):
		d.DeviceClass = "bluetooth"
	case strings.Contains(classes, " 02 ") || strings.Contains(classes, " 0a ") || strings.Contains(classes, " e0 ") || strings.Contains(drivers, "r815") || strings.Contains(drivers, "asix"):
		d.DeviceClass = "network"
	case strings.Contains(classes, " 03 "):
		d.DeviceClass = "hid"
	}
	return d
}

func isInternalUSBDevice(d model.USBDevice, sysPath string) bool {
	if d.DeviceClass == "bluetooth" {
		return true
	}
	if strings.EqualFold(d.VendorID, "8087") && strings.EqualFold(d.ProductID, "0026") {
		return true
	}
	if sysPath != "" && strings.EqualFold(ReadAttr(sysPath+"/removable"), "fixed") {
		return true
	}
	return false
}

func (c *IOCollector) usb(out *model.HardwareIOTelemetry, now time.Time, next map[string]diskSample) {
	base := c.root + "/bus/usb/devices/"
	entries, err := os.ReadDir(base)
	state := "empty"
	if err != nil {
		state = "unknown"
	}
	for i := range out.USB2Slots {
		n := strconv.Itoa(i + 1)
		out.USB2Slots[i] = model.USBSlot{PortLabel: "USB 2.0 #" + n, State: state}
		out.USB3Slots[i] = model.USBSlot{PortLabel: "USB 3.0 #" + n, State: state}
	}
	devices := make(map[string]model.USBDevice)
	slots := make(map[string]string)
	// Reuse descriptors only while the kernel's device number is unchanged.
	// A storage interface may appear before its SCSI disk is ready.
	type attached struct {
		device   model.USBDevice
		path     string
		internal bool
	}
	var all []attached
	for _, entry := range entries {
		name := entry.Name()
		b, p, ok := strings.Cut(name, "-")
		if !ok || strings.Contains(name, ":") || p == "" {
			continue
		}
		bus, err := strconv.Atoi(b)
		if err != nil || bus < 1 {
			continue
		}
		path := base + name
		key := name + ":" + ReadAttr(path+"/devnum")
		d, known := c.devices[key]
		if !known || d.SpeedMbps <= 0 || d.DeviceClass == "other" || d.DeviceClass == "storage" && d.BlockDevice == "" {
			if virtualBus(base + "usb" + b) {
				continue
			}
			d = describeUSB(path, bus, p)
		}
		if d.VendorID == "" && d.ProductID == "" && d.SpeedMbps == 0 {
			continue
		}
		devices[key] = d
		if d.BlockDevice != "" {
			d.ReadMBs, d.WriteMBs = c.diskRates(d.BlockDevice, key+"/"+d.BlockDevice, now, next)
		}
		internal := isInternalUSBDevice(d, path)
		// A downstream hub shares one physical connector with all its children.
		root, _, _ := strings.Cut(name, ".")
		if !internal {
			if label := c.slots[root]; label != "" && (name != root || strings.HasPrefix(label, "USB 3") == (d.SpeedMbps >= 5000)) {
				slots[root] = label
			}
		}
		all = append(all, attached{device: d, path: root, internal: internal})
	}
	externalDevices := make([]model.USBDevice, 0, len(all))
	for _, item := range all {
		d := item.device
		if !item.internal {
			if slots[item.path] == "" && d.SpeedMbps > 0 {
				group := out.USB2Slots
				if d.SpeedMbps >= 5000 {
					group = out.USB3Slots
				}
				for _, slot := range group {
					taken := false
					for _, label := range slots {
						if slot.PortLabel == label {
							taken = true
							break
						}
					}
					if !taken {
						slots[item.path] = slot.PortLabel
						break
					}
				}
			}
			d.PortLabel = slots[item.path]
			for _, group := range []*[2]model.USBSlot{&out.USB2Slots, &out.USB3Slots} {
				for i, s := range group {
					if s.PortLabel == d.PortLabel {
						group[i].State = "connected"
					}
				}
			}
			externalDevices = append(externalDevices, d)
		}
		out.USBDevices = append(out.USBDevices, d)
	}
	out.USBSlots = buildDynamicUSBSlots(out.USB2Slots, out.USB3Slots, externalDevices)
	c.devices, c.slots = devices, slots
}

func buildDynamicUSBSlots(usb2, usb3 [2]model.USBSlot, devices []model.USBDevice) []model.USBSlot {
	slots := make([]model.USBSlot, 0, len(usb2)+len(usb3)+len(devices))
	seen := make(map[string]bool, len(usb2)+len(usb3)+len(devices))
	for _, s := range usb3 {
		slots = append(slots, s)
		seen[s.PortLabel] = true
	}
	for _, s := range usb2 {
		slots = append(slots, s)
		seen[s.PortLabel] = true
	}
	for _, d := range devices {
		label := d.PortLabel
		if label == "" {
			if d.SpeedMbps >= 10000 {
				label = "USB 3.2 10G (" + strconv.Itoa(d.Bus) + "-" + d.DevPath + ")"
			} else if d.SpeedMbps >= 5000 {
				label = "USB 3.0 (" + strconv.Itoa(d.Bus) + "-" + d.DevPath + ")"
			} else {
				label = "USB 2.0 (" + strconv.Itoa(d.Bus) + "-" + d.DevPath + ")"
			}
		}
		if !seen[label] {
			seen[label] = true
			slots = append(slots, model.USBSlot{PortLabel: label, State: "connected"})
		}
	}
	return slots
}

func readBluetoothAdapterAt(sysRoot string, usbDevices []model.USBDevice) *model.BluetoothAdapterTelemetry {
	btRoot := filepath.Join(sysRoot, "class", "bluetooth")
	var hciName string
	var powered bool
	if entries, err := os.ReadDir(btRoot); err == nil {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "hci") {
				names = append(names, e.Name())
			}
		}
		slices.Sort(names)
		if len(names) > 0 {
			hciName = names[0]
			powered = true
			rfkills, _ := filepath.Glob(filepath.Join(btRoot, hciName, "rfkill*", "soft"))
			for _, rf := range rfkills {
				if ReadAttr(rf) == "1" {
					powered = false
					break
				}
			}
		}
	}
	var vendorID, productID, name string
	for _, d := range usbDevices {
		if d.DeviceClass == "bluetooth" || (strings.EqualFold(d.VendorID, "8087") && strings.EqualFold(d.ProductID, "0026")) {
			vendorID, productID, name = d.VendorID, d.ProductID, d.Name
			break
		}
	}
	if hciName == "" && vendorID == "" {
		return nil
	}
	if name == "" && strings.EqualFold(vendorID, "8087") && strings.EqualFold(productID, "0026") {
		name = "Intel AX201 Bluetooth"
	}
	return &model.BluetoothAdapterTelemetry{
		Present:   true,
		HCI:       hciName,
		VendorID:  vendorID,
		ProductID: productID,
		Name:      name,
		Powered:   powered,
	}
}

func readWiFiAdapterAt(sysRoot string) *model.WiFiAdapterTelemetry {
	netRoot := filepath.Join(sysRoot, "class", "net")
	entries, err := os.ReadDir(netRoot)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	for _, ifName := range names {
		dir := filepath.Join(netRoot, ifName)
		if _, err := os.Stat(filepath.Join(dir, "wireless")); err != nil {
			if _, err2 := os.Stat(filepath.Join(dir, "phy80211")); err2 != nil {
				continue
			}
		}
		driver := ""
		if link, err := os.Readlink(filepath.Join(dir, "device", "driver")); err == nil {
			driver = filepath.Base(link)
		}
		oper := ReadAttr(filepath.Join(dir, "operstate"))
		return &model.WiFiAdapterTelemetry{
			Iface:     ifName,
			Driver:    driver,
			OperState: oper,
			TempC:     readWiFiTempAt(sysRoot),
		}
	}
	return nil
}

// Linux bridge FDB records are 16 bytes. Only learned, non-local MACs
// provide evidence of which physical port a client is behind.
func bridgeClients(root string) map[string]string {
	data, err := os.ReadFile(root + "/class/net/br-lan/brforward")
	if err != nil || len(data) < 16 {
		return nil
	}
	ports := map[int]string{}
	for i := 1; i <= 5; i++ {
		name := "eth" + strconv.Itoa(i)
		if n, err := strconv.ParseInt(ReadAttr(root+"/class/net/"+name+"/brport/port_no"), 0, 32); err == nil {
			ports[int(n)] = strings.ToUpper(name)
		}
	}
	result := map[string]string{}
	for ; len(data) >= 16; data = data[16:] {
		port := ports[int(data[6])|int(data[12])<<8]
		if data[7] == 0 && port != "" {
			result[net.HardwareAddr(data[:6]).String()] = port
		}
	}
	return result
}

// ReadHardwareIO samples sysfs hardware I/O telemetry using the current wall clock.
func (c *IOCollector) ReadHardwareIO(site *config.SiteConfig) *model.HardwareIOTelemetry {
	if c.root == "" {
		c.root = "/sys"
	}
	return c.Sample(site, time.Now())
}

// Sample reads hardware I/O state at the provided timestamp.
func (c *IOCollector) Sample(site *config.SiteConfig, now time.Time) *model.HardwareIOTelemetry {
	status := func(conn string) string {
		v := ReadAttr(c.root + "/class/drm/card0-" + conn + "/status")
		if v == "connected" || v == "disconnected" {
			return v
		}
		return "unknown"
	}
	out := &model.HardwareIOTelemetry{
		HDMI:       status("HDMI-A-1"),
		DP:         status("DP-1"),
		Console:    "unknown",
		USBDevices: []model.USBDevice{},
		LANPorts:   bridgeClients(c.root),
	}
	if hdmi2 := status("HDMI-A-2"); hdmi2 != "unknown" {
		out.HDMI2 = hdmi2
	}
	if n, ok := ReadSysfsInt(c.root + "/class/tty/ttyS0/type"); ok && n > 0 {
		out.Console = "ttyS0"
		if s := ReadAttr(c.root + "/class/tty/ttyS0/console"); s == "Y" || s == "N" {
			active := s == "Y"
			out.ConsoleActive = &active
		}
	}
	next := make(map[string]diskSample)
	c.usb(out, now, next)
	out.Bluetooth = readBluetoothAdapterAt(c.root, out.USBDevices)
	out.WiFiAdapter = readWiFiAdapterAt(c.root)
	// These are the gateway's internal disks. Never count USB as SATA if
	// Linux assigns sda to a removable disk after a reboot.
	var total float64
	valid := true
	var names []string
	if site != nil && len(site.StorageVolumes) > 0 {
		names = allTrackedBlockDevicesWith(site, StorageResolver{ProcMounts: "/proc/mounts", SysRoot: c.root})
	} else {
		primary, secondary := TrackedBlockDevices(site)
		names = slices.DeleteFunc([]string{primary, secondary}, func(name string) bool { return name == "" })
	}
	valid = valid && len(names) > 0
	for _, name := range slices.Compact(names) {
		if path, _ := os.Readlink(c.root + "/block/" + name); strings.Contains(path, "/usb") {
			valid = false
			break
		}
		r, w := c.diskRates(name, name, now, next)
		if r == nil {
			valid = false
			continue
		}
		total += *r + *w
	}
	if valid {
		out.DiskActiveMBs = &total
	}
	c.disks = next
	return out
}
