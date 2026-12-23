package selection

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestReplacementKeepsTargetAliveDuringWrite(t *testing.T) {
	// Closing a card while a native editor is answering must neither release
	// the in-use reference nor give a second click another chance to write.
	started, finish, released := make(chan struct{}), make(chan struct{}), make(chan struct{})
	target := &Replacement{
		apply: func(_ context.Context, _ string, _ bool) error {
			close(started)
			<-finish
			return nil
		},
		release: func() { close(released) },
	}
	result := make(chan error, 1)
	go func() { result <- target.Apply(t.Context(), "你好", true) }()
	<-started
	target.Close()
	select {
	case <-released:
		t.Error("target released before the write returned")
	default:
	}
	if err := target.Apply(t.Context(), "再见", true); !errors.Is(err, ErrSourceChanged) {
		t.Errorf("second click returned %v", err)
	}
	close(finish)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	select {
	case <-released:
	default:
		t.Fatal("write did not release its target")
	}
}

func TestReplacementWriteDeadline(t *testing.T) {
	// Both entry points must bound a stalled write and respect an earlier cancellation.
	synctest.Test(t, func(t *testing.T) {
		for _, limit := range []time.Duration{time.Second, 5 * time.Second} {
			ctx, cancel := context.WithTimeout(t.Context(), limit)
			target := &Replacement{apply: func(ctx context.Context, _ string, _ bool) error {
				<-ctx.Done()
				return ctx.Err()
			}}
			start := time.Now()
			err := target.Apply(ctx, "你好", false)
			cancel()
			if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != min(limit, 2*time.Second) {
				t.Fatalf("parent timeout %s: write ended after %s with %v", limit, time.Since(start), err)
			}
		}
	})
}

func TestReplacementFeedbackWhenPasteIsUnavailable(t *testing.T) {
	// A disabled Paste command never dispatched a write to the editor.
	if got := ReplacementErrorMessage(ErrPasteUnavailable); got != "当前位置无法粘贴译文" {
		t.Fatalf("disabled paste reported %q", got)
	}
}

func TestReplacementFeedbackAvoidsRetryForUnconfirmedWrite(t *testing.T) {
	if got := ReplacementErrorMessage(ErrSourceChanged); got != "原选区已变化，请重新划词" {
		t.Fatalf("changed selection reported %q", got)
	}
	// Failed backup prevents dispatch, so the user need not check for a partial write.
	if got := ReplacementErrorMessage(ErrClipboardBackupRequired); got != "无法安全备份剪贴板，已取消操作" {
		t.Fatalf("failed clipboard backup reported %q", got)
	}
	// Clipboard ownership can change while the editor still selects the same word.
	clipboardErr := errors.Join(ErrClipboardVerification, ErrSourceChanged)
	if got := ReplacementErrorMessage(clipboardErr); got != "无法替换原文，请重新划词" {
		t.Fatalf("clipboard verification failure reported %q", got)
	}
	err := errors.Join(ErrReplacementUnconfirmed, clipboardErr)
	if got := ReplacementErrorMessage(err); got != "未能确认替换结果，请检查原应用" {
		t.Fatalf("unconfirmed write reported %q", got)
	}
}

func TestCanceledReplacementReleasesTargetWithoutWriting(t *testing.T) {
	released := false
	target := &Replacement{
		apply: func(_ context.Context, _ string, _ bool) error {
			t.Fatal("canceled replacement attempted a native write")
			return nil
		},
		release: func() { released = true },
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := target.Apply(ctx, "你好", false); !errors.Is(err, context.Canceled) || !released {
		t.Fatalf("canceled replacement: released=%t, error=%v", released, err)
	}
}

func TestDispatchedPasteKeepsClipboardUntilReadbackOrTimeout(t *testing.T) {
	// Canceling an entry must not restore the clipboard underneath a queued paste.
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		dispatched := errors.New("partial key batch")
		start := time.Now()
		err := awaitPastedText(ctx, dispatched, func(context.Context) bool {
			t.Fatal("read a canceled editor")
			return false
		})
		if !errors.Is(err, ErrReplacementUnconfirmed) || !errors.Is(err, dispatched) || time.Since(start) != 600*time.Millisecond {
			t.Fatalf("paste completed after %s with %v", time.Since(start), err)
		}
		reads := 0
		err = awaitPastedText(t.Context(), dispatched, func(context.Context) bool {
			reads++
			return reads == 2
		})
		if err != nil || reads != 2 {
			t.Fatalf("verified edit: reads=%d, error=%v", reads, err)
		}
	})
}

