package selection

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"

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
		name, role              string
		length                  int64
		text, direct            string
		rangeError              int32
		editable, readOnly      bool
		disabledEditing         bool
		editableError           int32
		passive                 bool
		move, disappear, secure bool
		parent, automatic       bool
		editor                  macEditor
		emptyText, noRange      bool
		want                    string
		wantErr                 error
	}{
		{name: "direct text wins", length: 3, direct: "abc", want: "abc"},
		{name: "range", length: 3, text: "🙂字", want: "🙂字"},
		{name: "caret", want: "copy"},
		// A placeholder range on a group should not weaken actual editor caret checks.
		{name: "editor caret", role: "AXTextArea", want: "copy"},
		// Parent reads omit the output span, which used to bypass the caret guard.
		{name: "parent caret without text attribute", parent: true, automatic: true, wantErr: ErrNoSelection},
		{name: "parent caret with empty text", parent: true, automatic: true, emptyText: true, wantErr: ErrNoSelection},
		{name: "parent range unavailable", parent: true, automatic: true, noRange: true, want: "copy"},
		{name: "parent caret in ordinary translation", parent: true, want: "copy"},
		// Some providers expose only AXValue and the selected UTF-16 range.
		{name: "paste-only editor", role: "AXTextArea", passive: true, rangeError: axParameterizedAttributeUnsupported, length: 3, want: "🙂字"},
		{name: "editable value", passive: true, rangeError: axAttributeUnsupported, editable: true, length: 3, want: "🙂字"},
		// Missing AX attributes do not rule out Paste in custom editors.
		{name: "no editable value", passive: true, editableError: axNoValue, length: 3, want: "🙂字"},
		{name: "editability timed out", editableError: axCannotComplete, length: 3, want: "🙂字", readOnly: true},
		{name: "read-only value", disabledEditing: true, length: 3, want: "🙂字", readOnly: true},
		{name: "empty selected text", emptyText: true, rangeError: axNoValue, length: 3, want: "🙂字"},
		{name: "value moved", rangeError: axParameterizedAttributeUnsupported, length: 3, move: true, wantErr: ErrSourceChanged},
		{name: "value disappeared", rangeError: axParameterizedAttributeUnsupported, length: 3, disappear: true, wantErr: ErrSourceChanged},
		{name: "value splits surrogate", length: 1, want: "copy"},
		{name: "value out of bounds", length: 7, want: "copy"},
		{name: "range query failed", rangeError: axCannotComplete, length: 3, want: "copy"},
		// Writer reports an empty split-container range even during a real text drag.
		{name: "Writer split container", role: "AXSplitGroup", editor: wpsWriter, automatic: true, want: "copy"},
		{name: "Writer split container native range", role: "AXSplitGroup", editor: wpsWriter, length: 3, text: "abc", want: "abc"},
		// WPS Spreadsheets keeps a zero-length group range during an in-cell selection.
		{name: "workbook group", role: "AXGroup", editor: wpsSpreadsheet, automatic: true, want: "copy"},
		{name: "workbook native range", role: "AXGroup", editor: wpsSpreadsheet, length: 3, text: "abc", want: "abc"},
		{name: "workbook caret", role: "AXTextArea", editor: wpsSpreadsheet, automatic: true, wantErr: ErrNoSelection},
		// Unsaved documents have no reliable editor identity until the first save.
		{name: "draft workbook", role: "AXGroup", editor: wpsUnknown, automatic: true, want: "copy"},
		{name: "draft Writer", role: "AXSplitGroup", editor: wpsUnknown, automatic: true, want: "copy"},
		{name: "draft caret", role: "AXTextArea", editor: wpsUnknown, automatic: true, wantErr: ErrNoSelection},
		{name: "draft Writer value", editor: wpsUnknown, length: 3, want: "🙂字"},
		{name: "known Writer group", role: "AXGroup", editor: wpsWriter, automatic: true, wantErr: ErrNoSelection},
		{name: "other group", role: "AXGroup", automatic: true, wantErr: ErrNoSelection},
		{name: "other split container", role: "AXSplitGroup", automatic: true, wantErr: ErrNoSelection},
		{name: "Writer caret", role: "AXTextArea", editor: wpsWriter, automatic: true, wantErr: ErrNoSelection},
		{name: "Writer value", editor: wpsWriter, length: 3, want: "🙂字"},
		{name: "Writer moved", editor: wpsWriter, length: 3, move: true, wantErr: ErrSourceChanged},
		{name: "Writer partial surrogate", editor: wpsWriter, length: 1, want: "copy"},
		{name: "partial", length: 3, text: "🙂", want: "copy"},
		{name: "moved", length: 3, text: "🙂字", move: true, wantErr: ErrSourceChanged},
		{name: "moved and partial", length: 3, text: "🙂", move: true, wantErr: ErrSourceChanged},
		{name: "moved and unreadable", length: 3, move: true, wantErr: ErrSourceChanged},
		{name: "range disappeared", length: 3, text: "abc", disappear: true, wantErr: ErrSourceChanged},
		{name: "secure", length: 3, secure: true, wantErr: ErrProtectedSelection},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := axTextRange{location: 5, length: tc.length}
			disappeared := false
			axAttribute = func(_ uintptr, key objc.ID, value *uintptr) int32 {
				switch macnative.GoString(key) {
				case "AXRole":
					*value = cfRetainAX(uintptr(macnative.String(tc.role)))
					return 0
				case "AXEditable":
					if tc.editableError != 0 {
						return tc.editableError
					}
					if tc.editable || tc.disabledEditing {
						*value = cfRetainAX(uintptr(macnative.Class("NSNumber").Send(macnative.Sel("numberWithBool:"), tc.editable)))
						return 0
					}
				case "AXValue":
					if tc.secure || tc.length == 0 || tc.direct != "" || tc.rangeError == axCannotComplete {
						t.Fatal("unexpected AXValue read")
					}
					*value = cfRetainAX(uintptr(macnative.String("12345🙂字abc")))
					return 0
				case "AXSelectedText":
					if tc.direct != "" || tc.emptyText {
						*value = cfRetainAX(uintptr(macnative.String(tc.direct)))
						return 0
					}
				case "AXSubrole":
					if tc.secure {
						*value = cfRetainAX(uintptr(macnative.String("AXSecureTextField")))
						return 0
					}
				case "AXSelectedTextRange":
					if disappeared || tc.noRange {
						return axNoValue
					}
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
					disappeared = tc.disappear
					if tc.move {
						r.location++
					}
					if tc.rangeError != 0 {
						return tc.rangeError
					}
					if tc.text != "" {
						*value = cfRetainAX(uintptr(macnative.String(tc.text)))
						return 0
					}
				}
				return axAttributeUnsupported
			}
			var selected macAXSelection
			span := &selected
			if tc.parent {
				span = nil
			}
			ctx := t.Context()
			if tc.automatic {
				ctx = WithAutomaticReplacement(ctx)
			}
			read := func(ctx context.Context) (Selection, error) {
				var sel Selection
				var err error
				macnative.Pool(func() {
					var outcome string
					sel, err = tc.editor.readSelection(ctx, 1, &outcome, span)
				})
				if tc.role == "AXTextArea" && tc.length == 0 && sel.surface != surfaceCaret {
					t.Fatal("editor caret would offer deferred actions")
				}
				if err == errTrySelectionParent {
					err = ErrNoSelection
				}
				return sel, err
			}
			policy := explicitSelection
			var gesture *pointerGesture
			if tc.passive {
				policy = normalSelection
				gesture = &pointerGesture{downCursor: cursorArrow, upCursor: cursorArrow}
			}
			sel, err := readMacSelection(ctx, policy, gesture, func(ctx context.Context) error { return ctx.Err() }, func() error { return nil }, read, func(context.Context) (Selection, error) {
				if tc.passive {
					t.Fatal("passive read issued Copy")
				}
				return Selection{Text: "copy"}, nil
			})
			if sel.Text != tc.want || !errors.Is(err, tc.wantErr) {
				t.Fatalf("selected %q, err=%v", sel.Text, err)
			}
			if sel.EditBlocked != tc.readOnly {
				t.Fatalf("edit blocked = %t, want %t", sel.EditBlocked, tc.readOnly)
			}
			if tc.passive && (sel.Via != "ax" || sel.CanPaste() == tc.readOnly) {
				t.Fatalf("unexpected toolbar selection: %+v", sel)
			}
			if tc.editable {
				// Rechecking a writable selection must reject lost editability.
				tc.editable = false
				macnative.Pool(func() {
					target := macReplacementTarget{valueRange: selected.valueRead == valueSelected}
					tc.disabledEditing = true
					if _, err := target.selectionAtFocus(WithAutomaticReplacement(ctx), 1); !errors.Is(err, ErrPasteUnavailable) {
						t.Fatalf("accepted read-only value for replacement: %v", err)
					}
					tc.disabledEditing = false
					current, err := target.selectionAtFocus(WithAutomaticReplacement(ctx), 1)
					if err != nil || current.text != sel.Text {
						t.Fatalf("lost writable selection without AXEditable: %+v, %v", current, err)
					}
				})
			}
			if sel.Via == "ax" && selected.span != r {
				t.Fatalf("replacement range = %+v, want %+v", selected, r)
			}
		})
	}
}

