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
	cfRetainAX             func(uintptr) uintptr
	cfEqualAX              func(uintptr, uintptr) bool
	cfTypeID               func(uintptr) uint64
	cfStringID             func() uint64
	cfStringLength         func(uintptr) int64
	cfStringSubstring      func(uintptr, uintptr, axTextRange) uintptr
	cfBooleanAXID          func() uint64
	cfArrayAXID            func() uint64
)

var loadCoreFoundation = sync.OnceValue(func() error {
	return macnative.Bind("CoreFoundation",
		macnative.Symbol{Target: &cfRelease, Name: "CFRelease"},
		macnative.Symbol{Target: &cfRetainAX, Name: "CFRetain"},
		macnative.Symbol{Target: &cfEqualAX, Name: "CFEqual"},
		macnative.Symbol{Target: &cfTypeID, Name: "CFGetTypeID"},
		macnative.Symbol{Target: &cfStringID, Name: "CFStringGetTypeID"},
		macnative.Symbol{Target: &cfStringLength, Name: "CFStringGetLength"},
		macnative.Symbol{Target: &cfStringSubstring, Name: "CFStringCreateWithSubstring"},
		macnative.Symbol{Target: &cfBooleanAXID, Name: "CFBooleanGetTypeID"},
		macnative.Symbol{Target: &cfArrayAXID, Name: "CFArrayGetTypeID"})
})