func TestDispatchedPasteWithoutReadbackKeepsTemporaryClipboard(t *testing.T) {
	// An editor without AX text can still consume a queued paste after the
	// translation entry is canceled. Missing readback alone is expected.
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		start := time.Now()
		if err := awaitPastedText(ctx, nil, nil); err != nil || time.Since(start) != 600*time.Millisecond {
			t.Fatalf("paste completed after %s with %v", time.Since(start), err)
		}
	})
}

func TestWindowsReplacementChecksSelectionLocationAndEditor(t *testing.T) {
	// Repeated text can exist in another location or another editor control.
	original := Selection{Text: "first\r\nline", Rect: Rect{X: 42, Y: 18, W: 64, H: 14}, HasRect: true, uiaLocation: uiaLocation{editor: "editor", offset: 12}}
	current := Selection{Text: "first\nline", Rect: original.Rect, HasRect: true, uiaLocation: original.uiaLocation}
	if !matchesWindowsRange(original, current, original.Text) {
		t.Fatal("the original selection failed validation")
	}
	current.Rect.Y++
	if !matchesWindowsRange(original, current, original.Text) {
		t.Fatal("scrolling the original range out of its screen position revoked it")
	}
	current.Rect = original.Rect
	current.uiaLocation.offset++
	if matchesWindowsRange(original, current, original.Text) {
		t.Fatal("identical text scrolled to the same screen position passed validation")
	}
	current.uiaLocation = original.uiaLocation
	current.Rect.W += 5
	current.Text = "译文"
	current.uiaLocation.editor = "other editor"
	if matchesWindowsRange(original, current, "译文") {
		t.Fatal("a different editor confirmed the paste")
	}
	current.uiaLocation = original.uiaLocation
	if !matchesWindowsRange(original, current, "译文") {
		t.Fatal("the new text at the original location failed verification")
	}
}

func TestWindowsPasteKeepsOwnedSequenceForRollback(t *testing.T) {
	// Notepad can publish more formats after CloseClipboard. A failed write
	// also needs rollback, even if the entry is canceled during publication.
	partial := errors.New("failed to publish text")
	for _, tc := range []struct {
		name     string
		writeErr error
		takeover bool
		want     uint32
	}{
		{"published", nil, false, 440},
		{"partial write", partial, false, 440},
		{"new owner", nil, true, 429},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				start := time.Now()
				seq, err := settleWindowsPaste(ctx, 428, 429, tc.writeErr, func() (uint32, error) {
					if time.Since(start) < 30*time.Millisecond {
						return 432, nil
					}
					if tc.takeover {
						return 441, ErrSourceChanged
					}
					return 440, nil
				})
				wantErr := tc.writeErr
				if tc.takeover {
					wantErr = ErrSourceChanged
				}
				if seq != tc.want || !errors.Is(err, wantErr) {
					t.Fatalf("rollback sequence=%d err=%v, want %d and %v", seq, err, tc.want, wantErr)
				}
			})
		})
	}
}

