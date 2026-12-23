package hardware

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

// BTIdentity holds UI metadata joined from Home Assistant registries.
// Never persist HA names as manual aliases.
type BTIdentity struct {
	Name  string `json:"name,omitempty"`
	Room  string `json:"room,omitempty"`
	Model string `json:"model,omitempty"`
}

func registryFile(root *os.Root, file string, limit int64, out any) bool {
	f, err := root.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	return err == nil && int64(len(data)) <= limit && json.Unmarshal(data, out) == nil
}

func registryLabel(value string) string {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > 128 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return ""
	}
	return value
}

// AddBluetoothNames joins only observed Xiaomi devices on the AP's existing
// 30 s lease. No HA API, credentials, new timers, or registry data outside
// this snapshot are exposed.
func AddBluetoothNames(s *BTSnapshot, dir string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	var devices struct {
		Data struct {
			Devices []struct {
				Identifiers [][]string
				Name, Model string
				CustomName  string `json:"name_by_user"`
				Area        string `json:"area_id"`
				Disabled    string `json:"disabled_by"`
			}
		}
	}
	if !registryFile(root, "core.device_registry", 1<<20, &devices) {
		return
	}
	var areas struct {
		Data struct {
			Areas []struct {
				ID     string `json:"id"`
				AreaID string `json:"area_id"`
				Name   string `json:"name"`
			}
		}
	}
	rooms := make(map[string]string)
	if registryFile(root, "core.area_registry", 128<<10, &areas) {
		for _, a := range areas.Data.Areas {
			key := a.ID
			if key == "" {
				key = a.AreaID
			}
			if key != "" {
				rooms[key] = registryLabel(a.Name)
			}
		}
	}
	labels := make(map[string]BTIdentity)
	for _, d := range devices.Data.Devices {
		if d.Disabled != "" {
			continue
		}
		for _, id := range d.Identifiers {
			if len(id) != 2 || id[0] != "xiaomi_home" || !strings.HasPrefix(id[1], "cn_") {
				continue
			}
			if _, conflict := labels[id[1]]; conflict {
				labels[id[1]] = BTIdentity{}
				continue
			}
			name := registryLabel(d.CustomName)
			if name == "" {
				name = registryLabel(d.Name)
			}
			labels[id[1]] = BTIdentity{Name: name, Room: rooms[d.Area], Model: registryLabel(d.Model)}
		}
	}
	lookup := func(did string) BTIdentity {
		// Xiaomi Home stores a mesh DID verbatim and blt.3.xxx as blt_3_xxx.
		if strings.HasPrefix(did, "blt.") && !strings.Contains(did, "_") {
			did = strings.ReplaceAll(did, ".", "_")
		} else if did == "" || strings.Trim(did, "0123456789") != "" {
			return BTIdentity{}
		}
		return labels["cn_"+did]
	}
	for i := range s.Devices {
		s.Devices[i].BTIdentity = lookup(s.Devices[i].DID)
	}
	for i := range s.Gateways {
		s.Gateways[i].BTIdentity = lookup(s.Gateways[i].DID)
	}
}
