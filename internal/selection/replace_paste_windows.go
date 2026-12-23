//go:build windows

package selection

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"time"

	"golang.org/x/sys/windows"
)

func (source winEdit) verifyPasteTarget(ctx context.Context, original Selection) (Selection, bool, error) {
	readCtx, cancelRead := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancelRead()
	if source.readRange != nil {
		return Selection{}, false, source.readRange.recheck(readCtx, original)
	}
	current, readErr := readUIAReplacement(readCtx, source.pid, uiaReplacementRead{originalEditor: original.uiaLocation.editor, allowTextless: true})
	if errors.Is(readErr, ErrSourceChanged) || errors.Is(readErr, ErrProtectedSelection) {
		return Selection{}, false, readErr
	}
	if err := ctx.Err(); err != nil {
		return Selection{}, false, err
	}
	needsCopy, err := verifyWindowsPasteSelection(ctx, original, current, source.readMSAA)
	return current, needsCopy, err
}

func (e winEdit) paste(ctx context.Context, original Selection, text string, protectClipboard bool) error {
	if sameWindowsText(original.Text, text) {
		return nil
	}
	encoded, err := windows.UTF16FromString(text)
	if err != nil {
		return fmt.Errorf("encode replacement: %w: %w", errReplacementUnavailable, err)
	}
	data := make([]byte, 0, 2*len(encoded))
	for _, char := range encoded {
		data = binary.LittleEndian.AppendUint16(data, char)
	}

	select {
	case <-clipboardMu:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { clipboardMu <- struct{}{} }()
	if err := waitCopyRelease(ctx, func() bool { return copyControlsDown(keyDown) }); err != nil {
		return err
	}
	watch, err := watchCopyInput()
	if err != nil {
		return fmt.Errorf("watch replacement input: %w: %w", errReplacementUnavailable, err)
	}
	defer watch.stop()
	sourceValid := func() bool { return e.focusedControl() && sameForeground(e.window, e.pid) }
	check := func() bool {
		return ctx.Err() == nil && watch.unchanged() && !copyControlsDown(keyDown) && sourceValid()
	}
	if !check() {
		return ErrSourceChanged
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	saved, before, err := backupWindowsClipboard(ctx, protectClipboard, 0)
	if err != nil {
		return err
	}
	defer func() { saved.free() }()
	staged, err := prepareClipboardRestore(&clipboardSnapshot{formats: []clipboardFormat{{id: cfUnicodeText, data: data}}})
	if err != nil {
		return fmt.Errorf("prepare clipboard text: %w: %w", errReplacementUnavailable, err)
	}
	defer staged.free()

	// Check the native range when the user commits the action. A stalled provider
	// must leave time for the copy-based path to run in this transaction.
	current, needsCopy, err := e.verifyPasteTarget(ctx, original)
	if err != nil {
		return err
	}

	var restoreGuard func() bool
	defer func() {
		if saved == nil || restoreGuard == nil {
			return
		}
		logPasteRestore(ctx, saved.restore(restoreGuard))
	}()

	verifyClipboard := func() error {
		if clipboardSeq() != before {
			return ErrClipboardVerification
		}
		return nil
	}
	if needsCopy {
		if e.control == 0 || !check() {
			return ErrSourceChanged
		}
		key := windowsCopyKey(windowClass(e.window))
		if key == 0 {
			return ErrSourceChanged
		}
		var stage string
		copied, stamp, err := readWindowsCopy(ctx, key, before, watch, sourceValid, &stage)
		if err != nil {
			if !errors.Is(err, ErrSourceChanged) {
				err = errors.Join(ErrClipboardVerification, err)
			}
			return fmt.Errorf("verify selection (%s): %w", stage, err)
		}
		before = stamp.sequence
		verifyClipboard = stamp.check
		verifyErr := stamp.verifyText(original.Text, copied)
		if stamp.canRestore() {
			restoreGuard = func() bool {
				if !check() || stamp.check() != nil {
					return false
				}
				_, pid := windowThread(stamp.owner)
				return stamp.canUndoVerification(verifyErr == nil, e.pid, pid)
			}
		}
		if verifyErr != nil {
			return fmt.Errorf("verify copied selection: %w", verifyErr)
		}
		if !stamp.canRestore() {
			// The earlier clipboard must never replace an ownerless copy.
			saved.free()
			saved, _, err = backupWindowsClipboard(ctx, protectClipboard, before)
			if err != nil {
				return err
			}
		}
	}

	sequence, changed, writeErr := staged.write(func() error {
		if !check() {
			return ErrSourceChanged
		}
		return verifyClipboard()
	})
	if !changed {
		if writeErr != nil {
			return fmt.Errorf("stage clipboard text: %w: %w", errReplacementUnavailable, writeErr)
		}
		return errReplacementUnavailable
	}
	sequence, err = settleWindowsPaste(ctx, before, sequence, writeErr, staged.ownedSequence)
	ownsClipboard := func() bool {
		current, err := staged.ownedSequence()
		return err == nil && current == sequence
	}
	restoreGuard = func() bool {
		// The restore guard runs with the clipboard open. A partial write
		// may own the clipboard without having published any text.
		return ownsClipboard() && (writeErr != nil || readOpenClipboardText() == text)
	}
	if err != nil {
		return fmt.Errorf("publish replacement clipboard: %w: %w", ErrClipboardVerification, err)
	}
	if readClipboardText() != text {
		return ErrClipboardVerification
	}
	if !check() {
		return ErrSourceChanged
	}
	if !ownsClipboard() {
		return ErrClipboardVerification
	}

	_, dispatchErr := sendClipboardKey(vkV, watch.marker)

	if current.uiaLocation.editor == "" {
		return awaitPastedText(ctx, dispatchErr, nil)
	}
	original.uiaLocation = current.uiaLocation
	return awaitPastedText(ctx, dispatchErr, func(readback context.Context) bool {
		if !watch.unchanged() || !e.focusedControl() || !sameForeground(e.window, e.pid) {
			return false
		}
		current, err := readUIAReplacement(readback, e.pid, uiaReplacementRead{inserted: text, allowTextless: original.uiaLocation.end != 0})
		// The post-paste range has a new end. Verify the inserted text
		// at the original start, including when the original came from copy.
		return err == nil && verifiesWindowsPaste(original, current, text)
	})
}
