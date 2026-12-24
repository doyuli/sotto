//go:build darwin

package selection

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"

	"sotto/internal/hotkey"
	"sotto/internal/macnative"
)

var (
	axApplication          func(int32) uintptr
	axSystemWide           func() uintptr
	axElementAtPosition    func(uintptr, float32, float32, *uintptr) int32
	axCount                func(uintptr, objc.ID, *int64) int32
	axAttribute            func(uintptr, objc.ID, *uintptr) int32
	axParameter            func(uintptr, objc.ID, uintptr, *uintptr) int32
	axTimeout              func(uintptr, float32) int32
	axPID                  func(uintptr, *int32) int32
	axValue                func(uintptr, uint32, unsafe.Pointer) bool
	axValueType            func(uintptr) uint32
	axElementID, axValueID func() uint64
	cfRelease              func(uintptr)
	cfTypeID               func(uintptr) uint64
	cfStringID             func() uint64
	cfBooleanAXID          func() uint64
)

var loadAX = sync.OnceValue(func() error {
	if _, err := macnative.Framework("AppKit"); err != nil {
		return err
	}
	if err := macnative.Bind("CoreFoundation",
		macnative.Symbol{Target: &cfRelease, Name: "CFRelease"},
		macnative.Symbol{Target: &cfRetainAX, Name: "CFRetain"},
		macnative.Symbol{Target: &cfTypeID, Name: "CFGetTypeID"},
		macnative.Symbol{Target: &cfStringID, Name: "CFStringGetTypeID"},
		macnative.Symbol{Target: &cfBooleanAXID, Name: "CFBooleanGetTypeID"}); err != nil {
		return err
	}
	return macnative.Bind("ApplicationServices",
		macnative.Symbol{Target: &axElementID, Name: "AXUIElementGetTypeID"}, macnative.Symbol{Target: &axValueID, Name: "AXValueGetTypeID"},
		macnative.Symbol{Target: &axSystemWide, Name: "AXUIElementCreateSystemWide"},
		macnative.Symbol{Target: &axElementAtPosition, Name: "AXUIElementCopyElementAtPosition"},
		macnative.Symbol{Target: &axApplication, Name: "AXUIElementCreateApplication"},
		macnative.Symbol{Target: &axCount, Name: "AXUIElementGetAttributeValueCount"},
		macnative.Symbol{Target: &axAttribute, Name: "AXUIElementCopyAttributeValue"},
		macnative.Symbol{Target: &axParameter, Name: "AXUIElementCopyParameterizedAttributeValue"},
		macnative.Symbol{Target: &axTimeout, Name: "AXUIElementSetMessagingTimeout"},
		macnative.Symbol{Target: &axPID, Name: "AXUIElementGetPid"},
		macnative.Symbol{Target: &axValue, Name: "AXValueGetValue"},
		macnative.Symbol{Target: &axValueType, Name: "AXValueGetType"})
})

type macSource struct {
	pid        int32
	generation uint64
	self       bool
}

func prepareMacSource() (s macSource) {
	s.pid, s.generation = macnative.FrontmostPID(), macnative.WorkspaceGeneration()
	s.self = s.pid == int32(os.Getpid())
	// A nonactivating panel may be key while the external app is frontmost.
	// Prepare runs on the UI thread before hiding our panels.
	mygo.RunOnMain(func() {
		macnative.Pool(func() {
			app := macnative.Class("NSApplication").Send(macnative.Sel("sharedApplication"))
			s.self = s.self || app.Send(macnative.Sel("keyWindow")) != 0
		})
	})
	return s
}

func (s macSource) check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.self {
		return ErrSelfWindow
	}
	if s.pid <= 0 || s.generation != macnative.WorkspaceGeneration() || s.pid != macnative.FrontmostPID() {
		return ErrSourceChanged
	}
	return nil
}

func macSelectionBundle(pid int32) (id string) {
	mygo.RunOnMain(func() {
		macnative.Pool(func() {
			app := macnative.Class("NSRunningApplication").Send(macnative.Sel("runningApplicationWithProcessIdentifier:"), pid)
			id = macnative.GoString(app.Send(macnative.Sel("bundleIdentifier")))
		})
	})
	return id
}

