package decoder

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func logged(t *testing.T, lines ...string) string {
	t.Helper()
	var out bytes.Buffer
	l := newLineLog(slog.New(slog.NewTextHandler(&out, nil)))
	for _, line := range lines {
		if _, err := fmt.Fprintln(l, line); err != nil {
			t.Fatal(err)
		}
	}
	return out.String()
}

func TestLineLogIgnoresTimestamps(t *testing.T) {
	out := logged(t,
		"Wed Dec  2 09:00:00 2026 UTC  dump1090-mutability v1 starting up.",
		"Wed Dec 23 19:00:10 2026 +03  dump1090-mutability v1 starting up.",
		"Thu Dec 24 00:00:20 2026 PST  dump1090-mutability v1 starting up.",
		"Thu Dec 24 00:00:30 2026 PST  another message",
	)
	if n := strings.Count(out, "starting up"); n != 1 {
		t.Errorf("start line logged %d times: %s", n, out)
	}
	if !strings.Contains(out, "another message") || !strings.Contains(out, "Dec  2 09:00:00") {
		t.Errorf("lines must be logged as printed: %s", out)
	}
}

func TestLineLogMasksSerials(t *testing.T) {
	var seen []string
	var out bytes.Buffer
	l := newLineLog(slog.New(slog.NewTextHandler(&out, nil)))
	l.watch = func(line string) { seen = append(seen, line) }
	if _, err := l.Write([]byte("0: Generic, RTL2832U, SN: SECRET1\r\n1: Generic, RTL2832U, SN: SECRET2 (currently selected)\n")); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if strings.Contains(got, "SECRET") || strings.Count(got, "SN: ***") != 2 || !strings.Contains(got, "(currently selected)") {
		t.Errorf("log: %s", got)
	}
	// Device selection still needs the real serial.
	if len(seen) != 2 || !strings.Contains(seen[0], "SECRET1") {
		t.Errorf("watch saw %q", seen)
	}
	if got := maskSerials("a, SN: SECRET\nb, SN: SECRET\n"); got != "a, SN: ***\nb, SN: ***\n" {
		t.Errorf("several lines: %q", got)
	}
}
