package selection

import (
	"context"
	"errors"
	"time"
)

// Briefly queue behind an overlapping read before trying guarded copy.
const nativeReadWait = 150 * time.Millisecond

var errNativeBusy = errors.New("native selection slot busy")

type nativeSlot chan struct{}

func (s nativeSlot) tryAcquire() bool {
	select {
	case s <- struct{}{}:
		return true
	default:
		return false
	}
}

// AX writes use a zero wait budget to rely solely on the caller's deadline.
func (s nativeSlot) acquire(ctx context.Context, wait time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.tryAcquire() {
		return nil
	}
	var timeout <-chan time.Time
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		timeout = timer.C
	}
	select {
	case s <- struct{}{}:
		// Cancellation and release can become ready together.
		if err := ctx.Err(); err != nil {
			s.release()
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timeout:
		if err := ctx.Err(); err != nil {
			return err
		}
		return errNativeBusy
	}
}

func (s nativeSlot) release() { <-s }
