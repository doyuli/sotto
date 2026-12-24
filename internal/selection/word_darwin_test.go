package selection

import (
	"context"
	"errors"
	"testing"

	"github.com/ebitengine/purego/objc"

	"sotto/internal/macnative"
)

func TestMacWordCopyPolicy(t *testing.T) {
	// Even a restored simulated Copy dismisses Writer's floating toolbar.
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	attribute, timeout := axAttribute, axTimeout
	t.Cleanup(func() { axAttribute, axTimeout = attribute, timeout })
	axTimeout = func(uintptr, float32) int32 { return 0 }
	for _, tc := range []struct {
		name, document, title, native, want string
		shortcut                            bool
		editor                              macEditor
	}{
		{name: "Writer native", editor: wpsWriter, document: "file:///draft.docx", native: "word", want: "word"},
		{name: "Writer miss", editor: wpsWriter, document: "file:///draft.docx", title: "other.pdf"},
		{name: "unsaved", editor: wpsUnknown, title: "文档1 - WPS Office"},
		{name: "unknown tab", editor: wpsUnknown},
		{name: "PDF", document: "file:///draft.PDF"},
		{name: "presentation", title: "slides.pptx - WPS Office"},
		{name: "spreadsheet", document: "file:///sheet.xlsx", editor: wpsSpreadsheet},
		{name: "workbook title", title: "sample.ET - WPS Office", editor: wpsSpreadsheet},
		{name: "localized draft", title: "Classeur1", editor: wpsUnknown},
		{name: "manual shortcut", shortcut: true, want: "copy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gesture := &pointerGesture{downCursor: cursorCustom, upCursor: cursorArrow}
			if tc.shortcut {
				gesture = nil
			}
			policy, appID, err := gesture.sourcePolicy(t.Context(), func() string { return "com.kingsoft.wpsoffice.mac" })
			if err != nil {
				t.Fatal(err)
			}
			axAttribute = func(_ uintptr, key objc.ID, value *uintptr) int32 {
				name := tc.document
				if macnative.GoString(key) == "AXTitle" {
					name = tc.title
				}
				if name == "" {
					return axNoValue
				}
				*value = cfRetainAX(uintptr(macnative.String(name)))
				return 0
			}
			read := func(ctx context.Context) (Selection, error) {
				// Document type affects AX reading, not the application cursor policy.
				macnative.Pool(func() {
					editor := resolveMacEditor(ctx, appID, 1)
					if editor != tc.editor {
						t.Errorf("unexpected document handling for %s", tc.name)
					}
				})
				if tc.native != "" {
					return Selection{Text: tc.native}, nil
				}
				return Selection{surface: surfaceUnknown}, ErrNoSelection
			}
			got, err := readMacSelection(t.Context(), policy, gesture, func(ctx context.Context) error { return ctx.Err() }, func() error { return nil }, read, func(context.Context) (Selection, error) {
				return Selection{Text: "copy"}, nil
			})
			if got.Text != tc.want || (got.Deferred != nil) != (tc.want == "") || err != nil {
				t.Fatalf("got %q, deferred=%t, %v", got.Text, got.Deferred != nil, err)
			}
		})
	}
}

func TestMacWordDeferredGesture(t *testing.T) {
	// A native miss should keep both toolbars without offering actions for
	// a known caret or a selected object.
	for _, tc := range []struct {
		surface selectionSurface
		cursor  cursorShape
		show    bool
	}{
		{surfaceText, cursorArrow, true},
		{surfaceUnknown, cursorText, true},
		{surfaceUnknown, cursorCustom, true},
		{surfaceUnknown, cursorUnknown, true},
		{surfaceUnknown, cursorArrow, false},
		{surfaceCaret, cursorText, false},
		{surfaceObject, cursorText, false},
		{surfaceProbeFailed, cursorText, false},
	} {
		gesture := &pointerGesture{downCursor: tc.cursor, upCursor: tc.cursor}
		got, err := readMacSelection(t.Context(), policyForApp("com.kingsoft.wpsoffice.mac"), gesture,
			func(ctx context.Context) error { return ctx.Err() }, func() error { return nil },
			func(context.Context) (Selection, error) {
				return Selection{surface: tc.surface}, ErrNoSelection
			},
			func(context.Context) (Selection, error) { t.Fatal("sent Copy before a click"); return Selection{}, nil })
		if (got.Deferred != nil) != tc.show || tc.show && err != nil || !tc.show && !errors.Is(err, ErrNoSelection) {
			t.Errorf("%+v: got %+v, %v", tc, got, err)
		}
	}
}

func TestMacWordDeferredSource(t *testing.T) {
	// A deferred click must not switch editors just because the PID is unchanged.
	ctx := t.Context()
	target := macReplacementTarget{editor: wpsWriter, window: 1, focus: 2}
	if target.matchesWindow(ctx, 0, axNoValue) || target.matchesFocus(ctx, 0, axNoValue) {
		t.Fatal("lost the captured document or control")
	}
	span := axTextRange{location: 4, length: 3}
	for _, current := range []macAXSelection{{}, {hasSpan: true}, {hasSpan: true, span: axTextRange{8, 3}}} {
		if current.matchesRange(span) {
			t.Fatalf("accepted changed selection %+v", current)
		}
	}
}
