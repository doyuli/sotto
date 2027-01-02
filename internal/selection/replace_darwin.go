//go:build darwin

package selection

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"sotto/internal/macnative"
)

var (
	axIsSettable   func(uintptr, objc.ID, *bool) int32
	axSetAttribute func(uintptr, objc.ID, objc.ID) int32
	axCreateValue  func(uint32, unsafe.Pointer) uintptr
)

const (
	axRangeValueType    = 4 // kAXValueCFRangeType
	axNotImplemented    = -25208
	axReplacementSettle = 200 * time.Millisecond
)

var loadAXReplacement = sync.OnceValue(func() error {
	if err := loadAX(); err != nil {
		return err
	}
	return macnative.Bind("ApplicationServices",
		macnative.Symbol{Target: &axIsSettable, Name: "AXUIElementIsAttributeSettable"},
		macnative.Symbol{Target: &axCreateValue, Name: "AXValueCreate"},
		macnative.Symbol{Target: &axSetAttribute, Name: "AXUIElementSetAttributeValue"})
})

type macReplacementTarget struct {
	window, focus   uintptr
	span            axTextRange
	disabled        bool
	readOnly        bool
	copied          bool
	valueRange      bool // A non-Writer selection sliced from AXValue.
	toolbar         bool
	terminal        bool
	editor          macEditor
	placeholderRole string
}

func (target *macReplacementTarget) release() {
	for _, node := range []uintptr{target.window, target.focus} {
		if node != 0 {
			cfRelease(node)
		}
	}
}

// A clipboard-only editor may expose a window without a focused child.
// readFocus pins that window and rejects any newly focused control.
func (target *macReplacementTarget) hasWriteTarget() bool {
	return target.focus != 0 || (target.copied && target.window != 0)
}

func (target *macReplacementTarget) replacement(source macSource, original string) *Replacement {
	return &Replacement{
		apply: func(ctx context.Context, replacement string, protectClipboard bool) error {
			if target.readOnly || target.disabled || !target.hasWriteTarget() {
				return ErrPasteUnavailable
			}
			return target.replace(ctx, source, original, replacement, protectClipboard)
		},
		release:  target.release,
		readOnly: target.readOnly,
	}
}

type macAXSelection struct {
	text      string
	span      axTextRange
	hasSpan   bool
	valueRead macValueRead
}

func (current macAXSelection) matchesRange(original axTextRange) bool {
	if !current.hasSpan {
		return original.length == 0
	}
	return current.span.length > 0 && (original.length == 0 || current.span == original)
}

// Missing AX attributes leave the copy path available. A known caret or a
// changed range is evidence that the original selection should not be edited.
func (target macReplacementTarget) confirm(ctx context.Context, current macAXSelection, original string, span axTextRange) (needsCopy bool, err error) {
	if target.valueRange && !current.hasSpan {
		return false, errReplacementUnreadable
	}
	if !current.matchesRange(span) {
		return false, ErrSourceChanged
	}
	if current.text != "" {
		if current.text != original {
			return false, ErrSourceChanged
		}
		return false, nil
	}
	// AXValue may disappear between capture and dispatch. Only verify by
	// Copy when readFocus and selectionAtFocus can pin the editable range.
	if target.valueRange {
		if current.valueRead != valueMissing || target.window == 0 || target.focus == 0 || span.length == 0 {
			return false, errReplacementUnreadable
		}
		logSelection(ctx, "replacement=verify_copy reason=value_missing")
		return true, nil
	}
	if target.copied || (!automatic(ctx) && current.hasSpan) {
		return true, nil
	}
	return false, ErrSourceChanged
}

// A placeholder range identifies no text on its own. Like a WPS document,
// it depends on the original window and control even for a manual read.
func (target *macReplacementTarget) pinsDocument() bool {
	return target.valueRange || target.placeholderRole != "" || target.editor.pinsDocument()
}