func prepare(shortcut string, protectClipboard bool, gesture *pointerGesture) (func(context.Context) (Selection, error), func(context.Context) error) {
	s := prepareMacSource()
	mainKey := hotkey.MacMainKeyCode(shortcut)
	read := func(ctx context.Context) (Selection, error) {
		logSelection(ctx, "event=source pid=%d self=%t", s.pid, s.self)
		policy, appID, err := gesture.sourcePolicy(ctx, func() string { return macSelectionBundle(s.pid) })
		if err != nil {
			return Selection{}, err
		}
		var target *macReplacementTarget
		if wantsReplacement(ctx) || gesture != nil {
			target = &macReplacementTarget{
				toolbar: gesture != nil,
			}
		}
		permission := func() error {
			if err := macnative.RequireAccessibility(gesture == nil); err != nil {
				return err
			}
			if err := loadCopy(); err != nil {
				return err
			}
			if secureInput() {
				return ErrProtectedSelection
			}
			return nil
		}
		native := func(ctx context.Context, policy *selectionPolicy) (Selection, error) {
			return readAX(ctx, s, target, gesture, policy)
		}
		fallback := func(ctx context.Context) (Selection, error) {
			if automatic(ctx) && (target == nil || target.disabled || target.readOnly) {
				return Selection{}, ErrNoSelection
			}
			return copyMacSelection(ctx, s, mainKey, protectClipboard)
		}
		sel, err := readMacSelection(ctx, policy, gesture, s.check, permission, native, fallback)
		sel.SourceAppID = appID
		if target == nil {
			return sel, err
		}
		if target.disabled || target.readOnly {
			sel.Editable = Denied
		}
		switch {
		case sel.Deferred != nil && (target.disabled || target.focus == 0 && target.window == 0):
			target.release()
			return Selection{}, ErrNoSelection
		case sel.Deferred != nil:
			sel.Replacement = target.deferSelection(s, sel.Deferred)
			sel.shortcut = &shortcutTarget{check: target.shortcutCheck(s)}
		case err == nil && sel.Text != "" && !target.disabled:
			target.copied = sel.Via == "clipboard"
			sel.Replacement = target.replacement(s, sel.Text)
			sel.shortcut = &shortcutTarget{check: target.shortcutCheck(s)}
		default:
			target.release()
		}
		return sel, err
	}
	return read, s.check
}

func readMacSelection(ctx context.Context, policy selectionPolicy, gesture *pointerGesture,
	check func(context.Context) error, permission func() error,
	read func(context.Context, *selectionPolicy) (Selection, error), copy func(context.Context) (Selection, error),
) (Selection, error) {
	if err := check(ctx); err != nil {
		return Selection{}, err
	}
	if err := permission(); err != nil {
		return Selection{}, err
	}
	sel, err := read(ctx, &policy)
	if err == nil && sel.Text != "" {
		if err := check(ctx); err != nil {
			sel.Replacement.Close()
			return Selection{}, err
		}
		return sel, nil
	}
	if err != nil && !errors.Is(err, ErrNoSelection) {
		return Selection{}, err
	}
	if err := check(ctx); err != nil {
		return Selection{}, err
	}
	if gesture != nil {
		down, up := gesture.downCursor, gesture.upCursor
		if !policy.canDefer(sel.surface, down, up) && !(policy.deferCopy && macWordGesture(sel.surface, down, up)) {
			return Selection{}, ErrNoSelection
		}
		sel.Deferred = &DeferredSelection{Read: copy}
		return sel, nil
	}
	if err := policy.checkCopy(ctx, sel.surface, cursorUnknown, cursorUnknown); err != nil {
		return Selection{}, err
	}
	return copy(ctx)
}

func grab(ctx context.Context) (Selection, error) { return Prepare("", false)(ctx) }
func grabUIA(ctx context.Context) (Selection, error) {
	s := prepareMacSource()
	if err := macnative.RequireAccessibility(true); err != nil {
		return Selection{}, err
	}
	policy := explicitSelection
	return readAX(ctx, s, nil, nil, &policy)
}

