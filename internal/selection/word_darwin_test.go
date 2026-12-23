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
	attribute := axAttribute
	t.Cleanup(func() { axAttribute = attribute })
	for _, tc := range []struct {
		name, document, title, native, want string
		shortcut                            bool
	}{
		{name: "Writer native", document: "file:///draft.docx", native: "word", want: "word"},
		{name: "Writer miss", document: "file:///draft.docx", title: "other.pdf"},
		{name: "unsaved", title: "文档1 - WPS Office"},
		{name: "unknown tab"},
		{name: "PDF", document: "file:///draft.PDF", want: "copy"},
		{name: "presentation", title: "slides.pptx - WPS Office", want: "copy"},
		{name: "spreadsheet", document: "file:///sheet.xlsx", want: "copy"},
		{name: "manual shortcut", shortcut: true, want: "copy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gesture := &pointerGesture{downCursor: cursorText}
			if tc.shortcut {
				gesture = nil
			}
			policy, _, err := gesture.sourcePolicy(t.Context(), func() string { return "com.kingsoft.wpsoffice.mac" })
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
			read := func(_ context.Context, p *selectionPolicy) (Selection, error) {
				if p.deferCopy {
					macnative.Pool(func() { p.deferCopy = macWordDocument(1) })
				}
				if tc.native != "" {
					return Selection{Text: tc.native}, nil
				}
				return Selection{surface: surfaceText}, ErrNoSelection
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
		{surfaceUnknown, cursorOther, true},
		{surfaceUnknown, cursorUnknown, true},
		{surfaceUnknown, cursorArrow, false},
		{surfaceCaret, cursorText, false},
		{surfaceObject, cursorText, false},
		{surfaceProbeFailed, cursorText, false},
	} {
		gesture := &pointerGesture{downCursor: tc.cursor, upCursor: tc.cursor}
		got, err := readMacSelection(t.Context(), policyForApp("com.kingsoft.wpsoffice.mac"), gesture,
			func(ctx context.Context) error { return ctx.Err() }, func() error { return nil },
			func(context.Context, *selectionPolicy) (Selection, error) {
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
	target := macReplacementTarget{writer: true, window: 1, focus: 2}
	if target.matchesWindow(ctx, 0, axNoValue) || target.matchesFocus(ctx, 0, axNoValue) {
		t.Fatal("lost the captured document or control")
	}
	span := axTextRange{location: 4, length: 3}
	for _, current := range []macAXSelection{{}, {hasSpan: true}, {hasSpan: true, span: axTextRange{8, 3}}} {
		if current.matchesRange(span, true) {
			t.Fatalf("accepted changed selection %+v", current)
		}
	}
}

func TestMacWordDismissBeforeRead(t *testing.T) {
	// Dismissal can race a scheduled text action. Only one path owns AX.
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	release := cfRelease
	t.Cleanup(func() { cfRelease = release })
	released := 0
	cfRelease = func(node uintptr) { released++ }
	for _, dismiss := range []bool{true, false} {
		target := macReplacementTarget{writer: true, focus: 1, window: 2}
		deferred := &DeferredSelection{Read: func(context.Context) (Selection, error) { t.Fatal("copied after dismissal"); return Selection{}, nil }}
		pending := target.deferWordSelection(macSource{}, deferred)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if dismiss {
			pending.Close()
		}
		if _, err := deferred.Read(ctx); !errors.Is(err, ErrSourceChanged) && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		pending.Close()
		if released != 2 {
			t.Fatalf("released %d objects", released)
		}
		released = 0
	}
}