func TestWindowsReplacementWithOwnerlessCopy(t *testing.T) {
	// Sublime can publish the selected text without a clipboard owner HWND.
	// Only the exact verified publication may be saved for a later restore.
	saved := &clipboardSnapshot{}
	unreadable := errors.New("unsupported format")
	for _, tc := range []struct {
		name         string
		text         string
		owned        bool
		copySequence uint32
		saveSequence uint32
		saveErr      error
		wantSnapshot bool
		wantErr      error
	}{
		{name: "matching ownerless copy", text: "hello\r\nworld", copySequence: 8, saveSequence: 8, wantSnapshot: true},
		{name: "editor owns copy", text: "hello\nworld", owned: true, copySequence: 8},
		{name: "different text", text: "different", copySequence: 8, wantErr: ErrSourceChanged},
		{name: "unreadable text", copySequence: 8, wantErr: ErrClipboardVerification},
		{name: "sequence unavailable", text: "hello\nworld", wantErr: ErrClipboardVerification},
		{name: "newer publication", text: "hello\nworld", copySequence: 8, saveSequence: 9, wantSnapshot: true, wantErr: ErrClipboardVerification},
		{name: "unreadable formats", text: "hello\nworld", copySequence: 8, saveSequence: 8, saveErr: unreadable, wantSnapshot: true, wantErr: unreadable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			got, err := windowsCopyBackup("hello\nworld", tc.text, tc.owned, tc.copySequence, func() (*clipboardSnapshot, uint32, error) {
				called = true
				return saved, tc.saveSequence, tc.saveErr
			})
			if called != tc.wantSnapshot || !errors.Is(err, tc.wantErr) {
				t.Fatalf("snapshot called=%t, err=%v", called, err)
			}
			if !tc.owned {
				for _, protect := range []bool{false, true} {
					decision := checkClipboardBackup(t.Context(), protect, "paste", err)
					if errors.Is(err, unreadable) {
						if protect != errors.Is(decision, ErrClipboardBackupRequired) || (!protect && decision != nil) {
							t.Fatal(decision)
						}
					} else if !errors.Is(decision, tc.wantErr) {
						t.Fatalf("protection=%t changed verification result to %v", protect, decision)
					}
				}
			}
			if tc.wantSnapshot && tc.wantErr == nil {
				if got != saved {
					t.Fatal("ownerless paste lost the verified clipboard contents")
				}
			} else if got != nil {
				t.Fatal("unexpected backup")
			}
		})
	}
}

func TestWindowsPasteCanConfirmWithoutUIARange(t *testing.T) {
	// A custom editor can accept paste even without a readable UIA range.
	original := Selection{Text: "original\r\ntext", uiaLocation: uiaLocation{editor: "edit", offset: 12}}
	for _, tc := range []struct {
		name      string
		current   Selection
		needsCopy bool
		wantErr   error
	}{
		{name: "no UIA evidence", needsCopy: true},
		{name: "matching text only", current: Selection{Text: "original\ntext"}},
		{name: "changed text", current: Selection{Text: "edited"}, wantErr: ErrSourceChanged},
		{name: "alternate provider", current: Selection{Text: original.Text, uiaLocation: uiaLocation{editor: "document", offset: 12}}, wantErr: ErrSourceChanged},
		{name: "read-only", current: Selection{uiaReplacementBlocked: true}, wantErr: ErrSourceChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			needsCopy, err := confirmWindowsPasteSelection(original, tc.current)
			if needsCopy != tc.needsCopy || !errors.Is(err, tc.wantErr) {
				t.Fatalf("needs copy = %t, error = %v, want %t, %v", needsCopy, err, tc.needsCopy, tc.wantErr)
			}
		})
	}
}

