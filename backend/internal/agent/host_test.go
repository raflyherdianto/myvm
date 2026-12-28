package agent

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCPUUseBetweenTwoReadings(t *testing.T) {
	dir := t.TempDir()
	h := &host{proc: dir}
	read := func(line string) float64 {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(line+"\ncpu0 1 2 3\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		pct, err := h.cpu()
		if err != nil {
			t.Fatal(err)
		}
		return pct
	}
	if got := read("cpu  100 0 100 800 0 0 0 0 0 0"); got != 0 {
		t.Errorf("the first reading has nothing to compare with, got %v", got)
	}
	// 30 busy (one of them stolen by other VMs) and 70 idle, of which 10 waiting for the disk.
	if got := read("cpu  115 4 105 860 10 2 3 1 15 0"); math.Abs(got-30) > 0.01 {
		t.Errorf("got %v, want 30", got)
	}
	if got := read("cpu  1 0 1 8 0 0 0 0 0 0"); got != 0 {
		t.Errorf("counters that start again gave %v", got)
	}
}

func TestRAMDoesNotCountCaches(t *testing.T) {
	used, total, err := parseRAM(strings.NewReader("MemTotal:        4000000 kB\nMemFree:          100000 kB\nMemAvailable:    3000000 kB\nCached:  2900000 kB\n"))
	if err != nil || total != 4000000<<10 || used != 1000000<<10 {
		t.Errorf("used %d of %d, %v", used, total, err)
	}
	for _, bad := range []string{"", "MemTotal: x kB\n", "MemTotal: 5 kB\nMemAvailable: 9 kB\n"} {
		if _, _, err := parseRAM(strings.NewReader(bad)); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