func TestMacValueRangeReplacement(t *testing.T) {
	// An editor can stop exposing its backing string during translation.
	// Copy may verify the text, but cannot establish that the target is editable.
	if err := loadAXReplacement(); err != nil {
		t.Fatal(err)
	}
	attribute, parameter := axAttribute, axParameter
	t.Cleanup(func() { axAttribute, axParameter = attribute, parameter })
	original := axTextRange{location: 1, length: 3}
	span := original
	contents, writable := "xabcy", true
	var transient, missingRange bool
	var valueError int32
	axAttribute = func(_ uintptr, key objc.ID, value *uintptr) int32 {
		switch macnative.GoString(key) {
		case "AXSelectedTextRange":
			if missingRange {
				return axNoValue
			}
			*value = axCreateValue(axRangeValueType, unsafe.Pointer(&span))
		case "AXEditable":
			if writable {
				return axAttributeUnsupported
			}
			*value = cfRetainAX(uintptr(macnative.Class("NSNumber").Send(macnative.Sel("numberWithBool:"), false)))
		case "AXValue":
			if transient {
				transient = false
				return axCannotComplete
			}
			if valueError != 0 {
				return valueError
			}
			if contents == "" {
				return axNoValue
			}
			*value = cfRetainAX(uintptr(macnative.String(contents)))
		default:
			return axAttributeUnsupported
		}
		return 0
	}
	axParameter = func(uintptr, objc.ID, uintptr, *uintptr) int32 { return axParameterizedAttributeUnsupported }
	macnative.Pool(func() {
		var initial macAXSelection
		var outcome string
		sel, err := standardEditor.readSelection(t.Context(), 1, &outcome, &initial)
		if err != nil || sel.Text != "abc" || !sel.CanPaste() {
			t.Fatalf("selection: %+v, %v", sel, err)
		}
		for _, ctx := range []context.Context{WithReplacement(t.Context()), WithAutomaticReplacement(t.Context())} {
			target := macReplacementTarget{focus: 1, window: 2, span: initial.span, valueRange: initial.valueRead == valueSelected}
			if target.matchesWindow(ctx, 0, axNoValue) || target.matchesFocus(ctx, 0, axNoValue) {
				t.Fatal("lost the original window or control")
			}
			check := func() (bool, error) {
				current, err := target.selectionAtFocus(ctx, 1)
				if err != nil {
					return false, err
				}
				return target.confirm(ctx, current, sel.Text, target.span)
			}
			for _, tc := range []struct {
				name, value, copied                              string
				valueError                                       int32
				moved, locked, noWindow, transient, missingRange bool
				wantCopy                                         bool
				wantErr                                          error
			}{
				{name: "native match", value: "xabcy"},
				{name: "transient value timeout", value: "xabcy", transient: true},
				{name: "invalid range", value: "x", wantErr: errReplacementUnreadable},
				{name: "value timed out", valueError: axCannotComplete, wantErr: errReplacementUnreadable},
				{name: "changed text", value: "xdefy", wantErr: ErrSourceChanged},
				{name: "missing value", copied: "abc", wantCopy: true},
				{name: "different copy", copied: "def", wantCopy: true, wantErr: ErrSourceChanged},
				{name: "moved", moved: true, wantErr: ErrSourceChanged},
				{name: "range unavailable", missingRange: true, wantErr: errReplacementUnreadable},
				{name: "no captured window", noWindow: true, wantErr: errReplacementUnreadable},
				{name: "became read-only", locked: true, wantErr: ErrPasteUnavailable},
				{name: "became read-only with text", value: "xabcy", locked: true, wantErr: ErrPasteUnavailable},
			} {
				span, contents, writable = original, tc.value, !tc.locked
				valueError, transient, missingRange = tc.valueError, tc.transient, tc.missingRange
				if tc.moved {
					span.location++
				}
				target.window = 2
				if tc.noWindow {
					target.window = 0
				}
				called := false
				_, err := confirmMacPasteText(sel.Text, check, func() (string, error) {
					called = true
					return tc.copied, nil
				})
				if called != tc.wantCopy || !errors.Is(err, tc.wantErr) {
					t.Errorf("%s (automatic=%t): copied=%t, err=%v", tc.name, automatic(ctx), called, err)
				}
			}
		}
	})
}