func TestWindowsClipboardReplacementRequiresOriginalRangeAndText(t *testing.T) {
	// An empty UIA text response used to discard the target, while using its
	// start alone would also accept a collapsed or shortened selection.
	original := Selection{Text: "a🙂\r\nb", uiaLocation: uiaLocation{
		editor: "focused edit", offset: 10, end: 15, text: windowsRangeTextDigest("a🙂\nb"),
	}}
	if !clipboardMatchesWindowsRange(original.uiaLocation, original.Text) ||
		clipboardMatchesWindowsRange(original.uiaLocation, "z🙂\r\nb") {
		t.Fatal("clipboard text did not have to match the range's document text")
	}

	// The first simulated copy can race a change after UIA captured its range.
	mismatched := original
	mismatched.uiaLocation.text = windowsRangeTextDigest("different")
	if _, err := confirmWindowsPasteSelection(mismatched, original); !errors.Is(err, ErrSourceChanged) {
		t.Fatal("current text hid a disagreement between the original range and original copy")
	}

	current := Selection{uiaLocation: original.uiaLocation}
	if needsCopy, err := confirmWindowsPasteSelection(original, current); needsCopy || err != nil {
		t.Fatal("the same range lost eligibility when GetText returned empty")
	}
	for _, change := range []func(*Selection){
		func(s *Selection) { s.uiaLocation.end = s.uiaLocation.offset },
		func(s *Selection) { s.uiaLocation.end-- },
		func(s *Selection) { s.uiaLocation.offset++ },
		func(s *Selection) { s.uiaLocation.editor = "another edit" },
		func(s *Selection) { s.uiaLocation.text = windowsRangeTextDigest("z🙂\nb") },
		func(s *Selection) { s.Text = "z🙂\nb" },
	} {
		different := current
		change(&different)
		if _, err := confirmWindowsPasteSelection(original, different); !errors.Is(err, ErrSourceChanged) {
			t.Fatalf("accepted a different selection: %+v", different)
		}
	}
	atStart := uiaLocation{editor: original.uiaLocation.editor, offset: original.uiaLocation.offset}
	if !verifiesWindowsPaste(original, Selection{Text: "译文", uiaLocation: atStart}, "译文") {
		t.Fatal("the new text at the original start should verify a paste")
	}
	if verifiesWindowsPaste(original, Selection{uiaLocation: atStart}, "译文") {
		t.Fatal("a caret cannot verify a paste")
	}
	atStart.end = atStart.offset + 2
	atStart.text = windowsRangeTextDigest("译文")
	if !verifiesWindowsPaste(original, Selection{uiaLocation: atStart}, "译文") ||
		verifiesWindowsPaste(original, Selection{uiaLocation: atStart}, "別の") {
		t.Fatal("paste verification accepted a textless range without matching its document text")
	}
}

func TestAutomaticReplacementCopyFallback(t *testing.T) {
	// Some editors copy the current line even after the selection collapses.
	auto := WithAutomaticReplacement(t.Context())
	manual := WithReplacement(t.Context())
	if !wantsReplacement(auto) || explicitSelection.checkCopy(auto, surfaceUnknown, cursorUnknown, cursorUnknown) != nil {
		t.Fatal("missing native support should allow copy")
	}
	for _, surface := range []selectionSurface{surfaceCaret, surfaceObject} {
		if !errors.Is(explicitSelection.checkCopy(auto, surface, cursorUnknown, cursorUnknown), ErrNoSelection) {
			t.Fatalf("attempted to replace a non-text selection: %v", surface)
		}
	}
	copied := Selection{Text: "line", Via: "clipboard"}
	if copy, err := verifyWindowsPasteSelection(auto, copied, Selection{}, nil); !copy || err != nil {
		t.Fatalf("clipboard recheck = %t, %v", copy, err)
	}
	if _, err := verifyWindowsPasteSelection(auto, copied, Selection{Text: "other"}, nil); !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("changed selection = %v", err)
	}
	if err := explicitSelection.checkCopy(manual, surfaceUnknown, cursorUnknown, cursorUnknown); err != nil {
		t.Fatal(err)
	}
	original := Selection{Text: "line", Via: "uia"}
	if copy, err := verifyWindowsPasteSelection(manual, original, Selection{}, nil); !copy || err != nil {
		t.Fatalf("manual fallback = %t, %v", copy, err)
	}
	if copy, err := verifyWindowsPasteSelection(auto, original, Selection{}, nil); copy || !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("missing UIA selection = %t, %v", copy, err)
	}
	if copy, err := verifyWindowsPasteSelection(auto, original, original, nil); copy || err != nil {
		t.Fatalf("matching UIA selection = %t, %v", copy, err)
	}
	original.uiaLocation.editor = "editor"
	if _, err := verifyWindowsPasteSelection(auto, original, Selection{Text: original.Text}, nil); !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("lost editor identity = %v", err)
	}
}

