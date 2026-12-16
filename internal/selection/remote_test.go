package selection

import (
	"errors"
	"testing"
)

func TestRemoteClientCopyFallback(t *testing.T) {
	// A local automatic Ctrl+C could dismiss the remote selection button.
	// A failed client lookup must still let custom editors copy their text.
	for _, tc := range []struct {
		name     string
		trigger  selectionTrigger
		remote   bool
		wantCopy bool
	}{
		{"automatic remote", passiveSelection, true, false},
		{"explicit remote", explicitSelection, true, true},
		{"automatic local or unknown", passiveSelection, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copies := 0
			sel, err := tc.trigger.copyFallback(t.Context(), func() bool {
				if tc.trigger == explicitSelection {
					t.Fatal("explicit shortcut queried the remote client policy")
				}
				return tc.remote
			}, func() (Selection, error) {
				copies++
				return Selection{Text: "selected"}, nil
			})
			if tc.wantCopy {
				if copies != 1 || err != nil || sel.Text != "selected" {
					t.Fatalf("copies=%d selection=%+v err=%v", copies, sel, err)
				}
			} else if copies != 0 || !errors.Is(err, ErrNoSelection) || sel.Text != "" {
				t.Fatalf("copies=%d selection=%+v err=%v", copies, sel, err)
			}
		})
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
