package history_test

import (
	"context"
	"testing"
	"time"

	"adsb-explorer/internal/aircraft"
	"adsb-explorer/internal/history"
)

// heard is north("a1", 10) with its callsign as the parser delivers it.
func heard(callsign string) aircraft.Aircraft {
	a := north("a1", 10)
	a.Flight = aircraft.Callsign(callsign)
	return a
}

func TestPlaceholderCallsignThenRealOne(t *testing.T) {
	t.Parallel()
	r := open(t)
	flight := func() string {
		r.flush()
		page, err := r.s.Search(context.Background(), history.Query{})
		if err != nil || len(page.Flights) != 1 {
			t.Fatalf("%+v %v", page, err)
		}
		return page.Flights[0].Flight
	}
	for _, step := range []struct{ sent, stored string }{
		{"00000000", ""}, {"TEST100", "TEST100"}, {"0000 ", "TEST100"},
	} {
		r.after(10*time.Second, heard(step.sent))
		if got := flight(); got != step.stored {
			t.Errorf("after %q: %q", step.sent, got)
		}
	}
}

// Rows written before are read as without a callsign, and stay as they are.
func TestStoredPlaceholderCallsigns(t *testing.T) {
	t.Parallel()
	r := open(t)
	ctx := context.Background()
	r.after(time.Second, heard(""))
	r.flush()
	for _, statement := range []string{
		"UPDATE flights SET flight = '00000000', call_key = '00000000'",
		"UPDATE record SET flight = '0000 '",
	} {
		if _, err := r.db().Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	check := func() {
		t.Helper()
		page, err := r.s.Search(ctx, history.Query{})
		if err != nil || len(page.Flights) != 1 || page.Flights[0].Flight != "" {
			t.Fatalf("%+v %v", page, err)
		}
		one, err := r.s.Flight(ctx, page.Flights[0].ID)
		if err != nil || one.Flight.Flight != "" {
			t.Errorf("%+v %v", one, err)
		}
		for search, found := range map[string]int{"0": 0, "0000": 0, "a1": 1} {
			page, err := r.s.Search(ctx, history.Query{Search: search})
			if err != nil || len(page.Flights) != found {
				t.Errorf("search %q: %d flights, %v", search, len(page.Flights), err)
			}
		}
	}
	check()
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(time.Hour) // the flight is over and is not touched again
	r.reopen()
	check()
	report := r.report()
	if report.Farthest == nil || report.Farthest.Flight != "" {
		t.Errorf("farthest %+v", report.Farthest)
	}
	var stored string
	if err := r.db().QueryRow("SELECT flight FROM flights").Scan(&stored); err != nil || stored != "00000000" {
		t.Errorf("the stored row changed: %q %v", stored, err)
	}
}