func TestAutomaticReplacementRechecksIA2(t *testing.T) {
	// IA2 can supply a real selection when UIA exposes no text.
	original := Selection{Via: "msaa", Text: "line"}
	for _, tc := range []struct {
		text    string
		start   int32
		wantErr error
	}{
		{"line", 0, nil},
		{"", 0, ErrSourceChanged},
		{"changed", 0, ErrSourceChanged},
		{"line", 5, ErrSourceChanged},
	} {
		copy, err := verifyWindowsPasteSelection(WithAutomaticReplacement(t.Context()), original, Selection{}, func(context.Context) (Selection, error) {
			return Selection{Via: "msaa", Text: tc.text, ia2Start: tc.start}, nil
		})
		if copy || !errors.Is(err, tc.wantErr) {
			t.Errorf("IA2 text %q at %d: copy=%t, err=%v", tc.text, tc.start, copy, err)
		}
	}
}

func TestToolbarPasteRejectsChangedSelection(t *testing.T) {
	// A clipboard shortcut must not write to a different range or reuse an old target.
	released := 0
	sel := Selection{Replacement: &Replacement{validatePaste: func(ctx context.Context) error {
		if !automatic(ctx) {
			t.Fatal("missing strict selection check")
		}
		return ErrSourceChanged
	}, release: func() { released++ }}}
	check := func(ctx context.Context) error { return ctx.Err() }
	for range 2 {
		if err := sel.runClipboardShortcut(t.Context(), true, check, nil, func() (bool, error) { t.Fatal("dispatched stale paste"); return false, nil }); !errors.Is(err, ErrSourceChanged) {
			t.Fatal(err)
		}
	}
	if released != 1 {
		t.Fatal(released)
	}
}

func TestAutomaticReplacementFeedback(t *testing.T) {
	// Successful edits can lose their selection before readback. Never show
	// a retry prompt for that write, even if a joined error mentions focus.
	for _, err := range []error{ErrReplacementUnconfirmed, errors.Join(ErrReplacementUnconfirmed, ErrSourceChanged), errors.New("editor did not answer")} {
		if got := AutomaticReplacementMessage(err); got != "" {
			t.Errorf("unexpected overlay for %v: %q", err, got)
		}
	}
	for _, err := range []error{ErrSourceChanged, ErrPasteUnavailable, ErrClipboardBackupRequired, ErrClipboardVerification} {
		if got := AutomaticReplacementMessage(err); got == "" || got != ReplacementErrorMessage(err) {
			t.Errorf("lost actionable feedback for %v: %q", err, got)
		}
	}
}

func TestReplacementClipboardProtection(t *testing.T) {
	// A replacement may start long after selection capture. Use the preference
	// supplied at dispatch, including when the backup cannot be prepared.
	for _, protect := range []bool{false, true} {
		pasted := false
		target := &Replacement{apply: func(ctx context.Context, _ string, enabled bool) error {
			if err := checkClipboardBackup(ctx, enabled, "paste", errors.New("unsupported format")); err != nil {
				return err
			}
			pasted = true
			return nil
		}}
		err := target.Apply(t.Context(), "译文", protect)
		if pasted == protect || errors.Is(err, ErrClipboardBackupRequired) != protect || (!protect && err != nil) {
			t.Fatalf("protect=%t pasted=%t err=%v", protect, pasted, err)
		}
	}
}

