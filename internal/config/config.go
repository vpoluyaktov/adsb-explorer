// Package config loads the JSON configuration file.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// DefaultPath is the config file used when -config is not given.
const DefaultPath = "config.json"

// Location is the receiver position.
type Location struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// UnmarshalJSON requires both coordinates and rejects unknown fields.
func (l *Location) UnmarshalJSON(data []byte) error {
	var raw struct {
		Lat *float64 `json:"lat"`
		Lon *float64 `json:"lon"`
	}
	if err := decodeStrict(data, &raw); err != nil {
		return fmt.Errorf("location: %w", err)
	}
	if raw.Lat == nil || raw.Lon == nil {
		return errors.New("location requires both lat and lon")
	}
	l.Lat, l.Lon = *raw.Lat, *raw.Lon
	return nil
}

// Decoder modes.
const (
	// DecoderSystemd controls the decoder's systemd service.
	DecoderSystemd = "systemd"
	// DecoderProcess runs the decoder as a child process.
	DecoderProcess = "process"
)

// Config is the application configuration.
type Config struct {
	Listen         string    `json:"listen"`
	AircraftJSON   string    `json:"aircraft_json"`
	DataDir        string    `json:"data_dir"`
	Location       *Location `json:"location"`
	AllowedOrigins []string  `json:"allowed_origins"`
	// Lookups enables adsbdb lookups.
	Lookups bool `json:"lookups"`
	// HistoryDays is how long flights and tracks are kept; 0 keeps everything.
	HistoryDays int `json:"history_days"`
	// StatsDays is how long daily statistics are kept; 0 keeps everything.
	StatsDays int `json:"stats_days"`
	// DecoderMode is DecoderSystemd or DecoderProcess.
	DecoderMode string `json:"decoder_mode"`
	// RawAddress is host:port of a Beast output for the raw data screen, outside
	// process mode, which has its own.
	RawAddress string `json:"raw_address"`
	// Online offers aircraft from adsb.lol that the antenna does not hear.
	Online bool `json:"online"`
	// OnlineAPIKey is secret: never logged or served.
	OnlineAPIKey string `json:"online_api_key"`
	// With both of these, both secret, OpenSky is asked instead of adsb.lol.
	OpenSkyClientID     string `json:"opensky_client_id"`
	OpenSkyClientSecret string `json:"opensky_client_secret"`
	// OnlineDailyLimit is the requests a day, for OpenSky the credits; 0 means
	// the default.
	OnlineDailyLimit int `json:"online_daily_limit"`
	// OnlineRadiusNM is the radius around the receiver, 10 to 200.
	OnlineRadiusNM int `json:"online_radius_nm"`
	// WeatherEnabled downloads the weather reports for the pressure on Radar.
	WeatherEnabled bool `json:"weather_enabled"`
	// SDRDevice is the serial number of the dongle in process mode; empty takes
	// the first one. Only the SDR_DEVICE environment variable sets it.
	SDRDevice string `json:"-"`
	// SDRGain is the tuner gain in dB in process mode; empty leaves the
	// decoder at its default, the maximum. Only SDR_GAIN sets it.
	SDRGain string `json:"-"`
}

// Default returns the configuration used for omitted fields.
func Default() Config {
	return Config{
		Listen:         "0.0.0.0:8095",
		AircraftJSON:   "/run/adsb-decoder/aircraft.json",
		DataDir:        "data",
		AllowedOrigins: []string{},
		Lookups:        true,
		Online:         true,
		WeatherEnabled: true,
		OnlineRadiusNM: 100,
		HistoryDays:    30,
		StatsDays:      365,
		DecoderMode:    DecoderSystemd,
	}
}

// Load reads the config file at path. A missing file yields the defaults
// unless the path was given explicitly.
func Load(path string, explicit bool) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) && !explicit {
		return cfg, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	if trimmed := bytes.TrimSpace(data); len(trimmed) == 0 || trimmed[0] != '{' {
		return Config{}, fmt.Errorf("parse config %s: not a JSON object", path)
	}
	if err := decodeStrict(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := cfg.validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config %s: %w", path, err)
	}
	return cfg, nil
}

func decodeStrict(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("unexpected data after JSON value")
	}
	return nil
}

func (c Config) validate() error {
	if c.Listen == "" || c.AircraftJSON == "" || c.DataDir == "" {
		return errors.New("listen, aircraft_json and data_dir must not be empty")
	}
	if c.HistoryDays < 0 || c.StatsDays < 0 {
		return errors.New("history_days and stats_days must not be negative")
	}
	if c.RawAddress != "" && !validAddress(c.RawAddress) {
		return fmt.Errorf("raw_address %q is not host:port", c.RawAddress)
	}
	if !validKey(c.OnlineAPIKey) {
		return errors.New("online_api_key must be printable characters without spaces")
	}
	if !validKey(c.OpenSkyClientID) || !validKey(c.OpenSkyClientSecret) {
		return errors.New("opensky_client_id and opensky_client_secret must be printable characters without spaces")
	}
	if c.OnlineDailyLimit < 0 {
		return errors.New("online_daily_limit must not be negative")
	}
	if c.OnlineRadiusNM < minRadius || c.OnlineRadiusNM > maxRadius {
		return fmt.Errorf("online_radius_nm must be %d to %d", minRadius, maxRadius)
	}
	if !validDecoderMode(c.DecoderMode) {
		return fmt.Errorf("decoder_mode %q is not %q or %q", c.DecoderMode, DecoderSystemd, DecoderProcess)
	}
	if l := c.Location; l != nil {
		if l.Lat < -90 || l.Lat > 90 {
			return fmt.Errorf("location.lat %v out of range [-90, 90]", l.Lat)
		}
		if l.Lon < -180 || l.Lon > 180 {
			return fmt.Errorf("location.lon %v out of range [-180, 180]", l.Lon)
		}
	}
	return nil
}
