package selection

import (
	"context"
	"errors"
	"time"
)

const (
	vkC      = 0x43
	vkInsert = 0x2D
)

// The explicit Copy action uses this Ctrl shortcut. For simulated reads it
// also determines whether Ctrl+C is safe after an unanswered Ctrl+Insert.
func windowsCopyKey(class string) uint16 {
	switch class {
	case "ConsoleWindowClass", "mintty":
		return vkInsert
	case "CASCADIA_HOSTING_WINDOW_CLASS":
		// With no selection, Ctrl+C can interrupt the foreground command.
		return 0
	default:
		return vkC
	}
}

type windowsCopyStamp struct {
	sequence uint32
	owner    uintptr
}

func (stamp windowsCopyStamp) canRestore() bool {
	return stamp.sequence != 0 && stamp.owner != 0
}

// A verification copy with different text may be an unrelated background
// publication. Only the editor itself can authorize rollback in that case.
func (stamp windowsCopyStamp) canUndoVerification(matched bool, sourcePID, ownerPID uint32) bool {
	return stamp.canRestore() && (matched || sourcePID != 0 && sourcePID == ownerPID)
}

func (stamp windowsCopyStamp) verify(sequence uint32, owner uintptr) error {
	if sequence == 0 || sequence != stamp.sequence || owner != stamp.owner {
		return ErrClipboardVerification
	}
	return nil
}

// The initial snapshot can materialize delayed formats. A second snapshot
// after an ownerless copy must still describe the exact verified publication.
func validBackupSequence(expected, actual uint32) bool {
	return actual != 0 && (expected == 0 || expected == actual)
}

// Never let the backup preference waive selection verification.
func (stamp windowsCopyStamp) verifyText(original, copied string) error {
	if stamp.sequence == 0 || copied == "" {
		return ErrClipboardVerification
	}
	if !sameWindowsText(original, copied) {
		return ErrSourceChanged
	}
	return nil
}

// Resample after the key scan on both attempts. A change before the first
// send is unrelated, while one before the retry can be the first copy.
func dispatchWindowsCopy(ctx context.Context, key uint16, before uint32, prepare func() error,
	send func(uint16) error, sample func() (uint32, error),
) (uint32, error) {
	if key == 0 {
		return 0, ErrNoSelection
	}
	if before == 0 {
		return 0, ErrClipboardVerification
	}
	attempt := func(k uint16) (uint32, error) {
		if err := prepare(); err != nil {
			return 0, err
		}
		seq, err := sample()
		if err != nil || seq != before {
			return seq, err
		}
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		return seq, send(k)
	}
	if seq, err := attempt(vkInsert); err != nil {
		return 0, err
	} else if seq != before {
		return 0, errors.Join(ErrClipboardVerification, ErrSourceChanged)
	}
	retry := key == vkC
	retryAt := time.Now().Add(100 * time.Millisecond)
	return waitForStableCopy(ctx, before, func() (uint32, error) {
		if retry && !time.Now().Before(retryAt) {
			retry = false
			return attempt(vkC)
		}
		seq, err := sample()
		if seq != before {
			retry = false
		}
		return seq, err
	})
}
