//go:build darwin

package selection

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/ebitengine/purego/objc"

	"sotto/internal/macnative"
)

var postPasteToPID func(int32, uintptr)

const macPasteKey = 9 // ANSI V

var loadMacPaste = sync.OnceValue(func() error {
	if err := loadCopy(); err != nil {
		return err
	}
	return macnative.Bind("CoreGraphics", macnative.Symbol{Target: &postPasteToPID, Name: "CGEventPostToPid"})
})

// pasteMacReplacement shares the copy admission slot so the synthetic copy
// path cannot observe or overwrite the temporary replacement pasteboard.
func pasteMacReplacement(ctx context.Context, source macSource, menu uintptr, original, replacement string, protectClipboard bool, checkSelection func() (bool, error), verify func(context.Context) (bool, error)) error {
	if err := loadMacPaste(); err != nil {
		return err
	}
	select {
	case <-clipboardMu:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { clipboardMu <- struct{}{} }()
	if err := waitCopyRelease(ctx, func() bool { return copyControlsHeld(macPasteKey) }); err != nil {
		return err
	}
	watch, stop, err := watchMacCopyInput()
	if err != nil {
		return fmt.Errorf("watch replacement input: %w: %w", errReplacementUnavailable, err)
	}
	defer stop()
	check := func() error {
		if err := source.check(ctx); err != nil {
			return err
		}
		if secureInput() {
			return ErrProtectedSelection
		}
		if !watch.unchanged() || copyControlsHeld(macPasteKey) {
			return ErrSourceChanged
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}

	before := pasteboardChange()
	backup, err := snapshotMacPasteboard(ctx, pasteboard, pasteboardOnMain)
	if backup != 0 {
		defer pasteboardOnMain(func() { backup.Send(macnative.Sel("release")) })
	}
	if err := checkClipboardBackup(ctx, protectClipboard, "paste", err); err != nil {
		return err
	}

	var ownership int64
	var ownsClipboard bool
	defer func() {
		if backup == 0 || !ownsClipboard {
			return
		}
		pasteboardOnMain(func() {
			restoreErr := restorePasteboard(pasteboard(), backup, ownership, func() bool { return true })
			logPasteRestore(ctx, restoreErr)
		})
	}()

	// Keep the same input watch and clipboard snapshot from verification to
	// dispatch so a new edit or copy cannot slip between two transactions.
	copiedForVerification, err := confirmMacPasteText(original, checkSelection, func() (string, error) {
		var stage string
		copied, sequence, err := readMacCopy(ctx, source, watch, before, &stage)
		if err != nil {
			return "", fmt.Errorf("verify selection (%s): %w", stage, err)
		}
		ownership, ownsClipboard, before = sequence, true, sequence
		return copied, nil
	})
	if err != nil {
		return err
	}
	checkBeforeDispatch := func() error {
		unreadable, err := checkSelection()
		if err == nil && unreadable && !copiedForVerification {
			return ErrSourceChanged
		}
		return err
	}

	checkStaged := func() error {
		if err := check(); err != nil {
			return err
		}
		if objc.Send[int64](pasteboard(), macnative.Sel("changeCount")) != ownership {
			return ErrSourceChanged
		}
		return nil
	}
	err = ErrSourceChanged
	pasteboardOnMain(func() {
		if err = check(); err == nil {
			var sequence int64
			var staged bool
			sequence, staged, err = stageMacPaste(pasteboard(), before, replacement)
			if staged {
				ownership, ownsClipboard = sequence, true
			}
		}
	})
	if err != nil {
		return err
	}

	var press func() (int32, error)
	if menu != 0 {
		press = func() (int32, error) {
			if err := setAXSelectionTimeout(ctx, menu); err != nil {
				return 0, err
			}
			// Paste availability can depend on the staged text.
			enabled, known := macAXEnabled(menu)
			if !known {
				return 0, fmt.Errorf("could not read paste menu availability: %w", errReplacementUnavailable)
			}
			if !enabled {
				return 0, ErrPasteUnavailable
			}
			if err := checkBeforeDispatch(); err != nil {
				return 0, err
			}
			err := ErrSourceChanged
			pasteboardOnMain(func() { err = checkStaged() })
			if err != nil {
				return 0, err
			}
			return axPerformAction(menu, macnative.String("AXPress")), nil
		}
	}
	dispatched, dispatchErr := dispatchMacPaste(press, func() error {
		if err := checkBeforeDispatch(); err != nil {
			return err
		}
		err := ErrSourceChanged
		pasteboardOnMain(func() {
			if err = checkStaged(); err == nil {
				err = postMacCommandKeys(source.pid, macPasteKey, watch.marker)
			}
		})
		return err
	})
	if !dispatched {
		return dispatchErr
	}
	if verify == nil {
		return awaitPastedText(ctx, dispatchErr, nil)
	}
	return awaitPastedText(ctx, dispatchErr, func(readback context.Context) bool {
		if !watch.unchanged() || secureInput() {
			return false
		}
		written, err := verify(readback)
		return err == nil && written
	})
}

func confirmMacPasteText(original string, readAX func() (bool, error), copyText func() (string, error)) (copied bool, err error) {
	needsCopy, err := readAX()
	if err != nil || !needsCopy {
		return false, err
	}
	text, err := copyText()
	if err != nil {
		return false, errors.Join(ErrSourceChanged, err)
	}
	if text != original {
		return false, fmt.Errorf("copied text changed: %w", ErrSourceChanged)
	}
	return true, nil
}

// An ambiguous AX reply may still be executing Paste. Keep its clipboard
// payload alive for readback and never send a second action in that case.
func dispatchMacPaste(press func() (int32, error), shortcut func() error) (dispatched bool, err error) {
	if press != nil {
		code, err := press()
		if err != nil {
			return false, err
		}
		switch code {
		case 0:
			return true, nil
		case axActionUnsupported, axNotImplemented:
		default:
			return true, fmt.Errorf("press paste menu: AXError %d", code)
		}
	}
	err = shortcut()
	return err == nil, err
}

func postMacCommandKeys(pid int32, key uint16, marker uintptr) error {
	down, up := createKey(0, key, true), createKey(0, key, false)
	for _, event := range []uintptr{down, up} {
		if event != 0 {
			defer cfRelease(event)
			setFlags(event, 1<<20) // Command
			setField(event, macCGEventUserData, int64(marker))
		}
	}
	if down == 0 || up == 0 {
		return fmt.Errorf("create clipboard key events: %w", errReplacementUnavailable)
	}
	postPasteToPID(pid, down)
	postPasteToPID(pid, up)
	return nil
}

func stageMacPaste(board objc.ID, before int64, text string) (ownership int64, staged bool, err error) {
	item := macnative.Class("NSPasteboardItem").Send(macnative.Sel("new"))
	if item == 0 {
		return 0, false, fmt.Errorf("create temporary pasteboard item: %w", errReplacementUnavailable)
	}
	defer item.Send(macnative.Sel("release"))
	value := macnative.String(text)
	if value == 0 || !objc.Send[bool](item, macnative.Sel("setString:forType:"), value, macnative.String("public.utf8-plain-text")) ||
		!objc.Send[bool](item, macnative.Sel("setData:forType:"), macnative.Data(nil), macnative.String("org.nspasteboard.ConcealedType")) {
		return 0, false, fmt.Errorf("prepare temporary pasteboard item: %w", errReplacementUnavailable)
	}
	items := macnative.Array()
	items.Send(macnative.Sel("addObject:"), item)
	if objc.Send[int64](board, macnative.Sel("changeCount")) != before {
		return 0, false, ErrSourceChanged
	}
	const currentHostOnly = 1
	ownership = objc.Send[int64](board, macnative.Sel("prepareForNewContentsWithOptions:"), currentHostOnly)
	if objc.Send[int64](board, macnative.Sel("changeCount")) != ownership {
		return ownership, true, ErrSourceChanged
	}
	if !objc.Send[bool](board, macnative.Sel("writeObjects:"), items) {
		return ownership, true, fmt.Errorf("write temporary pasteboard item: %w", errReplacementUnavailable)
	}
	return ownership, true, nil
}
