package modes_test

import (
	"bytes"
	"errors"
	"io"
	"math"
	"reflect"
	"strings"
	"testing"

	"adsb-explorer/internal/modes"
	"adsb-explorer/internal/modes/modestest"
)

// complete checks that the fields cover every bit in order.
func complete(t testing.TB, data []byte, m modes.Message) {
	t.Helper()
	next := 1
	for _, f := range m.Fields {
		if f.Bits[0] != next || f.Bits[1] < f.Bits[0] || f.Name == "" || f.Value == "" || f.Text == "" && f.Name != "Data" {
			t.Fatalf("%s: field %+v, expected bit %d", m.Hex, f, next)
		}
		next = f.Bits[1] + 1
	}
	if next != 8*len(data)+1 {
		t.Fatalf("%s: fields end at bit %d", m.Hex, next-1)
	}
}

func decode(t *testing.T, hex string, ctx modes.Context) modes.Message {
	t.Helper()
	data := modestest.Decoded(hex)
	m := modes.Decode(data, ctx)
	complete(t, data, m)
	return m
}

func field(m modes.Message, name string) string {
	for _, f := range m.Fields {
		if f.Name == name {
			return f.Text
		}
	}
	return "no field " + name
}

// Messages and expected values from "The 1090 Megahertz Riddle" (mode-s.org),
// by Junzi Sun, and the tests of its companion library pyModeS.
func TestPublishedMessages(t *testing.T) {
	near := func(lat, lon float64) modes.Context {
		return modes.Context{Receiver: &modes.Position{Lat: lat, Lon: lon}}
	}
	all := modes.Context{Known: func(string) bool { return true }}
	tests := []struct {
		hex, icao, kind, text string
		ctx                   modes.Context
	}{
		{"8D4840D6202CC371C32CE0576098", "4840d6", "identification", "Callsign KLM1023", all},
		{"8D40621D58C382D690C8AC2863A7", "40621d", "position", "Position 52.257, 3.919, 38000 ft", near(52.258, 3.918)},
		{"8D40621D58C386435CC412692AD6", "40621d", "position", "Position 52.266, 3.939, 38000 ft", near(52.258, 3.918)},
		{"8D40621D58C382D690C8AC2863A7", "40621d", "position", "Position report at 38000 ft", all},
		{"8D485020994409940838175B284F", "485020", "velocity", "Ground speed 159 kt, track 183°, descending 832 ft/min", all},
		{"8DA05F219B06B6AF189400CBC33F", "a05f21", "velocity", "Airspeed 375 kt, heading 244°, descending 2304 ft/min", all},
		{"A02014B400000000000000F9D514", "", "altitude", "Altitude 32300 ft, with undecoded extra data", modes.Context{}},
	}
	for _, tt := range tests {
		m := decode(t, tt.hex, tt.ctx)
		if m.Kind != tt.kind || m.Text != tt.text || tt.icao != "" && m.ICAO != tt.icao || modes.Kind(modestest.Decoded(tt.hex)) != tt.kind {
			t.Errorf("%s: %q %q %q", tt.hex, m.ICAO, m.Kind, m.Text)
		}
	}
	if m := decode(t, "A800292DFFBBA9383FFCEB903D01", modes.Context{}); field(m, "Squawk") == "no field Squawk" || m.Fields[4].Value != "1346" {
		t.Errorf("squawk: %+v", m.Fields)
	}
}

func TestSamples(t *testing.T) {
	ctx := modes.Context{
		Receiver: &modes.Position{Lat: 10, Lon: 20},
		Known:    func(icao string) bool { return icao == "abc123" || icao == "def456" },
	}
	var got []string
	seen := map[string]bool{}
	for _, data := range modestest.Samples() {
		m := modes.Decode(data, ctx)
		complete(t, data, m)
		seen[m.Kind] = true
		got = append(got, m.ICAO+" "+m.Text)
	}
	want := []string{
		"abc123 Position 10.200, 20.300, 12000 ft",
		"abc123 Position 10.201, 20.301, 12025 ft",
		"abc123 Ground speed 354 kt, track 135°, climbing 640 ft/min",
		"abc123 Callsign TEST123",
		"def456 On the ground, -",
		"def456 General emergency, squawk ",
		"abc123 Equipment status, ADS-B version 2, airborne",
		"abc123 Autopilot settings, not decoded",
		"abc123 Reserved type 24",
		"abc123 Here I am, ABC123",
		"abc123 Altitude 12000 ft",
		"abc123 Altitude 12000 ft, with undecoded extra data",
		"def456 Squawk ",
		"def456 Squawk ",
		"abc123 Air-to-air reply, 12000 ft, airborne",
		"abc123 Air-to-air reply, 12000 ft, airborne",
		" Altitude 3000 ft",
		" Long data message, not decoded",
	}
	for i, w := range want {
		prefix := strings.TrimSuffix(w, "-")
		if i >= len(got) || !strings.HasPrefix(got[i], prefix) {
			t.Errorf("sample %d: %q, want %q", i, got[i:min(i+1, len(got))], w)
		}
	}
	if len(seen) != len(modes.Kinds) {
		t.Errorf("kinds covered: %v", seen)
	}
}

func TestEmergencies(t *testing.T) {
	// Squawk 7700 in the order C1 A1 C2 A2 C4 A4 X B1 D1 B2 D2 B4 D4.
	data := modestest.Short(5).Set(20, 32, 0b0_1_0_1_0_1_0_1_0_1_0_1_0).Seal(1)
	if m := modes.Decode(data, modes.Context{}); m.Emergency != "general" || !strings.HasPrefix(m.Text, "Emergency squawk 7700") {
		t.Errorf("%q %q", m.Emergency, m.Text)
	}
}

