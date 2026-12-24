package selection

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync/atomic"
	"time"
)

// Chromium may need time to warm up its accessibility tree on the first call.
const (
	uiaTimeout        = 800 * time.Millisecond
	passiveUIATimeout = 120 * time.Millisecond
)

// The internal outcomes grabUIA reports to Grab.
var (
	errUIAMiss           = errors.New("uia: no text pattern or selection")
	errUIASkipped        = errors.New("uia: skipped (breaker open or a call in flight)")
	errUIATimeout        = errors.New("uia: timeout")
	errUIAPatternMissing = fmt.Errorf("uia: text pattern unavailable: %w", errUIAMiss)
	errUIAEmpty          = fmt.Errorf("uia: no selection ranges: %w", errUIAMiss)
)

type uiaReader struct {
	slot         nativeSlot
	breakers     uiaBreakerRegistry
	processStart func(uint32) int64
	callID       atomic.Uint64
}

func newUIAReader(processStart func(uint32) int64) *uiaReader {
	return &uiaReader{slot: make(nativeSlot, 1), processStart: processStart}
}

// Publish the text and any known restrictions before a potentially slow
// bounds query. The worker retains ownership of the native range.
type publishUIAText func(Selection, string)

type uiaAnswer struct {
	sel Selection
	err error
}

// An ancestor with multiple ranges cannot supply a unique paste target.
// Only a recheck of an existing target must reject the whole operation.
func checkUIARangeCount(count int32, requireSingle, capturing bool) (Selection, error) {
	if count == 0 {
		return Selection{}, errUIAEmpty
	}
	if requireSingle && count != 1 {
		if capturing {
			return Selection{EditBlocked: true}, ErrNoSelection
		}
		return Selection{}, ErrSourceChanged
	}
	return Selection{}, nil
}

// Only the worker releases the slot, even if its caller has timed out.
// Release before publishing the range so replacement can immediately recheck it.
func (u *uiaReader) run(read func() (Selection, error)) uiaAnswer {
	defer u.slot.release()
	sel, err := read()
	return uiaAnswer{sel, err}
}

func (s *Selection) publishUIARange(capture chan<- Selection) {
	s.uiaOrigin = make(chan uiaLocation, 1)
	capture <- *s
}

func (u *uiaReader) grab(ctx context.Context, pid uint32, policy selectionPolicy, capture <-chan Selection, read func(publishUIAText) (Selection, error)) (sel Selection, err error) {
	started, outcome, hit := time.Now(), "canceled", "none"
	callID := u.callID.Add(1)
	defer func() {
		elapsed := time.Since(started).Round(time.Millisecond)
		switch {
		case outcome == "selected":
			logSelection(ctx, "uia hit=%s elapsed=%s", hit, elapsed)
		case outcome == "selected_without_bounds" || outcome == "timeout":
			logSelection(ctx, "uia call=%d outcome=%s hit=%s elapsed=%s", callID, outcome, hit, elapsed)
		case outcome == "error":
			logSelection(ctx, "uia err=%v elapsed=%s", err, elapsed)
		default:
			logSelection(ctx, "uia outcome=%s elapsed=%s", outcome, elapsed)
		}
	}()
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	if !u.breakers.allow(pid, u.processStart) {
		outcome = "breaker_open"
		return Selection{}, errUIASkipped
	}
	// Keep the entire gesture probe within budget, including queueing. A
	// caller deadline would discard GetText when only the bounds are slow.
	wait := nativeReadWait
	if !policy.explicit {
		wait = min(wait, passiveUIATimeout)
	}
	if err := u.slot.acquire(ctx, wait); err != nil {
		if err == errNativeBusy {
			outcome = "slot_busy"
			return Selection{}, errUIASkipped
		}
		return Selection{}, err
	}
	timeout := uiaTimeout
	if !policy.explicit {
		timeout = passiveUIATimeout - time.Since(started)
		if timeout <= 0 {
			u.slot.release()
			outcome = "slot_busy"
			return Selection{}, errUIASkipped
		}
	}
	ch := make(chan uiaAnswer, 1)
	type nativeText struct {
		text, hit   string
		editBlocked bool
	}
	var selected atomic.Pointer[nativeText]
	go func() {
		started := time.Now()
		a := u.run(func() (Selection, error) {
			return read(func(sel Selection, hit string) {
				selected.Store(&nativeText{sel.Text, hit, sel.EditBlocked})
			})
		})
		if a.sel.uiaOrigin != nil {
			a.sel.uiaOrigin <- a.sel.uiaLocation
		}
		// Keep a separate worker line only for calls that outlast the UIA budget.
		if elapsed := time.Since(started); elapsed >= timeout {
			logSelection(ctx, "event=native_worker backend=uia call=%d outcome=returned elapsed=%s err=%v", callID, elapsed.Round(time.Millisecond), a.err)
		}
		ch <- a
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case sel = <-capture:
	case a := <-ch:
		sel, err = a.sel, a.err
	case <-timer.C:
		if err := ctx.Err(); err != nil {
			return Selection{}, err
		}
		// Bounds and COM cleanup can stall after GetText already succeeded.
		// Keep the text while the worker retains its slot until it returns.
		if text := selected.Load(); text != nil {
			u.breakers.noteAnswer(pid)
			outcome = "selected_without_bounds"
			hit = text.hit
			return Selection{Text: text.text, Via: "uia", EditBlocked: text.editBlocked}, nil
		}
		// Exceeding the shorter gesture budget must not disable explicit
		// shortcuts for providers that normally answer within 800 ms.
		if policy.explicit && u.breakers.noteTimeout(pid, u.processStart(pid)) {
			log.Printf("selection: uia breaker=open pid=%d cooldown=%s", pid, uiaBreakerCooldown)
		}
		outcome = "timeout"
		return Selection{}, errUIATimeout
	case <-ctx.Done():
		return Selection{}, ctx.Err()
	}
	u.breakers.noteAnswer(pid)
	switch {
	case errors.Is(err, errUIAPatternMissing):
		outcome = "pattern_missing"
	case errors.Is(err, errUIAEmpty):
		outcome = "empty"
	case errors.Is(err, ErrProtectedSelection):
		outcome = "protected"
	case errors.Is(err, errUIAMiss):
		outcome = "miss"
	case err != nil:
		outcome = "error"
	case sel.Text == "":
		outcome = "no_text"
	default:
		outcome = "selected"
		if result := selected.Load(); result != nil {
			hit = result.hit
		}
	}
	return sel, err
}

// Supplemental probes share the UIA slot and never queue. A timed-out COM
// call retains the slot until the worker has released all native objects.
func (u *uiaReader) tryRead(ctx context.Context, read func() (Selection, error)) (Selection, error) {
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	if !u.slot.tryAcquire() {
		return Selection{}, errUIASkipped
	}
	result := make(chan uiaAnswer, 1)
	go func() {
		result <- u.run(func() (Selection, error) {
			if err := ctx.Err(); err != nil {
				return Selection{}, err
			}
			return read()
		})
	}()
	select {
	case a := <-result:
		if err := ctx.Err(); err != nil {
			return Selection{}, err
		}
		return a.sel, a.err
	case <-ctx.Done():
		return Selection{}, ctx.Err()
	}
}
