package selection

import (
	"context"
	"errors"
	"testing"
)

func TestWPSWriterCopyPolicy(t *testing.T) {
	// Copy on a native miss dismissed Writer's floating formatting toolbar.
	for _, test := range []struct {
		app, class string
		gesture    *pointerGesture
		wantErr    error
	}{
		{"WPS.EXE", "_WwG", &pointerGesture{}, ErrNoSelection},
		{"wps.exe", "_WwG", nil, nil},
		{"wps.exe", "PDF", &pointerGesture{}, nil},
		{"WINWORD.EXE", "_WwG", &pointerGesture{}, nil},
		{"Acrobat.exe", "_WwG", &pointerGesture{}, nil},
	} {
		policy, appID, err := test.gesture.sourcePolicy(t.Context(), func() string { return test.app })
		if err != nil {
			t.Fatal(err)
		}
		policy = policy.forDocumentControl(appID, test.class)
		if err := policy.checkCopy(t.Context(), surfaceText, cursorText, cursorText); !errors.Is(err, test.wantErr) {
			t.Errorf("%s %s: copy error = %v, want %v", test.app, test.class, err, test.wantErr)
		}
	}
}

func TestWPSRange(t *testing.T) {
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
			got, err := readWPSRange(t.Context(), func(name string) any {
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
