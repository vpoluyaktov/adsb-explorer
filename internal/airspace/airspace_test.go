package airspace_test

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"adsb-explorer/internal/airspace"
	"adsb-explorer/internal/airspace/airspacetest"
)

type result struct {
	Available bool               `json:"available"`
	MagVar    *float64           `json:"mag_var"`
	Areas     []airspace.Area    `json:"areas"`
	Airports  []airspace.Airport `json:"airports"`
	Fixes     []airspace.Fix     `json:"fixes"`
	Navaids   []airspace.Navaid  `json:"navaids"`
	Airways   []airspace.Airway  `json:"airways"`
}

func decode(t *testing.T, r airspace.Response) result {
	t.Helper()
	z, err := gzip.NewReader(strings.NewReader(string(r.Gzip)))
	if err != nil {
		t.Fatal(err)
	}
	var out result
	if err := json.NewDecoder(z).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func fetch(dir, base string) error {
	return airspace.Fetcher{BaseURL: base, Backoff: time.Millisecond}.Fetch(context.Background(), dir)
}

func TestFetchAndCut(t *testing.T) {
	fake := airspacetest.New()
	// The first request fails inside a 200 answer and is tried again.
	fake.FailNext = 1
	server := httptest.NewServer(fake)
	defer server.Close()
	dir := t.TempDir()
	service := airspace.NewService(dir, 10, 20, nil)
	if got := service.Response(); got.Gzip != nil {
		t.Fatal("a map without a file")
	}
	if err := fetch(dir, server.URL); err != nil {
		t.Fatal(err)
	}
	for _, request := range fake.Requests() {
		// Nothing about the place may leave.
		for _, forbidden := range []string{"geometry=", "distance=", "inSR="} {
			if strings.Contains(request, forbidden) {
				t.Errorf("request with %s: %s", forbidden, request)
			}
		}
	}

	response := service.Response()
	got := decode(t, response)
	if !got.Available || got.MagVar == nil || *got.MagVar != -5.2 {
		t.Errorf("available %t, mag_var %v", got.Available, got.MagVar)
	}
	kinds := map[string]airspace.Area{}
	for _, a := range got.Areas {
		kinds[a.Kind] = a
	}
	if len(got.Areas) != 4 || kinds["R"].Kind == "" || kinds["ARTCC"].Kind == "" {
		t.Fatalf("areas %+v", got.Areas)
	}
	b := kinds["B"]
	if b.Floor == nil || *b.Floor != 0 || b.FloorRef != "SFC" || *b.Ceiling != 12500 || b.CeilingRef != "MSL" {
		t.Errorf("class B %+v", b)
	}
	if r := kinds["R"]; r.Ceiling == nil || *r.Ceiling != 18000 || r.CeilingRef != "STD" || *r.Floor != 500 {
		t.Errorf("restricted %+v", r)
	}
	if a := kinds["ARTCC"]; a.Floor != nil || a.Ceiling != nil || a.FloorRef != "" || a.CeilingRef != "" {
		t.Errorf("placeholders must be omitted: %+v", a)
	}

	if len(got.Airports) != 1 {
		t.Fatalf("airports %+v", got.Airports)
	}
	a := got.Airports[0]
	// The fetched file has no mark of its own: it is chosen when served.
	if a.Major != a.Primary || (response.Primary != "") != a.Primary || a.Primary && response.Primary != a.ID {
		t.Errorf("primary %q, airport %+v", response.Primary, a)
	}
	if !a.Primary {
		t.Error("no primary airport")
	}
	if a.ID != "KXXX" || !a.Major || *a.Elev != 433 || len(a.Runways) != 1 {
		t.Fatalf("airport %+v", a)
	}
	// 09 is flown eastwards, so its end is the western one.
	ends := a.Runways[0].Ends
	if math.Abs(ends[0][0]-20.08) > 1e-3 || math.Abs(ends[1][0]-20.12) > 1e-3 || math.Abs(ends[0][1]-10.11) > 1e-3 {
		t.Errorf("runway %v", ends)
	}
	if len(got.Fixes) != 1 || len(got.Navaids) != 1 || got.Navaids[0].Type != "VORTAC" {
		t.Errorf("fixes %+v, navaids %+v", got.Fixes, got.Navaids)
	}
	if len(got.Airways) != 1 || len(got.Airways[0].Line) != 3 || !got.Airways[0].Low {
		t.Errorf("airways %+v", got.Airways)
	}

	// A failing download keeps the old file, and so the map.
	before, err := os.ReadFile(airspace.Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	for name, breakIt := range map[string]func(){
		"errors":      func() { fake.FailNext = 1000 },
		"short count": func() { fake.FailNext, fake.ExtraCount = 0, 1 },
	} {
		breakIt()
		if err := fetch(dir, server.URL); err == nil {
			t.Errorf("%s: want error", name)
		}
		after, err := os.ReadFile(airspace.Path(dir))
		if err != nil || string(after) != string(before) {
			t.Errorf("%s: file changed, %v", name, err)
		}
	}
	entries, err := os.ReadDir(dir + "/airspace")
	if err != nil || len(entries) != 1 {
		t.Errorf("left over files: %v %v", entries, err)
	}

	// A damaged file keeps the map that was loaded; a removed one ends it.
	if err := os.WriteFile(airspace.Path(dir), []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := service.Response(); got.ETag != response.ETag {
		t.Error("damaged file replaced the map")
	}
	if err := os.Remove(airspace.Path(dir)); err != nil {
		t.Fatal(err)
	}
	if got := service.Response(); got.Gzip != nil {
		t.Error("removed file still served")
	}
}

func TestPagesAreFollowed(t *testing.T) {
	fake := airspacetest.New()
	fake.PageLimit = 1
	server := httptest.NewServer(fake)
	defer server.Close()
	dir := t.TempDir()
	if err := fetch(dir, server.URL); err != nil {
		t.Fatal(err)
	}
	if got := decode(t, airspace.NewService(dir, 10, 20, nil).Response()); len(got.Areas) != 4 {
		t.Errorf("%d areas", len(got.Areas))
	}
	if offsets := strings.Count(strings.Join(fake.Requests(), "\n"), "resultOffset="+strconv.Itoa(1)); offsets == 0 {
		t.Error("no second page was asked for")
	}
}

func TestFetchStopsWhenCancelled(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := airspace.Fetcher{BaseURL: server.URL}.Fetch(ctx, t.TempDir())
	if err == nil {
		t.Error("want error")
	}
}