// A window-only editor may accept keyboard paste. If a control appears or
// disappears before either toolbar action, the original target is ambiguous.
func (target *macReplacementTarget) matchesFocus(ctx context.Context, focus uintptr, code int32) bool {
	if focus != 0 && target.focus != 0 {
		return cfEqualAX(target.focus, focus)
	}
	if !target.pinsDocument() && !automatic(ctx) {
		return true
	}
	return focus == 0 && target.focus == 0 && axAttributeMissing(code)
}

func (target *macReplacementTarget) matchesWindow(ctx context.Context, window uintptr, code int32) bool {
	if window != 0 {
		return cfEqualAX(target.window, window)
	}
	// The original control can identify the window if the app omits
	// AXFocusedWindow. readFocus still compares the focused control.
	if target.valueRange && target.focus != 0 && axAttributeMissing(code) {
		owner, _ := copyAXElementAttribute(target.focus, "AXWindow")
		if owner != 0 {
			defer cfRelease(owner)
			return cfEqualAX(target.window, owner)
		}
	}
	// Toolbar actions must retain the window identified at capture.
	if target.pinsDocument() {
		return false
	}
	return !automatic(ctx) || (!target.toolbar && target.focus != 0 && axAttributeMissing(code))
}

func (target *macReplacementTarget) readFocus(ctx context.Context, source macSource, app uintptr) (uintptr, error) {
	if err := source.check(ctx); err != nil {
		return 0, err
	}
	if app == 0 {
		if target.pinsDocument() || automatic(ctx) && (target.window != 0 || target.focus != 0) {
			return 0, ErrSourceChanged
		}
		return 0, nil
	}
	if err := setAXSelectionTimeout(ctx, app); err != nil {
		return 0, err
	}
	if target.window != 0 {
		window, code := copyAXElementAttribute(app, "AXFocusedWindow")
		same := target.matchesWindow(ctx, window, code)
		if window != 0 {
			cfRelease(window)
		}
		if !same {
			return 0, fmt.Errorf("focused window changed: %w", ErrSourceChanged)
		}
	}
	focus, code := copyAXElementAttribute(app, "AXFocusedUIElement")
	if !target.matchesFocus(ctx, focus, code) {
		if focus != 0 {
			cfRelease(focus)
		}
		return 0, fmt.Errorf("focused element changed: %w", ErrSourceChanged)
	}
	if focus == 0 {
		return 0, ctx.Err()
	}
	err := setAXSelectionTimeout(ctx, focus)
	if err == nil {
		if role, _ := axStringAttribute(focus, "AXSubrole"); role == "AXSecureTextField" {
			err = ErrProtectedSelection
		} else if enabled, known := macAXEnabled(focus); known && !enabled {
			err = ErrSourceChanged
		}
	}
	if err != nil {
		cfRelease(focus)
		return 0, err
	}
	return focus, nil
}

func (target *macReplacementTarget) replace(ctx context.Context, source macSource, original, replacement string, protectClipboard bool) (err error) {
	if err := loadClipboardEvents(); err != nil {
		return err
	}
	if secureInput() {
		return ErrProtectedSelection
	}
	if err := macnative.RequireAccessibility(false); err != nil {
		return err
	}
	if err := loadAXReplacement(); err != nil {
		return err
	}
	if err := axAdmission.acquire(ctx, 0); err != nil {
		return err
	}
	defer axAdmission.release()
	if err := source.check(ctx); err != nil {
		return err
	}
	macnative.Pool(func() {
		err = target.replaceSelection(ctx, source, original, replacement, protectClipboard)
	})
	return err
}

