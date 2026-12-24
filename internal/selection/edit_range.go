package selection

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
)

type editSelection struct {
	caret      bool
	start, end uint32
	text       string
	digest     [sha256.Size]byte
}

// EM_GETSEL and WM_GETTEXT are separate calls. Only use a nonempty range
// that still refers to the same UTF-16 offsets after reading the field.
func readEditRange(ctx context.Context, offsets func() (uint32, uint32, bool), read func() []uint16) (editSelection, []uint16, error) {
	start, end, ok := offsets()
	if !ok || start > end {
		return editSelection{}, nil, nil
	}
	if start == end {
		if automatic(ctx) {
			return editSelection{}, nil, ErrNoSelection
		}
		return editSelection{caret: true}, nil, nil
	}
	if err := ctx.Err(); err != nil {
		return editSelection{}, nil, err
	}
	content := read()
	if err := ctx.Err(); err != nil {
		return editSelection{}, nil, err
	}
	// A shorter read can itself be the result of an edit. Check for a
	// moved selection before allowing clipboard fallback on incomplete text.
	from, to, ok := offsets()
	if !ok {
		return editSelection{}, nil, nil
	}
	if from != start || to != end {
		return editSelection{}, nil, ErrSourceChanged
	}
	if end > uint32(len(content)) {
		return editSelection{}, nil, nil
	}
	// A partial surrogate pair would silently turn into a replacement rune.
	if content[start] >= 0xdc00 && content[start] <= 0xdfff ||
		content[end-1] >= 0xd800 && content[end-1] <= 0xdbff {
		return editSelection{}, nil, nil
	}
	return editSelection{start: start, end: end, text: string(utf16.Decode(content[start:end]))}, content, nil
}

// Some providers omit the focused flag even on the node returned by accFocus.
// Only a change from a previously confirmed focus establishes focus loss.
func msaaFocusState(flags int32) (bool, error) {
	const focused, protected = 0x4, 0x20000000
	if flags&protected != 0 {
		return false, ErrProtectedSelection
	}
	return flags&focused != 0, nil
}

// Several accessible nodes may share one HWND. A miss can trigger copy,
// so it needs the same focus check as a successful text read.
func readAccessibleSelection(ctx context.Context, state func() (bool, error), readText func() (string, error), hasObjects func() bool) (Selection, error) {
	focused, err := state()
	if err != nil {
		return Selection{}, err
	}
	var sel Selection
	if focused && readText != nil && ctx.Err() == nil {
		text, err := readText()
		if err != nil {
			return Selection{}, err
		}
		if text != "" {
			sel = Selection{Text: text, Via: "msaa"}
		}
	}
	if sel.Text == "" && ctx.Err() == nil && hasObjects() {
		sel.surface = surfaceObject
	}
	if focused && ctx.Err() == nil {
		stillFocused, err := state()
		if err != nil {
			return Selection{}, err
		}
		if !stillFocused {
			return Selection{}, ErrSourceChanged
		}
	}
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	return sel, nil
}

// IA2 exposes the range and its text through separate calls. Never pass a
// negative special offset (end of document or caret) to the text provider.
func readAccessibleRange(ctx context.Context, offsets func() (int32, int32, bool), read func(int32, int32) string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	start, end, ok := offsets()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !ok || start < 0 || end <= start {
		return "", nil
	}
	text := read(start, end)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	from, to, ok := offsets()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !ok || start != from || end != to {
		return "", ErrSourceChanged
	}
	if utf16Length(text) != int(end-start) {
		return "", nil
	}
	return text, nil
}

// Native readers may add text to a UIA result, but cannot replace an
// already captured range or weaken a provider's paste restrictions.
func finishWindowsNative(ctx context.Context, sel Selection, uiaErr error,
	readEdit func(context.Context) (editSelection, error),
	readMSAA, readDocument nativeRangeReader,
) (Selection, editSelection, error) {
	var native editSelection
	if err := ctx.Err(); err != nil {
		return Selection{}, native, err
	}
	if errors.Is(uiaErr, ErrProtectedSelection) || errors.Is(uiaErr, ErrSourceChanged) {
		return Selection{}, native, uiaErr
	}
	if sel.Text != "" {
		return sel, native, uiaErr
	}
	if readEdit != nil {
		var err error
		native, err = readEdit(ctx)
		if err != nil {
			return Selection{}, editSelection{}, err
		}
		// A passive grab can still find native text through another
		// reader, but a known Edit caret must not offer delayed Copy.
		if native.caret && sel.surface != surfaceObject {
			sel.surface = surfaceCaret
		}
		if native.text != "" {
			sel.Text, sel.Via = native.text, "edit"
			logSelection(ctx, "edit hit=range")
			return sel, native, nil
		}
	}
	// A stalled UIA provider retains the single MTA slot.
	if sel.uiaOrigin != nil || errors.Is(uiaErr, errUIATimeout) || errors.Is(uiaErr, errUIASkipped) {
		return sel, native, nil
	}
	legacy, err := readMSAA(ctx)
	if err != nil {
		return Selection{}, editSelection{}, err
	}
	if legacy.Text != "" {
		sel.Text, sel.Via, sel.rangeStart = legacy.Text, legacy.Via, legacy.rangeStart
	}
	if legacy.surface == surfaceObject {
		sel.surface = surfaceObject
	}
	if err := sel.readDocumentRange(ctx, readDocument); err != nil {
		return Selection{}, editSelection{}, err
	}
	return sel, native, nil
}

type nativeRangeReader func(context.Context) (Selection, error)

func (sel *Selection) readDocumentRange(ctx context.Context, read nativeRangeReader) error {
	if read == nil || sel.Text != "" || sel.uiaOrigin != nil || sel.uiaLocation.editor != "" {
		return nil
	}
	// A document can still report an old text range while a row is selected.
	switch sel.surface {
	case surfaceObject, surfaceContainer, surfaceProbeFailed:
		return nil
	}
	selected, err := read(ctx)
	// A plain miss leaves the copy decision to the control's policy.
	if errors.Is(err, ErrNoSelection) {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	sel.Text, sel.Via, sel.rangeStart = selected.Text, selected.Via, selected.rangeStart
	sel.EditBlocked = sel.EditBlocked || selected.EditBlocked
	return nil
}

func (read nativeRangeReader) recheck(ctx context.Context, original Selection) error {
	current, err := read(ctx)
	if err != nil {
		return err
	}
	if current.Text == "" || current.Text != original.Text || current.rangeStart != original.rangeStart {
		return ErrSourceChanged
	}
	return ctx.Err()
}

func checkEditLines(text string, multiline bool) error {
	if !multiline && strings.ContainsAny(text, "\r\n") {
		return fmt.Errorf("cannot insert multiline text into a single-line edit: %w", errReplacementUnavailable)
	}
	return nil
}

// Edit control limits count UTF-16 units after CRLF conversion, excluding NUL.
func (sel editSelection) checkEditLength(content, replacement int, limit uintptr) error {
	if uintptr(content-int(sel.end-sel.start)+replacement) > limit {
		return fmt.Errorf("replacement exceeds the editor's text limit: %w", errReplacementUnavailable)
	}
	return nil
}