func grabClipboard(ctx context.Context) (Selection, error) {
	s := prepareMacSource()
	if err := macnative.RequireAccessibility(true); err != nil {
		return Selection{}, err
	}
	return copyMacSelection(ctx, s, -1, false)
}

const (
	axSelectionTimeout     = 250 * time.Millisecond
	axCannotComplete       = -25204
	axAttributeUnsupported = -25205
	axNoValue              = -25212
)

var axAdmission = make(nativeSlot, 1)

func readAX(ctx context.Context, s macSource, target *macReplacementTarget, passive *pointerGesture, policy *selectionPolicy) (sel Selection, err error) {
	started, outcome, hit := time.Now(), "miss", "focus"
	defer func() {
		switch {
		case err == nil:
			logSelection(ctx, "ax hit=%s elapsed=%s", hit, time.Since(started).Round(time.Millisecond))
		case errors.Is(err, ErrNoSelection):
			logSelection(ctx, "ax outcome=%s elapsed=%s", outcome, time.Since(started).Round(time.Millisecond))
		default:
			logSelection(ctx, "ax err=%v elapsed=%s", err, time.Since(started).Round(time.Millisecond))
		}
	}()
	if err := loadAX(); err != nil {
		return sel, err
	}
	if err := s.check(ctx); err != nil {
		return sel, err
	}
	if err := axAdmission.acquire(ctx, nativeReadWait); err != nil {
		if err == errNativeBusy {
			if passive != nil {
				return sel, errNativeBusy
			}
			outcome = "slot_busy"
			return sel, ErrNoSelection
		}
		return sel, err
	}
	defer axAdmission.release()
	if err := s.check(ctx); err != nil {
		return sel, err
	}
	macnative.Pool(func() {
		var hitSurface selectionSurface
		if passive != nil {
			// The system screenshot UI can leave the underlying app focused.
			// Hit-test the release point before accepting even its native text.
			var hitPID int32
			hitPID, hitSurface, err = macPointerSurface(ctx, passive.release)
			if err != nil {
				return
			}
			if hitPID > 0 && hitPID != s.pid && policyForApp(macSelectionBundle(hitPID)).skipRead(ctx) {
				err = ErrSourceChanged
				return
			}
		}
		sel.surface = hitSurface
		app := axApplication(s.pid)
		if app == 0 {
			err = ErrNoSelection
			return
		}
		defer cfRelease(app)
		if err = setAXSelectionTimeout(ctx, app); err != nil {
			return
		}
		focus, focusCode := copyAXElementAttribute(app, "AXFocusedUIElement")
		if target != nil {
			target.window, _ = copyAXElementAttribute(app, "AXFocusedWindow")
			if policy.deferCopy {
				if target.window != 0 && setAXSelectionTimeout(ctx, target.window) == nil {
					policy.deferCopy = macWordDocument(target.window)
				}
				target.writer = policy.deferCopy
			}
		}
		if focus == 0 {
			// Some keyboard-only editors expose a window but no focused child.
			// Keep the original window pinned for clipboard actions.
			if target != nil && target.toolbar && target.window != 0 && axAttributeMissing(focusCode) &&
				setAXSelectionTimeout(ctx, target.window) == nil {
				target.readOnly = !target.toolbarEditable(0)
			}
			err = ErrNoSelection
			return
		}
		defer cfRelease(focus)
		if err = setAXSelectionTimeout(ctx, focus); err != nil {
			return
		}
		if target != nil {
			target.focus = cfRetainAX(focus)
			enabled, known := macAXEnabled(focus)
			target.disabled = known && !enabled
		}
		var span axTextRange
		sel, err = readAXElementSelection(ctx, focus, &outcome, &span, policy.deferCopy)
		// A subsequent clipboard read must not authorize editing a different range.
		if target != nil && (err == nil || automatic(ctx) || target.toolbar || target.writer) {
			target.span = span
		}
		// Ancestor text can be translated but does not identify the focused
		// edit target. A native miss can still lead to a successful Copy.
		focusedText := err == nil
		if err == errTrySelectionParent {
			hit = "ancestor"
			sel, err = readAXParents(ctx, focus, s.pid, &outcome)
		}
		if target != nil && !target.disabled && ctx.Err() == nil {
			target.readOnly = (!focusedText && err == nil) || !target.toolbarEditable(focus)
		}
		if passive != nil && target != nil && !target.readOnly && !target.disabled && (err == nil || errors.Is(err, ErrNoSelection)) {
			menuCtx, cancel := context.WithTimeout(ctx, 40*time.Millisecond)
			if menu := findMacPasteMenu(menuCtx, app); menu != 0 {
				if enabled, known := macAXEnabled(menu); known {
					sel.Paste = Allowed
					if !enabled {
						sel.Paste = Denied
					}
				}
				cfRelease(menu)
			}
			cancel()
		}
		if err == nil && outcome == "range" {
			hit = "range"
		}
		if policy.needsSurface() && sel.surface != surfaceCaret && errors.Is(err, ErrNoSelection) && ctx.Err() == nil {
			sel.surface = macSelectionSurface(ctx, focus, span, hitSurface)
		}
	})
	if sourceErr := s.check(ctx); sourceErr != nil {
		return Selection{}, sourceErr
	}
	return sel, err
}

