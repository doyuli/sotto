package selection

import (
	"context"
	"strings"

	"github.com/egoist/mygo"
)

// A gesture can offer deferred actions without issuing a clipboard shortcut.
type pointerGesture struct {
	allowApp             func(string) bool
	downCursor, upCursor cursorSample
	release              mygo.Point
}

type cursorShape uint8

const (
	cursorUnknown cursorShape = iota
	cursorText
	cursorArrow
	cursorOther
)

type selectionSurface uint8

const (
	surfaceUnknown selectionSurface = iota
	surfaceText
	surfaceCaret
	surfaceObject
	surfaceProbeFailed
)

// The zero value permits deferred actions for gestures with text evidence.
type selectionPolicy struct {
	explicit           bool
	skipReason         string
	nativeOnlyReason   string
	allowCustomCursor  bool
	allowUnknownCursor bool
}

const macWPSBundle = "com.kingsoft.wpsoffice.mac"

var (
	normalSelection   selectionPolicy
	explicitSelection = selectionPolicy{explicit: true}
)

func policyForApp(id string) selectionPolicy {
	// Match client identities exactly. Background host services must not
	// disable selection on the controlled computer.
	switch strings.ToLower(id) {
	case "mstsc.exe", "msrdc.exe", "msrdcw.exe", // Microsoft Remote Desktop
		"gameviewer.exe", "uuremote.exe", // NetEase UU Remote
		"sunloginclient.exe", "sunloginremote.exe",
		"todesk.exe", "rustdesk.exe", "anydesk.exe", "teamviewer.exe",
		"com.microsoft.rdc.macos", "com.apple.screensharing",
		"com.netease.uuremote", "com.oray.remote", "com.oray.sunlogin.macclient",
		"com.youqu.todesk.mac", "com.carriez.rustdesk",
		"com.philandro.anydesk", "com.philandro.anydesk.frontend",
		"com.teamviewer.teamviewer", "com.teamviewer.teamviewer_desktop":
		return selectionPolicy{nativeOnlyReason: "remote_client"}
	case "snow-shot.exe", "snowshot.exe", "snow_shot.exe", "snipaste.exe", "pixpin.exe",
		"sharex.exe", "snippingtool.exe", "screenclippinghost.exe",
		"com.apple.screencaptureui", "com.apple.screenshot.launcher", "com.snowshot.snow_shot",
		"pl.maketheweb.cleanshotx", "com.snipaste", "com.depthpicture.pixpin":
		return selectionPolicy{skipReason: "screenshot_app"}
	case "photoshop.exe", "illustrator.exe", "blender.exe", "acad.exe",
		"com.adobe.photoshop", "com.adobe.illustrator", "org.blenderfoundation.blender":
		return selectionPolicy{nativeOnlyReason: "design_app"}
	case macWPSBundle, "wps.exe":
		return selectionPolicy{allowCustomCursor: true, allowUnknownCursor: true}
	case "acrobat.exe", "acrord32.exe", "cajviewer.exe":
		return selectionPolicy{allowCustomCursor: true}
	}
	return normalSelection
}

// A nil gesture is an explicit shortcut. Avoid all passive lookups in
// that path, including cross-thread bundle resolution.
func (g *pointerGesture) sourcePolicy(ctx context.Context, lookup func() string) (selectionPolicy, string, error) {
	if err := ctx.Err(); err != nil {
		return normalSelection, "", err
	}
	if g == nil {
		return explicitSelection, "", nil
	}
	id := lookup()
	policy := policyForApp(id)
	if err := ctx.Err(); err != nil {
		return normalSelection, "", err
	}
	if policy.skipRead(ctx) {
		return policy, "", ErrNoSelection
	}
	if g.allowApp != nil && !g.allowApp(id) {
		return policy, "", ErrNoSelection
	}
	return policy, id, nil
}

// A capture overlay can veto a read even when another app retains focus.
func (policy selectionPolicy) skipRead(ctx context.Context) bool {
	if policy.skipReason == "" {
		return false
	}
	logSelection(ctx, "passive=skipped reason=%s", policy.skipReason)
	return true
}

// Only gestures eligible for deferred actions need an extra object probe.
func (policy selectionPolicy) needsSurface() bool {
	return !policy.explicit && policy.skipReason == "" && policy.nativeOnlyReason == ""
}

func (policy selectionPolicy) canDefer(surface selectionSurface, down, up cursorShape) bool {
	if !policy.needsSurface() || surface == surfaceObject || surface == surfaceCaret || surface == surfaceProbeFailed {
		return false
	}
	// A custom I-beam may have no system cursor at either end of a drag.
	return surface == surfaceText || down == cursorText || up == cursorText ||
		policy.allowUnknownCursor && down == cursorUnknown && up == cursorUnknown ||
		policy.allowCustomCursor && (down == cursorOther || up == cursorOther)
}

// Only explicit shortcuts may simulate Copy during the initial read.
// A gesture keeps the source metadata until a text action requests a read.
func (policy selectionPolicy) afterNativeMiss(ctx context.Context, sel Selection, down, up cursorShape,
	copyText func(context.Context) (Selection, error),
) (Selection, error) {
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	if policy.explicit {
		// Copy at a caret can return a whole line, or a label for an object.
		if automatic(ctx) && (sel.surface == surfaceCaret || sel.surface == surfaceObject) {
			return Selection{}, ErrNoSelection
		}
		logSelection(ctx, "fallback=clipboard")
		return copyText(ctx)
	}
	if sel.CopyUnavailable || !policy.canDefer(sel.surface, down, up) {
		if policy.nativeOnlyReason != "" {
			logSelection(ctx, "fallback=skipped reason=%s", policy.nativeOnlyReason)
		}
		return Selection{}, ErrNoSelection
	}
	sel.Deferred = &DeferredSelection{Read: copyText}
	return sel, nil
}

// UIAutomationClient.h control type IDs. An unknown provider may still
// support copying text, unlike a focused file, tab or tree node.
func windowsControlSurface(role int32) selectionSurface {
	switch role {
	case 50004, 50020, 50030: // Edit, Text, Document
		return surfaceText
	case 50000, 50002, 50006, 50011, 50013: // Button, CheckBox, Image, MenuItem, RadioButton
		return surfaceObject
	case 50007, 50019, 50024, 50029: // ListItem, TabItem, TreeItem, DataItem
		return surfaceObject
	}
	return surfaceUnknown
}

func macControlSurface(role string) selectionSurface {
	switch role {
	case "AXTextField", "AXTextArea", "AXStaticText", "AXWebArea":
		return surfaceText
	case "AXButton", "AXCheckBox", "AXImage", "AXMenuItem", "AXRadioButton", "AXRow", "AXCell", "AXSlider", "AXScrollBar", "AXOutline", "AXList":
		return surfaceObject
	}
	return surfaceUnknown
}
