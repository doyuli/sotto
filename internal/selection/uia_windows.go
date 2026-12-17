//go:build windows

package selection

import (
	"context"
	"errors"
	"fmt"
	"log"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/go-ole/go-ole"
)

// The UI Automation path: read the focused element or a containing
// element that exposes its TextPattern selection. Zero side effects — nothing touches the clipboard — and it
// names the selection's rectangle, which the clipboard path cannot.
//
// A frozen target app blocks the COM call, so every grab runs on a fresh
// MTA thread with a timeout that abandons it: a stuck call then costs
// one goroutine, not the app. The calls also go one at a time — two
// concurrent calls into the same provider, a timed-out grab's abandoned
// call and the next grab's fresh one, can hang each other — and
// consecutive timeouts open a circuit breaker that skips UIA for a
// while, so a bad neighbor does not add 800ms to every grab.

const (
	// Chromium UIA answers slowly on its first call, when the accessibility
	// tree is still warming up; 600ms timed out on grabs that would land.
	uiaTimeout         = 800 * time.Millisecond
	uiaBreakerAfter    = 3
	uiaBreakerCooldown = 60 * time.Second
	// How long a grab queues for the UIA slot before giving up on it. A
	// short wait rides out the normal overlap — the previous call just
	// finishing — but a call stuck inside the provider holds the slot
	// for good, and the clipboard beats queueing behind it.
	uiaBusyWait = 150 * time.Millisecond
)

// The internal outcomes grabUIA reports to Grab.
var (
	errUIAMiss           = errors.New("uia: no text pattern or selection")
	errUIASkipped        = errors.New("uia: skipped (breaker open or a call in flight)")
	errUIATimeout        = errors.New("uia: timeout")
	errUIAPatternMissing = fmt.Errorf("uia: text pattern unavailable: %w", errUIAMiss)
	errUIAEmpty          = fmt.Errorf("uia: no selection ranges: %w", errUIAMiss)
)

// Vtable slots, counted from UIAutomationClient.h's interface orders
// (IUnknown's three first).
const (
	vtblRelease                    = 2
	vtblUiaGetFocusedElement       = 8
	vtblUiaGetRawViewWalker        = 16
	vtblWalkerGetParentElement     = 3
	vtblElementGetRuntimeID        = 4
	vtblElementGetCurrentPatternAs = 14
	vtblElementGetProcessID        = 20
	vtblElementGetControlType      = 21
	vtblElementGetIsEnabled        = 28
	vtblElementGetIsPassword       = 35
	vtblTextPatternGetSelection    = 5
	vtblTextPatternDocumentRange   = 7
	vtblRangeMoveEndpointByRange   = 15
	vtblRangeArrayGetLength        = 3
	vtblRangeArrayGetElement       = 4
	vtblRangeCompareEndpoints      = 5
	vtblRangeGetAttributeValue     = 9
	vtblRangeGetBoundingRectangles = 10
	vtblRangeGetText               = 12
	vtblRangeMoveEndpointByUnit    = 14
)

const (
	uiaTextPatternID         = 10014
	uiaWindowControlTypeID   = 50032
	uiaIsReadOnlyAttributeID = 40015
)

var (
	clsidCUIAutomation = ole.NewGUID("{ff48dba4-60ef-4201-aa87-54103eef594e}")
	iidIUIAutomation   = ole.NewGUID("{30cbe57d-d9d0-452a-ab13-7ac5ac4825ee}")
	iidITextPattern    = ole.NewGUID("{32eba289-3583-42c9-9c59-3b6d9a1e9b6a}")
)

// uiaBreaker skips UIA for one source for a while after consecutive timeouts.
type uiaBreaker struct {
	mu        sync.Mutex
	timeouts  int
	openUntil time.Time
}

// uiaBreakerRegistry keeps a slow source from opening the UIA breaker for
// unrelated foreground processes. The admission slot remains global because
// providers can still interfere with one another even when their PIDs differ.
type uiaBreakerRegistry struct {
	mu    sync.Mutex
	byPID map[uint32]*uiaBreaker
}

