// Package aircraft models aircraft and parses decoder aircraft.json files.
package aircraft

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// Values of Aircraft.Emergency.
const (
	EmergencyHijack       = "hijack"
	EmergencyRadioFailure = "radio_failure"
	EmergencyGeneral      = "general"
)

var emergencies = map[string]string{
	"7500": EmergencyHijack,
	"7600": EmergencyRadioFailure,
	"7700": EmergencyGeneral,
}

// maxAge is the age in seconds after which aircraft and positions are dropped.
const maxAge = 60

// Aircraft is one aircraft as exposed by the API. Nil fields are unknown.
type Aircraft struct {
	Hex    string `json:"hex"`
	Flight string `json:"flight,omitempty"`
	Squawk string `json:"squawk,omitempty"`
	// Emergency is set for the emergency squawks only.
	Emergency string   `json:"emergency,omitempty"`
	Lat       *float64 `json:"lat,omitempty"`
	Lon       *float64 `json:"lon,omitempty"`
	Altitude  *float64 `json:"altitude,omitempty"`
	OnGround  bool     `json:"on_ground"`
	Speed     *float64 `json:"speed,omitempty"`
	Track     *float64 `json:"track,omitempty"`
	VertRate  *float64 `json:"vert_rate,omitempty"`
	Seen      *float64 `json:"seen,omitempty"`
	Messages  *int64   `json:"messages,omitempty"`
	RSSI      *float64 `json:"rssi,omitempty"`
	// CurrentTrack is Track in whole degrees, set by the feed only when Track
	// is known to belong to the position. Parse leaves it nil.
	CurrentTrack *int `json:"current_track,omitempty"`
	// SeenPos is the position age in seconds, set only with a position.
	SeenPos *float64 `json:"seen_pos,omitempty"`
}

// Frame is the content of one aircraft.json file.
type Frame struct {
	Now      time.Time
	Aircraft []Aircraft
	// Skipped counts entries that could not be decoded.
	Skipped int
}

type rawAircraft struct {
	Hex      string          `json:"hex"`
	Flight   string          `json:"flight"`
	Squawk   string          `json:"squawk"`
	Lat      *float64        `json:"lat"`
	Lon      *float64        `json:"lon"`
	Altitude json.RawMessage `json:"altitude"`
	AltBaro  json.RawMessage `json:"alt_baro"`
	Speed    *float64        `json:"speed"`
	GS       *float64        `json:"gs"`
	Track    *float64        `json:"track"`
	VertRate *float64        `json:"vert_rate"`
	BaroRate *float64        `json:"baro_rate"`
	Seen     *float64        `json:"seen"`
	SeenPos  *float64        `json:"seen_pos"`
	Messages *int64          `json:"messages"`
	RSSI     *float64        `json:"rssi"`
}

// Parse decodes a dump1090-mutability or readsb aircraft.json document.
// Undecodable aircraft entries are skipped and counted.
// The result is sorted by hex and never has a nil Aircraft slice.
func Parse(data []byte) (Frame, error) {
	var raw struct {
		Now      *float64          `json:"now"`
		Aircraft []json.RawMessage `json:"aircraft"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Frame{}, fmt.Errorf("parse aircraft.json: %w", err)
	}
	if raw.Now == nil {
		return Frame{}, errors.New(`parse aircraft.json: missing "now"`)
	}

	sec, frac := math.Modf(*raw.Now)
	frame := Frame{
		Now:      time.Unix(int64(sec), int64(frac*1e9)).UTC(),
		Aircraft: make([]Aircraft, 0, len(raw.Aircraft)),
	}
	for _, entry := range raw.Aircraft {
		a, keep, err := parseAircraft(entry)
		switch {
		case err != nil:
			frame.Skipped++
		case keep:
			frame.Aircraft = append(frame.Aircraft, a)
		}
	}
	slices.SortFunc(frame.Aircraft, func(a, b Aircraft) int { return strings.Compare(a.Hex, b.Hex) })
	return frame, nil
}

// ParseEntry decodes one aircraft of an aircraft.json document or of a service
// with the same fields. keep is false for entries that are valid but stale or
// without an address.
func ParseEntry(entry []byte) (a Aircraft, keep bool, err error) { return parseAircraft(entry) }

// parseAircraft decodes one entry. keep is false for entries that are valid
// but must be dropped.
func parseAircraft(entry json.RawMessage) (a Aircraft, keep bool, err error) {
	var r rawAircraft
	if err := json.Unmarshal(entry, &r); err != nil {
		return Aircraft{}, false, fmt.Errorf("aircraft entry: %w", err)
	}
	alt := r.Altitude
	if len(alt) == 0 {
		alt = r.AltBaro
	}
	feet, onGround, err := parseAltitude(alt)
	if err != nil {
		return Aircraft{}, false, err
	}
	hex := strings.ToLower(strings.TrimSpace(r.Hex))
	if hex == "" || hex == "000000" || (r.Seen != nil && *r.Seen > maxAge) {
		return Aircraft{}, false, nil
	}
	a = Aircraft{
		Hex:       hex,
		Flight:    strings.TrimSpace(r.Flight),
		Squawk:    r.Squawk,
		Emergency: emergencies[r.Squawk],
		Altitude:  feet,
		OnGround:  onGround,
		Speed:     cmp.Or(r.Speed, r.GS),
		Track:     r.Track,
		VertRate:  cmp.Or(r.VertRate, r.BaroRate),
		Seen:      r.Seen,
		Messages:  r.Messages,
		RSSI:      r.RSSI,
	}
	if r.Lat != nil && r.Lon != nil && (r.SeenPos == nil || *r.SeenPos <= maxAge) {
		a.Lat, a.Lon, a.SeenPos = r.Lat, r.Lon, r.SeenPos
	}
	return a, true, nil
}

func parseAltitude(raw json.RawMessage) (feet *float64, onGround bool, err error) {
	if len(raw) == 0 {
		return nil, false, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, false, fmt.Errorf("altitude: %w", err)
	}
	switch value := v.(type) {
	case nil:
		return nil, false, nil
	case float64:
		return &value, false, nil
	case string:
		if value == "ground" {
			return nil, true, nil
		}
	}
	return nil, false, fmt.Errorf("unsupported altitude %s", raw)
}