// Give parent traversal its own budget before falling back to copy.
func readAXParents(ctx context.Context, focus uintptr, pid int32, outcome *string) (Selection, error) {
	ctx, cancel := context.WithTimeout(ctx, axSelectionTimeout)
	defer cancel()
	sel, err := readSelectionParents(ctx, focus, 16, func(ctx context.Context, node uintptr) (Selection, error) {
		return readAXElementSelection(ctx, node, outcome, nil, false)
	}, func(node uintptr) uintptr {
		return axSelectionParent(ctx, node, pid)
	}, cfRelease)
	if err == context.DeadlineExceeded || ctx.Err() == context.DeadlineExceeded && err == errTrySelectionParent {
		*outcome = "timeout"
		return Selection{}, ErrNoSelection
	}
	if err == errTrySelectionParent {
		return Selection{}, ErrNoSelection
	}
	return sel, err
}

// The caller holds axAdmission. The system-wide timeout affects this
// entire process, so reset it before querying attributes on any element.
func macPointerSurface(ctx context.Context, point mygo.Point) (int32, selectionSurface, error) {
	ctx, cancel := context.WithTimeout(ctx, axSelectionTimeout)
	defer cancel()
	system := axSystemWide()
	if system == 0 {
		return 0, surfaceUnknown, ErrSourceChanged
	}
	defer cfRelease(system)
	if err := setAXSelectionTimeout(ctx, system); err != nil {
		return 0, surfaceUnknown, err
	}
	// MyGo and AX use the same top-left origin for global screen points.
	var node uintptr
	code := axElementAtPosition(system, float32(point.X), float32(point.Y), &node)
	reset := axTimeout(system, 0)
	if node != 0 {
		defer cfRelease(node)
	}
	if reset != 0 {
		return 0, surfaceUnknown, fmt.Errorf("reset AX messaging timeout: %d", reset)
	}
	if err := ctx.Err(); err != nil {
		return 0, surfaceUnknown, err
	}
	if code == axCannotComplete {
		return 0, surfaceUnknown, fmt.Errorf("AX pointer hit test: %d", code)
	}
	if code != 0 || node == 0 {
		return 0, surfaceUnknown, nil
	}
	var pid int32
	if axPID(node, &pid) != 0 {
		return 0, surfaceUnknown, ErrSourceChanged
	}
	if err := setAXSelectionTimeout(ctx, node); err != nil {
		return pid, surfaceUnknown, err
	}
	role, code := axStringAttribute(node, "AXRole")
	if code == axCannotComplete {
		return pid, surfaceUnknown, fmt.Errorf("AX pointer role: %d", code)
	}
	return pid, macControlSurface(role), ctx.Err()
}

// The caller owns the returned element reference.
func copyAXElementAttribute(node uintptr, attribute string) (uintptr, int32) {
	var value uintptr
	code := axAttribute(node, macnative.String(attribute), &value)
	if value != 0 {
		if code == 0 && cfTypeID(value) == axElementID() {
			return value, code
		}
		cfRelease(value)
	}
	return 0, code
}

func axAttributeMissing(code int32) bool {
	return code == axAttributeUnsupported || code == axNoValue
}