var breakerRegistry uiaBreakerRegistry

// uiaMu admits one UIA call at a time; acquiring is a receive, like
// clipboardMu. The worker holds the slot until its COM call returns —
// even one the grab has already timed out on — so a stuck call keeps
// the slot and the next grab skips UIA instead of piling a second call
// onto the same provider. A call that never returns therefore disables
// UIA for the rest of the process; the clipboard path carries on.
var uiaMu = make(chan struct{}, 1)

// makeUIASlotRelease returns an idempotent release function for a slot that
// may need to be returned before the worker finishes publishing its result.
// Keeping the release separate from the read makes every worker path safe to
// extend without risking a permanently occupied UIA slot.
func makeUIASlotRelease(slot chan struct{}) func() {
	var once sync.Once
	return func() {
		once.Do(func() { slot <- struct{}{} })
	}
}

// Correlate a late worker return with its timed-out caller without logging
// element names, selection text, or other provider content.
var uiaCallID atomic.Uint64

func init() { uiaMu <- struct{}{} }

func (b *uiaBreaker) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return time.Now().After(b.openUntil)
}

func (b *uiaBreaker) noteTimeout(pid uint32) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.timeouts++
	if b.timeouts >= uiaBreakerAfter {
		b.openUntil = time.Now().Add(uiaBreakerCooldown)
		b.timeouts = 0
		log.Printf("selection: uia breaker=open pid=%d cooldown=%s", pid, uiaBreakerCooldown)
	}
}

func (b *uiaBreaker) noteAnswer() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.timeouts = 0
}

func (r *uiaBreakerRegistry) forPID(pid uint32) *uiaBreaker {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byPID == nil {
		r.byPID = make(map[uint32]*uiaBreaker)
	}
	if b := r.byPID[pid]; b != nil {
		return b
	}
	b := new(uiaBreaker)
	r.byPID[pid] = b
	return b
}

func grabUIA(ctx context.Context) (Selection, error) {
	hwnd, pid, _ := foregroundWindow()
	sel, err := grabUIAFrom(ctx, pid, nil)
	if !sameForeground(hwnd, pid) {
		return Selection{}, fmt.Errorf("foreground after UIA: %w", ErrSourceChanged)
	}
	return sel, err
}

func grabUIAFrom(ctx context.Context, pid uint32, capture chan Selection) (Selection, error) {
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	return grabUIAWithPID(ctx, pid, capture, func(selected func(string, string)) (Selection, error) {
		return uiaGrabThread(workerCtx, pid, selected, nil, capture)
	})
}

type uiaReplacementRead struct {
	originalEditor string
	inserted       string
	allowTextless  bool
}

// A replacement probe uses the same MTA admission slot but never queues or
// opens the normal grab's circuit breaker.
func readUIAReplacement(ctx context.Context, pid uint32, read uiaReplacementRead) (Selection, error) {
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	select {
	case <-uiaMu:
	default:
		return Selection{}, errUIASkipped
	}
	type answer struct {
		sel Selection
		err error
	}
	result := make(chan answer, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		release := makeUIASlotRelease(uiaMu)
		defer release()
		sel, err := uiaGrabThread(ctx, pid, func(string, string) {}, &read, nil)
		release()
		result <- answer{sel, err}
	}()
	select {
	case a := <-result:
		return a.sel, a.err
	case <-ctx.Done():
		return Selection{}, ctx.Err()
	}
}

func grabUIAWith(ctx context.Context, capture <-chan Selection, read func(func(string, string)) (Selection, error)) (sel Selection, err error) {
	return grabUIAWithPID(ctx, 0, capture, read)
}

