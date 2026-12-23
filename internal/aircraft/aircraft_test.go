package aircraft_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"adsb-explorer/internal/aircraft"
)

func parseFile(t *testing.T, name string) aircraft.Frame {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	f, err := aircraft.Parse(data)
	if err != nil {
		t.Fatalf("Parse(%s): %v", name, err)
	}
	return f
}

func hexes(f aircraft.Frame) []string {
	out := []string{}
	for _, a := range f.Aircraft {
		out = append(out, a.Hex)
	}
	return out
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRecordedFrame(t *testing.T) {
	f := parseFile(t, "recorded_aircraft.json")
	if want := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC); !f.Now.Equal(want) {
		t.Errorf("Now = %v, want %v", f.Now, want)
	}
	// 000000 and the aircraft not seen for more than 60 s are dropped.
	if got, want := hexes(f), []string{"f00001", "f00002", "f00004"}; !slices.Equal(got, want) {
		t.Fatalf("hexes = %v, want %v", got, want)
	}
	a := f.Aircraft[0]
	if a.Flight != "TST101" || a.Squawk != "1000" || a.OnGround {
		t.Errorf("unexpected aircraft %s", asJSON(t, a))
	}
	if a.Altitude == nil || *a.Altitude != 3850 || a.Speed == nil || *a.Speed != 156 ||
		a.VertRate == nil || *a.VertRate != 0 || a.Lat == nil || a.Lon == nil {
		t.Errorf("missing or wrong values %s", asJSON(t, a))
	}
}

func TestRecordedHistoryInvariants(t *testing.T) {
	files, err := filepath.Glob("testdata/recorded_history_*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no history fixtures: %v", err)
	}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			f := parseFile(t, filepath.Base(path))
			if f.Aircraft == nil {
				t.Fatal("Aircraft is nil")
			}
			if !slices.IsSorted(hexes(f)) {
				t.Errorf("not sorted: %v", hexes(f))
			}
			for _, a := range f.Aircraft {
				if (a.Lat == nil) != (a.Lon == nil) {
					t.Errorf("%s: half a position", a.Hex)
				}
				if a.Flight != strings.TrimSpace(a.Flight) {
					t.Errorf("%s: flight not trimmed", a.Hex)
				}
			}
		})
	}
}

func TestReadsbDialect(t *testing.T) {
	f := parseFile(t, "synthetic_readsb.json")
	if got, want := hexes(f), []string{"abc123", "~2a0001"}; !slices.Equal(got, want) {
		t.Fatalf("hexes = %v, want %v", got, want)
	}
	want := `{"hex":"abc123","flight":"TEST123","squawk":"1200","lat":10.6,"lon":20.6,"altitude":3850,"on_ground":false,"speed":156.4,"track":195.5,"vert_rate":-640,"seen":0.1,"messages":927,"rssi":-18.9,"seen_pos":0.4}`
	if got := asJSON(t, f.Aircraft[0]); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// Zero is a value, not "missing"; ground omits altitude.
	want = `{"hex":"~2a0001","lat":0,"lon":0,"on_ground":true,"speed":0,"track":0,"vert_rate":0,"seen":0,"messages":0,"rssi":0,"seen_pos":0}`
	if got := asJSON(t, f.Aircraft[1]); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestEmergencySquawksArePreserved(t *testing.T) {
	f := parseFile(t, "synthetic_emergency.json")
	got := []string{}
	for _, a := range f.Aircraft {
		got = append(got, a.Squawk+" "+a.Emergency)
	}
	if want := []string{"7500 hijack", "7600 radio_failure", "7700 general"}; !slices.Equal(got, want) {
		t.Errorf("squawks = %v, want %v", got, want)
	}
}

func TestAircraftEdgeCases(t *testing.T) {
	const minimal = `{"hex":"a1","on_ground":false}`
	tests := []struct {
		name, in string
		want     string // "" means dropped
	}{
		{"only hex", `{"hex":"a1"}`, minimal},
		{"empty hex", `{"hex":""}`, ""},
		{"missing hex", `{"flight":"X"}`, ""},
		{"zero hex", `{"hex":"000000"}`, ""},
		{"seen 60 kept", `{"hex":"a1","seen":60}`, `{"hex":"a1","on_ground":false,"seen":60}`},
		{"seen above 60 dropped", `{"hex":"a1","seen":60.1}`, ""},
		{"blank flight", `{"hex":"a1","flight":"        "}`, minimal},
		{"lat without lon", `{"hex":"a1","lat":1}`, minimal},
		{"lon without lat", `{"hex":"a1","lon":1}`, minimal},
		{"seen_pos 60 kept", `{"hex":"a1","lat":1,"lon":2,"seen_pos":60}`, `{"hex":"a1","lat":1,"lon":2,"on_ground":false,"seen_pos":60}`},
		{"seen_pos 0 kept", `{"hex":"a1","lat":1,"lon":2,"seen_pos":0}`, `{"hex":"a1","lat":1,"lon":2,"on_ground":false,"seen_pos":0}`},
		{"seen_pos without position", `{"hex":"a1","seen_pos":1}`, minimal},
		{"seen_pos above 60", `{"hex":"a1","lat":1,"lon":2,"seen_pos":60.1}`, minimal},
		{"null values", `{"hex":"a1","altitude":null,"speed":null,"lat":null,"lon":null}`, minimal},
		{"negative altitude", `{"hex":"a1","altitude":-75}`, `{"hex":"a1","altitude":-75,"on_ground":false}`},
		{"ground, mutability", `{"hex":"a1","altitude":"ground"}`, `{"hex":"a1","on_ground":true}`},
		{"unknown fields ignored", `{"hex":"a1","mlat":[],"tisb":[],"nucp":7,"category":"A3"}`, minimal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := aircraft.Parse([]byte(`{"now":1,"aircraft":[` + tt.in + `]}`))
			if err != nil {
				t.Fatal(err)
			}
			if tt.want == "" {
				if len(f.Aircraft) != 0 {
					t.Fatalf("want dropped, got %s", asJSON(t, f.Aircraft))
				}
				return
			}
			if len(f.Aircraft) != 1 {
				t.Fatalf("got %d aircraft", len(f.Aircraft))
			}
			if got := asJSON(t, f.Aircraft[0]); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestEmptyFrames(t *testing.T) {
	for _, in := range []string{`{"now":1,"aircraft":[]}`, `{"now":1}`, `{"now":1,"aircraft":null}`} {
		f, err := aircraft.Parse([]byte(in))
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if !reflect.DeepEqual(f.Aircraft, []aircraft.Aircraft{}) {
			t.Errorf("%s: Aircraft = %#v, want empty non-nil", in, f.Aircraft)
		}
	}
}

func TestMalformedInput(t *testing.T) {
	full, err := os.ReadFile("testdata/recorded_aircraft.json")
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]string{
		"empty":             "",
		"half written":      string(full[:len(full)/2]),
		"not JSON":          "<html>",
		"null":              "null",
		"array":             "[]",
		"missing now":       `{"aircraft":[]}`,
		"string now":        `{"now":"x","aircraft":[]}`,
		"trailing data":     `{"now":1}{"now":1}`,
		"aircraft object":   `{"now":1,"aircraft":{}}`,
		"NUL-filled buffer": "\x00\x00\x00\x00",
	}
	for name, in := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := aircraft.Parse([]byte(in)); err == nil {
				t.Error("want error")
			}
		})
	}
}

