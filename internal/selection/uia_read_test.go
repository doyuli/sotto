package selection

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func testProcessStart(pid uint32) int64 { return int64(pid) }

func TestUIASlotReturnsAfterWorkerFinishes(t *testing.T) {
	// A timeout ends the caller's wait, but only the worker can release the slot.
	// Create the slot inside synctest so a blocked grab can advance virtual time.
	synctest.Test(t, func(t *testing.T) {
		reader := newUIAReader(testProcessStart)
		unblock, release := context.WithCancel(t.Context())
		defer release()
		_, err := reader.grab(t.Context(), 101, nil, func(func(string, string)) (Selection, error) {
			<-unblock.Done()
			return Selection{}, nil
		})
		if !errors.Is(err, errUIATimeout) {
			t.Fatalf("stalled provider returned %v", err)
		}
		read := func(func(string, string)) (Selection, error) {
			return Selection{Text: "available", Via: "uia"}, nil
		}
		start := time.Now()
		_, err = reader.grab(t.Context(), 202, nil, read)
		if !errors.Is(err, errUIASkipped) || time.Since(start) != nativeReadWait {
			t.Fatalf("busy slot returned %v after %v", err, time.Since(start))
		}
		release()
		synctest.Wait()
		got, err := reader.grab(t.Context(), 202, nil, read)
		if err != nil || got.Text != "available" {
			t.Fatalf("UIA slot was not restored: selection=%+v err=%v", got, err)
		}
	})
}

func TestUIABusySlotDoesNotOpenBreaker(t *testing.T) {
	// Queueing behind another worker must not count as a provider timeout.
	synctest.Test(t, func(t *testing.T) {
		reader := newUIAReader(testProcessStart)
		reader.slot.tryAcquire()
		read := func(func(string, string)) (Selection, error) {
			return Selection{Text: "ready"}, nil
		}
		for range uiaBreakerAfter {
			if _, err := reader.grab(t.Context(), 101, nil, read); !errors.Is(err, errUIASkipped) {
				t.Fatalf("busy slot returned %v", err)
			}
		}
		reader.slot.release()
		if got, err := reader.grab(t.Context(), 101, nil, read); err != nil || got.Text != "ready" {
			t.Fatalf("queueing opened the breaker: %+v, %v", got, err)
		}
	})
}

func TestUIAKeepsTextWhenBoundsStall(t *testing.T) {
	// A slow bounds query used to force a simulated copy after GetText succeeded.
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		sel, err := newUIAReader(testProcessStart).grab(t.Context(), 101, nil, func(selected func(string, string)) (Selection, error) {
			selected("selected text", "ancestor")
			<-release
			return Selection{Text: "selected text", Via: "uia", HasRect: true}, nil
		})
		if err != nil || sel.Text != "selected text" || sel.HasRect || sel.Via != "uia" {
			t.Fatalf("got %+v, %v while bounds were pending", sel, err)
		}
	})
}

func TestUIAGrabReturnsBeforeReadingReplacementLocation(t *testing.T) {
	// A provider can stall on identity after it has already supplied either
	// the selected text or the writable range needed to start a copy.
	for _, tc := range []struct {
		name string
		text string
	}{
		{"native text", "word"},
		{"clipboard fallback", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				capture := make(chan Selection, 1)
				finish := make(chan struct{})
				want := uiaLocation{editor: "edit", offset: 8, end: 12, text: windowsRangeTextDigest("word")}
				reader := newUIAReader(testProcessStart)
				result, err := reader.grab(ctx, 101, capture, func(selected func(string, string)) (Selection, error) {
					sel := Selection{Via: "uia", Text: tc.text, HasRect: tc.text != ""}
					if sel.HasRect {
						selected(sel.Text, "focus")
					}
					sel.publishUIARange(capture)
					<-finish
					sel.uiaLocation = want
					return sel, nil
				})
				cancel() // The floating button has finished its selection read.
				close(finish)
				if err != nil || result.Text != tc.text || result.HasRect != (tc.text != "") || result.uiaOrigin == nil {
					t.Fatalf("lost the selection while the range was pending: %+v, %v", result, err)
				}
				if got := <-result.uiaOrigin; got != want {
					t.Fatalf("lost the captured range: %+v", got)
				}
				if !reader.slot.tryAcquire() {
					t.Fatal("ready range blocked the replacement probe")
				}
				reader.slot.release()
			})
		})
	}
}

func TestUIACapturedTextDoesNotRequireDiagnosticCallback(t *testing.T) {
	// A captured result is valid even when the provider did not publish a
	// separate hit diagnostic. Logging must not turn that result into a panic.
	capture := make(chan Selection)
	got, err := newUIAReader(testProcessStart).grab(t.Context(), 101, capture, func(func(string, string)) (Selection, error) {
		capture <- Selection{Text: "captured", Via: "uia"}
		return Selection{}, nil
	})
	if err != nil || got.Text != "captured" {
		t.Fatalf("captured selection = %+v err=%v", got, err)
	}
}