func TestMacPassiveObjectSelection(t *testing.T) {
	// Custom tables can expose only AXGroup at focus. Copying rows as
	// text can replace the user's pasteboard with files or other objects.
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	if err := loadAXReplacement(); err != nil {
		t.Fatal(err)
	}
	attribute, count, timeout, parameter := axAttribute, axCount, axTimeout, axParameter
	t.Cleanup(func() { axAttribute, axCount, axTimeout, axParameter = attribute, count, timeout, parameter })
	axParameter = func(uintptr, objc.ID, uintptr, *uintptr) int32 { return axAttributeUnsupported }
	axTimeout = func(uintptr, float32) int32 { return 0 }
	for _, tc := range []struct {
		name, attr string
		length     int64
		hit, want  selectionSurface
	}{
		{"selected item", "AXSelected", 0, surfaceText, surfaceObject},
		{"rows", "AXSelectedRows", 0, surfaceText, surfaceObject},
		{"children", "AXSelectedChildren", 0, surfaceText, surfaceObject},
		{"empty container", "", 0, surfaceUnknown, surfaceUnknown},
		{"editing text in a row", "AXSelectedRows", 3, surfaceUnknown, surfaceTextRange},
		{"image with stale text range", "", 3, surfaceObject, surfaceObject},
		{"text under generic focus", "", 0, surfaceText, surfaceText},
	} {
		t.Run(tc.name, func(t *testing.T) {
			axAttribute = func(_ uintptr, key objc.ID, value *uintptr) int32 {
				switch macnative.GoString(key) {
				case "AXRole":
					*value = cfRetainAX(uintptr(macnative.String("AXGroup")))
				case "AXSelectedTextRange":
					r := axTextRange{location: 1, length: tc.length}
					*value = axCreateValue(axRangeValueType, unsafe.Pointer(&r))
				case "AXSelected":
					*value = cfRetainAX(uintptr(macnative.Class("NSNumber").Send(macnative.Sel("numberWithBool:"), tc.attr == "AXSelected")))
				default:
					return axAttributeUnsupported
				}
				return 0
			}
			axCount = func(_ uintptr, key objc.ID, n *int64) int32 {
				if macnative.GoString(key) == tc.attr {
					*n = 2
				}
				return 0
			}
			macnative.Pool(func() {
				var focused macAXSelection
				var outcome string
				_, err := standardEditor.readSelection(t.Context(), 1, &outcome, &focused)
				if err != errTrySelectionParent {
					t.Fatalf("unexpected text result: %v", err)
				}
				got := macSelectionSurface(t.Context(), 1, focused.span, macPointerHit{surface: tc.hit})
				if got != tc.want {
					t.Errorf("surface = %v, want %v", got, tc.want)
				}
				if blocked := !normalSelection.canDefer(got, cursorText, cursorText); blocked != (tc.want == surfaceObject) {
					t.Errorf("deferred read blocked = %t", blocked)
				}
			})
		})
	}
}

