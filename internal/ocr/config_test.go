package ocr

import (
	"testing"

	"sotto/internal/ocr/pipeline"
)

func TestDetectorProfiles(t *testing.T) {
	for _, tc := range []struct {
		profile             string
		short, long, pixels int
		strip, up, area     bool
	}{
		{"", 448, 4096, 1 << 20, true, false, false},
		{"balanced", 448, 4096, 1 << 20, true, false, false},
		{"quality", 448, 4096, 2 << 20, true, false, true},
		{"bounded", 64, 960, 1 << 20, true, true, false},
		{"legacy", 736, 4096, 4 << 20, false, false, false},
	} {
		c, err := detectorConfig(tc.profile)
		// Profile selection must not silently change recognition or filtering.
		want := pipeline.DefaultConfig()
		want.DetectorSide, want.DetectorLongSide, want.MaxDetectorPixels = tc.short, tc.long, tc.pixels
		want.KeepStripScale, want.DetectorRoundUp, want.DetectorArea = tc.strip, tc.up, tc.area
		if err != nil || c != want {
			t.Fatalf("%s: %+v %v, want %+v", tc.profile, c, err, want)
		}
	}
	if _, err := detectorConfig("typo"); err == nil {
		t.Fatal("accepted unknown profile")
	}
}

func TestDetectorThreads(t *testing.T) {
	for cpus, want := range map[int]int{2: 2, 8: 4} {
		if got, err := detectorThreads("", cpus); err != nil || got != want {
			t.Fatalf("default with %d CPUs: got %d, want %d, err=%v", cpus, got, want, err)
		}
	}
	// Explicit overrides support comparisons even on a low-core machine.
	for value, want := range map[string]int{" 4 ": 4, "16": 16} {
		if got, err := detectorThreads(value, 1); err != nil || got != want {
			t.Fatalf("%q: %d %v", value, got, err)
		}
	}
	for _, value := range []string{"0", "17", "four"} {
		if _, err := detectorThreads(value, 8); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
}
