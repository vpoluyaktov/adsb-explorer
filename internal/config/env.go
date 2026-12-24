package config

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

func validAddress(address string) bool {
	host, port, err := net.SplitHostPort(address)
	n, perr := strconv.Atoi(port)
	return err == nil && perr == nil && host != "" && n > 0 && n <= 65535
}

func validDecoderMode(mode string) bool { return mode == DecoderSystemd || mode == DecoderProcess }

// ApplyEnv overrides the configuration with environment variables. An empty
// variable counts as unset; an invalid one is an error naming it.
func (c *Config) ApplyEnv(getenv func(string) string) error {
	get := func(name string) string { return strings.TrimSpace(getenv(name)) }
	invalid := func(name, want string) error {
		return fmt.Errorf("environment variable %s: %q is not %s", name, get(name), want)
	}

	if v := get("DECODER_MODE"); v != "" {
		if !validDecoderMode(v) {
			return invalid("DECODER_MODE", DecoderSystemd+" or "+DecoderProcess)
		}
		c.DecoderMode = v
	}
	if v := get("AIRCRAFT_JSON"); v != "" {
		c.AircraftJSON = v
	}
	if v := get("APP_DATA_DIR"); v != "" {
		c.DataDir = v
	}
	if v := get("RAW_ADDRESS"); v != "" {
		if !validAddress(v) {
			return invalid("RAW_ADDRESS", "host:port")
		}
		c.RawAddress = v
	}
	if v := get("SDR_DEVICE"); v != "" {
		c.SDRDevice = v
	}

	lat, lon := get("LOCATION_LAT"), get("LOCATION_LON")
	if (lat == "") != (lon == "") {
		return errors.New("environment variables LOCATION_LAT and LOCATION_LON: set both or neither")
	}
	if lat != "" {
		var location Location
		for _, coordinate := range []struct {
			name, value string
			limit       float64
			target      *float64
		}{
			{"LOCATION_LAT", lat, 90, &location.Lat},
			{"LOCATION_LON", lon, 180, &location.Lon},
		} {
			f, err := strconv.ParseFloat(coordinate.value, 64)
			// Written this way round so that NaN is refused.
			if err != nil || !(f >= -coordinate.limit && f <= coordinate.limit) {
				// The value is left out: a position does not belong in the log.
				return fmt.Errorf("environment variable %s: not a number from -%v to %v",
					coordinate.name, coordinate.limit, coordinate.limit)
			}
			*coordinate.target = f
		}
		c.Location = &location
	}

	if v := get("ALLOWED_ORIGINS"); v != "" {
		origins := []string{}
		for _, origin := range strings.Split(v, ",") {
			if origin = strings.TrimSpace(origin); origin != "" {
				origins = append(origins, origin)
			}
		}
		if len(origins) == 0 {
			return invalid("ALLOWED_ORIGINS", "a comma-separated list of origins")
		}
		c.AllowedOrigins = origins
	}

	for _, days := range []struct {
		name   string
		target *int
	}{{"HISTORY_DAYS", &c.HistoryDays}, {"STATS_DAYS", &c.StatsDays}} {
		if v := get(days.name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return invalid(days.name, "a whole number of days, 0 or more")
			}
			*days.target = n
		}
	}

	if v := get("LOOKUPS"); v != "" {
		if v != "true" && v != "false" {
			return invalid("LOOKUPS", "true or false")
		}
		c.Lookups = v == "true"
	}

	// Go falls back to UTC silently, which would shift the daily statistics.
	// Only checked for the container, where .env sets it.
	if v := get("TZ"); v != "" && c.DecoderMode == DecoderProcess && !strings.HasPrefix(v, "/") {
		if _, err := time.LoadLocation(strings.TrimPrefix(v, ":")); err != nil {
			return invalid("TZ", "a known time zone")
		}
	}
	return nil
}
