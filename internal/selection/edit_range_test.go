package selection

import (
	"context"
	"errors"
	"testing"
	"unicode/utf16"
)

func TestReadEditRange(t *testing.T) {
	// UIA can miss a real Edit selection. EM_GETSEL counts UTF-16 units,
	// and a selection can change during the separate text read.
	for _, tc := range []struct {
		name       string
		start, end uint32
		change     bool
		want       string
		wantErr    error
	}{
		{"selected emoji and CJK", 1, 4, false, "🙂中", nil},
		{"caret", 1, 1, false, "", nil},
		{"reversed", 4, 1, false, "", nil},
		{"truncated field", 1, 7, false, "", nil},
		{"split pair at end", 0, 2, false, "", nil},
		{"split pair at start", 2, 4, false, "", nil},
		{"moved and truncated", 1, 7, true, "", ErrSourceChanged},
		{"moved selection", 1, 4, true, "", ErrSourceChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := tc.start
			sel, _, err := readEditRange(t.Context(), func() (uint32, uint32, bool) {
				return start, tc.end, true
			}, func() []uint16 {
				if tc.start >= tc.end {
					t.Fatal("read field contents without a selection")
				}
				if tc.change {
					start++
				}
				return utf16.Encode([]rune("a🙂中z"))
			})
			if sel.text != tc.want || !errors.Is(err, tc.wantErr) {
				t.Fatalf("selected %q, err=%v", sel.text, err)
			}
		})
	}
}

func TestEditRangeCanceledDuringLookup(t *testing.T) {
	// A canceled gesture must not proceed to read the entire field.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, _, err := readEditRange(ctx, func() (uint32, uint32, bool) {
		cancel()
		return 0, 3, true
	}, func() []uint16 {
		t.Fatal("read after cancellation")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want cancellation", err)
	}
}

func TestAccessibleTextRange(t *testing.T) {
	// IA2 uses special negative offsets for whole-document operations.
	// Only the same positive-length selection may produce translation input.
	for _, tc := range []struct {
		name          string
		start, end    int32
		text          string
		moved, cancel bool
		want          string
		err           error
	}{
		{"UTF16", 4, 7, "🙂中", false, false, "🙂中", nil},
		{"partial", 4, 7, "🙂", false, false, "", nil},
		{"caret", 2, 2, "", false, false, "", nil},
		{"special offset", -2, 3, "", false, false, "", nil},
		{"reversed", 8, 3, "", false, false, "", nil},
		{"changed", 4, 7, "abc", true, false, "", ErrSourceChanged},
		{"canceled", 4, 7, "abc", false, true, "", context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			start := tc.start
			got, err := readAccessibleRange(ctx, func() (int32, int32, bool) {
				return start, tc.end, true
			}, func(a, b int32) string {
				if a != tc.start || b != tc.end || a < 0 || a >= b {
					t.Fatalf("read invalid range [%d,%d)", a, b)
				}
				if tc.moved {
					start++
				}
				if tc.cancel {
					cancel()
				}
				return tc.text
			})
			if !errors.Is(err, tc.err) || got != tc.want {
				t.Fatalf("text=%q err=%v", got, err)
			}
		})
	}
}

