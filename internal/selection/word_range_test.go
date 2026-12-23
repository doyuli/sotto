package selection

import (
	"context"
	"errors"
	"testing"
)

func TestWindowsDocumentControl(t *testing.T) {
	// Copy on a native miss dismissed Writer's floating formatting toolbar.
	for _, test := range []struct {
		app, class  string
		gesture     *pointerGesture
		wantText    string
		wantCopyErr error
	}{
		{"WPS.EXE", "_WwG", &pointerGesture{}, "selected", ErrNoSelection},
		{"wps.exe", "_WwG", nil, "", nil},
		{"wps.exe", "PDF", &pointerGesture{}, "", nil},
		{"WINWORD.EXE", "_WwG", &pointerGesture{}, "", nil},
		{"Acrobat.exe", "_WwG", &pointerGesture{}, "", nil},
	} {
		policy, appID, err := test.gesture.sourcePolicy(t.Context(), func() string { return test.app })
		if err != nil {
			t.Fatal(err)
		}
		readWord := func(context.Context) (Selection, error) { return Selection{Text: "selected", Via: "nativeom"}, nil }
		control := windowsDocumentControl(appID, func() string {
			if test.gesture == nil {
				t.Fatal("looked up a control on an explicit shortcut")
			}
			return test.class
		}, readWord)
		miss := func(context.Context) (Selection, error) { return Selection{}, nil }
		sel, _, err := finishWindowsNative(t.Context(), Selection{}, errUIAPatternMissing, nil, miss, control.readRange)
		if err != nil || sel.Text != test.wantText {
			t.Fatalf("%s %s: document selection = %+v, err = %v", test.app, test.class, sel, err)
		}
		policy = policy.forDocumentControl(control)
		if err := policy.checkCopy(t.Context(), surfaceText, cursorText, cursorText); !errors.Is(err, test.wantCopyErr) {
			t.Errorf("%s %s: copy error = %v, want %v", test.app, test.class, err, test.wantCopyErr)
		}
	}
}

func TestDocumentCopyAfterNativeMiss(t *testing.T) {
	// Reader availability alone cannot authorize or suppress automatic copy.
	miss := func(context.Context) (Selection, error) { return Selection{}, ErrNoSelection }
	moved := func(context.Context) (Selection, error) { return Selection{}, ErrSourceChanged }
	noMSAA := func(context.Context) (Selection, error) { return Selection{}, nil }
	for _, tc := range []struct {
		control documentControl
		wantErr error
	}{
		{documentControl{readRange: miss}, nil},
		{documentControl{blockPassiveCopy: true}, ErrNoSelection},
		{documentControl{readRange: miss, blockPassiveCopy: true}, ErrNoSelection},
		{documentControl{readRange: moved}, ErrSourceChanged},
	} {
		sel, _, err := finishWindowsNative(t.Context(), Selection{surface: surfaceText}, errUIAEmpty, nil, noMSAA, tc.control.readRange)
		if err == nil && sel.Text == "" {
			err = normalSelection.forDocumentControl(tc.control).checkCopy(t.Context(), sel.surface, cursorText, cursorText)
		}
		if !errors.Is(err, tc.wantErr) {
			t.Errorf("copy error = %v, want %v", err, tc.wantErr)
		}
		if err := explicitSelection.forDocumentControl(tc.control).checkCopy(t.Context(), surfaceText, cursorText, cursorText); err != nil {
			t.Fatalf("shortcut blocked: %v", err)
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
		{Text: "native"}, {surface: surfaceObject}, {uiaOrigin: make(chan uiaLocation)}, {uiaLocation: uiaLocation{editor: "other"}},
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
	got := Selection{uiaReplacementBlocked: true}
	err := got.readDocumentRange(t.Context(), func(context.Context) (Selection, error) {
		return Selection{Text: "word", rangeStart: 5}, nil
	})
	if err != nil || got.Text != "word" || got.rangeStart != 5 || !got.uiaReplacementBlocked {
		t.Fatalf("lost selected range or UIA restrictions: %+v, %v", got, err)
	}
}
