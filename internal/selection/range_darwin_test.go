package selection

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"sotto/internal/macnative"
)

func TestMacRangeFallback(t *testing.T) {
	// A missing AXSelectedText used to require copy even when the editor
	// exposed the selected range and its string. Stub only the provider.
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	if err := loadAXReplacement(); err != nil {
		t.Fatal(err)
	}
	attribute, parameter := axAttribute, axParameter
	t.Cleanup(func() { axAttribute, axParameter = attribute, parameter })
	for _, tc := range []struct {
		name         string
		length       int64
		text, direct string
		move, secure bool
		want         string
		wantErr      error
	}{
		{name: "direct text wins", length: 3, direct: "abc", want: "abc"},
		{name: "range", length: 3, text: "🙂字", want: "🙂字"},
		{name: "caret", want: "copy"},
		{name: "unsupported", length: 3, want: "copy"},
		{name: "partial", length: 3, text: "🙂", want: "copy"},
		{name: "moved", length: 3, text: "🙂字", move: true, wantErr: ErrSourceChanged},
		{name: "moved and partial", length: 3, text: "🙂", move: true, wantErr: ErrSourceChanged},
		{name: "moved and unreadable", length: 3, move: true, wantErr: ErrSourceChanged},
		{name: "secure", length: 3, secure: true, wantErr: ErrProtectedSelection},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := axTextRange{location: 5, length: tc.length}
			axAttribute = func(_ uintptr, key objc.ID, value *uintptr) int32 {
				switch macnative.GoString(key) {
				case "AXSelectedText":
					if tc.direct != "" {
						*value = cfRetainAX(uintptr(macnative.String(tc.direct)))
						return 0
					}
				case "AXSubrole":
					if tc.secure {
						*value = cfRetainAX(uintptr(macnative.String("AXSecureTextField")))
						return 0
					}
				case "AXSelectedTextRange":
					*value = axCreateValue(axRangeValueType, unsafe.Pointer(&r))
					return 0
				}
				return axAttributeUnsupported
			}
			axParameter = func(_ uintptr, key objc.ID, _ uintptr, value *uintptr) int32 {
				if macnative.GoString(key) == "AXStringForRange" {
					if tc.secure || tc.length == 0 || tc.direct != "" {
						t.Fatal("unnecessary AXStringForRange query")
					}
					if tc.move {
						r.location++
					}
					if tc.text != "" {
						*value = cfRetainAX(uintptr(macnative.String(tc.text)))
						return 0
					}
				}
				return axAttributeUnsupported
			}
			var selected axTextRange
			read := func(ctx context.Context) (Selection, error) {
				var sel Selection
				var err error
				macnative.Pool(func() {
					var outcome string
					sel, err = readAXElementSelection(ctx, 1, &outcome, &selected)
				})
				if err == errTrySelectionParent {
					err = ErrNoSelection
				}
				return sel, err
			}
			sel, err := readMacSelection(t.Context(), func(ctx context.Context) error { return ctx.Err() }, func() error { return nil }, read, func(context.Context) (Selection, error) {
				return Selection{Text: "copy"}, nil
			})
			if sel.Text != tc.want || !errors.Is(err, tc.wantErr) {
				t.Fatalf("selected %q, err=%v", sel.Text, err)
			}
			if sel.Via == "ax" && selected != r {
				t.Fatalf("replacement range = %+v, want %+v", selected, r)
			}
		})
	}
}

func TestMacAXAdmissionSkipsBusySlot(t *testing.T) {
	// A stalled AX request must let selection fall back to copy promptly.
	synctest.Test(t, func(t *testing.T) {
		admission := make(chan struct{}, 1)
		admission <- struct{}{}
		got := make(chan error, 1)
		go func() {
			got <- acquireAXAdmission(t.Context(), admission, axAdmissionWait)
		}()
		time.Sleep(axAdmissionWait)
		synctest.Wait()
		if err := <-got; !errors.Is(err, errAXAdmissionBusy) || !errors.Is(err, ErrNoSelection) {
			t.Fatalf("busy AX admission returned %v", err)
		}
	})
}

func TestMacAXAdmissionHonorsCancellation(t *testing.T) {
	admission := make(chan struct{}, 1)
	admission <- struct{}{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := acquireAXAdmission(ctx, admission, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled AX admission returned %v", err)
	}
}
