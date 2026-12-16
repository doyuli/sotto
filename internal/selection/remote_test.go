package selection

import (
	"context"
	"errors"
	"testing"
)

func TestRemoteClientCopyFallback(t *testing.T) {
	// A local automatic Ctrl+C could dismiss the remote selection button.
	// A failed client lookup must still let custom editors copy their text.
	for _, tc := range []struct {
		name    string
		trigger selectionTrigger
		remote  bool
		wantErr error
	}{
		{"automatic remote", passiveSelection, true, ErrNoSelection},
		{"explicit remote", explicitSelection, true, nil},
		{"automatic local or unknown", passiveSelection, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.trigger.checkCopyFallback(t.Context(), func() bool {
				if tc.trigger == explicitSelection {
					t.Fatal("explicit shortcut queried the remote client policy")
				}
				return tc.remote
			})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("fallback error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestRemoteClientLookupCancellation(t *testing.T) {
	// A new gesture can cancel the old one while AppKit resolves the client.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := passiveSelection.checkCopyFallback(ctx, func() bool {
		cancel()
		return true
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled lookup returned %v", err)
	}
	err = passiveSelection.checkCopyFallback(ctx, func() bool {
		t.Fatal("resolved client for a canceled gesture")
		return false
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled gesture returned %v", err)
	}
}

func TestRemoteClientIdentity(t *testing.T) {
	// Matching window titles or partial process names would suppress local
	// browsers and editors just because they mention a remote client.
	for _, tc := range []struct {
		match func(string) bool
		id    string
		want  bool
	}{
		{windowsRemoteClient, "MSTSC.EXE", true},
		{windowsRemoteClient, "GameViewer.exe", true},
		{windowsRemoteClient, "SunloginClient.exe", true},
		{windowsRemoteClient, "sublime_text.exe", false},
		{windowsRemoteClient, "other-mstsc.exe", false},
		{windowsRemoteClient, "", false},
		{macRemoteClient, "com.microsoft.rdc.macos", true},
		{macRemoteClient, "com.apple.ScreenSharing", true},
		{macRemoteClient, "com.netease.uuremote", true},
		{macRemoteClient, "com.sublimetext.4", false},
		{macRemoteClient, "com.netease.uuremote.updater", false},
		{macRemoteClient, "", false},
	} {
		if got := tc.match(tc.id); got != tc.want {
			t.Errorf("remote(%q) = %t, want %t", tc.id, got, tc.want)
		}
	}
}
