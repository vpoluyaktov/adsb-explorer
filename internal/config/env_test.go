package config_test

import (
	"reflect"
	"strings"
	"testing"

	"adsb-explorer/internal/config"
)

func env(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestApplyEnvOverrides(t *testing.T) {
	got := config.Default()
	got.Location = &config.Location{Lat: 1, Lon: 2}
	err := got.ApplyEnv(env(map[string]string{
		"DECODER_MODE": "process", "AIRCRAFT_JSON": "/x/aircraft.json", "APP_DATA_DIR": "/data",
		"SDR_DEVICE": " 00000001 ", "LOCATION_LAT": "-10.5", "LOCATION_LON": "20.5",
		"ALLOWED_ORIGINS": "a.example, b.example,", "HISTORY_DAYS": "0", "STATS_DAYS": "7",
		"LOOKUPS": "false", "TZ": "UTC",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := config.Default()
	want.DecoderMode, want.AircraftJSON, want.DataDir = "process", "/x/aircraft.json", "/data"
	want.SDRDevice, want.Location = "00000001", &config.Location{Lat: -10.5, Lon: 20.5}
	want.AllowedOrigins = []string{"a.example", "b.example"}
	want.HistoryDays, want.StatsDays, want.Lookups = 0, 7, false
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestEmptyVariablesAreUnset(t *testing.T) {
	got := config.Default()
	got.HistoryDays, got.Lookups = 5, false
	want := got
	empty := func(string) string { return "  " }
	if err := got.ApplyEnv(empty); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestInvalidVariablesAreNamed(t *testing.T) {
	tests := []struct {
		name, value string
		also        map[string]string
	}{
		{"DECODER_MODE", "docker", nil},
		{"RAW_ADDRESS", "30005", nil},
		{"LOCATION_LAT", "1", nil},
		{"LOCATION_LON", "1", nil},
		{"LOCATION_LAT", "91", map[string]string{"LOCATION_LON": "0"}},
		{"LOCATION_LON", "NaN", map[string]string{"LOCATION_LAT": "0"}},
		{"ALLOWED_ORIGINS", " , ", nil},
		{"HISTORY_DAYS", "-1", nil},
		{"STATS_DAYS", "1.5", nil},
		{"LOOKUPS", "yes", nil},
		{"TZ", "Nowhere/Town", map[string]string{"DECODER_MODE": "process"}},
	}
	for _, tt := range tests {
		vars := map[string]string{tt.name: tt.value}
		for k, v := range tt.also {
			vars[k] = v
		}
		cfg := config.Default()
		if err := cfg.ApplyEnv(env(vars)); err == nil || !strings.Contains(err.Error(), tt.name) {
			t.Errorf("%s=%q: %v", tt.name, tt.value, err)
		}
	}
}

func TestDecoderModeInFile(t *testing.T) {
	got, err := load(t, `{"decoder_mode":"process"}`)
	if err != nil || got.DecoderMode != config.DecoderProcess {
		t.Errorf("%q, %v", got.DecoderMode, err)
	}
	for _, bad := range []string{`{"decoder_mode":""}`, `{"decoder_mode":"x"}`, `{"sdr_device":"1"}`} {
		if _, err := load(t, bad); err == nil {
			t.Errorf("%s: want error", bad)
		}
	}
}
