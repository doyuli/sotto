//go:build windows

package selection

import (
	"context"
	"errors"
	"fmt"
	"runtime"
)

func grabClipboard(ctx context.Context) (Selection, error) {
	hwnd, pid, class := foregroundWindow()
	return (winEdit{window: hwnd, pid: pid}).grabClipboard(ctx, class, false)
}

// Focus can move between controls while a clipboard provider is rendering.
// Terminal and diagnostic reads have only a top-level window identity.
func (e winEdit) current() bool {
	return sameForeground(e.window, e.pid) && (e.control == 0 || threadFocus(e.thread) == e.control)
}

// A copy is a bounded transaction. Never undo a late write in the background:
// a later deliberate copy from the same process cannot be distinguished by PID.
func (e winEdit) grabClipboard(ctx context.Context, class string, protectClipboard bool) (sel Selection, err error) {
	stage := "wait_slot"
	defer func() { logCopyResult(ctx, stage, err) }()
	select {
	case <-ctx.Done():
		return Selection{}, ctx.Err()
	case <-clipboardMu:
	}
	defer func() { clipboardMu <- struct{}{} }()
	stage = "check_source"
	chord, ok := copyChordFor(class)
	if !ok {
		return Selection{}, ErrNoSelection
	}
	stage = "wait_input_release"
	if err := waitCopyRelease(ctx, func() bool { return copyControlsDown(keyDown) }); err != nil {
		return Selection{}, err
	}
	if !e.current() {
		return Selection{}, fmt.Errorf("foreground before clipboard snapshot: %w", ErrSourceChanged)
	}
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	stage = "watch_input"
	watch, err := watchCopyInput()
	if err != nil {
		return Selection{}, fmt.Errorf("%w: %w", ErrClipboardUnsafe, err)
	}
	defer watch.stop()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	stage = "snapshot"
	saved, before, err := saveClipboard()
	var prepared *preparedClipboard
	if err == nil {
		stage = "prepare_restore"
		prepared, err = prepareClipboardRestore(saved)
	}
	if prepared != nil {
		defer prepared.free()
	}
	// A delayed clipboard provider can take time. Recheck the source before injecting copy.
	if copyControlsDown(keyDown) {
		return Selection{}, fmt.Errorf("key or button held before copy injection: %w", ErrSourceChanged)
	}
	if clipboardSeq() != before || !e.current() {
		return Selection{}, fmt.Errorf("clipboard or foreground before copy injection: %w", ErrSourceChanged)
	}
	if err := watch.check("preparing to send copy"); err != nil {
		return Selection{}, err
	}
	if err := checkClipboardBackup(ctx, protectClipboard, stage, err); err != nil {
		return Selection{}, err
	}
	text, seq, owned, err := readWindowsCopy(ctx, e.pid, chord, before, watch, e.current, &stage)
	if err != nil {
		return Selection{}, err
	}
	if !owned || prepared == nil {
		stage = "read_without_restore"
		return finishClipboardCopy(ctx, text, errRestoreSkipped)
	}
	stage = "restore"
	err = prepared.restore(func() bool {
		return e.current() && watch.unchanged() && checkCopiedClipboard(e.pid, seq, true) == nil
	})
	return watch.finishAfterRestore(ctx, text, err, e.current())
}

// The caller holds the clipboard slot and the input watch until any
// restoration or paste that follows this copy is complete.
func readWindowsCopy(ctx context.Context, pid uint32, chord copyChord, before uint32, watch *copyInputWatch, sourceValid func() bool, stage *string) (text string, seq uint32, owned bool, err error) {
	*stage = "send_copy"
	if err := ctx.Err(); err != nil {
		return "", 0, false, err
	}
	if clipboardSeq() != before {
		return "", 0, false, errors.Join(ErrClipboardVerification, ErrSourceChanged)
	}
	if !sourceValid() || !watch.unchanged() || copyControlsDown(keyDown) {
		return "", 0, false, ErrSourceChanged
	}
	if !sendCopy(chord, watch.marker) {
		return "", 0, false, ErrNoSelection
	}
	*stage = "wait_copy"
	seq, err = waitForStableCopy(ctx, before, func() (uint32, error) {
		if err := watch.check("waiting for copy"); err != nil {
			return 0, err
		}
		if !sourceValid() {
			return 0, fmt.Errorf("foreground while waiting for copy: %w", ErrSourceChanged)
		}
		seq := clipboardSeq()
		if seq != before {
			_, err := checkClipboardOwner(pid)
			return seq, err
		}
		return seq, nil
	})
	if err != nil {
		return "", 0, false, err
	}
	*stage = "read_copy"
	owned, err = checkClipboardOwner(pid)
	if err != nil {
		return "", 0, false, err
	}
	text = readClipboardText()
	if err := watch.check("reading copy"); err != nil {
		return "", 0, false, err
	}
	if clipboardSeq() != seq {
		return "", 0, false, errors.Join(ErrClipboardVerification, ErrSourceChanged)
	}
	if !sourceValid() {
		return "", 0, false, fmt.Errorf("foreground while reading: %w", ErrSourceChanged)
	}
	stillOwned, err := checkClipboardOwner(pid)
	return text, seq, owned && stillOwned, err
}
