package config

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func validAddress(address string) bool {
	host, port, err := net.SplitHostPort(address)
	n, perr := strconv.Atoi(port)
	return err == nil && perr == nil && host != "" && n > 0 && n <= 65535
}

const (
	minRadius, maxRadius = 10, 200

	dailyLimit        = 500
	dailyLimitWithKey = 1000
	dailyCredits      = 4000

	maxGain = 50
)

// OpenSky reports whether OpenSky is the source of online aircraft.
func (c Config) OpenSky() bool { return c.OpenSkyClientID != "" && c.OpenSkyClientSecret != "" }

// DailyLimit is the number of requests to adsb.lol a day, or of credits with
// OpenSky.
func (c Config) DailyLimit() int {
	switch {
	case c.OnlineDailyLimit > 0:
		return c.OnlineDailyLimit
	case c.OpenSky():
		return dailyCredits
	case c.OnlineAPIKey != "":
		return dailyLimitWithKey
	}
	return dailyLimit
}

// validKey keeps a key usable as a header value.
func validKey(key string) bool {
	return !strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' })
}

// gainPattern is a plain decimal number. A sign is left out on purpose: the
// decoder takes -10 to mean automatic gain.
var gainPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

func validGain(v string) bool {
	db, err := strconv.ParseFloat(v, 64)
	return gainPattern.MatchString(v) && err == nil && db <= maxGain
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
	if v := get("SDR_GAIN"); v != "" {
		if !validGain(v) {
			return invalid("SDR_GAIN", "a number from 0 to 50 (dB)")
		}
		c.SDRGain = v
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

	if v := get("ONLINE"); v != "" {
		if v != "true" && v != "false" {
			return invalid("ONLINE", "true or false")
		}
		c.Online = v == "true"
	}
	if v := get("ONLINE_API_KEY"); v != "" {
		if !validKey(v) {
			// The value is left out: it is secret.
			return errors.New("environment variable ONLINE_API_KEY: not a key; it has spaces or unusual characters")
		}
		c.OnlineAPIKey = v
	}
	for _, secret := range []struct {
		name   string
		target *string
	}{{"OPENSKY_CLIENT_ID", &c.OpenSkyClientID}, {"OPENSKY_CLIENT_SECRET", &c.OpenSkyClientSecret}} {
		if v := get(secret.name); v != "" {
			if !validKey(v) {
				// The value is left out: it is secret.
				return fmt.Errorf("environment variable %s: it has spaces or unusual characters", secret.name)
			}
			*secret.target = v
		}
	}
	// Checked here, where config.json and the environment have come together.
	if (c.OpenSkyClientID == "") != (c.OpenSkyClientSecret == "") {
		missing := "OPENSKY_CLIENT_ID (opensky_client_id)"
		if c.OpenSkyClientSecret == "" {
			missing = "OPENSKY_CLIENT_SECRET (opensky_client_secret)"
		}
		return fmt.Errorf("%s is missing: OpenSky needs both credentials", missing)
	}
	if v := get("ONLINE_DAILY_LIMIT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return invalid("ONLINE_DAILY_LIMIT", "a whole number above 0")
		}
		c.OnlineDailyLimit = n
	}
	if v := get("ONLINE_RADIUS_NM"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < minRadius || n > maxRadius {
			return invalid("ONLINE_RADIUS_NM", "a whole number from 10 to 200")
		}
		c.OnlineRadiusNM = n
	}

	if v := get("WEATHER_ENABLED"); v != "" {
		if v != "true" && v != "false" {
			return invalid("WEATHER_ENABLED", "true or false")
		}
		c.WeatherEnabled = v == "true"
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