func (target *macReplacementTarget) replaceSelection(ctx context.Context, source macSource, original, replacement string, protectClipboard bool) error {
	app := axApplication(source.pid)
	if app != 0 {
		defer cfRelease(app)
	}
	readSelection := func() (macAXSelection, uintptr, error) { return target.readSelection(ctx, source, app) }
	current, focus, err := readSelection()
	if focus != 0 {
		defer cfRelease(focus)
	}
	if err != nil {
		return err
	}
	needsCopy, err := target.confirm(ctx, current, original, target.span)
	if err != nil || original == replacement {
		return err
	}
	span := target.span
	if current.hasSpan {
		span = current.span
	}
	checkSelection := func() (bool, error) {
		next, node, err := readSelection()
		if node != 0 {
			defer cfRelease(node)
		}
		if err != nil {
			return false, err
		}
		if focus != 0 && node != 0 && !cfEqualAX(focus, node) {
			return false, ErrSourceChanged
		}
		return target.confirm(ctx, next, original, span)
	}
	if needsCopy || !current.hasSpan {
		return pasteMacReplacement(ctx, source, 0, original, replacement, protectClipboard, checkSelection, nil)
	}

	value := macnative.String(replacement)
	if value == 0 {
		return fmt.Errorf("encode replacement text: %w", errReplacementUnavailable)
	}
	inserted := axTextRange{location: span.location, length: int64(utf16Length(replacement))}
	verify := func(ctx context.Context) (bool, error) {
		node, err := target.readFocus(ctx, source, app)
		if err != nil {
			return false, err
		}
		if node == 0 {
			return false, ErrSourceChanged
		}
		defer cfRelease(node)
		if !cfEqualAX(focus, node) {
			return false, ErrSourceChanged
		}
		return verifyMacAXReplacement(node, span, original, inserted, replacement)
	}
	paste := func() error {
		return pasteMacReplacement(ctx, source, 0, original, replacement, protectClipboard, checkSelection, verify)
	}
	// A control can support Paste even if neither AX text attribute is writable.
	if menu := findMacPasteMenu(ctx, app); menu != 0 {
		defer cfRelease(menu)
		menuErr := pasteMacReplacement(ctx, source, menu, original, replacement, protectClipboard, checkSelection, verify)
		if menuErr != ErrPasteUnavailable && !errors.Is(menuErr, ErrClipboardBackupRequired) {
			return menuErr
		}
		// The menu could not dispatch. Only a direct setter can still help.
		paste = func() error { return menuErr }
	}
	var writable bool
	if axIsSettable(focus, macnative.String("AXSelectedText"), &writable) != 0 || !writable {
		return paste()
	}
	return applyMacAXReplacement(ctx, checkSelection, func() int32 {
		return axSetAttribute(focus, macnative.String("AXSelectedText"), value)
	}, verify, paste)
}