func grabUIAWithPID(ctx context.Context, pid uint32, capture <-chan Selection, read func(func(string, string)) (Selection, error)) (sel Selection, err error) {
	started, outcome, hit := time.Now(), "canceled", "none"
	callID := uiaCallID.Add(1)
	breaker := breakerRegistry.forPID(pid)
	defer func() {
		elapsed := time.Since(started).Round(time.Millisecond)
		switch {
		case outcome == "selected":
			logSelection(ctx, "uia hit=%s elapsed=%s", hit, elapsed)
		case outcome == "selected_without_bounds" || outcome == "timeout":
			logSelection(ctx, "uia call=%d outcome=%s hit=%s elapsed=%s", callID, outcome, hit, elapsed)
		case outcome == "error":
			logSelection(ctx, "uia err=%v elapsed=%s", err, elapsed)
		default:
			logSelection(ctx, "uia outcome=%s elapsed=%s", outcome, elapsed)
		}
	}()
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	if !breaker.allow() {
		outcome = "breaker_open"
		return Selection{}, errUIASkipped
	}
	select {
	case <-ctx.Done():
		return Selection{}, ctx.Err()
	case <-uiaMu:
	case <-time.After(uiaBusyWait):
		// The slot is taken by a call still inside the provider —
		// exactly the call a timeout has already abandoned once.
		outcome = "slot_busy"
		return Selection{}, errUIASkipped
	}
	if err := ctx.Err(); err != nil {
		uiaMu <- struct{}{}
		return Selection{}, err
	}
	type answer struct {
		sel Selection
		err error
	}
	ch := make(chan answer, 1)
	type nativeText struct{ text, hit string }
	var selected atomic.Pointer[nativeText]
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		release := makeUIASlotRelease(uiaMu)
		defer release()
		started := time.Now()
		sel, err := read(func(text, hit string) { selected.Store(&nativeText{text, hit}) })
		release()
		if sel.uiaOrigin != nil {
			// A ready origin also means the validation can acquire the MTA slot.
			sel.uiaOrigin <- sel.uiaLocation
		}
		// Keep a separate worker line only for calls that outlast the UIA budget.
		if elapsed := time.Since(started); elapsed >= uiaTimeout {
			logSelection(ctx, "event=native_worker backend=uia call=%d outcome=returned elapsed=%s err=%v", callID, elapsed.Round(time.Millisecond), err)
		}
		ch <- answer{sel, err}
	}()
	timer := time.NewTimer(uiaTimeout)
	defer timer.Stop()
	select {
	case sel := <-capture:
		breaker.noteAnswer()
		outcome = "no_text"
		if sel.Text != "" {
			outcome = "selected"
			if result := selected.Load(); result != nil {
				hit = result.hit
			}
		}
		return sel, nil
	case a := <-ch:
		breaker.noteAnswer()
		switch {
		case errors.Is(a.err, errUIAPatternMissing):
			outcome = "pattern_missing"
		case errors.Is(a.err, errUIAEmpty):
			outcome = "empty"
		case errors.Is(a.err, ErrProtectedSelection):
			outcome = "protected"
		case errors.Is(a.err, errUIAMiss):
			outcome = "miss"
		case a.err != nil:
			outcome = "error"
		case a.sel.Text == "":
			outcome = "no_text"
		default:
			outcome = "selected"
			if result := selected.Load(); result != nil {
				hit = result.hit
			}
		}
		return a.sel, a.err
	case <-timer.C:
		// Bounds and COM cleanup can stall after GetText already succeeded.
		// Keep the text while the worker retains its slot until it returns.
		if text := selected.Load(); text != nil {
			breaker.noteAnswer()
			outcome = "selected_without_bounds"
			hit = text.hit
			return Selection{Text: text.text, Via: "uia"}, nil
		}
		breaker.noteTimeout(pid)
		outcome = "timeout"
		return Selection{}, errUIATimeout
	case <-ctx.Done():
		return Selection{}, ctx.Err()
	}
}

