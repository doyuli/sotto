package selection

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

// A UIA range is tied to its editor and its UTF-16 offset in the document.
type uiaLocation struct {
	editor string
	offset uint32
	end    uint32 // Set when the selected text could not be read directly.
	text   [sha256.Size]byte
}

// Replacement owns a captured target until it is used or discarded.
// A timed-out write may already have reached the editor, so it is single-use.
type Replacement struct {
	mu      sync.Mutex
	focus   func(uintptr) error
	apply   func(context.Context, string) error
	release func()
}

func (r *Replacement) take() (func(context.Context, string) error, func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	apply, release := r.apply, r.release
	r.focus, r.apply, r.release = nil, nil, nil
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
	// Bound the editor write independently of translation time.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return apply(ctx, text)
}

// ReplacementErrorMessage prioritizes uncertain writes over retryable errors.
func ReplacementErrorMessage(err error) string {
	switch {
	case errors.Is(err, ErrReplacementUnconfirmed):
		return "未能确认替换结果，请检查原应用"
	case errors.Is(err, ErrPasteUnavailable):
		return "当前位置无法粘贴译文"
	case errors.Is(err, ErrClipboardUnsafe):
		return "无法安全备份剪贴板，已取消替换"
	case errors.Is(err, ErrClipboardVerification):
		return "无法核实剪贴板来源或内容，已取消替换"
	case errors.Is(err, ErrSourceChanged), errors.Is(err, ErrNoSelection):
		return "原选区已变化，请重新划词"
	}
	return "未能确认替换结果，请检查原应用"
}

// An enqueued paste may still read its payload after cancellation. Keep the
// temporary clipboard until the editor confirms it or the grace period ends.
func awaitPastedText(ctx context.Context, dispatchErr error, verified func(context.Context) bool) error {
	readback, cancel := context.WithTimeout(context.WithoutCancel(ctx), 600*time.Millisecond)
	defer cancel()
	if verified == nil {
		// A keyboard paste into an editor without accessible text has no readback.
		// Keep the payload available for the same grace period after dispatch.
		<-readback.Done()
		return dispatchErr
	}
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
type replacementMode uint8

const (
	manualReplacement replacementMode = iota + 1
	automaticReplacement
)

// WithReplacement asks the grab to capture a target owned by the caller.
func WithReplacement(ctx context.Context) context.Context {
	return context.WithValue(ctx, replacementKey{}, manualReplacement)
}

// WithAutomaticReplacement keeps native selections pinned to their reader.
// Only a clipboard grab may fall back to a fresh copy before editing.
func WithAutomaticReplacement(ctx context.Context) context.Context {
	return context.WithValue(ctx, replacementKey{}, automaticReplacement)
}

func automatic(ctx context.Context) bool {
	return ctx.Value(replacementKey{}) == automaticReplacement
}

func wantsReplacement(ctx context.Context) bool {
	return ctx.Value(replacementKey{}) != nil
}

func sameWindowsText(a, b string) bool {
	return strings.ReplaceAll(a, "\r\n", "\n") == strings.ReplaceAll(b, "\r\n", "\n")
}

func matchesWindowsRange(original, current Selection, text string) bool {
	return original.uiaLocation.editor != "" && original.uiaLocation.editor == current.uiaLocation.editor &&
		original.uiaLocation.offset == current.uiaLocation.offset && sameWindowsText(text, current.Text)
}

// A provider may expose both endpoints and document text even when GetText
// on the selection itself returns empty. Keep only a digest of the range.
func windowsRangeTextDigest(text string) [sha256.Size]byte {
	return sha256.Sum256([]byte(strings.ReplaceAll(text, "\r\n", "\n")))
}

func clipboardMatchesWindowsRange(location uiaLocation, text string) bool {
	return location.editor != "" && location.end > location.offset &&
		strings.TrimSpace(text) != "" && location.text == windowsRangeTextDigest(text)
}

func verifiesWindowsPaste(original, current Selection, text string) bool {
	if current.Text != "" {
		return matchesWindowsRange(original, current, text)
	}
	return original.uiaLocation.editor == current.uiaLocation.editor &&
		original.uiaLocation.offset == current.uiaLocation.offset &&
		clipboardMatchesWindowsRange(current.uiaLocation, text)
}

func utf16Length(text string) int {
	n := 0
	for _, r := range text {
		n += utf16.RuneLen(r)
	}
	return n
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

// A fresh, stable copy can confirm the selected text even when the editor
// publishes no owner HWND. In that case preserve the verified copy itself:
// its publication cannot authorize rolling back to the pre-copy clipboard.
func windowsCopyBackup(original, copied string, owned bool, sequence uint32, snapshot func() (*clipboardSnapshot, uint32, error)) (*clipboardSnapshot, error) {
	if copied == "" {
		return nil, ErrClipboardVerification
	}
	if !sameWindowsText(original, copied) {
		return nil, ErrSourceChanged
	}
	if owned {
		return nil, nil
	}
	if sequence == 0 {
		return nil, ErrClipboardVerification
	}
	current, seq, err := snapshot()
	if err != nil {
		return nil, errors.Join(ErrClipboardVerification, err)
	}
	if seq != sequence {
		return nil, ErrClipboardVerification
	}
	return current, nil
}

// IA2 editors may expose no UIA text. Recheck the same native reader before
// an automatic paste instead of trusting a matching copy of the current line.
func verifyWindowsPasteSelection(ctx context.Context, original, current Selection, readMSAA func(context.Context) (Selection, error)) (bool, error) {
	needsCopy, err := confirmWindowsPasteSelection(original, current)
	if err != nil || !automatic(ctx) {
		return needsCopy, err
	}
	if original.uiaLocation.editor != "" && current.uiaLocation.editor == "" {
		return false, ErrSourceChanged
	}
	if original.Via == "msaa" {
		legacy, err := readMSAA(ctx)
		if err != nil {
			return false, err
		}
		if original.ia2Start != legacy.ia2Start || original.Text != legacy.Text {
			return false, ErrSourceChanged
		}
		return false, nil
	}
	if needsCopy && original.Via != "clipboard" {
		return false, ErrSourceChanged
	}
	return needsCopy, nil
}

// Compare each piece of evidence exposed by UIA. Missing text requires a
// fresh copy unless the provider supplies a digest of the selected range.
func confirmWindowsPasteSelection(original, current Selection) (needsCopy bool, err error) {
	if current.uiaReplacementBlocked {
		return false, ErrSourceChanged
	}
	before, now := original.uiaLocation, current.uiaLocation
	if before.end != 0 && !clipboardMatchesWindowsRange(before, original.Text) {
		return false, ErrSourceChanged
	}
	if before.editor != "" && now.editor != "" {
		if before.editor != now.editor || before.offset != now.offset ||
			before.end != 0 && now.end != 0 && before.end != now.end {
			return false, ErrSourceChanged
		}
	}
	if current.Text != "" {
		if !sameWindowsText(original.Text, current.Text) {
			return false, ErrSourceChanged
		}
		return false, nil
	}
	if now.editor != "" && now.end > now.offset {
		if !clipboardMatchesWindowsRange(now, original.Text) {
			return false, ErrSourceChanged
		}
		return false, nil
	}
	return true, nil
}