var loadAX = sync.OnceValue(func() error {
	if _, err := macnative.Framework("AppKit"); err != nil {
		return err
	}
	if err := loadCoreFoundation(); err != nil {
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
		// Explicit shortcuts skip passive app policy, but replacement still
		// needs the editor's range handling at acquisition and verification.
		if gesture == nil && wantsReplacement(ctx) {
			appID = macSelectionBundle(s.pid)
		}
		var target *macReplacementTarget
		if wantsReplacement(ctx) || gesture != nil {
			target = &macReplacementTarget{
				toolbar:  gesture != nil,
				terminal: macTerminalApp(appID),
			}
		}
		permission := func() error {
			if err := macnative.RequireAccessibility(gesture == nil); err != nil {
				return err
			}
			if err := loadClipboardEvents(); err != nil {
				return err
			}
			if secureInput() {
				return ErrProtectedSelection
			}
			return nil
		}
		native := func(ctx context.Context) (Selection, error) {
			return readAX(ctx, s, target, gesture, appID, policy.needsSurface())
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
			sel.EditBlocked = true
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
	read func(context.Context) (Selection, error), copy func(context.Context) (Selection, error),
) (Selection, error) {
	if err := check(ctx); err != nil {
		return Selection{}, err
	}
	if err := permission(); err != nil {
		return Selection{}, err
	}
	sel, err := read(ctx)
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
	var down, up cursorShape
	if gesture != nil {
		down, up = gesture.downCursor, gesture.upCursor
	}
	return policy.afterNativeMiss(ctx, sel, down, up, copy)
}

func grab(ctx context.Context) (Selection, error) { return Prepare("", false)(ctx) }
func grabUIA(ctx context.Context) (Selection, error) {
	s := prepareMacSource()
	if err := macnative.RequireAccessibility(true); err != nil {
		return Selection{}, err
	}
	return readAX(ctx, s, nil, nil, "", false)
}

func grabClipboard(ctx context.Context) (Selection, error) {
	s := prepareMacSource()
	if err := macnative.RequireAccessibility(true); err != nil {
		return Selection{}, err
	}
	return copyMacSelection(ctx, s, -1, false)
}

const (
	axSelectionTimeout                  = 250 * time.Millisecond
	axCannotComplete                    = -25204
	axAttributeUnsupported              = -25205
	axParameterizedAttributeUnsupported = -25213
	axNoValue                           = -25212
)

var axAdmission = make(nativeSlot, 1)

func readAX(ctx context.Context, s macSource, target *macReplacementTarget, passive *pointerGesture, appID string, needsSurface bool) (sel Selection, err error) {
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
		var pointer macPointerHit
		if passive != nil {
			// The system screenshot UI can leave the underlying app focused.
			// Hit-test the release point before accepting even its native text.
			pointer, err = macPointerSurface(ctx, passive.release)
			if err != nil {
				return
			}
			if pointer.node != 0 {
				defer cfRelease(pointer.node)
			}
			if pointer.pid > 0 && pointer.pid != s.pid && policyForApp(macSelectionBundle(pointer.pid)).skipRead(ctx) {
				err = ErrSourceChanged
				return
			}
		}
		sel.surface = pointer.surface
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
		editor := standardEditor
		if target != nil {
			target.window, _ = copyAXElementAttribute(app, "AXFocusedWindow")
			editor = resolveMacEditor(ctx, appID, target.window)
			target.editor = editor
		}
		if focus == 0 {
			if pointer.surface == surfaceContainer {
				sel.surface = surfaceObject
			}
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
		var focused macAXSelection
		sel, err = editor.readSelection(ctx, focus, &outcome, &focused)
		// A subsequent clipboard read must not authorize editing a different range.
		if target != nil && (err == nil || target.toolbar || editor.requiresSource(ctx)) {
			target.span, target.valueRange = focused.span, focused.valueRead == valueSelected
		}
		// Ancestor text can be translated but does not identify the focused
		// edit target. A native miss can still lead to a successful Copy.
		focusedText := err == nil
		if err == errTrySelectionParent {
			hit = "ancestor"
			sel, err = readAXParents(ctx, focus, s.pid, &outcome)
		}
		if target != nil && !target.disabled && ctx.Err() == nil {
			if target.valueRange {
				// The value reader already checked the control's editability.
				target.readOnly = sel.EditBlocked || !target.matchesControl(focus, true)
			} else {
				target.readOnly = sel.EditBlocked || (!focusedText && err == nil) || !target.toolbarEditable(focus)
			}
		}
		if err == nil && outcome == "range" {
			hit = "range"
		}
		if needsSurface && sel.surface != surfaceCaret && errors.Is(err, ErrNoSelection) && ctx.Err() == nil {
			sel.surface = target.deferredSurface(ctx, focus, focused, pointer, passive)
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
		return standardEditor.readSelection(ctx, node, outcome, nil)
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

type macPointerHit struct {
	pid     int32
	node    uintptr
	role    string
	surface selectionSurface
}

func (hit macPointerHit) matches(focus uintptr) bool {
	return hit.node != 0 && focus != 0 && cfEqualAX(hit.node, focus)
}

// Only treat a zero range as unavailable for this exact container and
// gesture. A real insertion point can also be at offset zero.
func (target *macReplacementTarget) deferredSurface(ctx context.Context, focus uintptr, current macAXSelection, hit macPointerHit, gesture *pointerGesture) selectionSurface {
	surface := macSelectionSurface(ctx, focus, current.span, hit)
	if !current.hasSpan || current.span.length > 0 || surface == surfaceObject || surface == surfaceProbeFailed {
		return surface
	}
	if target == nil || gesture == nil || current.span.location != 0 ||
		gesture.downCursor != cursorText || gesture.upCursor != cursorText ||
		(hit.role != "AXGroup" && hit.role != "AXCell") || !hit.matches(focus) {
		return surfaceCaret
	}
	target.placeholderRole = hit.role
	return surface
}

// The caller holds axAdmission and owns the returned node. The system-wide
// timeout affects this process, so reset it before querying any element.
func macPointerSurface(ctx context.Context, point mygo.Point) (macPointerHit, error) {
	ctx, cancel := context.WithTimeout(ctx, axSelectionTimeout)
	defer cancel()
	system := axSystemWide()
	if system == 0 {
		return macPointerHit{}, ErrSourceChanged
	}
	defer cfRelease(system)
	if err := setAXSelectionTimeout(ctx, system); err != nil {
		return macPointerHit{}, err
	}
	// MyGo and AX use the same top-left origin for global screen points.
	var node uintptr
	code := axElementAtPosition(system, float32(point.X), float32(point.Y), &node)
	reset := axTimeout(system, 0)
	defer func() {
		if node != 0 {
			cfRelease(node)
		}
	}()
	if reset != 0 {
		return macPointerHit{}, fmt.Errorf("reset AX messaging timeout: %d", reset)
	}
	if err := ctx.Err(); err != nil {
		return macPointerHit{}, err
	}
	if code == axCannotComplete {
		return macPointerHit{}, fmt.Errorf("AX pointer hit test: %d", code)
	}
	if code != 0 || node == 0 {
		return macPointerHit{}, nil
	}
	var pid int32
	if axPID(node, &pid) != 0 {
		return macPointerHit{}, ErrSourceChanged
	}
	if err := setAXSelectionTimeout(ctx, node); err != nil {
		return macPointerHit{}, err
	}
	role, code := axStringAttribute(node, "AXRole")
	if code == axCannotComplete {
		return macPointerHit{}, fmt.Errorf("AX pointer role: %d", code)
	}
	if err := ctx.Err(); err != nil {
		return macPointerHit{}, err
	}
	hit := macPointerHit{pid: pid, node: node, role: role, surface: macControlSurface(role)}
	node = 0 // Transfer ownership to the caller for comparison with focus.
	return hit, nil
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
func macSelectionSurface(ctx context.Context, node uintptr, span axTextRange, hit macPointerHit) selectionSurface {
	if hit.surface == surfaceObject || hit.surface == surfaceContainer && !hit.matches(node) {
		return surfaceObject
	}
	if span.length > 0 && hit.surface != surfaceContainer {
		return surfaceTextRange
	}
	probe, cancel := context.WithTimeout(ctx, axSelectionTimeout)
	defer cancel()
	// Unsupported attributes are common in editors. A timeout can instead
	// hide selected objects, so it must not authorize automatic copy.
	role, code := axStringAttribute(node, "AXRole")
	if code == axCannotComplete || probe.Err() != nil {
		return surfaceProbeFailed
	}
	surface := macControlSurface(role)
	if hit.role == "AXGroup" && role != hit.role && hit.matches(node) {
		return surfaceObject
	}
	if surface == surfaceContainer || hit.surface == surfaceContainer {
		if surface != hit.surface || role != hit.role {
			return surfaceObject
		}
		if span.length > 0 {
			surface = surfaceTextRange
		}
	} else if surface != surfaceUnknown {
		return surface
	} else {
		// A generic focus container must not erase a text hit under the pointer.
		surface = hit.surface
	}
	if result := macObjectProbe(probe, node); result != surfaceUnknown {
		return result
	}
	return surface
}

func macObjectProbe(probe context.Context, node uintptr) selectionSurface {
	if setAXSelectionTimeout(probe, node) != nil {
		return surfaceProbeFailed
	}
	selected, code := macAXBoolean(node, "AXSelected")
	if code == axCannotComplete || probe.Err() != nil {
		return surfaceProbeFailed
	}
	if selected {
		logSelection(probe, "ax object=selected")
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
			logSelection(probe, "ax object=%s", name)
			return surfaceObject
		}
	}
	return surfaceUnknown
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

// Retry only a transient text read. The caller still verifies the range and
// source before using the result. Never retry a write with an ambiguous reply.
func axSelectionString(ctx context.Context, node uintptr, attribute string, span *axTextRange) (string, int32) {
	text, code := axStringSlice(node, attribute, span)
	if code == axCannotComplete && ctx.Err() == nil {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) >= axSelectionTimeout {
			return axStringSlice(node, attribute, span)
		}
	}
	return text, code
}

func axStringAttribute(node uintptr, attribute string) (string, int32) {
	return axStringSlice(node, attribute, nil)
}

func axStringSlice(node uintptr, attribute string, span *axTextRange) (string, int32) {
	var value uintptr
	code := axAttribute(node, macnative.String(attribute), &value)
	if value == 0 {
		return "", code
	}
	defer cfRelease(value)
	if code != 0 || cfTypeID(value) != cfStringID() {
		return "", code
	}
	if span != nil {
		return macAXValueRange(value, *span), code
	}
	return macnative.GoString(objc.ID(value)), code
}

// AX and CFString both use UTF-16 offsets. Slice before converting to UTF-8
// so a short selection never copies or scans the entire document in Go.
func macAXValueRange(value uintptr, span axTextRange) string {
	if span.location < 0 || span.length <= 0 || span.location > cfStringLength(value)-span.length {
		return ""
	}
	part := cfStringSubstring(0, value, span)
	if part == 0 {
		return ""
	}
	defer cfRelease(part)
	return macnative.GoString(objc.ID(part))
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

func (editor macEditor) readSelection(ctx context.Context, node uintptr, outcome *string, focused *macAXSelection) (Selection, error) {
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	if subrole, _ := axStringAttribute(node, "AXSubrole"); subrole == "AXSecureTextField" {
		return Selection{}, ErrProtectedSelection
	}
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	text, code := axSelectionString(ctx, node, "AXSelectedText", nil)
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	if code != 0 && !axAttributeMissing(code) {
		*outcome = "miss"
		return Selection{}, ErrNoSelection
	}
	value, r := editor.copyRange(node)
	if value != 0 {
		defer cfRelease(value)
	}
	if value != 0 && r.length == 0 {
		// Automatic writes must respect a caret even on an ancestor. During
		// passive reads a generic container can expose a placeholder range.
		if automatic(ctx) {
			return Selection{surface: surfaceCaret}, ErrNoSelection
		}
		if focused != nil && text == "" {
			role, _ := axStringAttribute(node, "AXRole")
			if editor.isCaret(role) {
				return Selection{surface: surfaceCaret}, ErrNoSelection
			}
		}
	}
	var valueRead macValueRead
	if text == "" && r.length > 0 {
		var err error
		text, valueRead, err = editor.textForSelection(ctx, node, value, r)
		if err != nil {
			return Selection{}, err
		}
		if text != "" {
			*outcome = "range"
		}
	}
	if focused != nil {
		*focused = macAXSelection{span: r, hasSpan: value != 0, text: text, valueRead: valueRead}
	}
	if text != "" {
		sel := Selection{Text: text, Via: "ax", EditBlocked: valueRead == valueSelected && !macAXValueEditable(node)}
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
func (editor macEditor) textForSelection(ctx context.Context, node, span uintptr, expected axTextRange) (text string, valueRead macValueRead, err error) {
	if err := ctx.Err(); err != nil {
		return "", noValueRead, err
	}
	var value uintptr
	code := axParameter(node, macnative.String("AXStringForRange"), span, &value)
	if value != 0 {
		defer cfRelease(value)
	}
	if err := ctx.Err(); err != nil {
		return "", noValueRead, err
	}
	if code == 0 && value != 0 && cfTypeID(value) == cfStringID() {
		text = macnative.GoString(objc.ID(value))
	} else if axAttributeMissing(code) || code == axParameterizedAttributeUnsupported {
		text, valueRead = editor.rangeFallback(ctx, node, expected)
	}
	current, ok := axSelectedRange(node)
	if err := ctx.Err(); err != nil {
		return "", noValueRead, err
	}
	// Losing the range must not trigger Copy on a newly focused control.
	if !ok || current != expected {
		return "", noValueRead, ErrSourceChanged
	}
	if valueRead != valueMissing && int64(utf16Length(text)) != expected.length {
		return "", noValueRead, nil
	}
	return text, valueRead, nil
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

// A terminal can paste at a prompt unrelated to the selected output.
func macTerminalApp(id string) bool {
	switch strings.ToLower(id) {
	case "com.apple.terminal", "com.googlecode.iterm2", "com.mitchellh.ghostty",
		"com.github.wez.wezterm", "org.alacritty", "net.kovidgoyal.kitty",
		"dev.warp.warp-stable", "co.zeit.hyper", "org.tabby":
		return true
	}
	return false
}

// An IDE can host both a normal editor and a terminal. Scope the exception
// to the focused xterm.js control when the web view exposes its DOM classes.
func macEmbeddedTerminal(node uintptr) bool {
	var classes uintptr
	code := axAttribute(node, macnative.String("AXDOMClassList"), &classes)
	if classes == 0 {
		return false
	}
	defer cfRelease(classes)
	if code != 0 || cfTypeID(classes) != cfArrayAXID() {
		return false
	}
	for _, item := range macnative.Items(objc.ID(classes)) {
		if cfTypeID(uintptr(item)) == cfStringID() {
			switch macnative.GoString(item) {
			case "xterm", "xterm-helper-textarea", "xterm-accessibility", "xterm-screen":
				return true
			}
		}
	}
	return false
}

// An editor can accept Paste even if neither text attribute has an AX setter.
// Missing metadata is different from a failed request or explicit read-only text.
func macAXValueEditable(node uintptr) bool {
	editable, code := macAXBoolean(node, "AXEditable")
	return axAttributeMissing(code) || code == 0 && editable
}

func (target *macReplacementTarget) toolbarEditable(focus uintptr) bool {
	if focus == 0 {
		if target.focus != 0 || target.window == 0 {
			return false
		}
		focus = target.window
		if enabled, known := macAXEnabled(focus); known && !enabled {
			return false
		}
	} else if !target.matchesControl(focus, target.valueRange) {
		return false
	}
	if target.valueRange {
		return macAXValueEditable(focus)
	}
	// Custom editors can accept Paste without exposing a writable AX attribute.
	editable, code := macAXBoolean(focus, "AXEditable")
	return code != 0 || editable
}

func (target *macReplacementTarget) matchesControl(focus uintptr, valueRange bool) bool {
	role, _ := axStringAttribute(focus, "AXRole")
	if role == "AXWindow" && (target.window == 0 || !cfEqualAX(target.window, focus)) {
		return false
	}
	// Only the AXValue fallback newly admits controls without AXEditable.
	// Leave native text and clipboard-only selections on their existing path.
	if !valueRange {
		return true
	}
	// Keep search fields usable in terminal apps.
	if target.terminal && role != "AXTextField" {
		return false
	}
	switch role {
	case "AXTextArea", "AXTextField", "AXWebArea":
		return !macEmbeddedTerminal(focus)
	}
	return true
}