func TestMacPassiveObjectProbeFailure(t *testing.T) {
	// A slow table used to look just like an editor with no object attributes.
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	attribute, count, timeout := axAttribute, axCount, axTimeout
	t.Cleanup(func() { axAttribute, axCount, axTimeout = attribute, count, timeout })
	axTimeout = func(uintptr, float32) int32 { return 0 }
	for _, failAt := range []string{"AXRole", "AXSelected", "AXSelectedRows", "AXSelectedChildren", "deadline", "unsupported"} {
		t.Run(failAt, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				status := func(key objc.ID) int32 {
					name := macnative.GoString(key)
					if name == failAt {
						return axCannotComplete
					}
					if failAt == "deadline" && (name == "AXSelectedRows" || name == "AXSelectedChildren") {
						<-time.After(axSelectionTimeout/2 + time.Millisecond)
					}
					return axAttributeUnsupported
				}
				axAttribute = func(_ uintptr, key objc.ID, value *uintptr) int32 {
					if failAt == "deadline" && macnative.GoString(key) == "AXRole" {
						*value = cfRetainAX(uintptr(macnative.String("AXGroup")))
						return 0
					}
					return status(key)
				}
				axCount = func(_ uintptr, key objc.ID, _ *int64) int32 { return status(key) }
				macnative.Pool(func() {
					surface := macSelectionSurface(t.Context(), 1, axTextRange{}, macPointerHit{surface: surfaceText})
					blocked := !normalSelection.canDefer(surface, cursorArrow, cursorArrow)
					if blocked != (failAt != "unsupported") {
						t.Fatalf("unexpected deferred policy for surface %d", surface)
					}
					// Rechecking a placeholder used to give each object query a fresh budget.
					if failAt == "deadline" {
						target := macReplacementTarget{placeholderRole: "AXGroup"}
						if _, err := target.selectionAtFocus(t.Context(), 1); !errors.Is(err, ErrSourceChanged) {
							t.Fatalf("slow placeholder recheck allowed copy: %v", err)
						}
					}
				})
			})
		})
	}
}

