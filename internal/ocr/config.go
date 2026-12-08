package ocr

import (
	"fmt"
	"strconv"
	"strings"

	"sotto/internal/ocr/pipeline"
)

// Profiles are read once when local sessions initialize.
func detectorConfig(profile string) (pipeline.Config, error) {
	c := pipeline.DefaultConfig()
	switch strings.TrimSpace(profile) {
	case "", "balanced":
	case "quality":
		c.MaxDetectorPixels, c.DetectorArea = 2<<20, true
	case "bounded":
		c.DetectorSide, c.DetectorLongSide, c.DetectorRoundUp = 64, 960, true
	case "legacy":
		c.DetectorSide, c.KeepStripScale, c.MaxDetectorPixels = 736, false, 4<<20
	default:
		return c, fmt.Errorf("ocr: SOTTO_OCR_PROFILE must be balanced, quality, bounded or legacy")
	}
	return c, nil
}

func detectorThreads(value string, cpuCount int) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		// Use the measured four-thread setting without oversubscribing small
		// machines. Explicit diagnostic overrides remain independent of it.
		return min(4, max(1, cpuCount)), nil
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("ocr: SOTTO_OCR_DETECTOR_THREADS: %w", err)
	}
	if n < 1 || n > 16 {
		return 0, fmt.Errorf("ocr: SOTTO_OCR_DETECTOR_THREADS must be in [1, 16]")
	}
	return n, nil
}
