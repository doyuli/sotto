package selection

import (
	"context"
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

func TestWPSDeferredGestures(t *testing.T) {
	// A custom cursor used to work only in Writer on macOS. Both platforms
	// must still reject a selected object, a caret or a failed surface probe.
	for _, app := range []string{"wps.exe", "com.kingsoft.wpsoffice.mac"} {
		policy := policyForApp(app)
		for _, tc := range []struct {
			surface  selectionSurface
			down, up cursorShape
			want     bool
		}{
			{surfaceUnknown, cursorOther, cursorArrow, true},
			{surfaceUnknown, cursorArrow, cursorOther, true},
			{surfaceUnknown, cursorUnknown, cursorUnknown, true},
			{surfaceUnknown, cursorArrow, cursorArrow, false},
			{surfaceObject, cursorOther, cursorOther, false},
			{surfaceCaret, cursorOther, cursorOther, false},
			{surfaceProbeFailed, cursorUnknown, cursorUnknown, false},
		} {
			if policy.canDefer(tc.surface, tc.down, tc.up) != tc.want {
				t.Errorf("%s: unexpected gesture result for %+v", app, tc)
			}
		}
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

func TestPassiveDeferredSelection(t *testing.T) {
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
		{"Mac WPS editor", "com.kingsoft.wpsoffice.mac", surfaceText, cursorText, cursorText, true},
		{"Mac WPS custom cursor", "com.kingsoft.wpsoffice.mac", surfaceUnknown, cursorOther, cursorOther, true},
		{"PDF toolbar", "Acrobat.EXE", windowsControlSurface(50000), cursorOther, cursorOther, false},
		{"unknown AX provider", "", macControlSurface("AXGroup"), cursorUnknown, cursorUnknown, false},
		{"AX editor", "", macControlSurface("AXTextArea"), cursorUnknown, cursorUnknown, true},
		{"Mac design tool", "com.adobe.Photoshop", surfaceUnknown, cursorUnknown, cursorUnknown, false},
		{"Windows design tool", "Photoshop.exe", surfaceUnknown, cursorText, cursorText, false},
		{"remote Mac", "com.apple.ScreenSharing", surfaceText, cursorUnknown, cursorUnknown, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sel, err := policyForApp(tc.app).afterNativeMiss(t.Context(), Selection{surface: tc.surface}, tc.down, tc.up,
				func(context.Context) (Selection, error) {
					t.Fatal("showing the toolbar issued a Copy")
					return Selection{}, nil
				})
			if (sel.Deferred != nil) != tc.allow || (tc.allow && err != nil) || (!tc.allow && !errors.Is(err, ErrNoSelection)) {
				t.Fatalf("deferred = %t, err = %v, want deferred = %t", sel.Deferred != nil, err, tc.allow)
			}
		})
	}
}

func TestPassiveCopyUnavailable(t *testing.T) {
	// Windows Terminal has no safe shortcut to resolve a deferred read.
	sel, err := normalSelection.afterNativeMiss(t.Context(), Selection{CopyUnavailable: true, surface: surfaceText}, cursorText, cursorText,
		func(context.Context) (Selection, error) {
			t.Fatal("attempted an unavailable Copy")
			return Selection{}, nil
		})
	if sel.Deferred != nil || !errors.Is(err, ErrNoSelection) {
		t.Fatalf("unavailable Copy returned %+v, %v", sel, err)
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
	if err != nil || appID != "com.adobe.Photoshop" || policy.canDefer(surfaceText, cursorText, cursorText) {
		t.Fatal(policy, appID, err)
	}
}
