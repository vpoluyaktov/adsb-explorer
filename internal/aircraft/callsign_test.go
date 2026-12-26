package aircraft_test

import (
	"testing"

	"adsb-explorer/internal/aircraft"
)

func TestPlaceholderCallsigns(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"": "", "0": "", "00000000": "", "0000 ": "", "  000": "",
		"N100": "N100", "0A1": "0A1", "100": "100", "000A": "000A", "TEST000 ": "TEST000", "O000": "O000",
	} {
		if got := aircraft.Callsign(in); got != want {
			t.Errorf("Callsign(%q) = %q, want %q", in, got, want)
		}
		frame, err := aircraft.Parse([]byte(`{"now":1,"aircraft":[{"hex":"abc123","flight":"` + in + `"}]}`))
		if err != nil || len(frame.Aircraft) != 1 || frame.Aircraft[0].Flight != want {
			t.Errorf("parsed %q: %+v %v", in, frame.Aircraft, err)
		}
	}
}