// uiaGrabThread runs on its own thread: a UIA client must join the MTA,
// and a fresh thread per grab keeps a hung call from blocking the next.
func uiaGrabThread(ctx context.Context, pid uint32, selected func(string, string), replacement *uiaReplacementRead, capture chan<- Selection) (Selection, error) {
	// COINIT_MULTITHREADED = 0: the apartment UIA clients want, which
	// needs no message pump.
	if err := ole.CoInitializeEx(0, 0); err != nil {
		return Selection{}, fmt.Errorf("uia: CoInitializeEx: %w", err)
	}
	defer ole.CoUninitialize()

	unk, err := ole.CreateInstance(clsidCUIAutomation, iidIUIAutomation)
	if err != nil {
		return Selection{}, fmt.Errorf("uia: CoCreateInstance(CUIAutomation): %w", err)
	}
	auto := unsafe.Pointer(unk)
	defer comCall(auto, vtblRelease)

	var elem unsafe.Pointer
	if err := comCall(auto, vtblUiaGetFocusedElement, uintptr(unsafe.Pointer(&elem))); err != nil {
		return Selection{}, fmt.Errorf("uia: GetFocusedElement: %w", err)
	}
	if elem == nil {
		return Selection{}, errUIAMiss
	}
	defer comCall(elem, vtblRelease)
	if replacement != nil && !uiaOwnedBy(elem, pid) {
		return Selection{}, ErrSourceChanged
	}
	hit := "focus"
	read := func(ctx context.Context, node unsafe.Pointer) (Selection, error) {
		if err := ctx.Err(); err != nil {
			return Selection{}, err
		}
		sel, err := uiaElementSelection(node, func(text string) { selected(text, hit) }, replacement, capture)
		if replacement != nil && missingUIARange(sel, err) {
			return Selection{}, errTrySelectionParent
		}
		return sel, err
	}
	sel, err := read(ctx, elem)
	// Keep the existing clipboard read when the focused provider answered
	// empty. A writable ancestor can still supply the range for replacement.
	seekClipboardRange := capture != nil && replacement == nil && missingUIARange(sel, err)
	if seekClipboardRange {
		replacement = &uiaReplacementRead{allowTextless: true}
	} else if err != errTrySelectionParent {
		return sel, err
	}
	if ctx.Err() != nil || !uiaOwnedBy(elem, pid) {
		return Selection{}, errUIAMiss
	}

	// Chromium can focus a leaf while its containing document exposes the
	// selection. The raw walker follows that branch, including non-controls.
	var walker unsafe.Pointer
	if err := comCall(auto, vtblUiaGetRawViewWalker, uintptr(unsafe.Pointer(&walker))); err != nil || walker == nil {
		return Selection{}, errUIAMiss
	}
	defer comCall(walker, vtblRelease)
	hit = "ancestor"
	sel, err = readSelectionParents(ctx, elem, 48, read, func(node unsafe.Pointer) unsafe.Pointer {
		return uiaSelectionParent(walker, node, pid)
	}, func(node unsafe.Pointer) {
		comCall(node, vtblRelease)
	})
	if err == errTrySelectionParent {
		err = errUIAPatternMissing
	}
	if seekClipboardRange {
		sel.Text = ""
	}
	return sel, err
}

// A published range belongs to the selected provider even if its position
// later proves unreadable. Never substitute another provider after capture.
func missingUIARange(sel Selection, err error) bool {
	return errors.Is(err, errUIAEmpty) || (err == nil && sel.Text == "" && sel.uiaOrigin == nil && sel.uiaLocation.editor == "")
}

func uiaOwnedBy(elem unsafe.Pointer, pid uint32) bool {
	var owner int32
	return pid != 0 && comCall(elem, vtblElementGetProcessID, uintptr(unsafe.Pointer(&owner))) == nil && uint32(owner) == pid
}

func uiaSelectionParent(walker, node unsafe.Pointer, pid uint32) unsafe.Pointer {
	var parent unsafe.Pointer
	if err := comCall(walker, vtblWalkerGetParentElement, uintptr(node), uintptr(unsafe.Pointer(&parent))); err != nil || parent == nil {
		return nil
	}
	var role int32
	if uiaOwnedBy(parent, pid) &&
		comCall(parent, vtblElementGetControlType, uintptr(unsafe.Pointer(&role))) == nil && role != uiaWindowControlTypeID {
		return parent
	}
	comCall(parent, vtblRelease)
	return nil
}

