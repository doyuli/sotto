//go:build windows

package selection

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
)

// Vtable slots, counted from UIAutomationClient.h's interface orders
// (IUnknown's three first).
const (
	vtblRelease                    = 2
	vtblSelectionItemIsSelected    = 6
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
	uiaTextPatternID          = 10014
	uiaSelectionItemPatternID = 10010
	uiaWindowControlTypeID    = 50032
	uiaIsReadOnlyAttributeID  = 40015
)

var (
	clsidCUIAutomation       = ole.NewGUID("{ff48dba4-60ef-4201-aa87-54103eef594e}")
	iidIUIAutomation         = ole.NewGUID("{30cbe57d-d9d0-452a-ab13-7ac5ac4825ee}")
	iidISelectionItemPattern = ole.NewGUID("{a8efa66a-0fda-421a-9194-38021f3578ea}")
	iidITextPattern          = ole.NewGUID("{32eba289-3583-42c9-9c59-3b6d9a1e9b6a}")
)

// UIA providers share a single worker slot even across source processes.
var uia = newUIAReader(uiaProcessStart)

// Query creation time only for timeouts and open breakers. A process may
// have exited or denied access, in which case the PID record still expires.
func uiaProcessStart(pid uint32) int64 {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(process)
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(process, &created, &exited, &kernel, &user) != nil {
		return 0
	}
	return created.Nanoseconds()
}

func grabUIA(ctx context.Context) (Selection, error) {
	hwnd, pid, _ := foregroundWindow()
	sel, err := grabUIAFrom(ctx, pid, nil, explicitSelection)
	if !sameForeground(hwnd, pid) {
		return Selection{}, fmt.Errorf("foreground after UIA: %w", ErrSourceChanged)
	}
	return sel, err
}