func TestReplacementRejectedBeforeWrite(t *testing.T) {
	// A known rejection used to be silenced with ambiguous post-write failures.
	for _, err := range []error{errReplacementUnavailable, ErrProtectedSelection} {
		if got := AutomaticReplacementMessage(err); got != "当前位置无法替换选中文字" {
			t.Fatalf("%v: %q", err, got)
		}
	}
	if got := AutomaticReplacementMessage(errors.Join(ErrReplacementUnconfirmed, errReplacementUnavailable)); got != "" {
		t.Fatal(got)
	}
}

func TestToolbarPasteIA2Fallback(t *testing.T) {
	// IA2-only editors return a missing UIA pattern on both capture and paste.
	ctx := WithAutomaticReplacement(t.Context())
	original := Selection{Via: "msaa", Text: "word", ia2Start: 4}
	current := original
	read := func(context.Context) (Selection, error) { return current, nil }
	if err := validateWindowsShortcut(ctx, original, Selection{}, errUIAPatternMissing, read); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		ErrSourceChanged, ErrProtectedSelection, ErrNoSelection, errUIATimeout, errUIAMiss,
		errors.Join(errUIAPatternMissing, ErrProtectedSelection),
	} {
		if got := validateWindowsShortcut(ctx, original, Selection{}, err, read); !errors.Is(got, err) {
			t.Fatalf("overrode %v with %v", err, got)
		}
	}
	current.ia2Start++
	if err := validateWindowsShortcut(ctx, original, Selection{}, errUIAPatternMissing, read); !errors.Is(err, ErrSourceChanged) {
		t.Fatal("accepted a moved IA2 selection")
	}
}

func TestToolbarPasteClipboardEditor(t *testing.T) {
	// Sublime may expose neither a native range nor a clipboard owner.
	ctx := WithAutomaticReplacement(t.Context())
	original := Selection{Text: "word", Via: "clipboard"}
	for _, readErr := range []error{nil, errUIAPatternMissing, errUIAEmpty} {
		if err := validateWindowsShortcut(ctx, original, Selection{}, readErr, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, readErr := range []error{errUIAMiss, errUIATimeout, ErrProtectedSelection, ErrSourceChanged} {
		if err := validateWindowsShortcut(ctx, original, Selection{}, readErr, nil); !errors.Is(err, readErr) {
			t.Fatalf("ignored %v", readErr)
		}
	}
	for _, current := range []Selection{{Text: "different"}, {uiaReplacementBlocked: true}} {
		if err := validateWindowsShortcut(ctx, original, current, nil, nil); !errors.Is(err, ErrSourceChanged) {
			t.Fatal("accepted conflicting selection evidence")
		}
	}
	// UIA can publish the existence of a range before its location arrives.
	original.uiaOrigin = make(chan uiaLocation, 1)
	if err := validateWindowsShortcut(ctx, original, Selection{}, nil, nil); !errors.Is(err, ErrSourceChanged) {
		t.Fatal("treated a pending native range as a clipboard-only selection")
	}
	original.uiaOrigin = nil
	original.uiaLocation.editor = "editor"
	if err := validateWindowsShortcut(ctx, original, Selection{}, nil, nil); !errors.Is(err, ErrSourceChanged) {
		t.Fatal("lost the original native range")
	}
}

func TestToolbarClipboardDispatch(t *testing.T) {
	// Focus can change while a native provider is verifying the range.
	for _, tc := range []struct {
		name                               string
		paste, changed, readOnly, canceled bool
		restore                            ClipboardRestoreState
		wantErr                            error
	}{
		{name: "copy", readOnly: true},
		{name: "paste", paste: true},
		{name: "focus changed", paste: true, changed: true, wantErr: ErrSourceChanged},
		{name: "ownerless copy", paste: true, restore: ClipboardRestoreSkipped},
		{name: "unsafe paste", paste: true, restore: ClipboardRestoreFailed, wantErr: ErrPasteUnavailable},
		{name: "read-only", paste: true, readOnly: true, wantErr: ErrPasteUnavailable},
		{name: "canceled", paste: true, canceled: true, wantErr: context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				changed := false
				sent, released := 0, 0
				sel := Selection{ClipboardRestore: tc.restore, Replacement: &Replacement{
					readOnly: tc.readOnly,
					validatePaste: func(context.Context) error {
						changed = tc.changed
						if tc.canceled {
							cancel()
						}
						return nil
					},
					release: func() { released++ },
				}}
				err := sel.runClipboardShortcut(ctx, tc.paste, func(ctx context.Context) error {
					if changed {
						return ErrSourceChanged
					}
					return ctx.Err()
				}, func() uint32 { return uint32(sent) }, func() (bool, error) { sent++; return true, nil })
				sel.Replacement.Close()
				if released != 1 || !errors.Is(err, tc.wantErr) || (tc.wantErr == nil && sent != 1) || (tc.wantErr != nil && sent != 0) {
					t.Fatalf("sent %d, released %d, err %v", sent, released, err)
				}
			})
		})
	}
}