func macAXEnabled(node uintptr) (enabled, known bool) {
	enabled, code := macAXBoolean(node, "AXEnabled")
	return enabled, code == 0
}

func macAXBoolean(node uintptr, attribute string) (bool, int32) {
	var value uintptr
	code := axAttribute(node, macnative.String(attribute), &value)
	if value != 0 {
		defer cfRelease(value)
		if code == 0 && cfTypeID(value) == cfBooleanAXID() {
			return objc.Send[bool](objc.ID(value), macnative.Sel("boolValue")), 0
		}
	}
	if code == 0 {
		code = axNoValue
	}
	return false, code
}

// A custom container can report selected rows without exposing text.
// Count the objects without copying a potentially large AX array.
func macSelectionSurface(ctx context.Context, node uintptr, span axTextRange, hit selectionSurface) selectionSurface {
	if hit == surfaceObject {
		return surfaceObject
	}
	if span.length > 0 {
		return surfaceText
	}
	probe, cancel := context.WithTimeout(ctx, axSelectionTimeout)
	defer cancel()
	// Unsupported attributes are common in editors. A timeout can instead
	// hide selected objects, so it must not authorize automatic copy.
	role, code := axStringAttribute(node, "AXRole")
	if code == axCannotComplete || probe.Err() != nil {
		return surfaceProbeFailed
	}
	if surface := macControlSurface(role); surface != surfaceUnknown {
		return surface
	}
	if setAXSelectionTimeout(probe, node) != nil {
		return surfaceProbeFailed
	}
	selected, code := macAXBoolean(node, "AXSelected")
	if code == axCannotComplete || probe.Err() != nil {
		return surfaceProbeFailed
	}
	if selected {
		logSelection(ctx, "ax object=selected")
		return surfaceObject
	}
	for _, name := range []string{"AXSelectedRows", "AXSelectedChildren"} {
		if setAXSelectionTimeout(probe, node) != nil {
			return surfaceProbeFailed
		}
		var count int64
		code := axCount(node, macnative.String(name), &count)
		if code == axCannotComplete || probe.Err() != nil {
			return surfaceProbeFailed
		}
		if code == 0 && count > 0 {
			logSelection(ctx, "ax object=%s", name)
			return surfaceObject
		}
	}
	// A generic focus container must not erase a text hit under the pointer.
	return hit
}

// AX messaging timeouts belong to individual element references.
func setAXSelectionTimeout(ctx context.Context, node uintptr) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	timeout := axSelectionTimeout
	if deadline, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline))
	}
	if timeout <= 0 {
		return context.DeadlineExceeded
	}
	if code := axTimeout(node, float32(timeout.Seconds())); code != 0 {
		return fmt.Errorf("AX messaging timeout: %d", code)
	}
	return nil
}

// A focused link may omit selected text that its containing document exposes.
func axSelectionParent(ctx context.Context, node uintptr, pid int32) uintptr {
	var parent uintptr
	if axAttribute(node, macnative.String("AXParent"), &parent) != 0 || parent == 0 {
		return 0
	}
	var owner int32
	if cfTypeID(parent) == axElementID() && axPID(parent, &owner) == 0 && owner > 0 && setAXSelectionTimeout(ctx, parent) == nil &&
		(owner == pid || sameAXWindow(node, parent)) {
		// Window and application nodes can aggregate unrelated selections.
		role, _ := axStringAttribute(parent, "AXRole")
		if role != "" && role != "AXWindow" && role != "AXApplication" {
			return parent
		}
	}
	cfRelease(parent)
	return 0
}

func sameAXWindow(node, parent uintptr) bool {
	if loadAXReplacement() != nil {
		return false
	}
	window, _ := copyAXElementAttribute(node, "AXWindow")
	if window == 0 {
		return false
	}
	defer cfRelease(window)
	other, _ := copyAXElementAttribute(parent, "AXWindow")
	if other == 0 {
		return false
	}
	defer cfRelease(other)
	return cfEqualAX(window, other)
}