func TestWindowsNativeSelectionFallback(t *testing.T) {
	// A stale or protected UIA read must never turn into another native
	// read or a simulated copy. Only a miss can try the next provider.
	for _, tc := range []struct {
		name     string
		uia      Selection
		uiaErr   error
		editText string
		wantVia  string
		wantErr  error
	}{
		{name: "stale focus", uiaErr: ErrSourceChanged, wantErr: ErrSourceChanged},
		{name: "password", uiaErr: ErrProtectedSelection, wantErr: ErrProtectedSelection},
		{name: "uia text", uia: Selection{Text: "selected", Via: "uia"}, wantVia: "uia"},
		{name: "edit before msaa", uiaErr: errUIAPatternMissing, editText: "selected", wantVia: "edit"},
		{name: "uia timeout", uiaErr: errUIATimeout},
		{name: "uia busy", uiaErr: errUIASkipped},
		{name: "captured range", uia: Selection{uiaOrigin: make(chan uiaLocation, 1)}},
		{name: "legacy editor", uia: Selection{EditBlocked: true}, uiaErr: ErrNoSelection, wantVia: "msaa"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edited, queried := false, false
			got, _, err := finishWindowsNative(t.Context(), tc.uia, tc.uiaErr, func(context.Context) (editSelection, error) {
				edited = true
				return editSelection{text: tc.editText}, nil
			}, func(context.Context) (Selection, error) {
				queried = true
				return Selection{Text: "selected", Via: "msaa"}, nil
			}, func(context.Context) (Selection, error) {
				t.Fatal("unexpected document read after a hit or a blocked native probe")
				return Selection{}, nil
			})
			if !errors.Is(err, tc.wantErr) || got.Via != tc.wantVia || queried != (tc.wantVia == "msaa") {
				t.Fatalf("via %q, msaa=%t err=%v", got.Via, queried, err)
			}
			if (tc.wantErr != nil || tc.wantVia == "uia") && edited {
				t.Fatal("unexpected Edit read")
			}
			if got.uiaOrigin != tc.uia.uiaOrigin || got.EditBlocked != tc.uia.EditBlocked {
				t.Fatal("lost UIA replacement restrictions")
			}
		})
	}
}

func TestWindowsNativeObjectVeto(t *testing.T) {
	// A custom editor may report a document in UIA but selected child
	// objects in MSAA. The more specific object result must veto deferred actions.
	sel, _, err := finishWindowsNative(t.Context(), Selection{surface: surfaceText}, errUIAEmpty, nil,
		func(context.Context) (Selection, error) { return Selection{surface: surfaceObject}, nil }, nil)
	if err != nil || normalSelection.canDefer(sel.surface, cursorText, cursorText) {
		t.Fatalf("legacy object allowed deferred actions: %+v, %v", sel, err)
	}
}

func TestAccessibleRangeCancellation(t *testing.T) {
	// A canceled provider call can report an unavailable range. That miss
	// cannot authorize a retry or a copy on behalf of the old gesture.
	for _, cancelAt := range []int{1, 2} {
		ctx, cancel := context.WithCancel(t.Context())
		calls := 0
		text, err := readAccessibleRange(ctx, func() (int32, int32, bool) {
			calls++
			if calls == cancelAt {
				cancel()
				return 0, 0, false
			}
			return 0, 3, true
		}, func(int32, int32) string {
			if ctx.Err() != nil {
				t.Fatal("read canceled selection")
			}
			return "abc"
		})
		cancel()
		if !errors.Is(err, context.Canceled) || text != "" {
			t.Fatalf("cancellation at %d: text=%q err=%v", cancelAt, text, err)
		}
	}
}

func TestMSAAInitialFocus(t *testing.T) {
	// VS Code can return a node from accFocus without the focused flag.
	// Treating that first sample as focus loss blocked deferred actions.
	for _, tc := range []struct {
		name     string
		flags    int32
		object   bool
		wantText string
		wantErr  error
	}{
		{name: "missing focus flag allows deferred actions"},
		{name: "object still blocks deferred actions", object: true, wantErr: ErrNoSelection},
		{name: "protected", flags: 0x20000000, wantErr: ErrProtectedSelection},
		{name: "focused", flags: 0x4, wantText: "selected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			readMSAA := func(ctx context.Context) (Selection, error) {
				return readAccessibleSelection(ctx, func() (bool, error) {
					return msaaFocusState(tc.flags)
				}, func() (string, error) {
					return "selected", nil
				}, func() bool { return tc.object })
			}
			sel, _, err := finishWindowsNative(t.Context(), Selection{}, errUIAPatternMissing, nil, readMSAA, nil)
			if err == nil && sel.Text == "" && !normalSelection.canDefer(sel.surface, cursorText, cursorText) {
				err = ErrNoSelection
			}
			if !errors.Is(err, tc.wantErr) || sel.Text != tc.wantText {
				t.Fatalf("text=%q err=%v, want %q, %v", sel.Text, err, tc.wantText, tc.wantErr)
			}
		})
	}
}