func TestMacPointerHitTestBudget(t *testing.T) {
	// A slow overlay could occupy the AX slot for the system default
	// timeout. A failed hit test must not authorize copy behind the overlay.
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	system, hit, timeout, release := axSystemWide, axElementAtPosition, axTimeout, cfRelease
	pid, attribute := axPID, axAttribute
	t.Cleanup(func() {
		axSystemWide, axElementAtPosition, axTimeout, cfRelease = system, hit, timeout, release
		axPID, axAttribute = pid, attribute
	})
	axSystemWide = func() uintptr { return 1 }
	for _, tc := range []struct {
		name    string
		code    int32
		cancel  bool
		wantErr bool
	}{
		{"no element", axNoValue, false, false},
		{"messaging failed", axCannotComplete, false, true},
		{"canceled during hit", axNoValue, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var budget float32
			var called, released bool
			axTimeout = func(_ uintptr, seconds float32) int32 {
				budget = seconds
				return 0
			}
			axElementAtPosition = func(_ uintptr, _, _ float32, _ *uintptr) int32 {
				called = true
				if budget <= 0 || budget > float32(axSelectionTimeout.Seconds()) {
					t.Fatalf("unbounded hit test: %f", budget)
				}
				if tc.cancel {
					cancel()
				}
				return tc.code
			}
			cfRelease = func(uintptr) {
				released = true
				if budget != 0 {
					t.Error("system-wide timeout left active")
				}
			}
			_, err := macPointerSurface(ctx, mygo.Point{})
			if !called || !released || (err != nil) != tc.wantErr || errors.Is(err, ErrNoSelection) {
				t.Fatalf("called=%t released=%t err=%v", called, released, err)
			}
		})
	}
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		var global, element float32
		axTimeout = func(node uintptr, seconds float32) int32 {
			if node == 1 {
				global = seconds
			} else {
				element = seconds
			}
			return 0
		}
		axElementAtPosition = func(_ uintptr, _, _ float32, node *uintptr) int32 {
			if global != 0.05 {
				t.Fatalf("hit test ignored the caller's deadline: %f", global)
			}
			<-time.After(20 * time.Millisecond)
			*node = 2
			return 0
		}
		axPID = func(_ uintptr, out *int32) int32 { *out = 42; return 0 }
		axAttribute = func(_ uintptr, _ objc.ID, out *uintptr) int32 {
			if global != 0 || element != 0.03 {
				t.Fatalf("role lookup timeouts: global=%f, element=%f", global, element)
			}
			*out = cfRetainAX(uintptr(macnative.String("AXRow")))
			return 0
		}
		cfRelease = func(node uintptr) {
			if node > 2 {
				release(node)
			}
		}
		macnative.Pool(func() {
			got, err := macPointerSurface(ctx, mygo.Point{})
			if err != nil || got.pid != 42 || got.surface != surfaceContainer || got.node != 2 {
				t.Fatalf("pointer target: %+v err=%v", got, err)
			}
		})
	})
}