func axStringAttribute(node uintptr, attribute string) (string, int32) {
	var value uintptr
	code := axAttribute(node, macnative.String(attribute), &value)
	if code != 0 || value == 0 {
		return "", code
	}
	defer cfRelease(value)
	if cfTypeID(value) != cfStringID() {
		return "", code
	}
	return macnative.GoString(objc.ID(value)), code
}

type axTextRange struct {
	location, length int64
}

// The caller owns the returned AXValue. A valid zero-length range is a
// caret, which replacement must distinguish from an unavailable attribute.
func copyAXSelectedRange(node uintptr) (uintptr, axTextRange) {
	var value uintptr
	code := axAttribute(node, macnative.String("AXSelectedTextRange"), &value)
	if value == 0 {
		return 0, axTextRange{}
	}
	var span axTextRange
	if code == 0 && cfTypeID(value) == axValueID() && axValueType(value) == axRangeValueType &&
		axValue(value, axRangeValueType, unsafe.Pointer(&span)) && span.location >= 0 && span.length >= 0 {
		return value, span
	}
	cfRelease(value)
	return 0, axTextRange{}
}

func axSelectedRange(node uintptr) (axTextRange, bool) {
	value, span := copyAXSelectedRange(node)
	if value != 0 {
		cfRelease(value)
	}
	return span, value != 0
}

func readAXElementSelection(ctx context.Context, node uintptr, outcome *string, span *axTextRange, writer bool) (Selection, error) {
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	if subrole, _ := axStringAttribute(node, "AXSubrole"); subrole == "AXSecureTextField" {
		return Selection{}, ErrProtectedSelection
	}
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	text, code := axStringAttribute(node, "AXSelectedText")
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	if code != 0 && !axAttributeMissing(code) {
		*outcome = "miss"
		return Selection{}, ErrNoSelection
	}
	value, r := copyEditorRange(node, writer)
	if value != 0 {
		defer cfRelease(value)
	}
	if value != 0 && r.length == 0 {
		// Automatic writes must respect a caret even on an ancestor. During
		// passive reads a generic container can expose a placeholder range.
		if automatic(ctx) {
			return Selection{surface: surfaceCaret}, ErrNoSelection
		}
		if span != nil && text == "" {
			role, _ := axStringAttribute(node, "AXRole")
			if writer || macControlSurface(role) == surfaceText {
				return Selection{surface: surfaceCaret}, ErrNoSelection
			}
		}
	}
	if text == "" && r.length > 0 {
		var err error
		text, err = axTextForSelection(ctx, node, value, r, writer)
		if err != nil {
			return Selection{}, err
		}
		if text != "" {
			*outcome = "range"
		}
	}
	if span != nil && r.length > 0 {
		*span = r
	}
	if text != "" {
		sel := Selection{Text: text, Via: "ax"}
		if r.length > 0 {
			sel.Rect, sel.HasRect = axSelectionBounds(node, value)
		}
		return sel, nil
	}
	if code != 0 {
		*outcome = "attribute_missing"
		return Selection{}, errTrySelectionParent
	}
	// An explicit empty selection can be an insertion point. Keep the
	// existing copy fallback instead of taking an unrelated parent range.
	*outcome = "empty"
	return Selection{}, ErrNoSelection
}