func FuzzParse(f *testing.F) {
	for _, name := range []string{"recorded_aircraft.json", "synthetic_readsb.json", "synthetic_emergency.json"} {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		frame, err := aircraft.Parse(data)
		if err == nil && frame.Aircraft == nil {
			t.Error("nil Aircraft without error")
		}
	})
}

func TestBadEntriesAreSkipped(t *testing.T) {
	bad := []string{
		`{"hex":"b1","lat":"1"}`, `{"hex":"b1","lon":false}`, `{"hex":"b1","altitude":"high"}`,
		`{"hex":"b1","alt_baro":true}`, `{"hex":"b1","altitude":{}}`, `{"hex":123}`, `{"hex":"b1","flight":7}`,
		`{"hex":"b1","squawk":7700}`, `{"hex":"b1","speed":"fast"}`, `{"hex":"b1","messages":1.5}`,
		`{"hex":"b1","seen":[]}`, `"text"`, `42`, `[]`,
	}
	for _, entry := range bad {
		f, err := aircraft.Parse([]byte(`{"now":1,"aircraft":[{"hex":"c1"},` + entry + `,{"hex":"a1"}]}`))
		if err != nil {
			t.Errorf("%s: frame rejected: %v", entry, err)
			continue
		}
		if got := hexes(f); !slices.Equal(got, []string{"a1", "c1"}) || f.Skipped != 1 {
			t.Errorf("%s: hexes %v, skipped %d", entry, got, f.Skipped)
		}
	}
}

func TestSkippedCount(t *testing.T) {
	tests := map[string]struct {
		list          string
		kept, skipped int
	}{
		"empty":                       {``, 0, 0},
		"only bad":                    {`1,2,3`, 0, 3},
		"dropped entries not counted": {`{"hex":""},{"hex":"000000"},{"hex":"a1","seen":61},null`, 0, 0},
	}
	for name, tt := range tests {
		f, err := aircraft.Parse([]byte(`{"now":1,"aircraft":[` + tt.list + `]}`))
		if err != nil || f.Aircraft == nil || len(f.Aircraft) != tt.kept || f.Skipped != tt.skipped {
			t.Errorf("%s: %+v, %v", name, f, err)
		}
	}
}

func TestEmergencyField(t *testing.T) {
	for squawk, want := range map[string]string{
		"7500": "hijack", "7600": "radio_failure", "7700": "general",
		"7000": "", "7501": "", "1200": "", "": "",
	} {
		f, err := aircraft.Parse([]byte(`{"now":1,"aircraft":[{"hex":"a1","squawk":"` + squawk + `"}]}`))
		if err != nil || len(f.Aircraft) != 1 {
			t.Fatalf("%q: %v", squawk, err)
		}
		if got := f.Aircraft[0].Emergency; got != want {
			t.Errorf("%q: emergency %q, want %q", squawk, got, want)
		}
		if got := strings.Contains(asJSON(t, f.Aircraft[0]), `"emergency"`); got != (want != "") {
			t.Errorf("%q: emergency key present = %v", squawk, got)
		}
	}
}
