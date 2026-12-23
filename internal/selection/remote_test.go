package selection

import (
	"context"
	"errors"
	"testing"
)

func TestSelectionSourcePolicy(t *testing.T) {
	// A shortcut must not look up a capture overlay or inherit restrictions
	// from an earlier automatic selection.
	var shortcut *pointerGesture
	policy, _, err := shortcut.sourcePolicy(t.Context(), func() string {
		t.Fatal("application lookup on explicit shortcut")
		return ""
	})
	if err != nil || policy.checkCopy(t.Context(), surfaceObject, cursorOther, cursorOther) != nil {
		t.Fatal("shortcut blocked")
	}
	for _, tc := range []struct {
		app        string
		read, copy bool
	}{
		{"Snow-Shot.exe", false, false},
		{"com.apple.screencaptureui", false, false},
		{"mstsc.exe", true, false},
		{"com.adobe.Photoshop", true, false},
		{"", true, true},
	} {
		policy, _, err := (&pointerGesture{}).sourcePolicy(t.Context(), func() string { return tc.app })
		if (err == nil) != tc.read || (policy.checkCopy(t.Context(), surfaceUnknown, cursorText, cursorText) == nil) != tc.copy {
			t.Errorf("unexpected read/copy behavior for %q: policy=%v err=%v", tc.app, policy, err)
		}
	}
}

func TestRemoteClientLookupCancellation(t *testing.T) {
	// A new gesture can cancel the old one while evaluating the fallback.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, _, err := (&pointerGesture{}).sourcePolicy(ctx, func() string {
		cancel()
		return "mstsc.exe"
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled lookup returned %v", err)
	}
	_, _, err = (&pointerGesture{}).sourcePolicy(ctx, func() string {
		t.Fatal("resolved client for a canceled gesture")
		return ""
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled gesture returned %v", err)
	}
}

func TestRemoteClientIdentity(t *testing.T) {
	// Matching window titles or partial process names would suppress local
	// browsers and editors just because they mention a remote client.
	for _, tc := range []struct {
		id   string
		want bool
	}{
		{"MSTSC.EXE", true},
		{"GameViewer.exe", true},
		{"SunloginClient.exe", true},
		{"sublime_text.exe", false},
		{"other-mstsc.exe", false},
		{"", false},
		{"com.microsoft.rdc.macos", true},
		{"com.apple.ScreenSharing", true},
		{"com.netease.uuremote", true},
		{"com.sublimetext.4", false},
		{"com.netease.uuremote.updater", false},
		{"", false},
	} {
		err := policyForApp(tc.id).checkCopy(t.Context(), surfaceText, cursorText, cursorText)
		if got := errors.Is(err, ErrNoSelection); got != tc.want {
			t.Errorf("remote(%q) = %t, want %t", tc.id, got, tc.want)
		}
	}
}
