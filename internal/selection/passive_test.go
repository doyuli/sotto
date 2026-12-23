package selection

import (
	"errors"
	"testing"
)

func TestDeferredGestureEvidence(t *testing.T) {
	for _, surface := range []selectionSurface{surfaceObject, surfaceCaret, surfaceProbeFailed} {
		if normalSelection.canDefer(surface, cursorText, cursorText) {
			t.Fatalf("cursor overrode negative evidence %d", surface)
		}
	}
	if normalSelection.canDefer(surfaceUnknown, cursorArrow, cursorArrow) ||
		!normalSelection.canDefer(surfaceUnknown, cursorText, cursorArrow) ||
		!normalSelection.canDefer(surfaceText, cursorArrow, cursorArrow) ||
		policyForApp("mstsc.exe").canDefer(surfaceText, cursorText, cursorText) {
		t.Fatal("unexpected deferred action availability")
	}
}

func TestPassiveScreenshotSource(t *testing.T) {
	// Copy can finish a screenshot before the user adjusts the marquee.
	for _, id := range []string{"Snow-Shot.EXE", "ScreenClippingHost.exe", "com.apple.screencaptureui", "com.snowshot.snow_shot"} {
		if !policyForApp(id).skipRead(t.Context()) {
			t.Errorf("allowed passive read for %q", id)
		}
	}
	for _, id := range []string{"", "my-snow-shot.exe", "com.apple.screencaptureui.helper"} {
		if policyForApp(id).skipRead(t.Context()) {
			t.Errorf("suppressed unrelated source %q", id)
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
		{"WPS PDF custom cursor", "wps.exe", surfaceUnknown, cursorOther, cursorOther, true},
		{"Mac WPS editor", "com.kingsoft.wpsoffice.mac", surfaceText, cursorText, cursorText, false},
		{"Mac WPS custom cursor", "com.kingsoft.wpsoffice.mac", surfaceUnknown, cursorOther, cursorOther, false},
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

func TestPassiveAppFilter(t *testing.T) {
	// App filters must stop native reads and must never relax built-in copy protections.
	g := &pointerGesture{allowApp: func(id string) bool { return id != "editor.exe" }}
	for _, id := range []string{"editor.exe", "Snipaste.exe"} {
		if _, _, err := g.sourcePolicy(t.Context(), func() string { return id }); !errors.Is(err, ErrNoSelection) {
			t.Fatal(id, err)
		}
	}
	policy, appID, err := g.sourcePolicy(t.Context(), func() string { return "com.adobe.Photoshop" })
	if err != nil || appID != "com.adobe.Photoshop" || policy.checkCopy(t.Context(), surfaceText, cursorText, cursorText) == nil {
		t.Fatal(policy, appID, err)
	}
}
