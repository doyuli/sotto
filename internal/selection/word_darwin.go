package selection

import (
	"context"
	"path"
	"strings"
)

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

func macWordGesture(surface selectionSurface, down, up cursorShape) bool {
	switch surface {
	case surfaceText:
		return true
	case surfaceUnknown:
		// Writer can draw its own I-beam. An arrow alone is also used to
		// select document objects and drag the window.
		return down == cursorText || up == cursorText || (down != cursorArrow && up != cursorArrow)
	}
	return false
}

// WPS Writer focuses an AXSplitGroup while its document has selected
// text. The split container's empty range is not a caret in the document.
// Keep genuine editor carets and nonempty ranges for write validation.
func copyEditorRange(node uintptr, writer bool) (uintptr, axTextRange) {
	value, span := copyAXSelectedRange(node)
	if writer && value != 0 && span.length == 0 {
		if role, code := axStringAttribute(node, "AXRole"); code == 0 && role == "AXSplitGroup" {
			cfRelease(value)
			return 0, axTextRange{}
		}
	}
	return value, span
}

// Paste, a text action and dismissal compete for the same captured AX
// references. The first action claims them with Replacement.take.
func (target *macReplacementTarget) deferWordSelection(source macSource, deferred *DeferredSelection) *Replacement {
	pending := &Replacement{
		readOnly: target.readOnly,
		release:  target.release,
		// Paste already owns axAdmission and must never issue a Copy.
		validatePaste: func(ctx context.Context) error {
			_, err := target.currentSelection(ctx, source)
			return err
		},
	}
	copyText := deferred.Read
	deferred.Read = func(ctx context.Context) (Selection, error) {
		_, _, release := pending.take()
		if release == nil {
			return Selection{}, ErrSourceChanged
		}
		sel, err := target.readWordSelection(ctx, source, copyText)
		if err != nil || sel.Text == "" {
			release()
			return sel, err
		}
		target.copied = sel.Via == "clipboard"
		sel.Replacement = target.replacement(source, sel.Text)
		return sel, nil
	}
	return pending
}

func (target *macReplacementTarget) readWordSelection(ctx context.Context, source macSource, copyText func(context.Context) (Selection, error)) (Selection, error) {
	if err := axAdmission.acquire(ctx, 0); err != nil {
		return Selection{}, err
	}
	current, err := target.currentSelection(ctx, source)
	axAdmission.release()
	if err != nil {
		return Selection{}, err
	}
	if current.hasSpan {
		target.span = current.span
	}
	if current.text != "" {
		return Selection{Text: current.text, Via: "ax"}, nil
	}
	return copyText(ctx)
}
