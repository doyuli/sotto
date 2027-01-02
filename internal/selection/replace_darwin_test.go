//go:build darwin

package selection

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
)

func TestMacReplacementChecksAvailableSelectionEvidence(t *testing.T) {
	// Editors can leave AX text or range unavailable even when Copy works.
	// A confirmed caret or a different offset must still stop replacement.
	original := axTextRange{location: 10, length: 4}
	for _, tc := range []struct {
		name      string
		current   macAXSelection
		needsCopy bool
		wantErr   error
	}{
		{name: "same range and text", current: macAXSelection{text: "text", span: original, hasSpan: true}},
		{name: "lost range", current: macAXSelection{text: "text"}, wantErr: ErrSourceChanged},
		{name: "only range", current: macAXSelection{span: original, hasSpan: true}, needsCopy: true},
		{name: "no AX selection", wantErr: ErrSourceChanged},
		{name: "known caret", current: macAXSelection{span: axTextRange{location: 10}, hasSpan: true}, wantErr: ErrSourceChanged},
		{name: "same text elsewhere", current: macAXSelection{text: "text", span: axTextRange{location: 25, length: 4}, hasSpan: true}, wantErr: ErrSourceChanged},
		{name: "changed text", current: macAXSelection{text: "edit", span: original, hasSpan: true}, wantErr: ErrSourceChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			needsCopy, err := (macReplacementTarget{}).confirm(WithReplacement(t.Context()), tc.current, "text", original)
			if needsCopy != tc.needsCopy || !errors.Is(err, tc.wantErr) {
				t.Fatalf("needs copy = %t, error = %v, want %t, %v", needsCopy, err, tc.needsCopy, tc.wantErr)
			}
		})
	}
}

func TestMacReplacementNeverRepeatsAmbiguousWrite(t *testing.T) {
	// Some editors acknowledge AXSelectedText without updating the document.
	// A paste after a delayed or uncertain write can modify the text again.
	type readback struct {
		written bool
		err     error
	}
	original := readback{}
	replaced := readback{written: true}
	unavailable := readback{err: errors.New("cannot read selected range")}
	for _, tc := range []struct {
		name      string
		checkErr  error
		needsCopy bool
		axCode    int32
		readbacks []readback
		wantPaste bool
		wantErr   error
		wantAXErr string
		cancel    bool
	}{
		// The backing value may disappear after the initial check but before
		// the setter. Only a verifiable selection can proceed to guarded Paste.
		{name: "copy required before write", needsCopy: true, wantPaste: true},
		{name: "range moved before write", checkErr: ErrSourceChanged, wantErr: ErrSourceChanged},
		{name: "range unreadable before write", checkErr: errReplacementUnreadable, wantErr: errReplacementUnreadable},
		{name: "verified write", readbacks: []readback{replaced}},
		{name: "delayed write", readbacks: []readback{original, replaced}},
		{name: "acknowledged no-op", readbacks: []readback{original, original}, wantErr: ErrReplacementUnconfirmed},
		{name: "unsupported attribute", axCode: axAttributeUnsupported, wantPaste: true},
		{name: "unimplemented setter", axCode: axNotImplemented, wantPaste: true},
		{name: "messaging failure", axCode: -25204, wantAXErr: "AXError -25204"},
		{name: "selection changed", readbacks: []readback{original, {err: ErrSourceChanged}}, wantErr: ErrSourceChanged},
		{name: "unavailable readback", readbacks: []readback{unavailable}, wantErr: unavailable.err},
		{name: "canceled while settling", readbacks: []readback{original}, cancel: true, wantErr: context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				writes, pastes := 0, 0
				check := func() (bool, error) { return tc.needsCopy, tc.checkErr }
				err := applyMacAXReplacement(ctx, check, func() int32 {
					writes++
					return tc.axCode
				}, func(context.Context) (bool, error) {
					if len(tc.readbacks) == 0 {
						t.Fatal("unexpected AX readback")
					}
					result := tc.readbacks[0]
					tc.readbacks = tc.readbacks[1:]
					if tc.cancel {
						cancel()
					}
					return result.written, result.err
				}, func() error {
					pastes++
					return nil
				})
				if tc.wantAXErr != "" {
					if err == nil || !strings.Contains(err.Error(), tc.wantAXErr) {
						t.Fatalf("error = %v, want %q", err, tc.wantAXErr)
					}
				} else if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want %v", err, tc.wantErr)
				}
				if writes > 1 || (writes == 1) != (tc.checkErr == nil && !tc.needsCopy) {
					t.Fatalf("unexpected setter calls: %d", writes)
				}
				if pastes > 1 || (pastes == 1) != tc.wantPaste {
					t.Fatalf("pasted %d times, want paste = %t", pastes, tc.wantPaste)
				}
			})
		})
	}
}