func TestAccessibleSelectionRechecksFocus(t *testing.T) {
	// A different editor in the same HWND could receive copy when IA2
	// returned no text, including after an MSAA object lookup.
	for _, tc := range []struct {
		name                     string
		text                     string
		moved, protected, object bool
		wantErr                  error
	}{
		{name: "stable miss"},
		{name: "stable text", text: "selected"},
		{name: "stable object", object: true},
		{name: "focus lost on miss", moved: true, wantErr: ErrSourceChanged},
		{name: "focus lost on hit", text: "old", moved: true, wantErr: ErrSourceChanged},
		{name: "focus lost on object", object: true, moved: true, wantErr: ErrSourceChanged},
		{name: "protected on miss", protected: true, wantErr: ErrProtectedSelection},
	} {
		t.Run(tc.name, func(t *testing.T) {
			done := false
			state := func() (bool, error) {
				if done && tc.protected {
					return false, ErrProtectedSelection
				}
				return !(done && tc.moved), nil
			}
			sel, err := readAccessibleSelection(t.Context(), state, func() (string, error) {
				done = tc.text != ""
				return tc.text, nil
			}, func() bool {
				done = true
				return tc.object
			})
			if !errors.Is(err, tc.wantErr) || err != nil && sel != (Selection{}) {
				t.Fatalf("got %+v, %v, want %v", sel, err, tc.wantErr)
			}
			if err == nil && (sel.Text != tc.text || (sel.surface == surfaceObject) != tc.object) {
				t.Fatalf("unexpected selection %+v", sel)
			}
		})
	}
}

func TestAutomaticEditCaretStopsCopy(t *testing.T) {
	// Copy at a caret may return the current line.
	_, _, err := readEditRange(WithAutomaticReplacement(t.Context()), func() (uint32, uint32, bool) { return 3, 3, true }, nil)
	if !errors.Is(err, ErrNoSelection) {
		t.Fatalf("caret: %v", err)
	}
}

func TestEditRejectsUnsupportedReplacement(t *testing.T) {
	// Known editor limits reject the write before dispatch, unlike failed readback.
	sel := editSelection{start: 1, end: 3}
	for _, err := range []error{checkEditLines("a\nb", false), sel.checkEditLength(4, 3, 4)} {
		if !errors.Is(err, errReplacementUnavailable) || AutomaticReplacementMessage(err) == "" {
			t.Fatalf("silent rejection: %v", err)
		}
	}
	if checkEditLines("a\nb", true) != nil || checkEditLines("a", false) != nil || sel.checkEditLength(4, 2, 4) != nil {
		t.Fatal("valid replacement rejected")
	}
}

func TestPassiveEditCaret(t *testing.T) {
	// An Edit caret used to offer replacement, then reject the same
	// offsets after a Copy that could have returned the current line.
	readEdit := func(ctx context.Context) (editSelection, error) {
		sel, _, err := readEditRange(ctx, func() (uint32, uint32, bool) { return 0, 0, true }, nil)
		return sel, err
	}
	for _, text := range []string{"", "native"} {
		sel, _, err := finishWindowsNative(WithReplacement(t.Context()), Selection{surface: surfaceText}, errUIAEmpty, readEdit,
			func(context.Context) (Selection, error) { return Selection{Text: text, Via: "msaa"}, nil }, nil)
		if err != nil || sel.Text != text || normalSelection.canDefer(sel.surface, cursorText, cursorText) {
			t.Fatalf("unexpected passive Edit result %+v, %v", sel, err)
		}
	}
}
