package selection

import (
	"context"
	"errors"
	"testing"
)

func TestWindowsDocumentControl(t *testing.T) {
	// Other editors share Writer's control class but cannot use its reader.
	for _, test := range []struct {
		app, class string
		gesture    *pointerGesture
		writer     bool
	}{
		{"WPS.EXE", "_WwG", &pointerGesture{}, true},
		{"wps.exe", "_WwG", nil, false},
		{"wps.exe", "PDF", &pointerGesture{}, false},
		{"WINWORD.EXE", "_WwG", &pointerGesture{}, false},
		{"Acrobat.exe", "_WwG", &pointerGesture{}, false},
	} {
		_, appID, err := test.gesture.sourcePolicy(t.Context(), func() string { return test.app })
		if err != nil {
			t.Fatal(err)
		}
		writer := isWPSWriter(appID, func() string {
			if test.gesture == nil {
				t.Fatal("looked up a control on an explicit shortcut")
			}
			return test.class
		})
		if writer != test.writer {
			t.Errorf("%s %s: writer = %t", test.app, test.class, writer)
		}
	}
}

func TestDocumentDeferredAfterNativeMiss(t *testing.T) {
	// A Writer miss may offer deferred actions, but a moved range cancels the gesture.
	policy := policyForApp("wps.exe")
	noMSAA := func(context.Context) (Selection, error) { return Selection{}, nil }
	for _, readErr := range []error{ErrNoSelection, ErrSourceChanged} {
		read := func(context.Context) (Selection, error) { return Selection{}, readErr }
		sel, _, err := finishWindowsNative(t.Context(), Selection{surface: surfaceText}, errUIAEmpty, nil, noMSAA, read)
		if readErr == ErrSourceChanged {
			if !errors.Is(err, ErrSourceChanged) {
				t.Fatalf("lost source change: %v", err)
			}
		} else if err != nil || sel.Text != "" || !policy.canDefer(sel.surface, cursorUnknown, cursorUnknown) {
			t.Fatalf("expected deferred actions after a miss: %+v, %v", sel, err)
		}
	}
}

func TestWordRange(t *testing.T) {
	// Writer may return text at a caret or change the range between COM calls.
	for _, test := range []struct {
		name      string
		kind, end int32
		moved     bool
		want      string
		wantErr   error
	}{
		{"normal", 2, 7, false, "中😀", nil},
		{"caret", 1, 4, false, "", nil},
		{"object", 8, 7, false, "", nil},
		{"empty", 2, 4, false, "", nil},
		{"incomplete", 2, 9, false, "", nil},
		{"moved", 2, 7, true, "", ErrSourceChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			start := int32(4)
			got, err := readWordRange(t.Context(), func(name string) any {
				switch name {
				case "Type":
					return test.kind
				case "Start":
					return start
				case "End":
					return test.end
				case "Text":
					if test.kind != 2 || start >= test.end {
						t.Fatal("read text without a normal selection")
					}
					if test.moved {
						start++
					}
					return "中😀"
				}
				return nil
			})
			if !errors.Is(err, test.wantErr) || got.Text != test.want || got.Text != "" && got.rangeStart != 4 {
				t.Fatalf("selection=%+v err=%v", got, err)
			}
		})
	}
}

func TestDocumentRangePreservesNativeEvidence(t *testing.T) {
	// An existing UIA range or object must not be replaced with unrelated document text.
	for _, initial := range []Selection{
		{Text: "native"}, {surface: surfaceObject}, {surface: surfaceContainer}, {surface: surfaceProbeFailed},
		{uiaOrigin: make(chan uiaLocation)}, {uiaLocation: uiaLocation{editor: "other"}},
	} {
		got := initial
		err := got.readDocumentRange(t.Context(), func(context.Context) (Selection, error) {
			t.Fatal("read over existing selection evidence")
			return Selection{}, nil
		})
		if err != nil || got != initial {
			t.Fatalf("lost native evidence: %+v, %v", got, err)
		}
	}
	got := Selection{EditBlocked: true}
	err := got.readDocumentRange(t.Context(), func(context.Context) (Selection, error) {
		return Selection{Text: "word", rangeStart: 5}, nil
	})
	if err != nil || got.Text != "word" || got.rangeStart != 5 || !got.EditBlocked {
		t.Fatalf("lost selected range or UIA restrictions: %+v, %v", got, err)
	}
}
