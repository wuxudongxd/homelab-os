// Package miwifi implements a concurrency-safe HTTP client, snapshot poller,
// 24-hour WAN counter ring, and per-device WAN pause backend for MiWiFi routers.
package miwifi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// FlexInt64 unmarshals JSON integers, floats, quoted numeric strings, null, or "" as int64.
type FlexInt64 int64

func (f *FlexInt64) UnmarshalJSON(data []byte) error {
	raw := bytes.TrimSpace(data)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		*f = 0
		return nil
	}
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			*f = 0
			return nil
		}
		if v, err := strconv.ParseInt(s, 10, 64); err == nil {
			*f = FlexInt64(v)
			return nil
		}
		vf, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(vf) || math.IsInf(vf, 0) {
			return fmt.Errorf("miwifi: invalid int64 string %q", s)
		}
		*f = FlexInt64(int64(vf))
		return nil
	}
	if v, err := strconv.ParseInt(string(raw), 10, 64); err == nil {
		*f = FlexInt64(v)
		return nil
	}
	vf, err := strconv.ParseFloat(string(raw), 64)
	if err != nil || math.IsNaN(vf) || math.IsInf(vf, 0) {
		return fmt.Errorf("miwifi: invalid int64 value %q", string(raw))
	}
	*f = FlexInt64(int64(vf))
	return nil
}

// FlexUint64 unmarshals non-negative JSON numbers or quoted numeric strings as uint64.
// Negative, null, or empty values decode as 0.
type FlexUint64 uint64

func (f *FlexUint64) UnmarshalJSON(data []byte) error {
	raw := bytes.TrimSpace(data)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		*f = 0
		return nil
	}
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			*f = 0
			return nil
		}
		if strings.HasPrefix(s, "-") {
			*f = 0
			return nil
		}
		if v, err := strconv.ParseUint(s, 10, 64); err == nil {
			*f = FlexUint64(v)
			return nil
		}
		vf, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(vf) || math.IsInf(vf, 0) {
			return fmt.Errorf("miwifi: invalid uint64 string %q", s)
		}
		if vf < 0 {
			*f = 0
			return nil
		}
		*f = FlexUint64(uint64(vf))
		return nil
	}
	s := string(raw)
	if strings.HasPrefix(s, "-") {
		*f = 0
		return nil
	}
	if v, err := strconv.ParseUint(s, 10, 64); err == nil {
		*f = FlexUint64(v)
		return nil
	}
	vf, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(vf) || math.IsInf(vf, 0) {
		return fmt.Errorf("miwifi: invalid uint64 value %q", s)
	}
	if vf < 0 {
		*f = 0
		return nil
	}
	*f = FlexUint64(uint64(vf))
	return nil
}

// FlexFloat64 unmarshals JSON numbers, quoted floats, null, or "" as float64.
type FlexFloat64 float64

func (f *FlexFloat64) UnmarshalJSON(data []byte) error {
	raw := bytes.TrimSpace(data)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		*f = 0
		return nil
	}
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			*f = 0
			return nil
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("miwifi: invalid float64 string %q", s)
		}
		*f = FlexFloat64(v)
		return nil
	}
	v, err := strconv.ParseFloat(string(raw), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("miwifi: invalid float64 value %q", string(raw))
	}
	*f = FlexFloat64(v)
	return nil
}

// FlexString unmarshals JSON strings, numbers (6881 -> "6881"), booleans,
// or MiWiFi port-range objects ({"f":6881,"t":6890} -> "6881-6890") as string.
type FlexString string

func (f *FlexString) UnmarshalJSON(data []byte) error {
	raw := bytes.TrimSpace(data)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		*f = ""
		return nil
	}
	switch raw[0] {
	case '"':
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
		*f = FlexString(s)
		return nil
	case '{':
		var rng struct {
			From FlexInt64 `json:"f"`
			To   FlexInt64 `json:"t"`
		}
		if err := json.Unmarshal(raw, &rng); err != nil {
			return err
		}
		if rng.From > 0 && rng.To > 0 {
			if rng.From == rng.To {
				*f = FlexString(strconv.FormatInt(int64(rng.From), 10))
			} else {
				*f = FlexString(fmt.Sprintf("%d-%d", rng.From, rng.To))
			}
			return nil
		}
		*f = ""
		return nil
	default:
		*f = FlexString(strings.TrimSpace(string(raw)))
		return nil
	}
}

func parseMemTotalMB(raw string) int {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if s == "" {
		return 0
	}
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "GB"):
		mult = 1024
		s = strings.TrimSpace(strings.TrimSuffix(s, "GB"))
	case strings.HasSuffix(s, "G"):
		mult = 1024
		s = strings.TrimSpace(strings.TrimSuffix(s, "G"))
	case strings.HasSuffix(s, "MB"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "MB"))
	case strings.HasSuffix(s, "M"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "M"))
	case strings.HasSuffix(s, "KB"):
		mult = 1.0 / 1024.0
		s = strings.TrimSpace(strings.TrimSuffix(s, "KB"))
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return int(math.Round(v * mult))
}

func parsePortMaxSpeedMbps(raw string) int {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if s == "" {
		return 0
	}
	switch {
	case strings.HasSuffix(s, "GBPS"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "GBPS"))
		if v, err := strconv.ParseFloat(s, 64); err == nil && v > 0 {
			return int(math.Round(v * 1000))
		}
	case strings.HasSuffix(s, "G"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "G"))
		if v, err := strconv.ParseFloat(s, 64); err == nil && v > 0 {
			return int(math.Round(v * 1000))
		}
	case strings.HasSuffix(s, "MBPS"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "MBPS"))
		if v, err := strconv.ParseFloat(s, 64); err == nil && v > 0 {
			return int(math.Round(v))
		}
	case strings.HasSuffix(s, "M"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "M"))
		if v, err := strconv.ParseFloat(s, 64); err == nil && v > 0 {
			return int(math.Round(v))
		}
	default:
		if v, err := strconv.ParseFloat(s, 64); err == nil && v > 0 {
			return int(math.Round(v))
		}
	}
	return 0
}