// A queued key used to release the clipboard before the editor handled it.
// Model the next replacement taking a snapshot and staging its own payload.
func TestToolbarClipboardDelayedConsumption(t *testing.T) {
	for _, tc := range []struct {
		name         string
		paste        bool
		wantSnapshot uint32
	}{
		{"paste", true, 1},
		{"copy in two batches", false, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Both contenders must block on a channel owned by this virtual clock.
				old := clipboardMu
				t.Cleanup(func() { clipboardMu = old })
				clipboardMu = make(chan struct{}, 1)
				clipboardMu <- struct{}{}
				var board atomic.Uint32
				board.Store(1)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				sel := Selection{Replacement: &Replacement{validatePaste: func(context.Context) error { return nil }}}
				defer sel.Replacement.Close()
				snapshot := make(chan uint32, 1)
				consumed := make(chan uint32, 1)
				send := func() (bool, error) {
					go func() {
						<-clipboardMu
						snapshot <- board.Swap(4)
						clipboardMu <- struct{}{}
					}()
					if tc.paste {
						time.AfterFunc(100*time.Millisecond, func() { consumed <- board.Load() })
					} else {
						time.AfterFunc(50*time.Millisecond, func() { board.Store(2) })
						time.AfterFunc(75*time.Millisecond, func() { board.Store(3) })
					}
					cancel() // Queued input outlives the requesting task.
					return true, nil
				}
				if err := sel.runClipboardShortcut(ctx, tc.paste, func(ctx context.Context) error { return ctx.Err() }, board.Load, send); err != nil {
					t.Fatal(err)
				}
				if got := <-snapshot; got != tc.wantSnapshot {
					t.Fatalf("next transaction backed up %d, want %d", got, tc.wantSnapshot)
				}
				if tc.paste {
					if got := <-consumed; got != 1 {
						t.Fatalf("pasted staged payload %d", got)
					}
				}
			})
		})
	}
}

func TestToolbarClipboardWaitBounds(t *testing.T) {
	// A rejected dispatch needs no grace period. An ignored Copy must eventually
	// let subsequent transactions proceed even if the clipboard never changes.
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		shortcut := func(sent bool, err error) error {
			return (Selection{}).runClipboardShortcut(t.Context(), false,
				func(context.Context) error { return nil },
				func() uint32 { return 1 },
				func() (bool, error) { return sent, err },
			)
		}
		if err := shortcut(false, ErrSourceChanged); err != ErrSourceChanged || time.Since(start) != 0 {
			t.Fatal("waited for rejected input", err)
		}
		if err := shortcut(true, nil); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Second {
			t.Fatal("unbounded copy wait", err)
		}
		partial := errors.New("partial input batch")
		start = time.Now()
		if err := shortcut(true, partial); !errors.Is(err, partial) || time.Since(start) != time.Second {
			t.Fatal("lost the dispatch error or released a partially queued copy early", err)
		}
	})
}