func TestMacToolbarCustomEditor(t *testing.T) {
	// Custom editors can report a document or static role while accepting Paste.
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	if err := loadAXReplacement(); err != nil {
		t.Fatal(err)
	}
	attribute, equal := axAttribute, cfEqualAX
	t.Cleanup(func() { axAttribute, cfEqualAX = attribute, equal })
	cfEqualAX = func(a, b uintptr) bool { return a == b }
	for _, tc := range []struct {
		role                                                     string
		readOnly, timeout, disabled, differentWindow, windowOnly bool
		want                                                     bool
	}{
		{role: "AXGroup", want: true},
		{role: "AXTextArea", readOnly: true},
		{role: "AXTextField", timeout: true, want: true},
		{role: "AXCustomView", want: true},
		{role: "AXCustomView", readOnly: true},
		{role: "AXStaticText", want: true},
		{role: "AXLink", want: true},
		{role: "AXWebArea", want: true},
		{role: "AXWebArea", readOnly: true},
		{want: true},
		{role: "AXWindow", want: true},
		{role: "AXWindow", differentWindow: true},
		{windowOnly: true, want: true},
		{windowOnly: true, disabled: true},
		{windowOnly: true, readOnly: true},
	} {
		axAttribute = func(_ uintptr, key objc.ID, value *uintptr) int32 {
			switch macnative.GoString(key) {
			case "AXEditable":
				if tc.timeout {
					return axCannotComplete
				}
				if !tc.readOnly {
					return axAttributeUnsupported
				}
			case "AXEnabled":
				if !tc.disabled {
					return axAttributeUnsupported
				}
			case "AXRole":
				*value = cfRetainAX(uintptr(macnative.String(tc.role)))
				return 0
			default:
				return axAttributeUnsupported
			}
			*value = cfRetainAX(uintptr(macnative.Class("NSNumber").Send(macnative.Sel("numberWithBool:"), false)))
			return 0
		}
		macnative.Pool(func() {
			target := macReplacementTarget{window: 1, focus: 1}
			if tc.windowOnly {
				target.focus = 0
			}
			if tc.differentWindow {
				target.window = 2
			}
			target.readOnly = !target.toolbarEditable(target.focus)
			sel := Selection{Replacement: target.replacement(macSource{}, "selected")}
			if sel.CanEdit() != tc.want || sel.CanPaste() != tc.want || (!tc.windowOnly && target.toolbarEditable(0)) {
				t.Errorf("unexpected edit actions for %+v", tc)
			}
		})
	}
}

