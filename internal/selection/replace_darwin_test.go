//go:build darwin

package selection

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
)

func TestMacReplacementFallsBackOnlyWhenAXRejectsWrite(t *testing.T) {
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
		axCode    int32
		readbacks []readback
		wantPaste bool
		wantErr   error
		wantAXErr string
		cancel    bool
	}{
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
				pastes := 0
				err := applyMacAXReplacement(ctx, func() int32 { return tc.axCode }, func(context.Context) (bool, error) {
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
				if pastes > 1 || (pastes == 1) != tc.wantPaste {
					t.Fatalf("pasted %d times, want paste = %t", pastes, tc.wantPaste)
				}
			})
		})
	}
}
