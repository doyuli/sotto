package selection

import (
	"context"
	"path"
	"strings"
)

// Resolve the editor once, then reuse its range reader and source checks
// when a deferred action or a translation returns to the document.
type macEditor uint8

const (
	standardEditor macEditor = iota
	wpsWriter
	wpsSpreadsheet
	wpsUnknown
)

func resolveMacEditor(ctx context.Context, appID string, window uintptr) macEditor {
	if !strings.EqualFold(appID, macWPSBundle) {
		return standardEditor
	}
	if window != 0 && setAXSelectionTimeout(ctx, window) == nil {
		return macWPSDocument(window)
	}
	return wpsUnknown
}

// WPS can reuse the same process across documents. Even a manual
// action must retain the captured window and focused element.
func (editor macEditor) pinsDocument() bool {
	return editor != standardEditor
}

func (editor macEditor) requiresSource(ctx context.Context) bool {
	return automatic(ctx) || editor.pinsDocument()
}

func (editor macEditor) isCaret(role string) bool {
	return editor == wpsWriter || editor == wpsUnknown || macControlSurface(role) == surfaceText
}

// Unknown and unsaved documents may be Writer drafts. A simulated Copy
// dismisses Writer's formatting toolbar even when the clipboard is restored.
func macWPSDocument(window uintptr) macEditor {
	name, code := axStringAttribute(window, "AXDocument")
	if axAttributeMissing(code) || (code == 0 && name == "") {
		name, _ = axStringAttribute(window, "AXTitle")
	}
	name, _ = strings.CutSuffix(strings.TrimSpace(name), " - WPS Office")
	switch strings.ToLower(path.Ext(name)) {
	case ".xls", ".xlsx", ".xlsm", ".xlsb", ".et", ".ett":
		return wpsSpreadsheet
	case ".pdf", ".ppt", ".pptx", ".pptm", ".dps":
		return standardEditor
	case ".doc", ".docx", ".docm", ".wps", ".wpt", ".rtf", ".txt":
		return wpsWriter
	}
	return wpsUnknown
}

// WPS reports an empty range on the container even during a text drag.
// Ignore only that placeholder, preserving real carets and nonempty ranges.
func (editor macEditor) copyRange(node uintptr) (uintptr, axTextRange) {
	value, span := copyAXSelectedRange(node)
	if value != 0 && span.length == 0 && editor != standardEditor {
		role, code := axStringAttribute(node, "AXRole")
		// Unsaved titles are localized, so accept either WPS container.
		if code == 0 && (role == "AXSplitGroup" && (editor == wpsWriter || editor == wpsUnknown) ||
			role == "AXGroup" && (editor == wpsSpreadsheet || editor == wpsUnknown)) {
			cfRelease(value)
			return 0, axTextRange{}
		}
	}
	return value, span
}

// Only a missing attribute can justify a fresh Copy during replacement.
// A malformed value, a partial range or an AX failure cannot.
type macValueRead uint8

const (
	noValueRead macValueRead = iota
	valueSelected
	valueMissing
)

func (editor macEditor) rangeFallback(ctx context.Context, node uintptr, span axTextRange) (string, macValueRead) {
	selected, code := axSelectionString(ctx, node, "AXValue", &span)
	if axAttributeMissing(code) {
		return "", valueMissing
	}
	if code != 0 || selected == "" {
		return "", noValueRead
	}
	// Writer already pins the document and has its own range policy.
	if editor == wpsWriter || editor == wpsUnknown {
		return selected, noValueRead
	}
	return selected, valueSelected
}
