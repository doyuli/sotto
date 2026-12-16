package selection

import (
	"context"
	"strings"
)

type selectionTrigger uint8

const (
	explicitSelection selectionTrigger = iota
	passiveSelection
)

// The viewer may forward simulated keystrokes to the remote computer,
// dismissing its selection button. Only inspect the client after a native
// miss, and leave explicit shortcuts and unidentified apps alone.
func (trigger selectionTrigger) copyFallback(ctx context.Context, remote func() bool, copy func() (Selection, error)) (Selection, error) {
	if trigger == passiveSelection && remote() {
		logSelection(ctx, "fallback=skipped reason=remote_client")
		return Selection{}, ErrNoSelection
	}
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	logSelection(ctx, "fallback=clipboard")
	return copy()
}

// Match only foreground client identities. A background host service must
// never suppress selection in the editor on the controlled computer.
func windowsRemoteClient(executable string) bool {
	switch strings.ToLower(executable) {
	case "mstsc.exe", "msrdc.exe", "msrdcw.exe", // Microsoft Remote Desktop
		"gameviewer.exe", "uuremote.exe", // NetEase UU Remote
		"sunloginclient.exe", "sunloginremote.exe",
		"todesk.exe", "rustdesk.exe", "anydesk.exe", "teamviewer.exe":
		return true
	}
	return false
}

func macRemoteClient(bundleID string) bool {
	switch strings.ToLower(bundleID) {
	case "com.microsoft.rdc.macos", "com.apple.screensharing",
		"com.netease.uuremote", "com.oray.remote", "com.oray.sunlogin.macclient",
		"com.youqu.todesk.mac", "com.carriez.rustdesk",
		"com.philandro.anydesk", "com.philandro.anydesk.frontend",
		"com.teamviewer.teamviewer", "com.teamviewer.teamviewer_desktop":
		return true
	}
	return false
}