func grabUIAFrom(ctx context.Context, pid uint32, capture chan Selection, policy selectionPolicy) (Selection, error) {
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	return uia.grab(ctx, pid, policy, capture, func(selected publishUIAText) (Selection, error) {
		return onSelectionMTA(func() (Selection, error) { return readUIAFocus(workerCtx, pid, selected, nil, capture, policy) })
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
	return uia.tryRead(ctx, func() (Selection, error) {
		return onSelectionMTA(func() (Selection, error) {
			return readUIAFocus(ctx, pid, nil, &read, nil, explicitSelection)
		})
	})
}

func onSelectionMTA(read func() (Selection, error)) (Selection, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// COINIT_MULTITHREADED = 0: the apartment UIA clients want, which
	// needs no message pump.
	if err := ole.CoInitializeEx(0, 0); err != nil {
		return Selection{}, fmt.Errorf("selection: CoInitializeEx: %w", err)
	}
	defer ole.CoUninitialize()

	return read()
}

func readUIAFocus(ctx context.Context, pid uint32, selected publishUIAText, replacement *uiaReplacementRead, capture chan<- Selection, policy selectionPolicy) (result Selection, readErr error) {
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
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
	if policy.needsSurface() {
		// Keep the provider on the MTA thread. An ancestor may supply real
		// text even when focus is on an image or a list item.
		defer func() {
			if result.Text == "" && result.surface == surfaceUnknown && result.uiaOrigin == nil && ctx.Err() == nil && !errors.Is(readErr, ErrProtectedSelection) {
				result.surface = uiaFocusedSurface(elem)
			}
		}()
	}
	if replacement != nil && !uiaOwnedBy(elem, pid) {
		return Selection{}, ErrSourceChanged
	}
	hit := "focus"
	read := func(ctx context.Context, node unsafe.Pointer) (Selection, error) {
		if err := ctx.Err(); err != nil {
			return Selection{}, err
		}
		sel, err := uiaElementSelection(ctx, node, func(sel Selection) { selected(sel, hit) }, replacement, capture)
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

func uiaFocusedSurface(elem unsafe.Pointer) selectionSurface {
	var role int32
	if comCall(elem, vtblElementGetControlType, uintptr(unsafe.Pointer(&role))) != nil {
		return surfaceUnknown
	}
	surface := windowsControlSurface(role)
	if surface != surfaceUnknown && surface != surfaceContainer {
		return surface
	}
	// Custom controls can expose an object selection without a text pattern.
	var item unsafe.Pointer
	err := comCall(elem, vtblElementGetCurrentPatternAs, uiaSelectionItemPatternID,
		uintptr(unsafe.Pointer(iidISelectionItemPattern)), uintptr(unsafe.Pointer(&item)))
	if err != nil && surface == surfaceContainer {
		// A failed row probe cannot rule out an object selection.
		return surfaceProbeFailed
	}
	if err != nil || item == nil {
		return surface
	}
	defer comCall(item, vtblRelease)
	var selected int32
	if err := comCall(item, vtblSelectionItemIsSelected, uintptr(unsafe.Pointer(&selected))); err != nil {
		return surfaceProbeFailed
	}
	if selected != 0 {
		return surfaceObject
	}
	return surface
}

// A published range belongs to the selected provider even if its position
// later proves unreadable. Never substitute another provider after capture.
func missingUIARange(sel Selection, err error) bool {
	return errors.Is(err, errUIAEmpty) || (err == nil && sel.Text == "" && sel.uiaOrigin == nil && sel.uiaLocation.editor == "")
}

func uiaOwnedBy(elem unsafe.Pointer, pid uint32) bool {
	var owner int32
	if pid == 0 || comCall(elem, vtblElementGetProcessID, uintptr(unsafe.Pointer(&owner))) != nil || owner <= 0 {
		return false
	}
	if uint32(owner) == pid {
		return true
	}
	window, foreground, _ := foregroundWindow()
	if foreground != pid {
		return false
	}
	thread, _ := windowThread(window)
	focus := threadFocus(thread)
	_, focusedPID := windowThread(focus)
	return focusedPID == uint32(owner) && windowContains(window, focus) || editorChild(pid, uint32(owner))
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

func uiaElementSelection(ctx context.Context, elem unsafe.Pointer, selected func(Selection), replacement *uiaReplacementRead, capture chan<- Selection) (Selection, error) {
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
	if sel, err := checkUIARangeCount(length, replacement != nil, capture != nil); err != nil {
		return sel, err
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
			if compared && order == 0 && (automatic(ctx) || captureFallback) {
				comCall(r, vtblRelease)
				if replacement != nil {
					return Selection{}, ErrSourceChanged
				}
				return Selection{surface: surfaceCaret}, ErrNoSelection
			}
			if compared && order < 0 {
				if uiaReplacementBlocked(elem, r) {
					comCall(r, vtblRelease)
					return Selection{EditBlocked: true}, ErrNoSelection
				}
				if capture != nil {
					// A single writable range commits the grab to this provider.
					// Copy may now overlap reading its endpoints and text digest.
					sel.surface = surfaceTextRange
					sel.publishUIARange(capture)
				}
				// Paste and speech still need caret and read-only evidence,
				// but only a replacement needs the document offsets and digest.
				if capture == nil || wantsReplacement(ctx) {
					sel.uiaLocation = uiaRangeLocation(elem, pattern, r, true)
				}
				if capture != nil || sel.uiaLocation.editor != "" {
					sel.Text = text
					comCall(r, vtblRelease)
					return sel, nil
				}
			}
		}
		hasText := ok && strings.TrimSpace(text) != ""
		if ok && text != "" && !hasText && capture != nil {
			comCall(r, vtblRelease)
			return Selection{surface: surfaceCaret}, ErrNoSelection
		}
		if hasText {
			sel.Text = text
			if replacement != nil {
				if uiaReplacementBlocked(elem, r) {
					comCall(r, vtblRelease)
					return Selection{EditBlocked: true}, ErrNoSelection
				}
				sel.uiaLocation = uiaRangeLocation(elem, pattern, r, false)
			} else {
				sel.EditBlocked = length != 1
				selected(sel)
				if capture != nil && !sel.EditBlocked && uiaReplacementBlocked(elem, r) {
					sel.EditBlocked = true
					selected(sel)
				}
				sel.Rect, sel.HasRect = rangeFirstRect(r)
				if capture != nil && !sel.EditBlocked && wantsReplacement(ctx) {
					sel.publishUIARange(capture)
					sel.uiaLocation = uiaRangeLocation(elem, pattern, r, false)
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
