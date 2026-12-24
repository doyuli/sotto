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
		_, err := reader.grab(t.Context(), 101, explicitSelection, nil, func(publishUIAText) (Selection, error) {
			<-unblock.Done()
			return Selection{}, nil
		})
		if !errors.Is(err, errUIATimeout) {
			t.Fatalf("stalled provider returned %v", err)
		}
		read := func(publishUIAText) (Selection, error) {
			return Selection{Text: "available", Via: "uia"}, nil
		}
		start := time.Now()
		_, err = reader.grab(t.Context(), 202, explicitSelection, nil, read)
		if !errors.Is(err, errUIASkipped) || time.Since(start) != nativeReadWait {
			t.Fatalf("busy slot returned %v after %v", err, time.Since(start))
		}
		release()
		synctest.Wait()
		got, err := reader.grab(t.Context(), 202, explicitSelection, nil, read)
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
		read := func(publishUIAText) (Selection, error) {
			return Selection{Text: "ready"}, nil
		}
		for range uiaBreakerAfter {
			if _, err := reader.grab(t.Context(), 101, explicitSelection, nil, read); !errors.Is(err, errUIASkipped) {
				t.Fatalf("busy slot returned %v", err)
			}
		}
		reader.slot.release()
		if got, err := reader.grab(t.Context(), 101, explicitSelection, nil, read); err != nil || got.Text != "ready" {
			t.Fatalf("queueing opened the breaker: %+v, %v", got, err)
		}
	})
}

func TestUIAKeepsTextWhenBoundsStall(t *testing.T) {
	// A slow bounds query used to force a simulated copy after GetText succeeded.
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		sel, err := newUIAReader(testProcessStart).grab(t.Context(), 101, explicitSelection, nil, func(selected publishUIAText) (Selection, error) {
			selected(Selection{Text: "selected text"}, "ancestor")
			<-release
			return Selection{Text: "selected text", Via: "uia", HasRect: true}, nil
		})
		if err != nil || sel.Text != "selected text" || sel.HasRect || sel.Via != "uia" {
			t.Fatalf("got %+v, %v while bounds were pending", sel, err)
		}
	})
}

func TestPassiveUIABudget(t *testing.T) {
	// A slow bounds query used to drop the native text and force a clipboard
	// read on click. Queue time still counts against the toolbar budget.
	synctest.Test(t, func(t *testing.T) {
		reader := newUIAReader(testProcessStart)
		reader.slot.tryAcquire()
		time.AfterFunc(passiveUIATimeout/2, reader.slot.release)
		finish := make(chan struct{})
		defer close(finish)
		start := time.Now()
		got, err := reader.grab(t.Context(), 101, normalSelection, make(chan Selection, 1), func(selected publishUIAText) (Selection, error) {
			selected(Selection{Text: "word", EditBlocked: true}, "focus")
			<-finish
			return Selection{}, nil
		})
		if err != nil || got.Text != "word" || got.Via != "uia" || !got.EditBlocked || got.HasRect || time.Since(start) != passiveUIATimeout {
			t.Fatalf("selection = %+v, err = %v after %s", got, err, time.Since(start))
		}
		_, err = reader.grab(t.Context(), 101, normalSelection, nil, nil)
		if !errors.Is(err, errUIASkipped) || time.Since(start) != 2*passiveUIATimeout {
			t.Fatalf("busy probe returned %v after %s", err, time.Since(start))
		}
	})
}

func TestPassiveUIACancellationDropsText(t *testing.T) {
	// The next gesture invalidates even an already published text result.
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		finish := make(chan struct{})
		defer close(finish)
		got, err := newUIAReader(testProcessStart).grab(ctx, 101, normalSelection, nil, func(selected publishUIAText) (Selection, error) {
			selected(Selection{Text: "stale"}, "focus")
			cancel()
			<-finish
			return Selection{}, nil
		})
		if !errors.Is(err, context.Canceled) || got.Text != "" {
			t.Fatalf("canceled probe returned %+v, %v", got, err)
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
				result, err := reader.grab(ctx, 101, explicitSelection, capture, func(selected publishUIAText) (Selection, error) {
					sel := Selection{Via: "uia", Text: tc.text, HasRect: tc.text != ""}
					if sel.HasRect {
						selected(sel, "focus")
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
	got, err := newUIAReader(testProcessStart).grab(t.Context(), 101, explicitSelection, capture, func(publishUIAText) (Selection, error) {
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
				_, err := newUIAReader(testProcessStart).grab(WithEntry(t.Context(), 42), 101, explicitSelection, nil, func(publishUIAText) (Selection, error) {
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
	}, nil)
	if err != nil || sel.Text != "" || !sel.EditBlocked {
		t.Fatalf("expected a copy fallback without replacement, got %+v, %v", sel, err)
	}
	if _, err := checkUIARangeCount(2, true, false); !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("multiple ranges allowed replacing an existing target: %v", err)
	}
	if _, err := checkUIARangeCount(2, false, true); err != nil {
		t.Fatalf("blocked direct text read: %v", err)
	}
}
