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
	snapshot, before, err := saveClipboard()
	if before == 0 {
		return ErrClipboardVerification
	}
	saved, err := preparePasteBackup(ctx, protectClipboard, snapshot, err)
	if err != nil {
		return err
	}
	defer func() {
		if saved != nil {
			saved.free()
		}
	}()
	staged, err := prepareClipboardRestore(&clipboardSnapshot{formats: []clipboardFormat{{id: cfUnicodeText, data: data}}})
	if err != nil {
		return fmt.Errorf("prepare clipboard text: %w: %w", errReplacementUnavailable, err)
	}
	defer staged.free()

	// Check UIA only when the user commits the action. A stalled provider
	// must leave time for the copy-based path to run in this transaction.
	readCtx, cancelRead := context.WithTimeout(ctx, 300*time.Millisecond)
	current, readErr := readUIAReplacement(readCtx, e.pid, uiaReplacementRead{originalEditor: original.uiaLocation.editor, allowTextless: true})
	cancelRead()
	if errors.Is(readErr, ErrSourceChanged) || errors.Is(readErr, ErrProtectedSelection) {
		return readErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	needsCopy, err := verifyWindowsPasteSelection(ctx, original, current, e.readMSAA)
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
		chord, ok := copyChordFor(windowClass(e.window))
		if !ok {
			return ErrSourceChanged
		}
		var stage string
		copied, stamp, err := readWindowsCopy(ctx, chord, before, watch, sourceValid, &stage)
		if err != nil {
			if !errors.Is(err, ErrSourceChanged) {
				err = errors.Join(ErrClipboardVerification, err)
			}
			return fmt.Errorf("verify selection (%s): %w", stage, err)
		}
		before = stamp.sequence
		verifyClipboard = stamp.check
		backup, backupErr := windowsCopyBackup(original.Text, copied, stamp.canRestore(), before, saveClipboard)
		if stamp.canRestore() {
			restoreGuard = func() bool {
				if !check() || stamp.check() != nil {
					return false
				}
				_, pid := windowThread(stamp.owner)
				return stamp.canUndoVerification(backupErr == nil, e.pid, pid)
			}
			if backupErr != nil {
				return fmt.Errorf("verify copied selection: %w", backupErr)
			}
		} else {
			// An ownerless copy supersedes the original backup even when the
			// verified copy cannot itself be preserved.
			if saved != nil {
				saved.free()
			}
			saved, err = preparePasteBackup(ctx, protectClipboard, backup, backupErr)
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

	var dispatchErr error
	if !sendCopy(copyChord{modifiers: []uint16{vkControl}, key: vkV}, watch.marker) {
		dispatchErr = fmt.Errorf("paste key batch was not fully queued")
	}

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

// The translated payload is prepared independently and must always succeed.
func preparePasteBackup(ctx context.Context, protect bool, snapshot *clipboardSnapshot, err error) (*preparedClipboard, error) {
	var saved *preparedClipboard
	if err == nil {
		saved, err = prepareClipboardRestore(snapshot)
	}
	if err := checkClipboardBackup(ctx, protect, "paste", err); err != nil {
		if saved != nil {
			saved.free()
		}
		return nil, err
	}
	return saved, nil
}