func TestMacDeferredContainer(t *testing.T) {
	// An empty group range used to pass the gesture check but reject
	// every deferred action before Copy. Recheck it through paste as well.
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	if err := loadAXReplacement(); err != nil {
		t.Fatal(err)
	}
	attribute, count, timeout, equal := axAttribute, axCount, axTimeout, cfEqualAX
	t.Cleanup(func() { axAttribute, axCount, axTimeout, cfEqualAX = attribute, count, timeout, equal })
	cfEqualAX = func(a, b uintptr) bool { return a == b }
	axTimeout = func(uintptr, float32) int32 { return 0 }
	axCount = func(uintptr, objc.ID, *int64) int32 { return axAttributeUnsupported }
	var role string
	var span axTextRange
	var selected bool
	axAttribute = func(_ uintptr, key objc.ID, value *uintptr) int32 {
		switch macnative.GoString(key) {
		case "AXRole":
			*value = cfRetainAX(uintptr(macnative.String(role)))
		case "AXSelectedTextRange":
			*value = axCreateValue(axRangeValueType, unsafe.Pointer(&span))
		case "AXSelected":
			*value = cfRetainAX(uintptr(macnative.Class("NSNumber").Send(macnative.Sel("numberWithBool:"), selected)))
		default:
			return axAttributeUnsupported
		}
		return 0
	}
	for _, name := range []string{"AXGroup", "AXCell"} {
		t.Run(name, func(t *testing.T) {
			macnative.Pool(func() {
				role, span, selected = name, axTextRange{}, false
				hit := macPointerHit{node: 1, role: role, surface: macControlSurface(role)}
				gesture := &pointerGesture{downCursor: cursorText, upCursor: cursorText}
				var initial macAXSelection
				var outcome string
				if _, err := standardEditor.readSelection(t.Context(), 1, &outcome, &initial); err != errTrySelectionParent {
					t.Fatal(err)
				}
				target := macReplacementTarget{focus: 1, window: 3, toolbar: true, copied: true}
				surface := target.deferredSurface(t.Context(), 1, initial, hit, gesture)
				if !normalSelection.canDefer(surface, cursorText, cursorText) {
					t.Fatal("blocked a text drag")
				}
				if target.matchesFocus(t.Context(), 0, axNoValue) || target.matchesWindow(t.Context(), 0, axNoValue) {
					t.Fatal("lost placeholder target before the deferred read")
				}
				for _, ctx := range []context.Context{t.Context(), WithReplacement(t.Context()), WithAutomaticReplacement(t.Context())} {
					current, err := target.selectionAtFocus(ctx, 1)
					if err != nil || !current.matchesRange(target.span) {
						t.Fatalf("deferred read blocked: %+v, %v", current, err)
					}
					if copy, err := target.confirm(ctx, current, "original", target.span); err != nil || !copy {
						t.Fatalf("lost copy verification: %t, %v", copy, err)
					}
				}
				other := macReplacementTarget{}
				for _, g := range []*pointerGesture{nil, {downCursor: cursorArrow, upCursor: cursorText}, {downCursor: cursorText, upCursor: cursorArrow}} {
					if other.deferredSurface(t.Context(), 1, initial, hit, g) != surfaceCaret {
						t.Fatal("ignored caret without a text drag")
					}
				}
				if got := other.deferredSurface(t.Context(), 2, initial, hit, gesture); normalSelection.canDefer(got, cursorText, cursorText) {
					t.Fatal("accepted a different focused element")
				}
				if name == "AXCell" {
					r := axTextRange{location: 3, length: 5}
					if macSelectionSurface(t.Context(), 1, r, hit) != surfaceTextRange || macSelectionSurface(t.Context(), 2, r, hit) != surfaceObject {
						t.Fatal("lost the association between the cell and the text range")
					}
				}
				ctx := WithAutomaticReplacement(t.Context())
				span.location = 3
				current, err := target.selectionAtFocus(ctx, 1)
				if err != nil || current.matchesRange(target.span) {
					t.Fatal("accepted a moved caret")
				}
				span = axTextRange{}
				target.span = axTextRange{location: 0, length: 5}
				current, err = target.selectionAtFocus(ctx, 1)
				if err != nil || current.matchesRange(target.span) {
					t.Fatal("accepted a collapsed selection")
				}
				selected = true
				if macSelectionSurface(ctx, 1, span, hit) != surfaceObject {
					t.Fatal("selected object offered text actions")
				}
				if _, err := target.selectionAtFocus(ctx, 1); !errors.Is(err, ErrSourceChanged) {
					t.Fatal("ignored new object selection")
				}
				selected, role = false, "AXTextArea"
				if _, err := target.selectionAtFocus(ctx, 1); !errors.Is(err, ErrSourceChanged) {
					t.Fatal("ignored changed role")
				}
			})
		})
	}
}

func TestMacResizeWithFocusedEditor(t *testing.T) {
	// Resizing an editor with no AX range used to offer a deferred
	// action because AXTextArea was still focused after mouse-up.
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	attribute := axAttribute
	t.Cleanup(func() { axAttribute = attribute })
	axAttribute = func(_ uintptr, key objc.ID, value *uintptr) int32 {
		if macnative.GoString(key) != "AXRole" {
			return axAttributeUnsupported
		}
		*value = cfRetainAX(uintptr(macnative.String("AXTextArea")))
		return 0
	}
	macnative.Pool(func() {
		target := macReplacementTarget{toolbar: true}
		gesture := &pointerGesture{downCursor: cursorManipulation, upCursor: cursorManipulation}
		for _, current := range []macAXSelection{
			{}, {hasSpan: true}, {hasSpan: true, span: axTextRange{length: 5}},
		} {
			surface := target.deferredSurface(t.Context(), 1, current, macPointerHit{}, gesture)
			if normalSelection.canDefer(surface, gesture.downCursor, gesture.upCursor) != (current.span.length > 0) {
				t.Fatalf("unexpected resize decision for %+v", current)
			}
		}
	})
}

