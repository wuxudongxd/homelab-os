package main

import (
	"fmt"
	"homelab-agent/internal/config"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type rawPortRead struct {
	name        string
	label       string
	role        string
	connectedTo string
	state       string
	speed       int
	speedOK     bool
	duplex      string
	rxB         uint64
	rxOK        bool
	txB         uint64
	txOK        bool
	crc         uint64
	crcOK       bool
	sampleAt    time.Time
}

func configuredSysfsPortSpecs(site *config.SiteConfig) []config.PhysicalPortConfig {
	if site != nil && len(site.PhysicalPorts) > 0 {
		return site.PhysicalPorts
	}
	out := make([]config.PhysicalPortConfig, 6)
	for i := 0; i < 6; i++ {
		out[i] = config.PhysicalPortConfig{ID: fmt.Sprintf("eth%d", i)}
	}
	return out
}

func readSysfsPorts(site *config.SiteConfig) ([]rawPortRead, map[string]bool) {
	specs := configuredSysfsPortSpecs(site)
	reads := make([]rawPortRead, 0, len(specs))
	present := make(map[string]bool, len(specs))
	for _, spec := range specs {
		name := strings.TrimSpace(spec.ID)
		if name == "" {
			continue
		}
		base := filepath.Join("/sys/class/net", name)
		if _, err := os.Stat(base); err != nil {
			continue
		}
		present[name] = true
		state := readTrim(filepath.Join(base, "operstate"))
		speed, speedErr := strconv.Atoi(readTrim(filepath.Join(base, "speed")))
		speedOK := speedErr == nil && speed > 0
		duplex := readTrim(filepath.Join(base, "duplex"))
		if duplex == "" || duplex == "unknown" {
			duplex = "--"
		} else {
			duplex = strings.ToUpper(duplex[:1]) + duplex[1:]
		}
		rxB, rxErr := strconv.ParseUint(readTrim(filepath.Join(base, "statistics/rx_bytes")), 10, 64)
		txB, txErr := strconv.ParseUint(readTrim(filepath.Join(base, "statistics/tx_bytes")), 10, 64)
		crc, crcErr := strconv.ParseUint(readTrim(filepath.Join(base, "statistics/rx_crc_errors")), 10, 64)
		reads = append(reads, rawPortRead{
			name:        name,
			label:       spec.Label,
			role:        spec.Role,
			connectedTo: spec.ConnectedTo,
			state:       state,
			speed:       speed,
			speedOK:     speedOK,
			duplex:      duplex,
			rxB:         rxB,
			rxOK:        rxErr == nil,
			txB:         txB,
			txOK:        txErr == nil,
			crc:         crc,
			crcOK:       crcErr == nil,
			sampleAt:    time.Now(),
		})
	}
	return reads, present
}

func (a *Agent) samplePortsNow() {
	site := a.siteConfig()
	isFNOS := site != nil && site.IsFNOS()
	// Read all /sys/class/net files completely OUTSIDE domain locks so slow NIC/sysfs calls never block telemetry.
	reads, present := readSysfsPorts(site)

	now := time.Now()
	ports := make([]PortTelemetry, 0, len(reads))
	histSamples := make([]portSampleInput, 0, len(reads))

	a.rates.mu.Lock()
	// Drop stale baselines for interfaces that temporarily vanished so reappearance re-baselines cleanly
	for k := range a.rates.prevPortSamples {
		if !present[k] {
			delete(a.rates.prevPortSamples, k)
		}
	}
	for _, rd := range reads {
		linkUp := rd.state == "up"
		var rxMbps, txMbps float64
		var rxDelta, txDelta uint64
		var rxDeltaValid, txDeltaValid, ratesValid bool
		if linkUp {
			if prev, ok := a.rates.prevPortSamples[rd.name]; ok {
				dt := rd.sampleAt.Sub(prev.ts).Seconds()
				if !isFNOS && rd.name == "eth0" && dt > 0.2 && prev.rxValid && prev.txValid && rd.rxOK && rd.txOK {
					a.rates.wanRates = appendRate(a.rates.wanRates, rd.sampleAt, dt, rd.txB, rd.rxB, prev.txB, prev.rxB)
				}
				if dt > 0 && prev.rxValid && rd.rxOK && rd.rxB >= prev.rxB {
					rxDelta = rd.rxB - prev.rxB
					rxDeltaValid = true
				}
				if dt > 0 && prev.txValid && rd.txOK && rd.txB >= prev.txB {
					txDelta = rd.txB - prev.txB
					txDeltaValid = true
				}
				// Match live_rates.go (dt > 0.2 && dt <= 6) for instantaneous Mbps validity
				if dt > 0.2 && dt <= 6 && rxDeltaValid && txDeltaValid {
					ratesValid = true
					rxMbps = round3(float64(rxDelta) * 8.0 / 1e6 / dt)
					txMbps = round3(float64(txDelta) * 8.0 / 1e6 / dt)
				}
			}
			if rd.rxOK || rd.txOK {
				if a.rates.prevPortSamples == nil {
					a.rates.prevPortSamples = make(map[string]prevPortState)
				}
				a.rates.prevPortSamples[rd.name] = prevPortState{
					ts:      rd.sampleAt,
					rxB:     rd.rxB,
					txB:     rd.txB,
					rxValid: rd.rxOK,
					txValid: rd.txOK,
				}
			} else {
				delete(a.rates.prevPortSamples, rd.name)
			}
		} else {
			// Link down: drop baseline so no rates are reported while down and reconnection re-baselines cleanly
			delete(a.rates.prevPortSamples, rd.name)
		}

		status := "down"
		if linkUp {
			if rd.speed >= 2500 {
				status = "up-2.5g"
			} else {
				status = "up-1g"
			}
		}
		speed := rd.speed
		if !rd.speedOK {
			speed = 0
		}
		var speedPtr *int
		if linkUp && rd.speedOK {
			spd := speed
			speedPtr = &spd
		}
		var rxPtr, txPtr *float64
		if linkUp && ratesValid {
			rx, tx := rxMbps, txMbps
			rxPtr, txPtr = &rx, &tx
		}
		ports = append(ports, PortTelemetry{
			ID:          rd.name,
			Label:       rd.label,
			Role:        rd.role,
			ConnectedTo: rd.connectedTo,
			Status:      status,
			SpeedMbps:   speedPtr,
			Duplex:      rd.duplex,
			RxMbps:      rxPtr,
			TxMbps:      txPtr,
			CRCErrors:   rd.crc,
			RatesValid:  ratesValid,
		})
		histSamples = append(histSamples, portSampleInput{
			ID:         rd.name,
			LinkUp:     linkUp,
			SpeedMbps:  speed,
			RxDelta:    rxDelta,
			TxDelta:    txDelta,
			RxValid:    rxDeltaValid,
			TxValid:    txDeltaValid,
			RxMbps:     rxMbps,
			TxMbps:     txMbps,
			RatesValid: ratesValid,
			CRCErrors:  rd.crc,
			CRCValid:   rd.crcOK,
		})
	}
	a.rates.mu.Unlock()

	a.cache.mu.Lock()
	a.cache.cachedPorts = ports
	a.cache.mu.Unlock()

	if a.sub.portHistory != nil {
		a.sub.portHistory.Record(now, histSamples)
	}
}

func (a *Agent) readPorts() []PortTelemetry {
	a.cache.mu.RLock()
	out := append([]PortTelemetry(nil), a.cache.cachedPorts...)
	a.cache.mu.RUnlock()
	if len(out) == 0 {
		a.samplePortsNow()
		a.cache.mu.RLock()
		out = append([]PortTelemetry(nil), a.cache.cachedPorts...)
		a.cache.mu.RUnlock()
	}
	return out
}
