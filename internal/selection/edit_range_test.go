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
