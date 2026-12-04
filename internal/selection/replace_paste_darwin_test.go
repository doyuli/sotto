//go:build darwin

package selection

import (
	"context"
	"errors"
	"testing"
)

func TestMacPasteRechecksTextWhenAXCannotReadIt(t *testing.T) {
	// A copy-based selection needs fresh evidence before a paste can edit it.
	const original = "  selected\ntext  "
	for _, tc := range []struct {
		name      string
		needsCopy bool
		axErr     error
		copied    string
		copyErr   error
		wantErr   error
	}{
		{name: "AX confirms selection"},
		{name: "focus changed", axErr: ErrSourceChanged, wantErr: ErrSourceChanged},
		{name: "exact copy", needsCopy: true, copied: original},
		{name: "copy changed spacing", needsCopy: true, copied: "selected\ntext", wantErr: ErrSourceChanged},
		{name: "copy timed out", needsCopy: true, copyErr: context.DeadlineExceeded, wantErr: ErrSourceChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copies := 0
			copied, err := confirmMacPasteText(original, func() (bool, error) {
				return tc.needsCopy, tc.axErr
			}, func() (string, error) {
				copies++
				return tc.copied, tc.copyErr
			})
			if copies > 1 || (copies == 1) != tc.needsCopy || copied != (tc.needsCopy && tc.wantErr == nil) || !errors.Is(err, tc.wantErr) {
				t.Fatalf("copies = %d, confirmed by copy = %t, error = %v", copies, copied, err)
			}
		})
	}
}

func TestMacPasteDoesNotSendShortcutAfterMenuDispatch(t *testing.T) {
	// An AXPress can run even if the target does not answer before timeout.
	// Sending Cmd+V in that case would apply the same replacement twice.
	const axCannotComplete = -25204
	for _, tc := range []struct {
		name       string
		press      func() (int32, error)
		wantKey    bool
		dispatched bool
		wantErr    bool
	}{
		{name: "menu confirmed", press: func() (int32, error) { return 0, nil }, dispatched: true},
		{name: "menu result unknown", press: func() (int32, error) { return axCannotComplete, nil }, dispatched: true, wantErr: true},
		{name: "menu unsupported", press: func() (int32, error) { return axActionUnsupported, nil }, wantKey: true, dispatched: true},
		{name: "menu disabled", press: func() (int32, error) { return 0, errMacPasteMenuDisabled }, wantErr: true},
		{name: "no menu", wantKey: true, dispatched: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keys := 0
			dispatched, err := dispatchMacPaste(tc.press, func() error {
				keys++
				return nil
			})
			if dispatched != tc.dispatched || (err != nil) != tc.wantErr || keys > 1 || (keys == 1) != tc.wantKey {
				t.Fatalf("dispatched=%t, key batches=%d, error=%v", dispatched, keys, err)
			}
		})
	}

	keyErr := errors.New("could not create key events")
	if dispatched, err := dispatchMacPaste(nil, func() error { return keyErr }); dispatched || !errors.Is(err, keyErr) {
		t.Fatalf("failed key creation reported dispatched=%t, error=%v", dispatched, err)
	}
}

func TestMacPasteMenuSymbolsLoad(t *testing.T) {
	if err := loadMacPasteMenu(); err != nil {
		t.Fatal(err)
	}
}

func TestMacReplacementMatchesExactUTF16Range(t *testing.T) {
	// AX offsets count UTF-16 units. A preceding emoji must not shift
	// verification to another occurrence or accept half a surrogate pair.
	const value = "🙂你好🙂你好"
	for _, tc := range []struct {
		name string
		span axTextRange
		text string
		want bool
	}{
		{name: "first occurrence", span: axTextRange{2, 2}, text: "你好", want: true},
		{name: "last occurrence", span: axTextRange{6, 2}, text: "你好", want: true},
		{name: "whole surrogate", span: axTextRange{4, 2}, text: "🙂", want: true},
		{name: "split start", span: axTextRange{1, 3}, text: "你好"},
		{name: "split end", span: axTextRange{2, 3}, text: "你好"},
		{name: "wrong range", span: axTextRange{3, 2}, text: "你好"},
		{name: "past end", span: axTextRange{6, 3}, text: "你好"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := macAXValueMatches(value, tc.span, tc.text); got != tc.want {
				t.Fatalf("matched %t, want %t", got, tc.want)
			}
		})
	}
}
