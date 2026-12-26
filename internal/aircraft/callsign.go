package aircraft

import "strings"

// Callsign is the callsign as reported, without surrounding space. One made
// only of zeros was never filled in and counts as missing.
func Callsign(s string) string {
	s = strings.TrimSpace(s)
	if strings.Trim(s, "0") == "" {
		return ""
	}
	return s
}
