//go:build windows

package selection

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"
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
	if !e.current() || clipboardSeq() != before {
		return Selection{}, fmt.Errorf("clipboard or foreground before copy injection: %w", ErrSourceChanged)
	}
	if err := watch.check("preparing to send copy"); err != nil {
		return Selection{}, err
	}
	if err := checkClipboardBackup(ctx, protectClipboard, stage, err); err != nil {
		return Selection{}, err
	}
	text, stamp, err := readWindowsCopy(ctx, chord, before, watch, e.current, &stage)
	if err != nil {
		return Selection{}, err
	}
	if !stamp.canRestore() || prepared == nil {
		stage = "read_without_restore"
		return finishClipboardCopy(ctx, text, errRestoreSkipped)
	}
	stage = "restore"
	err = prepared.restore(func() bool {
		return e.current() && watch.unchanged() && stamp.check() == nil
	})
	return watch.finishAfterRestore(ctx, text, err, e.current())
}

// The caller holds the clipboard slot and the input watch until any
// restoration or paste that follows this copy is complete.
func readWindowsCopy(ctx context.Context, chord copyChord, before uint32, watch *copyInputWatch, sourceValid func() bool, stage *string) (string, windowsCopyStamp, error) {
	prepare := func() error {
		if copyControlsDown(keyDown) {
			return ErrSourceChanged
		}
		return ctx.Err()
	}
	send := func(keys copyChord) error {
		*stage = "send_copy"
		if !sendCopy(keys, watch.marker) {
			return ErrNoSelection
		}
		*stage = "wait_copy"
		return nil
	}
	var stamp windowsCopyStamp
	_, err := dispatchWindowsCopy(ctx, chord, before, prepare, send, func() (uint32, error) {
		if err := watch.check("waiting for copy"); err != nil {
			return 0, err
		}
		if !sourceValid() {
			return 0, fmt.Errorf("foreground while waiting for copy: %w", ErrSourceChanged)
		}
		seq := clipboardSeq()
		if seq == 0 {
			return 0, ErrClipboardVerification
		}
		if seq != before && seq != stamp.sequence {
			owner, err := clipboardOwnerWindow()
			if err != nil {
				return 0, err
			}
			if stamp.sequence != 0 && stamp.owner != owner {
				return 0, errors.Join(ErrClipboardVerification, ErrSourceChanged)
			}
			stamp = windowsCopyStamp{sequence: seq, owner: owner}
		}
		return seq, nil
	})
	if err != nil {
		return "", windowsCopyStamp{}, err
	}
	*stage = "read_copy"
	if !openClipboard() {
		return "", windowsCopyStamp{}, ErrClipboardVerification
	}
	defer closeClipboard()
	if err := stamp.check(); err != nil {
		return "", windowsCopyStamp{}, errors.Join(err, ErrSourceChanged)
	}
	text := readOpenClipboardText()
	if err := stamp.check(); err != nil {
		return "", windowsCopyStamp{}, errors.Join(err, ErrSourceChanged)
	}
	if err := watch.check("reading copy"); err != nil {
		return "", windowsCopyStamp{}, err
	}
	if !sourceValid() {
		return "", windowsCopyStamp{}, fmt.Errorf("foreground while reading: %w", ErrSourceChanged)
	}
	return text, stamp, nil
}

func dispatchWindowsCopy(ctx context.Context, chord copyChord, before uint32, prepare func() error, send func(copyChord) error, sample func() (uint32, error)) (uint32, error) {
	if before == 0 {
		return 0, ErrClipboardVerification
	}
	if err := prepare(); err != nil {
		return 0, err
	}
	if seq, err := sample(); err != nil {
		return 0, err
	} else if seq != before {
		return 0, errors.Join(ErrClipboardVerification, ErrSourceChanged)
	}
	first := chord
	first.key = vkInsert
	if err := send(first); err != nil {
		return 0, err
	}
	retry := chord.key == vkC
	retryAt := time.Now().Add(100 * time.Millisecond)
	return waitForStableCopy(ctx, before, func() (uint32, error) {
		due := retry && !time.Now().Before(retryAt)
		if due {
			if err := prepare(); err != nil {
				return 0, err
			}
		}
		seq, err := sample()
		if err != nil || seq != before {
			retry = false
			return seq, err
		}
		if due {
			retry = false
			return seq, send(chord)
		}
		return seq, nil
	})
}