func TestUIALogsMissingRangesSeparatelyFromEmptyText(t *testing.T) {
	// Empty ranges and ranges with no readable text had the same outcome.
	for _, tc := range []struct {
		outcome string
		err     error
	}{
		{"pattern_missing", errUIAPatternMissing},
		{"empty", errUIAEmpty},
		{"no_text", nil},
		{"protected", ErrProtectedSelection},
	} {
		t.Run(tc.outcome, func(t *testing.T) {
			var output bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&output)
			t.Cleanup(func() { log.SetOutput(previous) })
			synctest.Test(t, func(t *testing.T) {
				_, err := newUIAReader(testProcessStart).grab(WithEntry(t.Context(), 42), 101, nil, func(func(string, string)) (Selection, error) {
					return Selection{}, tc.err
				})
				if !errors.Is(err, tc.err) {
					t.Fatalf("error = %v, want %v", err, tc.err)
				}
			})
			if want := "entry=42 uia outcome=" + tc.outcome + " "; !strings.Contains(output.String(), want) {
				t.Fatalf("log %q is missing %q", output.String(), want)
			}
		})
	}
}

func TestSupplementalProbeSharesUIASlot(t *testing.T) {
	// A slow MSAA call must not race UIA, replacement, or another MSAA read.
	synctest.Test(t, func(t *testing.T) {
		reader := newUIAReader(testProcessStart)
		ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
		defer cancel()
		release := make(chan struct{})
		sel, err := reader.tryRead(ctx, func() (Selection, error) {
			<-release
			return Selection{Text: "late"}, nil
		})
		if !errors.Is(err, context.DeadlineExceeded) || sel.Text != "" {
			t.Errorf("timeout returned %+v, %v", sel, err)
		}
		_, err = reader.tryRead(t.Context(), func() (Selection, error) { return Selection{Text: "overlap"}, nil })
		if !errors.Is(err, errUIASkipped) {
			t.Errorf("overlapping probe: %v", err)
		}
		close(release)
		synctest.Wait()
		sel, err = reader.tryRead(t.Context(), func() (Selection, error) { return Selection{Text: "new"}, nil })
		if err != nil || sel.Text != "new" {
			t.Fatalf("fresh probe returned %+v, %v", sel, err)
		}
	})
}

func TestUIAMultipleAncestorRangesAllowTranslationOnly(t *testing.T) {
	// An empty focused child can lead to an ancestor with several ranges.
	// A shortcut used to abort before it could copy the selected text.
	sel, err := checkUIARangeCount(2, true, true)
	sel, _, err = finishWindowsNative(t.Context(), sel, err, nil, func(context.Context) (Selection, error) {
		return Selection{}, nil
	})
	if err != nil || sel.Text != "" || !sel.uiaReplacementBlocked {
		t.Fatalf("expected a copy fallback without replacement, got %+v, %v", sel, err)
	}
	if _, err := checkUIARangeCount(2, true, false); !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("multiple ranges allowed replacing an existing target: %v", err)
	}
	if _, err := checkUIARangeCount(2, false, true); err != nil {
		t.Fatalf("blocked direct text read: %v", err)
	}
}

func TestTouchUIARetry(t *testing.T) {
	// Retrying the whole button read could cross a screenshot guard or
	// query a new control after the first provider returned empty.
	for _, tc := range []struct {
		name      string
		policy    selectionPolicy
		first     error
		wantReads int
	}{
		{"delayed range", touchNativeOnly, errUIAEmpty, 2},
		{"empty text", touchNativeOnly, nil, 2},
		{"mouse", normalSelection, errUIAEmpty, 1},
		{"shortcut", explicitSelection, errUIAEmpty, 1},
		{"protected", touchNativeOnly, ErrProtectedSelection, 1},
		{"timeout", touchNativeOnly, errUIATimeout, 1},
		{"busy", touchNativeOnly, errUIASkipped, 1},
		{"blocked", touchNativeOnly, ErrNoSelection, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := 0
				got, err := readSelectionUIA(t.Context(), tc.policy, func() bool { return true }, func() (Selection, error) {
					reads++
					if reads == 1 {
						return Selection{}, tc.first
					}
					return Selection{Text: "new"}, nil
				})
				wantText, wantErr := "", tc.first
				if tc.wantReads == 2 {
					wantText, wantErr = "new", nil
				}
				if reads != tc.wantReads || err != wantErr || got.Text != wantText {
					t.Fatalf("reads=%d text=%q err=%v", reads, got.Text, err)
				}
			})
		})
	}
}

func TestTouchUIARetryRequiresCurrentSource(t *testing.T) {
	for _, want := range []error{ErrSourceChanged, context.Canceled} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			reads := 0
			_, err := readSelectionUIA(ctx, touchNativeOnly, func() bool { return false }, func() (Selection, error) {
				reads++
				if want == context.Canceled {
					cancel()
				}
				return Selection{}, errUIAMiss
			})
			if reads != 1 || !errors.Is(err, want) {
				t.Fatalf("reads=%d err=%v, want one read and %v", reads, err, want)
			}
		})
	}
}
