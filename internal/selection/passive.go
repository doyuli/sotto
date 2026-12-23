package selection

import (
	"context"
	"strings"

	"github.com/egoist/mygo"
)

// The button is offered only after reading text. A mouse gesture alone
// doesn't authorize a copy in a drawing surface or an object selection.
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

// Resolve a foreground executable or bundle once. Only a capture overlay
// can veto the native read itself, even when it did not take focus.
type selectionPolicy uint8

const (
	normalSelection selectionPolicy = iota
	explicitSelection
	skipScreenshots
	remoteNativeOnly
	designNativeOnly
	nativeReaderOnly
	documentViewer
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
		return remoteNativeOnly
	case "snow-shot.exe", "snowshot.exe", "snow_shot.exe", "snipaste.exe", "pixpin.exe",
		"sharex.exe", "snippingtool.exe", "screenclippinghost.exe",
		"com.apple.screencaptureui", "com.apple.screenshot.launcher", "com.snowshot.snow_shot",
		"pl.maketheweb.cleanshotx", "com.snipaste", "com.depthpicture.pixpin":
		return skipScreenshots
	case "photoshop.exe", "illustrator.exe", "blender.exe", "acad.exe",
		"com.adobe.photoshop", "com.adobe.illustrator", "org.blenderfoundation.blender":
		return designNativeOnly
	case "acrobat.exe", "acrord32.exe", "wps.exe", "cajviewer.exe":
		return documentViewer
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
	if policy == skipScreenshots {
		logSelection(ctx, "passive=skipped reason=screenshot_app")
		return policy, "", ErrNoSelection
	}
	if g.allowApp != nil && !g.allowApp(id) {
		return policy, "", ErrNoSelection
	}
	return policy, id, nil
}

// Only these policies can reach copy after a native miss. Avoid probing
// additional control attributes when an app already forbids automatic copy.
func (policy selectionPolicy) needsSurface() bool {
	return policy == normalSelection || policy == documentViewer
}

func (policy selectionPolicy) checkCopy(ctx context.Context, surface selectionSurface, down, up cursorShape) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Copy can return a whole line at a caret or a text label for a selected object.
	if automatic(ctx) && (surface == surfaceCaret || surface == surfaceObject) {
		return ErrNoSelection
	}
	if skip := policy.copyReason(surface, down, up); skip != "" {
		logSelection(ctx, "fallback=skipped reason=%s", skip)
		return ErrNoSelection
	}
	logSelection(ctx, "fallback=clipboard")
	return nil
}

// Run only after a native miss. Preserve native text in design tools and
// explicit shortcuts even when a drag usually selects objects.
func (policy selectionPolicy) copyReason(surface selectionSurface, down, up cursorShape) string {
	switch policy {
	case explicitSelection:
		return ""
	case skipScreenshots:
		return "screenshot_app"
	case remoteNativeOnly:
		return "remote_client"
	case designNativeOnly:
		return "design_app"
	case nativeReaderOnly:
		return "native_only"
	}
	if surface == surfaceObject {
		return "object_selection"
	}
	if surface == surfaceProbeFailed {
		return "surface_probe_failed"
	}
	// Document viewers can use a custom text selection cursor.
	if policy == documentViewer || down == cursorText || up == cursorText {
		return ""
	}
	if up == cursorUnknown {
		up = down
	}
	if up == cursorOther {
		return "custom_cursor"
	}
	if up == cursorArrow && surface != surfaceText {
		return "non_text_cursor"
	}
	// An unavailable system cursor alone is not evidence of an object selection.
	return ""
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
