package dockerctl

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
)

// ReadContainers lists all Docker containers and merges cached per-container resource stats.
func ReadContainers(client *http.Client, stats map[string]StatSample) []model.DockerTelemetry {
	return ReadContainersForSite(client, stats, nil)
}

// ReadContainersForSite lists containers, merges stats, and populates Protection from site.json.
func ReadContainersForSite(client *http.Client, stats map[string]StatSample, site *config.SiteConfig) []model.DockerTelemetry {
	if client == nil {
		return nil
	}
	resp, err := client.Get("http://docker/containers/json?all=1")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	var raw []struct {
		ID     string            `json:"Id"`
		Names  []string          `json:"Names"`
		Image  string            `json:"Image"`
		State  string            `json:"State"`
		Status string            `json:"Status"`
		Labels map[string]string `json:"Labels"`
		Ports  []struct {
			PublicPort  int `json:"PublicPort"`
			PrivatePort int `json:"PrivatePort"`
		} `json:"Ports"`
		HostConfig struct {
			NetworkMode string `json:"NetworkMode"`
		} `json:"HostConfig"`
		Mounts []struct {
			Source      string `json:"Source"`
			Destination string `json:"Destination"`
			RW          bool   `json:"RW"`
		} `json:"Mounts"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil
	}

	var list []model.DockerTelemetry
	for _, c := range raw {
		shortID := c.ID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		name := shortID
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		stack := c.Labels["com.docker.compose.project"]
		if stack == "" {
			stack = "standalone"
		}
		portSet := make(map[string]bool)
		var portList []string
		for _, p := range c.Ports {
			s := fmt.Sprintf(":%d", p.PrivatePort)
			if p.PublicPort > 0 {
				s = fmt.Sprintf(":%d", p.PublicPort)
			}
			if !portSet[s] {
				portSet[s] = true
				portList = append(portList, s)
			}
		}
		var vols []string
		for _, m := range c.Mounts {
			mode := "ro"
			if m.RW {
				mode = "rw"
			}
			vols = append(vols, fmt.Sprintf("%s:%s:%s", m.Source, m.Destination, mode))
		}
		status := "stopped"
		if c.State == "running" {
			status = "running"
		}
		st := stats[shortID]
		list = append(list, model.DockerTelemetry{
			ID:         shortID,
			Name:       name,
			Image:      c.Image,
			Stack:      stack,
			Status:     status,
			Uptime:     c.Status,
			Ports:      strings.Join(portList, " "),
			Network:    c.HostConfig.NetworkMode,
			Volumes:    vols,
			CPUPct:     st.CPUPct,
			MemMB:      st.MemMB,
			MemLimitMB: st.MemLimitMB,
			Protection: ProtectionForSite(site, name),
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

// StripMuxHeaders strips Docker 8-byte multiplexed log headers and splits non-empty lines.
func StripMuxHeaders(raw []byte) []string {
	var lines []string
	i := 0
	for i < len(raw) {
		if i+8 <= len(raw) && (raw[i] == 1 || raw[i] == 2) && raw[i+1] == 0 && raw[i+2] == 0 && raw[i+3] == 0 {
			sz := int(raw[i+4])<<24 | int(raw[i+5])<<16 | int(raw[i+6])<<8 | int(raw[i+7])
			i += 8
			if sz > 0 && i+sz <= len(raw) {
				chunk := strings.TrimRight(string(raw[i:i+sz]), "\r\n")
				for _, l := range strings.Split(chunk, "\n") {
					if strings.TrimSpace(l) != "" {
						lines = append(lines, l)
					}
				}
				i += sz
				continue
			}
		}
		// Fallback for TTY containers without 8-byte framing.
		rest := strings.TrimRight(string(raw[i:]), "\r\n")
		for _, l := range strings.Split(rest, "\n") {
			if strings.TrimSpace(l) != "" {
				lines = append(lines, l)
			}
		}
		break
	}
	return lines
}
