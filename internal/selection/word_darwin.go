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
)

func resolveMacEditor(ctx context.Context, appID string, window uintptr) macEditor {
	if !strings.EqualFold(appID, macWPSBundle) {
		return standardEditor
	}
	if window != 0 && setAXSelectionTimeout(ctx, window) == nil && !macWordDocument(window) {
		return standardEditor
	}
	return wpsWriter
}

// Writer can reuse the same process across documents. Even a manual
// action must retain the captured window and focused element.
func (editor macEditor) pinsDocument() bool {
	return editor == wpsWriter
}

func (editor macEditor) requiresSource(ctx context.Context) bool {
	return automatic(ctx) || editor.pinsDocument()
}

func (editor macEditor) isCaret(role string) bool {
	return editor == wpsWriter || macControlSurface(role) == surfaceText
}

// Unknown and unsaved documents may be Writer drafts. A simulated Copy
// dismisses Writer's formatting toolbar even when the clipboard is restored.
func macWordDocument(window uintptr) bool {
	name, code := axStringAttribute(window, "AXDocument")
	if axAttributeMissing(code) || (code == 0 && name == "") {
		name, _ = axStringAttribute(window, "AXTitle")
	}
	name, _ = strings.CutSuffix(strings.TrimSpace(name), " - WPS Office")
	switch strings.ToLower(path.Ext(name)) {
	case ".pdf", ".xls", ".xlsx", ".xlsm", ".et", ".ppt", ".pptx", ".pptm", ".dps":
		return false
	}
	return true
}

// WPS Writer focuses an AXSplitGroup while its document has selected
// text. The split container's empty range is not a caret in the document.
// Keep genuine editor carets and nonempty ranges for write validation.
func (editor macEditor) copyRange(node uintptr) (uintptr, axTextRange) {
	value, span := copyAXSelectedRange(node)
	if editor == wpsWriter && value != 0 && span.length == 0 {
		if role, code := axStringAttribute(node, "AXRole"); code == 0 && role == "AXSplitGroup" {
			cfRelease(value)
			return 0, axTextRange{}
		}
	}
	return value, span
}

// Writer can expose the backing string without AXStringForRange.
// Clone only the selected text so the result cannot retain the document.
func (editor macEditor) rangeFallback(node uintptr, span axTextRange) string {
	if editor != wpsWriter {
		return ""
	}
	contents, code := axStringAttribute(node, "AXValue")
	if code != 0 {
		return ""
	}
	selected, _ := macAXValueRange(contents, span)
	return strings.Clone(selected)
}