// AXStringForRange reads the requested offsets even if they are no longer
// selected. Check for a changed range before accepting text or trying copy.
func axTextForSelection(ctx context.Context, node, span uintptr, expected axTextRange, writer bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var value uintptr
	code := axParameter(node, macnative.String("AXStringForRange"), span, &value)
	if value != 0 {
		defer cfRelease(value)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var text string
	if code == 0 && value != 0 && cfTypeID(value) == cfStringID() {
		text = macnative.GoString(objc.ID(value))
	} else if writer && axAttributeMissing(code) {
		// Writer can expose the backing string without AXStringForRange.
		if contents, code := axStringAttribute(node, "AXValue"); code == 0 {
			// Do not retain the document in the selection or translation history.
			selected, _ := macAXValueRange(contents, expected)
			text = strings.Clone(selected)
		}
	}
	current, ok := axSelectedRange(node)
	// Losing a previously observed range cannot authorize copying the
	// newly focused element, even when the PID has not changed.
	if !ok || current != expected {
		return "", ErrSourceChanged
	}
	if int64(utf16Length(text)) != expected.length {
		return "", nil
	}
	return text, nil
}

func axSelectionBounds(node, span uintptr) (Rect, bool) {
	var bounds uintptr
	if axParameter(node, macnative.String("AXBoundsForRange"), span, &bounds) != 0 || bounds == 0 {
		return Rect{}, false
	}
	defer cfRelease(bounds)
	var r macnative.Rect
	if cfTypeID(bounds) == axValueID() && axValueType(bounds) == 3 && axValue(bounds, 3, unsafe.Pointer(&r)) &&
		r.Size.Width > 0 && r.Size.Height > 0 && math.Abs(r.Origin.X) <= 1<<30 && math.Abs(r.Origin.Y) <= 1<<30 &&
		r.Size.Width <= 1<<30 && r.Size.Height <= 1<<30 {
		return Rect{int(math.Round(r.Origin.X)), int(math.Round(r.Origin.Y)), int(math.Round(r.Size.Width)), int(math.Round(r.Size.Height))}, true
	}
	return Rect{}, false
}

const macControlModifier = 1 << 18

// CapturePrimaryPress is sampled on the UI thread before deferring a blur.
func CapturePrimaryPress() PrimaryPress {
	events := macnative.Class("NSEvent")
	if events.Send(macnative.Sel("pressedMouseButtons"))&1 != 0 &&
		events.Send(macnative.Sel("modifierFlags"))&macControlModifier == 0 {
		return PrimaryPress{At: time.Now(), Point: mygo.Screen.CursorScreenPoint()}
	}
	return PrimaryPress{}
}

func WatchWindowLeave(handle uintptr, changed func(PrimaryPress)) (stop func(), err error) {
	var global, local, activation func()
	mygo.RunOnMain(func() {
		const leftMouseDown = 1
		const mask uint64 = 1<<leftMouseDown | 1<<3 | 1<<25
		notify := func(event objc.ID) {
			var press PrimaryPress
			if event.Send(macnative.Sel("type")) == leftMouseDown &&
				event.Send(macnative.Sel("modifierFlags"))&macControlModifier == 0 {
				press = PrimaryPress{At: time.Now(), Point: mygo.Screen.CursorScreenPoint()}
			}
			go changed(press)
		}
		global, err = macnative.Monitor(mask, false, notify)
		if err != nil {
			return
		}
		local, err = macnative.Monitor(mask, true, func(event objc.ID) {
			hit := event.Send(macnative.Sel("window"))
			if hit != 0 && !macnative.MenuWindow(hit) && !macnative.WindowContains(objc.ID(handle), hit) {
				notify(event)
			}
		})
		if err != nil {
			global()
			return
		}
		activation, err = macnative.WatchActivation(func() { go changed(PrimaryPress{}) })
		if err != nil {
			global()
			local()
		}
	})
	if err != nil {
		return nil, err
	}
	return sync.OnceFunc(func() { mygo.RunOnMain(func() { global(); local(); activation() }) }), nil
}

func WindowOwnsForeground(handle uintptr) bool {
	var owns bool
	mygo.RunOnMain(func() {
		app := macnative.Class("NSApplication").Send(macnative.Sel("sharedApplication"))
		key := app.Send(macnative.Sel("keyWindow"))
		owns = macnative.WindowContains(objc.ID(handle), key) || macnative.MenuWindow(key)
	})
	return owns
}

// Like Windows UIA, only an explicit read-only result rules out editing.
// Neither the role nor a missing AX setter tells us whether Paste works.
func (target *macReplacementTarget) toolbarEditable(focus uintptr) bool {
	if focus == 0 {
		if target.focus != 0 || target.window == 0 {
			return false
		}
		focus = target.window
		if enabled, known := macAXEnabled(focus); known && !enabled {
			return false
		}
	} else if role, _ := axStringAttribute(focus, "AXRole"); role == "AXWindow" {
		// A window standing in for a control must be the captured window.
		if target.window == 0 || loadAXReplacement() != nil || !cfEqualAX(target.window, focus) {
			return false
		}
	}
	editable, code := macAXBoolean(focus, "AXEditable")
	return code != 0 || editable
}