func uiaElementSelection(elem unsafe.Pointer, selected func(string), replacement *uiaReplacementRead, capture chan<- Selection) (Selection, error) {
	var password int32
	if err := comCall(elem, vtblElementGetIsPassword, uintptr(unsafe.Pointer(&password))); err != nil {
		return Selection{}, errUIAMiss
	}
	if password != 0 {
		return Selection{}, ErrProtectedSelection
	}

	var pattern unsafe.Pointer
	if err := comCall(elem, vtblElementGetCurrentPatternAs,
		uintptr(uiaTextPatternID), uintptr(unsafe.Pointer(iidITextPattern)),
		uintptr(unsafe.Pointer(&pattern))); err != nil || pattern == nil {
		return Selection{}, errTrySelectionParent
	}
	defer comCall(pattern, vtblRelease)

	var ranges unsafe.Pointer
	if err := comCall(pattern, vtblTextPatternGetSelection, uintptr(unsafe.Pointer(&ranges))); err != nil || ranges == nil {
		return Selection{}, errUIAMiss
	}
	defer comCall(ranges, vtblRelease)

	var length int32
	if err := comCall(ranges, vtblRangeArrayGetLength, uintptr(unsafe.Pointer(&length))); err != nil {
		return Selection{}, errUIAMiss
	}
	if length == 0 {
		return Selection{}, errUIAEmpty
	}
	if replacement != nil && length != 1 {
		return Selection{}, ErrSourceChanged
	}

	sel := Selection{Via: "uia"}
	for i := int32(0); i < length && sel.Text == ""; i++ {
		var r unsafe.Pointer
		if err := comCall(ranges, vtblRangeArrayGetElement, uintptr(uint32(i)), uintptr(unsafe.Pointer(&r))); err != nil || r == nil {
			continue
		}
		text, ok := rangeText(r)
		if replacement != nil && replacement.inserted != "" && text == "" {
			// After Paste, most editors collapse the selection to a caret.
			var order, moved int32
			count := utf16Length(replacement.inserted)
			if comCall(r, vtblRangeCompareEndpoints, 0, uintptr(r), 1, uintptr(unsafe.Pointer(&order))) == nil && order == 0 &&
				comCall(r, vtblRangeMoveEndpointByUnit, 0, 0, uintptr(-count), uintptr(unsafe.Pointer(&moved))) == nil {
				text, ok = rangeText(r)
			}
		}
		captureFallback := capture != nil && length == 1 && ok && text == ""
		if captureFallback || (replacement != nil && replacement.allowTextless && (text == "" || replacement.inserted != "")) {
			var order int32
			compared := comCall(r, vtblRangeCompareEndpoints, 0, uintptr(r), 1, uintptr(unsafe.Pointer(&order))) == nil
			// Editors can copy a whole line at a caret. Only the original
			// provider can establish that its previously selected range collapsed.
			if compared && order == 0 && replacement != nil && replacement.originalEditor != "" &&
				uiaRuntimeID(elem) == replacement.originalEditor {
				comCall(r, vtblRelease)
				return Selection{}, ErrSourceChanged
			}
			if compared && order < 0 {
				if uiaReplacementBlocked(elem, r) {
					comCall(r, vtblRelease)
					return Selection{uiaReplacementBlocked: true}, ErrNoSelection
				}
				if capture != nil {
					// A single writable range commits the grab to this provider.
					// Copy may now overlap reading its endpoints and text digest.
					sel.publishUIARange(capture)
				}
				sel.uiaLocation = uiaRangeLocation(elem, pattern, r, true)
				if capture != nil || sel.uiaLocation.editor != "" {
					sel.Text = text
					comCall(r, vtblRelease)
					return sel, nil
				}
			}
		}
		if ok && strings.TrimSpace(text) != "" {
			sel.Text = text
			if replacement != nil {
				if uiaReplacementBlocked(elem, r) {
					comCall(r, vtblRelease)
					return Selection{uiaReplacementBlocked: true}, ErrNoSelection
				}
				sel.uiaLocation = uiaRangeLocation(elem, pattern, r, false)
			} else {
				selected(text)
				sel.Rect, sel.HasRect = rangeFirstRect(r)
				if capture != nil {
					sel.uiaReplacementBlocked = length != 1 || uiaReplacementBlocked(elem, r)
					if !sel.uiaReplacementBlocked {
						sel.publishUIARange(capture)
						sel.uiaLocation = uiaRangeLocation(elem, pattern, r, false)
					}
				}
			}
		}
		comCall(r, vtblRelease)
	}
	if sel.Text == "" {
		// The pattern answered with selection ranges that hold no text.
		// Most apps mean "nothing selected", but some Chromium ones answer
		// this way while a selection exists, so grab decides whether the
		// simulated copy is worth trying.
		return Selection{}, nil
	}
	return sel, nil
}

