package selection

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestNativeSlotHonorsCancellation(t *testing.T) {
	// An already canceled read must not take the uncontended fast path.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, wait := range []time.Duration{0, nativeReadWait} {
		admission := make(nativeSlot, 1)
		if err := admission.acquire(ctx, wait); !errors.Is(err, context.Canceled) || len(admission) != 0 {
			t.Fatalf("canceled admission with wait %v returned %v, occupied=%d", wait, err, len(admission))
		}
	}
}

func TestNativeSlotWaitsForRelease(t *testing.T) {
	// A queued read can still use the native provider, and writes must outwait the read budget.
	for _, wait := range []time.Duration{0, nativeReadWait} {
		synctest.Test(t, func(t *testing.T) {
			admission := make(nativeSlot, 1)
			if err := admission.acquire(t.Context(), wait); err != nil {
				t.Fatal(err)
			}
			delay := nativeReadWait / 2
			if wait == 0 {
				delay = 2 * nativeReadWait
			}
			time.AfterFunc(delay, admission.release)
			if err := admission.acquire(t.Context(), wait); err != nil {
				t.Fatalf("queued admission with wait %v returned %v", wait, err)
			}
			admission.release()
		})
	}
}

func TestNativeSlotCanceledWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		admission := make(nativeSlot, 1)
		admission <- struct{}{}
		for _, wait := range []time.Duration{0, nativeReadWait} {
			ctx, cancel := context.WithCancel(t.Context())
			time.AfterFunc(nativeReadWait/2, cancel)
			if err := admission.acquire(ctx, wait); !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled slot wait %v returned %v", wait, err)
			}
		}
	})
}
