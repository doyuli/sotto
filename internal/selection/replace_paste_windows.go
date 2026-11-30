//go:build windows

package selection

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"

	"golang.org/x/sys/windows"
)

func (e winEdit) paste(ctx context.Context, original Selection, text string) (err error) {
	if err := e.verifyReplacementFocus(ctx); err != nil {
		return err
	}
	checkSelection := func() error {
		if !e.focusedControl() || !sameForeground(e.window, e.pid) {
			return ErrSourceChanged
		}
		current, err := readUIAReplacement(ctx, e.pid, uiaReplacementRead{})
		if err != nil {
			return err
		}
		if !matchesWindowsRange(original, current, original.Text) {
			return ErrSourceChanged
		}
		return nil
	}
	if err := checkSelection(); err != nil {
		return err
	}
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
	check := func() bool {
		return ctx.Err() == nil && watch.unchanged() && !copyControlsDown(keyDown) &&
			e.focusedControl() && sameForeground(e.window, e.pid)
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
	sequence, changed, writeErr := staged.write(func() bool { return clipboardSeq() == before && check() })
	if !changed {
		return writeErr
	}
	sequence, err = settleWindowsPaste(ctx, before, sequence, writeErr, staged.ownedSequence)
	ownsClipboard := func() bool {
		current, err := staged.ownedSequence()
		return err == nil && current == sequence
	}
	defer func() {
		restoreErr := saved.restore(func() bool {
			// The restore guard runs with the clipboard open. A partial write
			// may own the clipboard without having published any text.
			return ownsClipboard() && (writeErr != nil || readOpenClipboardText() == text)
		})
		if restoreErr != nil && !errors.Is(restoreErr, ErrSourceChanged) {
			err = errors.Join(err, fmt.Errorf("restore clipboard after paste: %w", restoreErr))
		}
	}()

	if err != nil {
		return fmt.Errorf("publish replacement clipboard: %w", err)
	}
	if !ownsClipboard() || readClipboardText() != text {
		return ErrSourceChanged
	}
	if err := checkSelection(); err != nil {
		return err
	}
	if !ownsClipboard() || !check() {
		return ErrSourceChanged
	}
	var dispatchErr error
	if !sendCopy(copyChord{modifiers: []uint16{vkControl}, key: vkV}, watch.marker) {
		dispatchErr = fmt.Errorf("paste key batch was not fully queued")
	}

	return awaitPastedText(ctx, dispatchErr, func(readback context.Context) bool {
		if !watch.unchanged() || !e.focusedControl() || !sameForeground(e.window, e.pid) {
			return false
		}
		current, err := readUIAReplacement(readback, e.pid, uiaReplacementRead{inserted: text})
		return err == nil && matchesWindowsRange(original, current, text)
	})
}
