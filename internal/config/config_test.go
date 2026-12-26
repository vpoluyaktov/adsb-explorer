package config_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"adsb-explorer/internal/config"
)

func load(t *testing.T, content string) (config.Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return config.Load(path, true)
}

func TestDefaults(t *testing.T) {
	want := config.Config{
		Listen:         "0.0.0.0:8095",
		AircraftJSON:   "/run/adsb-decoder/aircraft.json",
		DataDir:        "data",
		AllowedOrigins: []string{},
		Lookups:        true,
		HistoryDays:    30,
		StatsDays:      365,
		DecoderMode:    "systemd",
		Online:         true,
		WeatherEnabled: true,
		OnlineRadiusNM: 100,
	}
	missing := filepath.Join(t.TempDir(), "config.json")
	got, err := config.Load(missing, false)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("missing default file: %+v, %v", got, err)
	}
	got, err = load(t, "{}")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("empty object: %+v, %v", got, err)
	}
	if _, err := config.Load(missing, true); err == nil {
		t.Error("missing explicit file: want error")
	}
}

func TestExampleFile(t *testing.T) {
	got, err := config.Load("../../config.example.json", true)
	if err != nil {
		t.Fatal(err)
	}
	if got.Location != nil {
		t.Error("example file must omit location")
	}
}

func TestUnreadableFileIsAnErrorEvenIfImplicit(t *testing.T) {
	if _, err := config.Load(t.TempDir(), false); err == nil {
		t.Error("want error for a directory")
	}
}

func TestPartialAndBoundaryValues(t *testing.T) {
	got, err := load(t, `{"listen":"127.0.0.1:1","location":{"lat":-90,"lon":180},"allowed_origins":["a.example"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if got.Listen != "127.0.0.1:1" || got.DataDir != "data" || *got.Location != (config.Location{Lat: -90, Lon: 180}) ||
		len(got.AllowedOrigins) != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestLookupsSwitch(t *testing.T) {
	for in, want := range map[string]bool{"{}": true, `{"lookups":true}`: true, `{"lookups":false}`: false} {
		got, err := load(t, in)
		if err != nil || got.Lookups != want {
			t.Errorf("%s: %v, %v", in, got.Lookups, err)
		}
	}
	if _, err := load(t, `{"lookups":"no"}`); err == nil {
		t.Error("want error for a non-boolean")
	}
}

func TestRetentionDays(t *testing.T) {
	for in, want := range map[string][2]int{
		"{}":                                  {30, 365},
		`{"history_days":0,"stats_days":0}`:   {0, 0},
		`{"history_days":400,"stats_days":7}`: {400, 7},
	} {
		got, err := load(t, in)
		if err != nil || got.HistoryDays != want[0] || got.StatsDays != want[1] {
			t.Errorf("%s: %d %d, %v", in, got.HistoryDays, got.StatsDays, err)
		}
	}
	for _, key := range []string{"history_days", "stats_days"} {
		for _, value := range []string{"-1", "1.5", `"30"`} {
			if _, err := load(t, `{"`+key+`":`+value+`}`); err == nil {
				t.Errorf("%s %s: want error", key, value)
			}
		}
	}
}

func TestInvalid(t *testing.T) {
	tests := map[string]string{
		"empty file":       "",
		"malformed":        `{"listen":`,
		"null":             "null",
		"array":            "[]",
		"trailing data":    "{} {}",
		"unknown field":    `{"port":1}`,
		"unknown nested":   `{"location":{"lat":1,"lon":1,"alt":1}}`,
		"wrong type":       `{"listen":8095}`,
		"lat high":         `{"location":{"lat":90.001,"lon":0}}`,
		"lat low":          `{"location":{"lat":-90.001,"lon":0}}`,
		"lon high":         `{"location":{"lat":0,"lon":180.001}}`,
		"lon low":          `{"location":{"lat":0,"lon":-180.001}}`,
		"lat only":         `{"location":{"lat":1}}`,
		"empty location":   `{"location":{}}`,
		"empty data dir":   `{"data_dir":""}`,
		"empty input path": `{"aircraft_json":""}`,
	}
	for name, in := range tests {
		t.Run(name, func(t *testing.T) {
			if got, err := load(t, in); err == nil {
				t.Errorf("want error, got %+v", got)
			}
		})
	}
}