func (s *Selection) publishUIARange(capture chan<- Selection) {
	s.uiaOrigin = make(chan uiaLocation, 1)
	capture <- *s
}

// Only an explicit disabled or read-only result blocks a paste. Custom
// editors may omit these properties while still supporting editing.
func uiaReplacementBlocked(elem, textRange unsafe.Pointer) bool {
	var enabled int32
	if comCall(elem, vtblElementGetIsEnabled, uintptr(unsafe.Pointer(&enabled))) == nil && enabled == 0 {
		return true
	}
	var readOnly ole.VARIANT
	defer readOnly.Clear()
	return comCall(textRange, vtblRangeGetAttributeValue, uiaIsReadOnlyAttributeID, uintptr(unsafe.Pointer(&readOnly))) == nil &&
		readOnly.VT == ole.VT_BOOL && readOnly.Val != 0
}

// Use the length of the document prefix as the UTF-16 offset. When the
// provider omits the selection text, also check its end and document text.
func uiaRangeLocation(elem, pattern, textRange unsafe.Pointer, bothEndpoints bool) uiaLocation {
	var prefix unsafe.Pointer
	if comCall(pattern, vtblTextPatternDocumentRange, uintptr(unsafe.Pointer(&prefix))) != nil || prefix == nil {
		return uiaLocation{}
	}
	defer comCall(prefix, vtblRelease)
	startPrefix := uiaPrefixText(prefix, textRange, 0)
	if startPrefix == nil {
		return uiaLocation{}
	}
	start := ole.SysStringLen(startPrefix)
	ole.SysFreeString(startPrefix)
	location := uiaLocation{offset: start}
	if bothEndpoints {
		// A zero-length prefix must be a caret at the start of the document.
		var order int32
		if start == 0 && (comCall(prefix, vtblRangeCompareEndpoints, 0, uintptr(prefix), 1, uintptr(unsafe.Pointer(&order))) != nil || order != 0) {
			return uiaLocation{}
		}
		endPrefix := uiaPrefixText(prefix, textRange, 1)
		if endPrefix == nil {
			return uiaLocation{}
		}
		defer ole.SysFreeString(endPrefix)
		end := ole.SysStringLen(endPrefix)
		if end <= start {
			return uiaLocation{}
		}
		location.end = end
		units := unsafe.Slice((*uint16)(unsafe.Pointer(endPrefix)), end)
		location.text = windowsRangeTextDigest(string(utf16.Decode(units[start:])))
	}
	location.editor = uiaRuntimeID(elem)
	if location.editor == "" {
		return uiaLocation{}
	}
	return location
}

func uiaRuntimeID(elem unsafe.Pointer) string {
	var id unsafe.Pointer
	if comCall(elem, vtblElementGetRuntimeID, uintptr(unsafe.Pointer(&id))) != nil || id == nil {
		return ""
	}
	defer procSafeArrayDestroy.Call(uintptr(id))
	var lb, ub int32
	if hr, _, _ := procSafeArrayGetLBound.Call(uintptr(id), 1, uintptr(unsafe.Pointer(&lb))); hr != 0 {
		return ""
	}
	if hr, _, _ := procSafeArrayGetUBound.Call(uintptr(id), 1, uintptr(unsafe.Pointer(&ub))); hr != 0 ||
		ub < lb || int64(ub)-int64(lb) > 31 {
		return ""
	}
	var key strings.Builder
	for offset := int64(lb); offset <= int64(ub); offset++ {
		index := int32(offset)
		var part int32
		if hr, _, _ := procSafeArrayGetElement.Call(uintptr(id), uintptr(unsafe.Pointer(&index)), uintptr(unsafe.Pointer(&part))); hr != 0 {
			return ""
		}
		key.WriteString(strconv.FormatInt(int64(part), 10))
		key.WriteByte('/')
	}
	return key.String()
}

