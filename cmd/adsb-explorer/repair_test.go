package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRepairAltitudesRefuses(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "config.json"), `{"data_dir":"data"}`)
	for list, want := range map[string]string{
		"":     "takes flight ids",
		"12,x": "takes flight ids",
		"-1":   "takes flight ids",
		"12":   "open history", // there is no database, and none is created
	} {
		out, err := command(t, dir, "-config", "config.json", "-repair-altitudes", list).CombinedOutput()
		if err == nil || !strings.Contains(string(out), want) || strings.Contains(string(out), "listening") {
			t.Errorf("%q: %v %s", list, err, out)
		}
	}
}
