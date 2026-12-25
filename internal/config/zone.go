package config

import (
	"strings"
	"time"
)

// ZoneName is the IANA name of the local time zone, or "" when it cannot be
// told. TZ decides if it is set; otherwise the target of /etc/localtime does.
func ZoneName(lookupEnv func(string) (string, bool), readlink func(string) (string, error)) string {
	value, set := lookupEnv("TZ")
	switch {
	case !set:
		target, err := readlink("/etc/localtime")
		if err != nil {
			return ""
		}
		value = target
		if !strings.Contains(value, "zoneinfo/") {
			return ""
		}
	case value == "":
		return "UTC" // as the time package reads it
	}
	value = strings.TrimPrefix(value, ":")
	if _, name, found := strings.Cut(value, "zoneinfo/"); found {
		value = strings.TrimPrefix(strings.TrimPrefix(name, "posix/"), "right/")
	}
	if value == "" || value == "Local" || strings.HasPrefix(value, "/") {
		return ""
	}
	if _, err := time.LoadLocation(value); err != nil {
		return ""
	}
	return value
}
