package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"adsb-explorer/internal/airspace"
	"adsb-explorer/internal/airspace/airspacetest"
)

// fakeMaps names the address that replaces the map service.
const fakeMaps = "ADSB_EXPLORER_TEST_MAPS"

func TestFetchMapsFlag(t *testing.T) {
	server := httptest.NewServer(airspacetest.New())
	defer server.Close()
	dir := t.TempDir()
	cmd := command(t, dir, "-fetch-maps")
	cmd.Env = append(cmd.Env, fakeMaps+"="+server.URL, "APP_DATA_DIR=data",
		"LOCATION_LAT=10.12345", "LOCATION_LON=20.54321", "NO_PROXY=127.0.0.1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := os.Stat(airspace.Path(filepath.Join(dir, "data"))); err != nil {
		t.Error(err)
	}
	// Downloading must neither serve nor create a login, nor log the position.
	for _, unwanted := range []string{"listening", "password", "10.12345", "20.54321"} {
		if strings.Contains(string(out), unwanted) {
			t.Errorf("%q in output: %s", unwanted, out)
		}
	}
}