func TestMacAutomaticReplacementRejectsLostSelection(t *testing.T) {
	// A matching line from Copy cannot prove that an AX selection still exists.
	span := axTextRange{location: 2, length: 4}
	target := macReplacementTarget{}
	if copy, err := target.confirm(WithAutomaticReplacement(t.Context()), macAXSelection{}, "line", axTextRange{}); copy || !errors.Is(err, ErrSourceChanged) {
		t.Fatal("lost native text fell back to copying a possible current line")
	}
	for _, current := range []macAXSelection{{}, {text: "line"}, {span: span, hasSpan: true}} {
		if copy, err := target.confirm(WithAutomaticReplacement(t.Context()), current, "line", span); copy || !errors.Is(err, ErrSourceChanged) {
			t.Errorf("lost AX evidence %+v: copy=%t, err=%v", current, copy, err)
		}
	}
}

func TestMacAutomaticClipboardReplacement(t *testing.T) {
	// Sublime and Writer can expose neither AX text nor a range. Require a
	// fresh matching copy when the original text came from the clipboard.
	ctx := WithAutomaticReplacement(t.Context())
	target := macReplacementTarget{copied: true}
	span := axTextRange{location: 2, length: 4}
	for _, current := range []macAXSelection{{}, {span: span, hasSpan: true}} {
		check := func() (bool, error) { return target.confirm(ctx, current, "line", current.span) }
		if copied, err := confirmMacPasteText("line", check, func() (string, error) { return "line", nil }); !copied || err != nil {
			t.Fatalf("matching copy: copied=%t err=%v", copied, err)
		}
		if _, err := confirmMacPasteText("line", check, func() (string, error) { return "other", nil }); !errors.Is(err, ErrSourceChanged) {
			t.Fatalf("changed copy: %v", err)
		}
	}
	for _, current := range []macAXSelection{{hasSpan: true}, {text: "changed"}} {
		if copy, err := target.confirm(ctx, current, "line", axTextRange{}); copy || !errors.Is(err, ErrSourceChanged) {
			t.Fatalf("conflicting AX evidence: copy=%t err=%v", copy, err)
		}
	}
	for _, current := range []macAXSelection{{}, {hasSpan: true}} {
		if copy, err := target.confirm(ctx, current, "line", span); copy || !errors.Is(err, ErrSourceChanged) {
			t.Fatalf("lost range: copy=%t err=%v", copy, err)
		}
	}
}

func TestMacWindowOnlyEditor(t *testing.T) {
	// A delayed translation used to accept a new control in the same window
	// even though the toolbar's Paste would have rejected it.
	ctx := WithAutomaticReplacement(t.Context())
	target := macReplacementTarget{window: 1, copied: true}
	if !target.hasWriteTarget() || (&macReplacementTarget{copied: true}).hasWriteTarget() || (&macReplacementTarget{window: 1}).hasWriteTarget() {
		t.Fatal("window-only replacement requires both a captured window and clipboard text")
	}
	if !target.matchesFocus(ctx, 0, axNoValue) || !target.matchesFocus(ctx, 0, axAttributeUnsupported) {
		t.Fatal("window-only editor lost its paste target")
	}
	if target.matchesFocus(ctx, 2, 0) || target.matchesFocus(ctx, 0, axCannotComplete) {
		t.Fatal("accepted a new focus or a timeout")
	}
	target.focus = 2
	if target.matchesFocus(ctx, 0, axNoValue) {
		t.Fatal("lost the original focus")
	}
}

func TestMacToolbarRequiresCapturedWindow(t *testing.T) {
	// A custom editor can reuse the same focused element across windows.
	ctx := WithAutomaticReplacement(t.Context())
	target := macReplacementTarget{toolbar: true, window: 1, focus: 2}
	if target.matchesWindow(ctx, 0, axNoValue) || target.matchesWindow(ctx, 0, axCannotComplete) {
		t.Fatal("toolbar accepted a missing window")
	}
	target.toolbar = false
	if !target.matchesWindow(ctx, 0, axNoValue) || target.matchesWindow(ctx, 0, axCannotComplete) {
		t.Fatal("shortcut lost its focused-element fallback or accepted a timeout")
	}
}
