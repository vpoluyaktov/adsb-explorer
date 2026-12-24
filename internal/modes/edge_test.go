package modes_test

import (
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"

	"adsb-explorer/internal/modes"
	"adsb-explorer/internal/modes/modestest"
)

func frames(t *testing.T, r io.Reader) []modes.Frame {
	t.Helper()
	reader := modes.NewReader(r)
	var out []modes.Frame
	for {
		f, err := reader.Next()
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatal(err)
			}
			return out
		}
		out = append(out, f)
	}
}

// Escapes anywhere in a frame, and reads cut at every place.
func TestReaderEscapesAndSplitReads(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	var stream []byte
	var want []modes.Frame
	for i := range 500 {
		data := make([]byte, 7+7*(i%2))
		for j := range data {
			data[j] = []byte{0x1a, '1', '2', '3', 0, byte(random.IntN(256))}[random.IntN(6)]
		}
		signal := []byte{0x1a, 9}[i%2]
		stream = append(stream, modestest.Beast(data, signal)...)
		want = append(want, modes.Frame{Data: data, Signal: signal})
		if i%7 == 0 {
			// A Mode A/C frame between them.
			stream = append(stream, 0x1a, '1', 0, 0, 0, 0, 0x1a, 0x1a, 0, 5, 0x12, 0x34)
		}
	}
	for name, r := range map[string]io.Reader{
		"whole":    bytes.NewReader(stream),
		"one byte": iotest.OneByteReader(bytes.NewReader(stream)),
		"halves":   iotest.HalfReader(bytes.NewReader(stream)),
	} {
		if got := frames(t, r); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %d frames of %d, or different ones", name, len(got), len(want))
		}
	}
}

// Every format and both lengths: fields cover all bits, whatever the content.
func TestFieldsCoverEveryFormat(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	ctx := modes.Context{Receiver: &modes.Position{Lat: 10, Lon: 20}, Known: func(string) bool { return true }}
	for df := range 32 {
		for range 3000 {
			n := 7
			if df >= 16 {
				n = 14
			}
			data := make([]byte, n)
			for i := range data {
				data[i] = byte(random.IntN(256))
			}
			data[0] = byte(df<<3) | data[0]&7
			m := modes.Decode(data, ctx)
			complete(t, data, m)
			if m.Text == "" || m.Kind != modes.Kind(data) {
				t.Fatalf("%X: %+v", data, m)
			}
		}
	}
}

// A mixed-in address is shown only for an aircraft the feed knows.
func TestMixedAddressNeedsAKnownAircraft(t *testing.T) {
	for _, df := range []int{0, 4, 5, 16, 20, 21} {
		b := modestest.Short(df)
		if df >= 16 {
			b = modestest.Long(df)
		}
		data := b.Seal(0xabc123)
		known := modes.Context{Known: func(icao string) bool { return icao == "abc123" }}
		if m := modes.Decode(data, known); m.ICAO != "abc123" {
			t.Errorf("DF%d known: %q", df, m.ICAO)
		}
		for name, ctx := range map[string]modes.Context{"nil": {}, "other": {Known: func(string) bool { return false }}} {
			m := modes.Decode(data, ctx)
			all := m.Text
			for _, f := range m.Fields {
				all += " " + f.Text
			}
			if m.ICAO != "" || strings.Contains(strings.ToUpper(all), "ABC123") {
				t.Errorf("DF%d %s: address shown: %q %s", df, name, m.ICAO, all)
			}
		}
	}
}

func TestUnavailableValuesAreOmitted(t *testing.T) {
	es := func(tc int) modestest.Builder { return modestest.Long(17).Set(9, 32, 0xabc123).Set(33, 37, uint64(tc)) }
	ctx := modes.Context{Receiver: &modes.Position{Lat: 10, Lon: 20}}
	for name, tt := range map[string]struct {
		data []byte
		text string
	}{
		"velocity":            {es(19).Set(38, 40, 1).Seal(0), "Speed report without values"},
		"airspeed":            {es(19).Set(38, 40, 3).Seal(0), "Speed report without values"},
		"reserved velocity":   {es(19).Set(38, 40, 7).Seal(0), "Speed report of a reserved kind"},
		"altitude only":       {es(0).Seal(0), "Position report"},
		"surface":             {es(5).Seal(0), "On the ground, "},
		"reserved type":       {es(23).Seal(0), "Reserved type 23"},
		"callsign":            {es(4).Seal(0), "Callsign not available"},
		"no altitude reply":   {modestest.Short(4).Seal(1), "Altitude not available"},
		"air to air, unknown": {modestest.Short(0).Seal(1), "Air-to-air reply, airborne"},
	} {
		m := modes.Decode(tt.data, ctx)
		complete(t, tt.data, m)
		if !strings.HasPrefix(m.Text, tt.text) || name != "surface" && m.Text != tt.text {
			t.Errorf("%s: %q, want %q", name, m.Text, tt.text)
		}
		if strings.Contains(m.Text, " 0 kt") || strings.Contains(m.Text, "-1000 ft") {
			t.Errorf("%s: invented value in %q", name, m.Text)
		}
	}
}
