package selection

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// A UIA range is tied to its editor and its UTF-16 offset in the document.
type uiaLocation struct {
	editor string
	offset uint32
}

// Replacement owns a verified native target until it is used or discarded.
// A timed-out write may already have reached the editor, so it is single-use.
type Replacement struct {
	mu      sync.Mutex
	resolve func(context.Context) (*Replacement, error)
	check   func(context.Context, uintptr) error
	focus   func(uintptr) error
	apply   func(context.Context, string) error
	release func()
}

func (r *Replacement) take() (func(context.Context, string) error, func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	apply, release := r.apply, r.release
	r.resolve, r.check, r.focus, r.apply, r.release = nil, nil, nil, nil, nil
	return apply, release
}

// RequestFocus lets a platform hand off activation before the requesting
// window hides. The worker still verifies the editor before writing.
func (r *Replacement) RequestFocus(window uintptr) error {
	if r.focus != nil {
		return r.focus(window)
	}
	return nil
}

// Resolve consumes the candidate on its worker. The caller owns the returned
// native target; a rejected or canceled candidate releases its references here.
func (r *Replacement) Resolve(ctx context.Context, bubble uintptr) (*Replacement, error) {
	if err := ctx.Err(); err != nil {
		r.Close()
		return nil, err
	}
	if r.resolve != nil {
		target, err := r.resolve(ctx)
		if err != nil {
			target.Close()
			return nil, err
		}
		if target == nil {
			return nil, ErrNoSelection
		}
		r = target
	}
	var err error
	if r.check != nil {
		err = r.check(ctx, bubble)
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

// DeferredReplacement recovers a native selection only when a completed card needs it.
func DeferredReplacement(resolve func(context.Context) (*Replacement, error)) *Replacement {
	return &Replacement{resolve: resolve}
}

func (r *Replacement) Close() {
	if r != nil {
		if _, release := r.take(); release != nil {
			release()
		}
	}
}

// Apply runs off the UI thread and owns the target until it returns.
func (r *Replacement) Apply(ctx context.Context, text string) error {
	apply, release := r.take()
	if release != nil {
		defer release()
	}
	if apply == nil {
		return ErrSourceChanged
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return apply(ctx, text)
}

// An enqueued paste may still read its payload after cancellation. Keep the
// temporary clipboard until the editor confirms it or the grace period ends.
func awaitPastedText(ctx context.Context, dispatchErr error, verified func(context.Context) bool) error {
	readback, cancel := context.WithTimeout(context.WithoutCancel(ctx), 600*time.Millisecond)
	defer cancel()
	poll := time.NewTicker(30 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-readback.Done():
			return errors.Join(ErrReplacementUnconfirmed, dispatchErr, readback.Err())
		case <-poll.C:
			if ctx.Err() == nil && verified(readback) {
				return nil
			}
		}
	}
}

type replacementKey struct{}

// WithReplacement requests a candidate tied to the selected range. The caller
// owns Selection.Replacement and resolves editability after translation.
func WithReplacement(ctx context.Context) context.Context {
	return context.WithValue(ctx, replacementKey{}, true)
}

func wantsReplacement(ctx context.Context) bool {
	want, _ := ctx.Value(replacementKey{}).(bool)
	return want
}

func sameWindowsText(a, b string) bool {
	return strings.ReplaceAll(a, "\r\n", "\n") == strings.ReplaceAll(b, "\r\n", "\n")
}

func matchesWindowsRange(original, current Selection, text string) bool {
	return original.uiaLocation.editor != "" && original.uiaLocation == current.uiaLocation &&
		sameWindowsText(text, current.Text)
}

// Even a partial write can have emptied the clipboard. Keep its last owned
// sequence for rollback if publication never settles under the same owner.
func settleWindowsPaste(ctx context.Context, before, written uint32, writeErr error, ownedSequence func() (uint32, error)) (uint32, error) {
	stable, err := waitForStableCopy(context.WithoutCancel(ctx), before, ownedSequence)
	if err != nil {
		return written, errors.Join(writeErr, err)
	}
	return stable, writeErr
}

// Focus and point hit-testing may expose the same selection through different
// providers. Matching visible bounds can offer the action, but cannot authorize
// a write. After focus returns, paste requires the original provider and offset.
func windowsReplacementPreview(original, current Selection) bool {
	return original.uiaLocation.editor != "" && current.uiaLocation.editor != "" &&
		original.uiaLocation.editor != current.uiaLocation.editor &&
		original.HasRect && current.HasRect && original.Rect == current.Rect &&
		sameWindowsText(original.Text, current.Text)
}