func TestMacPasteOnlyEditorAndTerminal(t *testing.T) {
	// Selectable terminal output may send Paste to a separate prompt. An
	// ordinary control with the same missing AX attributes can accept Paste.
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	attribute := axAttribute
	t.Cleanup(func() { axAttribute = attribute })
	for _, tc := range []struct {
		app, role, class string
		want             bool
	}{
		{"editor", "AXTextArea", "", true},
		{"editor", "AXTextArea", "editor-input", true},
		{"editor", "AXTextArea", "xterm-helper-textarea", false},
		{"com.apple.Terminal", "AXTextArea", "", false},
		{"com.mitchellh.ghostty", "AXGroup", "", false},
		{"com.googlecode.iterm2", "AXTextField", "", true},
	} {
		macnative.Pool(func() {
			axAttribute = func(_ uintptr, key objc.ID, out *uintptr) int32 {
				switch macnative.GoString(key) {
				case "AXRole":
					*out = cfRetainAX(uintptr(macnative.String(tc.role)))
				case "AXDOMClassList":
					if tc.class == "" {
						return axAttributeUnsupported
					}
					list := macnative.Array()
					list.Send(macnative.Sel("addObject:"), macnative.String(tc.class))
					*out = cfRetainAX(uintptr(list))
				default:
					return axAttributeUnsupported
				}
				return 0
			}
			for _, valueRange := range []bool{true, false} {
				target := macReplacementTarget{focus: 1, window: 2, terminal: macTerminalApp(tc.app), valueRange: valueRange}
				// Only the newly supported value fallback needs terminal filtering.
				if target.toolbarEditable(1) != (!valueRange || tc.want) {
					t.Fatalf("%+v valueRange=%t", tc, valueRange)
				}
			}
		})
	}
}

func TestMacReplacementReadbackWithSelectedValue(t *testing.T) {
	// A successful write was unconfirmed when the translation remained
	// selected in an editor that omitted AXSelectedText.
	if err := loadAXReplacement(); err != nil {
		t.Fatal(err)
	}
	attribute, parameter := axAttribute, axParameter
	t.Cleanup(func() { axAttribute, axParameter = attribute, parameter })
	original, inserted := axTextRange{1, 5}, axTextRange{1, 2}
	axParameter = func(uintptr, objc.ID, uintptr, *uintptr) int32 { return axParameterizedAttributeUnsupported }
	for _, tc := range []struct {
		span             axTextRange
		value, direct    string
		written, pending bool
	}{
		{inserted, "x你好y", "", true, false},
		{axTextRange{3, 0}, "x你好y", "", true, false},
		{inserted, "x再见y", "", false, false},
		{inserted, "x你好y", "再见", false, false},
		{axTextRange{4, 2}, "x你好y你好", "", false, false},
		{original, "xhelloy", "", false, true},
		{original, "xothery", "", false, false},
	} {
		macnative.Pool(func() {
			axAttribute = func(_ uintptr, key objc.ID, out *uintptr) int32 {
				switch macnative.GoString(key) {
				case "AXSelectedTextRange":
					*out = axCreateValue(axRangeValueType, unsafe.Pointer(&tc.span))
				case "AXSelectedText":
					if tc.direct == "" {
						return axAttributeUnsupported
					}
					*out = cfRetainAX(uintptr(macnative.String(tc.direct)))
				case "AXValue":
					*out = cfRetainAX(uintptr(macnative.String(tc.value)))
				default:
					return axAttributeUnsupported
				}
				return 0
			}
			ok, err := verifyMacAXReplacement(1, original, "hello", inserted, "你好")
			if ok != tc.written || (err == nil) != (tc.written || tc.pending) {
				t.Errorf("%+v: confirmed=%t, err=%v", tc, ok, err)
			}
		})
	}
}

func TestMacValueWindowRecheck(t *testing.T) {
	// An app can omit its focused window while the original control
	// still identifies it. A conflicting app window must always win.
	if err := loadAX(); err != nil {
		t.Fatal(err)
	}
	attr, elementID := axAttribute, axElementID
	t.Cleanup(func() { axAttribute, axElementID = attr, elementID })
	axElementID = cfStringID
	macnative.Pool(func() {
		first, second := uintptr(macnative.String("first")), uintptr(macnative.String("second"))
		target := macReplacementTarget{focus: 1, window: first, valueRange: true}
		owner := first
		axAttribute = func(node uintptr, key objc.ID, out *uintptr) int32 {
			if node != target.focus || macnative.GoString(key) != "AXWindow" {
				return axAttributeUnsupported
			}
			*out = cfRetainAX(owner)
			return 0
		}
		ctx := WithAutomaticReplacement(t.Context())
		if !target.matchesWindow(ctx, 0, axNoValue) || target.matchesWindow(ctx, second, 0) || target.matchesWindow(ctx, 0, axCannotComplete) {
			t.Fatal("did not distinguish missing and conflicting window information")
		}
		owner = second
		if target.matchesWindow(ctx, 0, axNoValue) {
			t.Fatal("accepted a different owner window")
		}
	})
}
