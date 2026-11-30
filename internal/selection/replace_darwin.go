//go:build darwin

package selection

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"sotto/internal/macnative"
)

var (
	axIsSettable   func(uintptr, objc.ID, *bool) int32
	axSetAttribute func(uintptr, objc.ID, objc.ID) int32
	axCreateValue  func(uint32, unsafe.Pointer) uintptr
	cfRetainAX     func(uintptr) uintptr
	cfEqualAX      func(uintptr, uintptr) bool
)

const (
	axRangeValueType    = 4 // kAXValueCFRangeType
	axNotImplemented    = -25208
	axReplacementSettle = 200 * time.Millisecond
)

var loadAXReplacement = sync.OnceValue(func() error {
	if err := macnative.Bind("CoreFoundation",
		macnative.Symbol{Target: &cfEqualAX, Name: "CFEqual"}); err != nil {
		return err
	}
	return macnative.Bind("ApplicationServices",
		macnative.Symbol{Target: &axIsSettable, Name: "AXUIElementIsAttributeSettable"},
		macnative.Symbol{Target: &axCreateValue, Name: "AXValueCreate"},
		macnative.Symbol{Target: &axSetAttribute, Name: "AXUIElementSetAttributeValue"})
})

type axTextRange struct {
	location, length int64
}

func axReplacementRange(node uintptr) (span axTextRange, ok bool) {
	var value uintptr
	if axAttribute(node, macnative.String("AXSelectedTextRange"), &value) != 0 || value == 0 {
		return span, false
	}
	defer cfRelease(value)
	ok = cfTypeID(value) == axValueID() && axValueType(value) == axRangeValueType &&
		axValue(value, axRangeValueType, unsafe.Pointer(&span)) && span.location >= 0 && span.length >= 0
	return span, ok
}

// An ancestor can represent a document-wide read-only selection. Only the
// focused element can provide a replacement, with both its range and raw text.
func macReplacement(source macSource, node uintptr, span axTextRange, text string) *Replacement {
	owned := cfRetainAX(node)
	return &Replacement{
		check: func(ctx context.Context, _ uintptr) error {
			return checkMacReplacement(ctx, source, owned, span, text)
		},
		apply: func(ctx context.Context, replacement string) error {
			return replaceMacSelection(ctx, source, owned, span, text, replacement)
		},
		release: func() { cfRelease(owned) },
	}
}

func checkMacReplacement(ctx context.Context, source macSource, node uintptr, span axTextRange, text string) (err error) {
	if err := loadAXReplacement(); err != nil {
		return err
	}
	select {
	case axAdmission <- struct{}{}:
		defer func() { <-axAdmission }()
	default:
		return ErrSourceChanged
	}
	if err := source.check(ctx); err != nil {
		return err
	}
	macnative.Pool(func() {
		app := axApplication(source.pid)
		if app == 0 {
			err = ErrSourceChanged
			return
		}
		defer cfRelease(app)
		if err = validateMacReplacement(ctx, app, node, span, text); err != nil {
			return
		}
		if _, editable := macReplacementWritable(node); !editable {
			err = ErrNoSelection
		}
	})
	return err
}

func macReplacementWritable(node uintptr) (selectedText, editable bool) {
	var writable bool
	if axIsSettable(node, macnative.String("AXSelectedText"), &writable) == 0 && writable {
		return true, true
	}
	return false, axIsSettable(node, macnative.String("AXValue"), &writable) == 0 && writable
}

func replaceMacSelection(ctx context.Context, source macSource, node uintptr, span axTextRange, text, replacement string) (err error) {
	select {
	case axAdmission <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-axAdmission }()
	if err = source.check(ctx); err != nil {
		return fmt.Errorf("verify source before reading selection: %w", err)
	}
	macnative.Pool(func() {
		app := axApplication(source.pid)
		if app == 0 {
			err = ErrSourceChanged
			return
		}
		defer cfRelease(app)
		checkSelection := func() error {
			if err := source.check(ctx); err != nil {
				return err
			}
			return validateMacReplacement(ctx, app, node, span, text)
		}
		if err = checkSelection(); err != nil {
			return
		}
		if text == replacement {
			return
		}
		canSetSelection, editable := macReplacementWritable(node)
		if !editable {
			err = ErrSourceChanged
			return
		}
		value := macnative.String(replacement)
		if value == 0 {
			err = fmt.Errorf("encode replacement text")
			return
		}
		inserted := axTextRange{location: span.location}
		for _, r := range replacement {
			inserted.length += int64(utf16.RuneLen(r))
		}
		verify := func(ctx context.Context) (bool, error) {
			if err := source.check(ctx); err != nil {
				return false, err
			}
			if err := validateMacReplacementFocus(ctx, app, node); err != nil {
				return false, err
			}
			return verifyMacAXReplacement(node, span, text, inserted, replacement, value)
		}
		paste := func() error {
			return pasteMacReplacement(ctx, source, 0, replacement, checkSelection, verify)
		}
		if menu := findMacPasteMenu(ctx, app); menu != 0 {
			defer cfRelease(menu)
			menuErr := pasteMacReplacement(ctx, source, menu, replacement, checkSelection, verify)
			if menuErr != errMacPasteMenuDisabled && !errors.Is(menuErr, ErrClipboardUnsafe) {
				err = menuErr
				return
			}
			// The menu did not dispatch. A direct write can still avoid the
			// clipboard. If it is unsupported too, report the paste failure.
			paste = func() error { return menuErr }
		}
		if err = checkSelection(); err != nil {
			err = fmt.Errorf("verify source before writing selection: %w", err)
			return
		}
		if !canSetSelection {
			err = paste()
			return
		}
		err = applyMacAXReplacement(ctx, func() int32 {
			return axSetAttribute(node, macnative.String("AXSelectedText"), value)
		}, verify, paste)
	})
	return err
}

