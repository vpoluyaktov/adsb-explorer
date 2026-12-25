package config_test

import (
	"errors"
	"testing"

	"adsb-explorer/internal/config"
)

func TestZoneName(t *testing.T) {
	for _, tt := range []struct {
		tz   string
		set  bool
		link string
		want string
	}{
		{tz: "America/New_York", set: true, want: "America/New_York"},
		{tz: ":Europe/Berlin", set: true, want: "Europe/Berlin"},
		{tz: "/usr/share/zoneinfo/Europe/Berlin", set: true, want: "Europe/Berlin"},
		{tz: "", set: true, link: "/usr/share/zoneinfo/Europe/Berlin", want: "UTC"},
		{tz: "Local", set: true},
		{tz: "No/Such_Zone", set: true},
		{tz: "/etc/localtime", set: true},
		{link: "/usr/share/zoneinfo/America/New_York", want: "America/New_York"},
		{link: "../usr/share/zoneinfo/posix/Europe/Berlin", want: "Europe/Berlin"},
		{link: "/somewhere/else"},
		{},
	} {
		got := config.ZoneName(
			func(string) (string, bool) { return tt.tz, tt.set },
			func(string) (string, error) {
				if tt.link == "" {
					return "", errors.New("not a link")
				}
				return tt.link, nil
			})
		if got != tt.want {
			t.Errorf("TZ %q (set %v), link %q: %q, want %q", tt.tz, tt.set, tt.link, got, tt.want)
		}
	}
}