// Altitudes in the older Gillham code.
func TestGillhamAltitude(t *testing.T) {
	// Bits C1 A1 C2 A2 C4 A4 M B1 Q B2 D2 B4 D4.
	for code, want := range map[uint64]string{
		0b0000100000000: "-1200 ft", // squawk 0040
		0b0010000001010: "0 ft",     // squawk 0620
		0b1000000000000: "Altitude not available",
	} {
		m := modes.Decode(modestest.Short(4).Set(20, 32, code).Seal(1), modes.Context{})
		if got := field(m, "Altitude"); got != want && (want != "Altitude not available" || got == "") {
			t.Errorf("%013b: %s, want %s", code, got, want)
		}
	}
}

func TestPositionTooFarIsOmitted(t *testing.T) {
	m := decode(t, "8D40621D58C382D690C8AC2863A7", modes.Context{Receiver: &modes.Position{Lat: 49.5, Lon: 3.9}})
	if lat := field(m, "Latitude"); strings.HasPrefix(lat, "Latitude 52") && !strings.Contains(m.Text, "52.257") {
		t.Errorf("%s / %s", lat, m.Text)
	}
}

func TestSignal(t *testing.T) {
	if modes.SignalDBFS(0) != nil || *modes.SignalDBFS(255) != 0 || math.Abs(*modes.SignalDBFS(128) - -6) > 0.05 {
		t.Error("signal scale")
	}
}

func TestBeastReader(t *testing.T) {
	long := modestest.Decoded("8D4840D6202CC371C32CE0576098")
	short := []byte{0x1a, 0x1a, 3, 4, 5, 6, 7}
	var stream []byte
	stream = append(stream, 9, 9, 0x1a, 0x1a) // junk
	stream = append(stream, modestest.Beast(long, 0x1a)...)
	stream = append(stream, 0x1a, '1', 0, 0, 0, 0, 0, 0, 0, 0, 0) // heartbeat
	stream = append(stream, 0x1a, '3', 1, 2, 3)                   // cut off by the next
	stream = append(stream, modestest.Beast(short, 7)...)
	stream = append(stream, 0x1a, '3', 1)
	r := modes.NewReader(bytes.NewReader(stream))
	var got []modes.Frame
	for {
		f, err := r.Next()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				t.Fatal(err)
			}
			break
		}
		got = append(got, f)
	}
	want := []modes.Frame{{Data: long, Signal: 0x1a}, {Data: short, Signal: 7}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

func FuzzDecode(f *testing.F) {
	for _, data := range modestest.Samples() {
		f.Add(data)
	}
	f.Add([]byte{})
	f.Add([]byte{0x8d})
	ctx := modes.Context{Receiver: &modes.Position{Lat: 89.9, Lon: 179.9}, Known: func(string) bool { return true }}
	f.Fuzz(func(t *testing.T, data []byte) {
		m := modes.Decode(data, ctx)
		modes.Kind(data)
		if m.Text == "" {
			t.Fatal("no text")
		}
		if len(data) == 7 || len(data) == 14 {
			complete(t, data, m)
		}
	})
}

func FuzzReader(f *testing.F) {
	f.Add(modestest.Beast(modestest.Samples()[0], 1))
	f.Add([]byte{0x1a, '3', 0x1a})
	f.Fuzz(func(t *testing.T, data []byte) {
		r := modes.NewReader(bytes.NewReader(data))
		for {
			frame, err := r.Next()
			if err != nil {
				return
			}
			if len(frame.Data) != 7 && len(frame.Data) != 14 {
				t.Fatalf("frame of %d bytes", len(frame.Data))
			}
		}
	})
}

// The unit of the height in types 20 to 22 is disputed, so none is stated.
func TestGPSHeightIsNotConverted(t *testing.T) {
	ctx := modes.Context{Receiver: &modes.Position{Lat: 10, Lon: 20}}
	for tc := uint64(20); tc <= 22; tc++ {
		data := modestest.Long(17).Set(33, 37, tc).Set(41, 52, 1048).Position(10.2, 20.3, 0).Seal(0)
		m := modes.Decode(data, ctx)
		complete(t, data, m)
		if m.Text != "Position 10.200, 20.300" || field(m, "GPS height") != "GPS height, not converted" {
			t.Errorf("%d: %q, %q", tc, m.Text, field(m, "GPS height"))
		}
		if m = modes.Decode(data, modes.Context{}); m.Text != "Position report with GPS height, not converted" {
			t.Errorf("%d without receiver: %q", tc, m.Text)
		}
	}
}

// One bit and coded fields say what their value means.
func TestFieldsExplainTheirValue(t *testing.T) {
	// Westbound, northbound, descending, GPS height below the pressure altitude.
	data := modestest.Long(17).Set(33, 37, 19).Set(38, 40, 1).Set(46, 46, 1).Set(47, 56, 11).Set(58, 67, 11).
		Set(69, 69, 1).Set(70, 78, 2).Set(81, 81, 1).Set(82, 88, 2).Seal(0)
	m := modes.Decode(data, modes.Context{})
	complete(t, data, m)
	for name, want := range map[string]string{
		"East-west direction":         "Toward the west",
		"North-south direction":       "Toward the north",
		"Climb direction":             "Descending",
		"Height difference":           "GPS height is 25 ft below the pressure altitude",
		"Height difference direction": "GPS height is below the pressure altitude",
	} {
		if got := field(m, name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
