package selection

import (
	"context"
	"errors"
	"testing"
)

func TestDocumentPasteRechecksOriginalRange(t *testing.T) {
	// A second occurrence of the same word is not the original paste target.
	original := Selection{Text: "word", rangeStart: 4}
	for _, test := range []struct {
		name    string
		current Selection
		readErr error
		wantErr error
	}{
		{"unchanged", original, nil, nil},
		{"collapsed", Selection{}, nil, ErrSourceChanged},
		{"moved", Selection{Text: "word", rangeStart: 9}, nil, ErrSourceChanged},
		{"edited", Selection{Text: "else", rangeStart: 4}, nil, ErrSourceChanged},
		{"timeout", Selection{}, context.DeadlineExceeded, context.DeadlineExceeded},
		{"canceled", original, context.Canceled, context.Canceled},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := winEdit{readRange: func(context.Context) (Selection, error) { return test.current, test.readErr }}
			if err := source.verifyShortcutSelection(WithAutomaticReplacement(t.Context()), original); !errors.Is(err, test.wantErr) {
				t.Fatalf("paste: %v, want %v", err, test.wantErr)
			}
			if _, copy, err := source.verifyPasteTarget(t.Context(), original); copy || !errors.Is(err, test.wantErr) {
				t.Fatalf("replacement: copy=%t, err=%v, want %v", copy, err, test.wantErr)
			}
		})
	}
}