// A successful or ambiguous setter reply may have queued an edit. Readback
// can confirm a write, but a second action is only safe after explicit rejection.
func applyMacAXReplacement(ctx context.Context, write func() int32, verify func(context.Context) (bool, error), paste func() error) error {
	if err := ctx.Err(); err != nil {
		return err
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
func verifyMacAXReplacement(node uintptr, original axTextRange, text string, inserted axTextRange, replacement string, value objc.ID) (bool, error) {
	current, ok := axReplacementRange(node)
	if ok && (current == original || current == inserted) {
		selected, code := axStringAttribute(node, "AXSelectedText")
		if code == 0 {
			if current == inserted && selected == replacement {
				return true, nil
			}
			if current == original && selected == text {
				return false, nil
			}
		}
	}
	if ok && current.length == 0 && current.location == inserted.location+inserted.length &&
		macAXRangeMatches(node, inserted, value, replacement) {
		return true, nil
	}
	return false, fmt.Errorf("could not verify replacement or original selected text")
}

func macAXRangeMatches(node uintptr, span axTextRange, expected objc.ID, text string) bool {
	query := axCreateValue(axRangeValueType, unsafe.Pointer(&span))
	if query != 0 {
		defer cfRelease(query)
		var value uintptr
		code := axParameter(node, macnative.String("AXStringForRange"), query, &value)
		if value != 0 {
			defer cfRelease(value)
			if code == 0 && cfTypeID(value) == cfStringID() {
				return cfEqualAX(value, uintptr(expected))
			}
		}
	}
	// Some editable controls expose their value but omit AXStringForRange.
	contents, code := axStringAttribute(node, "AXValue")
	return code == 0 && macAXValueMatches(contents, span, text)
}

func macAXValueMatches(contents string, span axTextRange, text string) bool {
	start, end := -1, span.location+span.length
	var offset int64
	for i, r := range contents {
		if offset == span.location {
			start = i
		}
		if offset >= end {
			return offset == end && start >= 0 && contents[start:i] == text
		}
		offset += int64(utf16.RuneLen(r))
	}
	return offset == end && start >= 0 && contents[start:] == text
}

func validateMacReplacement(ctx context.Context, app, node uintptr, span axTextRange, text string) error {
	if err := validateMacReplacementFocus(ctx, app, node); err != nil {
		return err
	}
	selected, code := axStringAttribute(node, "AXSelectedText")
	current, ok := axReplacementRange(node)
	if !ok || code != 0 {
		return fmt.Errorf("read selected range or text (AXError %d): %w", code, ErrSourceChanged)
	}
	if current != span || selected != text {
		return fmt.Errorf("selected range or text changed: %w", ErrSourceChanged)
	}
	return nil
}

func validateMacReplacementFocus(ctx context.Context, app, node uintptr) error {
	if err := setAXSelectionTimeout(ctx, app); err != nil {
		return err
	}
	var focus uintptr
	if code := axAttribute(app, macnative.String("AXFocusedUIElement"), &focus); code != 0 || focus == 0 {
		return fmt.Errorf("read focused element (AXError %d): %w", code, ErrSourceChanged)
	}
	defer cfRelease(focus)
	if !cfEqualAX(focus, node) {
		return fmt.Errorf("focused element changed: %w", ErrSourceChanged)
	}
	if err := setAXSelectionTimeout(ctx, node); err != nil {
		return err
	}
	if subrole, _ := axStringAttribute(node, "AXSubrole"); subrole == "AXSecureTextField" {
		return ErrProtectedSelection
	}
	return nil
}
