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
	mottyTerminal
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

// Motty also uses AXTextField for editable controls. Only its localized
// terminal labels identify read-only output.
func isMottyTerminal(appID string, focus uintptr) bool {
	if !strings.EqualFold(appID, "dev.motty.app") {
		return false
	}
	if role, _ := axStringAttribute(focus, "AXRole"); role != "AXTextField" {
		return false
	}
	label, _ := axStringAttribute(focus, "AXDescription")
	return strings.HasPrefix(label, "终端 ") || strings.HasPrefix(label, "終端機 ") || strings.HasPrefix(label, "Terminal ")
}

// WPS and Motty can expose the backing string without AXStringForRange.
// Clone only the selected text so the result cannot retain the document.
func (editor macEditor) rangeFallback(node uintptr, span axTextRange) string {
	if editor != wpsWriter && editor != wpsUnknown && editor != mottyTerminal {
		return ""
	}
	contents, code := axStringAttribute(node, "AXValue")
	if code != 0 {
		return ""
	}
	selected, _ := macAXValueRange(contents, span)
	return strings.Clone(selected)
}
