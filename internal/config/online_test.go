package config

import (
	"strings"
	"testing"
)

func TestOnlineSettings(t *testing.T) {
	c := Default()
	if !c.Online || c.OnlineRadiusNM != 100 || c.DailyLimit() != 500 {
		t.Errorf("defaults %+v", c)
	}
	env := map[string]string{"ONLINE_API_KEY": "abc", "ONLINE_RADIUS_NM": "200", "ONLINE": "false"}
	if err := c.ApplyEnv(func(n string) string { return env[n] }); err != nil {
		t.Fatal(err)
	}
	if c.Online || c.OnlineRadiusNM != 200 || c.DailyLimit() != 1000 {
		t.Errorf("%+v", c)
	}
	env = map[string]string{"ONLINE_DAILY_LIMIT": "50"}
	if err := c.ApplyEnv(func(n string) string { return env[n] }); err != nil || c.DailyLimit() != 50 {
		t.Errorf("%v %d", err, c.DailyLimit())
	}
	for name, value := range map[string]string{"ONLINE": "yes", "ONLINE_API_KEY": "top secret",
		"ONLINE_DAILY_LIMIT": "0", "ONLINE_RADIUS_NM": "201"} {
		c := Default()
		err := c.ApplyEnv(func(n string) string {
			if n == name {
				return value
			}
			return ""
		})
		if err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s=%s: %v", name, value, err)
		}
	}
}

func TestOpenSkySettings(t *testing.T) {
	apply := func(env map[string]string) (Config, error) {
		c := Default()
		return c, c.ApplyEnv(func(n string) string { return env[n] })
	}
	both := map[string]string{"OPENSKY_CLIENT_ID": "id", "OPENSKY_CLIENT_SECRET": "topsecret", "ONLINE_API_KEY": "k"}
	if c, err := apply(both); err != nil || !c.OpenSky() || c.DailyLimit() != 4000 {
		t.Errorf("%v %d", err, c.DailyLimit())
	}
	for set, missing := range map[string]string{"OPENSKY_CLIENT_ID": "OPENSKY_CLIENT_SECRET", "OPENSKY_CLIENT_SECRET": "OPENSKY_CLIENT_ID"} {
		_, err := apply(map[string]string{set: "topsecret"})
		if err == nil || !strings.HasPrefix(err.Error(), missing) || strings.Contains(err.Error(), "topsecret") {
			t.Errorf("only %s: %v", set, err)
		}
	}
	both["OPENSKY_CLIENT_SECRET"] = "top secret"
	if _, err := apply(both); err == nil || strings.Contains(err.Error(), "top secret") {
		t.Errorf("%v", err)
	}
}

func TestWeatherSetting(t *testing.T) {
	c := Default()
	if !c.WeatherEnabled {
		t.Error("off by default")
	}
	if err := c.ApplyEnv(func(n string) string { return map[string]string{"WEATHER_ENABLED": "false"}[n] }); err != nil || c.WeatherEnabled {
		t.Errorf("%v %t", err, c.WeatherEnabled)
	}
	if err := c.ApplyEnv(func(n string) string { return map[string]string{"WEATHER_ENABLED": "no"}[n] }); err == nil {
		t.Error("an invalid value")
	}
}

func TestGainSetting(t *testing.T) {
	for value, valid := range map[string]bool{
		"": true, "0": true, "0.0": true, "7": true, "40.2": true, "49.6": true, "50": true, "50.0": true, " 20 ": true,
		"50.1": false, "51": false, "-10": false, "-0": false, "+20": false, "1e1": false, "0x14": false, "NaN": false,
		"Inf": false, "20dB": false, "20 5": false, "20,5": false, ".5": false, "5.": false, "max": false, "2_0": false,
	} {
		c := Default()
		err := c.ApplyEnv(func(n string) string { return map[string]string{"SDR_GAIN": value}[n] })
		if (err == nil) != valid || err != nil && !strings.Contains(err.Error(), "SDR_GAIN") {
			t.Errorf("%q: %v", value, err)
		}
		if err == nil && c.SDRGain != strings.TrimSpace(value) {
			t.Errorf("%q gives %q", value, c.SDRGain)
		}
	}
}
