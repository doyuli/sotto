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

func (e winEdit) paste(ctx context.Context, original Selection, text string) (err error) {
	if sameWindowsText(original.Text, text) {
		return nil
	}
	encoded, err := windows.UTF16FromString(text)
	if err != nil {
		return fmt.Errorf("encode replacement: %w", err)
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
		return fmt.Errorf("watch replacement input: %w", err)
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
	if err != nil {
		return fmt.Errorf("back up clipboard for paste: %w: %w", ErrClipboardUnsafe, err)
	}
	saved, err := prepareClipboardRestore(snapshot)
	if err != nil {
		return fmt.Errorf("prepare clipboard backup: %w", err)
	}
	defer saved.free()
	staged, err := prepareClipboardRestore(&clipboardSnapshot{formats: []clipboardFormat{{id: cfUnicodeText, data: data}}})
	if err != nil {
		return fmt.Errorf("prepare clipboard text: %w", err)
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
	needsCopy, err := confirmWindowsPasteSelection(original, current)
	if err != nil {
		return err
	}

	var restoreGuard func() bool
	defer func() {
		if restoreGuard == nil {
			return
		}
		restoreErr := saved.restore(restoreGuard)
		if restoreErr != nil && !errors.Is(restoreErr, ErrSourceChanged) {
			err = errors.Join(err, fmt.Errorf("restore clipboard after paste: %w", restoreErr))
		}
	}()

	if needsCopy {
		chord, ok := copyChordFor(windowClass(e.window))
		if !ok {
			return ErrSourceChanged
		}
		var stage string
		copied, sequence, owned, err := readWindowsCopy(ctx, e.pid, chord, before, watch, sourceValid, &stage)
		if err != nil {
			return fmt.Errorf("verify selection (%s): %w", stage, errors.Join(ErrSourceChanged, err))
		}
		if !owned {
			return fmt.Errorf("verify ownership of copied selection: %w", ErrSourceChanged)
		}
		before = sequence
		restoreGuard = func() bool {
			owned, err := checkClipboardOwner(e.pid)
			return owned && err == nil && clipboardSeq() == sequence
		}
		if !sameWindowsText(copied, original.Text) {
			return fmt.Errorf("copied text changed: %w", ErrSourceChanged)
		}
	}

	sequence, changed, writeErr := staged.write(func() bool {
		return check() && clipboardSeq() == before && (restoreGuard == nil || restoreGuard())
	})
	if !changed {
		return writeErr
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
		return fmt.Errorf("publish replacement clipboard: %w", err)
	}
	if readClipboardText() != text || !ownsClipboard() || !check() {
		return ErrSourceChanged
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