// uiaPrefixText returns an owned BSTR for the document prefix ending at the
// requested endpoint. Discard potentially truncated reads.
func uiaPrefixText(prefix, textRange unsafe.Pointer, endpoint uintptr) *int16 {
	if comCall(prefix, vtblRangeMoveEndpointByRange, 1, uintptr(textRange), endpoint) != nil {
		return nil
	}
	var value uintptr
	if comCall(prefix, vtblRangeGetText, editTextLimit, uintptr(unsafe.Pointer(&value))) != nil || value == 0 {
		return nil
	}
	bstr := (*int16)(native(value))
	if ole.SysStringLen(bstr) >= editTextLimit {
		ole.SysFreeString(bstr)
		return nil
	}
	return bstr
}

// rangeText distinguishes an empty answer from a failed GetText call.
func rangeText(r unsafe.Pointer) (string, bool) {
	var bstr uintptr
	if comCall(r, vtblRangeGetText, ^uintptr(0), uintptr(unsafe.Pointer(&bstr))) != nil {
		return "", false
	}
	if bstr == 0 {
		return "", true
	}
	text := bstrText(bstr)
	ole.SysFreeString((*int16)(native(bstr)))
	return text, true
}

// Only the first rectangle anchors the bubble, even for a multiline selection.
func rangeFirstRect(r unsafe.Pointer) (Rect, bool) {
	var sa unsafe.Pointer
	if err := comCall(r, vtblRangeGetBoundingRectangles, uintptr(unsafe.Pointer(&sa))); err != nil || sa == nil {
		return Rect{}, false
	}
	defer procSafeArrayDestroy.Call(uintptr(sa))
	var lb, ub int32
	if hr, _, _ := procSafeArrayGetLBound.Call(uintptr(sa), 1, uintptr(unsafe.Pointer(&lb))); hr != 0 {
		return Rect{}, false
	}
	if hr, _, _ := procSafeArrayGetUBound.Call(uintptr(sa), 1, uintptr(unsafe.Pointer(&ub))); hr != 0 {
		return Rect{}, false
	}
	if int64(ub)-int64(lb) < 3 {
		return Rect{}, false
	}
	var coords [4]float64
	for i := range coords {
		if hr, _, _ := procSafeArrayGetElement.Call(uintptr(sa), uintptr(unsafe.Pointer(&lb)), uintptr(unsafe.Pointer(&coords[i]))); hr != 0 {
			return Rect{}, false
		}
		lb++
	}
	return physRectToDIP(coords[0], coords[1], coords[2], coords[3])
}

// bstrText reads a BSTR as a Go string.
func bstrText(p uintptr) string {
	n := ole.SysStringLen((*int16)(native(p)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(native(p)), n))
}

// native turns a pointer Win32 returned into one Go can look through.
// The round trip through its own address keeps the conversion legal for
// go vet, which cannot know the uintptr held a pointer all along; the
// same trick mygo's own win32 layer uses.
func native(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

// COM reads and writes through pointers passed as uintptr. Keep their Go
// storage alive and at a stable address through the indirect SyscallN.
//
//go:uintptrescapes
func comCall(obj unsafe.Pointer, slot int, args ...uintptr) error {
	vtbl := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(vtbl, slot*8))
	call := append([]uintptr{uintptr(obj)}, args...)
	hr, _, _ := syscall.SyscallN(fn, call...)
	if hr != 0 {
		return fmt.Errorf("HRESULT 0x%08x", int32(hr))
	}
	return nil
}