// A successful or ambiguous setter reply may have queued an edit. Readback
// can confirm a write, but a second action is only safe after explicit rejection.
func applyMacAXReplacement(ctx context.Context, checkSelection func() (bool, error), write func() int32,
	verify func(context.Context) (bool, error), paste func() error,
) error {
	// If the backing value disappeared during menu lookup, only the paste
	// path can verify the original text by Copy before dispatch.
	needsCopy, err := checkSelection()
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if needsCopy {
		return paste()
	}
	switch code := write(); code {
	case 0:
		for attempt := 0; ; attempt++ {
			written, err := verify(ctx)
			if err != nil {
				return errors.Join(ErrReplacementUnconfirmed, err)
			}
			if written {
				return nil
			}
			if attempt == 1 {
				return ErrReplacementUnconfirmed
			}
			select {
			case <-ctx.Done():
				return errors.Join(ErrReplacementUnconfirmed, ctx.Err())
			case <-time.After(axReplacementSettle):
			}
		}
	case axAttributeUnsupported, axNotImplemented:
	default:
		return fmt.Errorf("set AXSelectedText: AXError %d", code)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return paste()
}

// A false result with no error explicitly confirms the original selection.
func verifyMacAXReplacement(node uintptr, original axTextRange, text string, inserted axTextRange, replacement string) (bool, error) {
	current, ok := axSelectedRange(node)
	if ok && (current == original || current == inserted) {
		selected, code := axStringAttribute(node, "AXSelectedText")
		if axAttributeMissing(code) || code == 0 && selected == "" {
			// A range-only editor may still expose the original text while the
			// write is pending. Let the caller wait without dispatching twice.
			selected = macAXRangeText(node, current)
		}
		if current == inserted && selected != "" && selected == replacement {
			return true, nil
		}
		if current == original && selected == text {
			return false, nil
		}
	}
	if ok && current.length == 0 && inserted.length > 0 && current.location == inserted.location+inserted.length &&
		macAXRangeText(node, inserted) == replacement {
		return true, nil
	}
	return false, fmt.Errorf("could not verify replacement or original selected text")
}

func macAXRangeText(node uintptr, span axTextRange) string {
	query := axCreateValue(axRangeValueType, unsafe.Pointer(&span))
	if query != 0 {
		defer cfRelease(query)
		var value uintptr
		code := axParameter(node, macnative.String("AXStringForRange"), query, &value)
		if value != 0 {
			defer cfRelease(value)
			if code == 0 && cfTypeID(value) == cfStringID() {
				return macnative.GoString(objc.ID(value))
			}
		}
	}
	text, _ := axStringSlice(node, "AXValue", &span)
	return text
}

func (target *macReplacementTarget) readSelection(ctx context.Context, source macSource, app uintptr) (macAXSelection, uintptr, error) {
	node, err := target.readFocus(ctx, source, app)
	if err != nil {
		return macAXSelection{}, node, err
	}
	if node == 0 {
		if automatic(ctx) && !target.toolbarEditable(0) {
			return macAXSelection{}, 0, ErrPasteUnavailable
		}
		return macAXSelection{}, 0, nil
	}
	current, err := target.selectionAtFocus(ctx, node)
	return current, node, err
}

// Keep the entire recheck within the same budget as the initial object probe.
func (target *macReplacementTarget) matchesPlaceholder(ctx context.Context, node uintptr) bool {
	probe, cancel := context.WithTimeout(ctx, axSelectionTimeout)
	defer cancel()
	role, code := axStringAttribute(node, "AXRole")
	return code == 0 && role == target.placeholderRole && macObjectProbe(probe, node) == surfaceUnknown
}

func (target *macReplacementTarget) selectionAtFocus(ctx context.Context, node uintptr) (macAXSelection, error) {
	// Probe editability before the final range check, even if the provider
	// now exposes AXSelectedText or has stopped returning its value.
	if (automatic(ctx) || target.valueRange && !target.readOnly) && !target.toolbarEditable(node) {
		return macAXSelection{}, ErrPasteUnavailable
	}
	var err error
	selected, code := axSelectionString(ctx, node, "AXSelectedText", nil)
	if code != 0 {
		if (automatic(ctx) || target.valueRange) && !axAttributeMissing(code) {
			return macAXSelection{}, fmt.Errorf("read AXSelectedText (%d): %w", code, errReplacementUnreadable)
		}
		selected = ""
	}
	if target.placeholderRole != "" && !target.matchesPlaceholder(ctx, node) {
		return macAXSelection{}, ErrSourceChanged
	}
	value, span := target.editor.copyRange(node)
	if value != 0 {
		defer cfRelease(value)
	}
	// Range-only editors need the same native text probe used at acquisition.
	var valueRead macValueRead
	if (target.valueRange || target.editor.requiresSource(ctx)) && selected == "" && span.length > 0 {
		selected, valueRead, err = target.editor.textForSelection(ctx, node, value, span)
		if err != nil {
			return macAXSelection{}, err
		}
		// A deferred read may be the first to expose an AXValue range.
		if valueRead == valueSelected && !target.valueRange && !target.readOnly {
			if !target.matchesControl(node, true) || !macAXValueEditable(node) {
				return macAXSelection{}, ErrPasteUnavailable
			}
		}
	}
	current := macAXSelection{text: selected, span: span, hasSpan: value != 0, valueRead: valueRead}
	if target.placeholderRole != "" && span == (axTextRange{}) && target.span.length == 0 {
		current.hasSpan = false
	}
	return current, ctx.Err()
}
