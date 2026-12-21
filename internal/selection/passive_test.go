package selection

import (
	"errors"
	"testing"
)

func TestPassiveScreenshotSource(t *testing.T) {
	// Copy can finish a screenshot before the user adjusts the marquee.
	for _, id := range []string{"Snow-Shot.EXE", "ScreenClippingHost.exe", "com.apple.screencaptureui", "com.snowshot.snow_shot"} {
		if policyForApp(id) != skipScreenshots {
			t.Errorf("allowed passive read for %q", id)
		}
	}
	for _, id := range []string{"", "my-snow-shot.exe", "com.apple.screencaptureui.helper"} {
		if policyForApp(id) == skipScreenshots {
			t.Errorf("suppressed unrelated source %q", id)
		}
	}
}

func TestTouchSelectionDoesNotCopy(t *testing.T) {
	// A pan over a document may end with the same mouse events as a drag.
	g := pointerGesture{touch: true}
	for _, app := range []string{"chrome.exe", "Acrobat.exe"} {
		policy, err := g.sourcePolicy(t.Context(), func() string { return app })
		if err != nil || !errors.Is(policy.checkCopy(t.Context(), surfaceText, cursorUnknown, cursorUnknown), ErrNoSelection) {
			t.Fatalf("expected a native-only read in %s, got policy=%v err=%v", app, policy, err)
		}
	}
}

func TestPassiveSelectionCopy(t *testing.T) {
	// A drag can select files or move an object. A native text miss alone
	// must not cause Copy, even with an I-beam at one edge of the gesture.
	for _, tc := range []struct {
		name, app string
		surface   selectionSurface
		down, up  cursorShape
		allow     bool
	}{
		{"screenshot overlay", "snow-shot.exe", surfaceText, cursorText, cursorText, false},
		{"file row", "explorer.exe", windowsControlSurface(50007), cursorText, cursorArrow, false},
		{"Finder row", "com.apple.finder", macControlSurface("AXRow"), cursorUnknown, cursorUnknown, false},
		{"selected image", "", macControlSurface("AXImage"), cursorUnknown, cursorUnknown, false},
		{"custom drawing cursor", "", surfaceUnknown, cursorOther, cursorOther, false},
		{"arrow on canvas", "", surfaceUnknown, cursorArrow, cursorArrow, false},
		{"unknown release", "", surfaceUnknown, cursorArrow, cursorUnknown, false},
		{"editor start", "", surfaceUnknown, cursorText, cursorArrow, true},
		{"editor end", "", surfaceUnknown, cursorArrow, cursorText, true},
		{"browser document", "chrome.exe", windowsControlSurface(50030), cursorArrow, cursorArrow, true},
		{"PDF custom cursor", "Acrobat.EXE", surfaceUnknown, cursorOther, cursorOther, true},
		{"PDF toolbar", "Acrobat.EXE", windowsControlSurface(50000), cursorOther, cursorOther, false},
		{"unknown AX provider", "", macControlSurface("AXGroup"), cursorUnknown, cursorUnknown, true},
		{"AX editor", "", macControlSurface("AXTextArea"), cursorUnknown, cursorUnknown, true},
		{"Mac design tool", "com.adobe.Photoshop", surfaceUnknown, cursorUnknown, cursorUnknown, false},
		{"Windows design tool", "Photoshop.exe", surfaceUnknown, cursorText, cursorText, false},
		{"remote Mac", "com.apple.ScreenSharing", surfaceText, cursorUnknown, cursorUnknown, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := policyForApp(tc.app).checkCopy(t.Context(), tc.surface, tc.down, tc.up)
			if tc.allow && err != nil || !tc.allow && !errors.Is(err, ErrNoSelection) {
				t.Fatalf("passive copy error = %v, want allow=%t", err, tc.allow)
			}
			if err := explicitSelection.checkCopy(t.Context(), tc.surface, tc.down, tc.up); err != nil {
				t.Fatalf("shortcut blocked: %v", err)
			}
		})
	}
}

func TestTouchChangeEligibility(t *testing.T) {
	// Chrome can restore the cursor before a notification while the last
	// promoted finger event still identifies the input unambiguously.
	for _, tc := range []struct {
		name                 string
		finger, event, other uint32
		suppressed, want     bool
	}{
		{"UIA alone", 0, 0, 0, true, true},
		{"IA2 alone", 0, 2990, 0, true, true},
		{"promoted finger", 2900, 2990, 0, false, true},
		{"unrelated input", 2600, 2990, 0, false, false},
		{"keyboard", 2900, 2990, 2900, true, false},
		{"stale IA2", 2900, 100, 0, true, false},
		{"queued before mouse", 2900, 2100, 2200, true, false},
	} {
		if got := touchChangeEligible(3000, 2900, tc.other, tc.finger, tc.event, tc.suppressed); got != tc.want {
			t.Errorf("%s: eligible = %v", tc.name, got)
		}
	}
}

func TestRecentTouchInput(t *testing.T) {
	// The cursor may still be suppressed when the user switches to the keyboard.
	for _, tc := range []struct {
		name              string
		now, input, other uint32
		want              bool
	}{
		{"long press", 3000, 2000, 0, true},
		{"after typing", 3000, 2700, 1000, true},
		{"keyboard selection", 3000, 2920, 2920, false},
		{"immediately after mouse click", 3000, 2990, 2800, false},
		{"key after touch", 3000, 2600, 2980, false},
		{"idle update", 6000, 2000, 0, false},
		{"tick rollover", 50, ^uint32(100), ^uint32(500), true},
		{"key before rollover", 50, 25, ^uint32(20), false},
	} {
		if recentTouchInput(tc.now, tc.input, tc.other) != tc.want {
			t.Errorf("unexpected touch eligibility for %s", tc.name)
		}
	}
}
