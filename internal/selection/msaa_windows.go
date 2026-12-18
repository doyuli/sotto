//go:build windows

package selection

import (
	"context"
	"errors"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
)

var (
	procAccessibleObjectFromWindow = windows.NewLazySystemDLL("oleacc.dll").NewProc("AccessibleObjectFromWindow")
	iidAccessible                  = ole.NewGUID("{618736e0-3c3d-11cf-810c-00aa00389b71}")
	iidServiceProvider             = ole.NewGUID("{6d5140c1-7436-11ce-8034-00aa006009fa}")
	iidAccessible2                 = ole.NewGUID("{e89f726e-c4f4-4c19-bb19-b647d7fa8478}")
	iidAccessibleText              = ole.NewGUID("{24fd2ffb-3aad-4a08-8335-a3ad89c0fb4b}")
	msaaBreakers                   uiaBreakerRegistry
)

// oleacc.h (IAccessible extends IDispatch) and AccessibleText.idl
// (IAccessibleText extends IUnknown).
const (
	accState          = 14
	accFocus          = 18
	accSelection      = 19
	ia2SelectionCount = 7
	ia2Selection      = 9
	ia2Text           = 10
)

func (e winEdit) readMSAA(ctx context.Context) (Selection, error) {
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	if e.control == 0 {
		return Selection{}, nil
	}
	// UIA may have waited on the original control while focus moved
	// within the same window. Do not send a fallback copy to its successor.
	if !e.current() {
		return Selection{}, ErrSourceChanged
	}
	_, owner := windowThread(e.control)
	if owner != e.pid || !windowContains(e.window, e.control) || !msaaBreakers.allow(e.pid, uiaProcessStart) {
		return Selection{}, nil
	}
	probe, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	// Once a node is identified, a timeout during its recheck or COM
	// cleanup must not turn a possible focus change into permission to copy.
	var identified atomic.Bool
	sel, err := uia.tryRead(probe, func() (Selection, error) {
		return onSelectionMTA(func() (Selection, error) {
			return msaaFocusedSelection(probe, e.control, &identified)
		})
	})
	if ctx.Err() != nil {
		return Selection{}, ctx.Err()
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		msaaBreakers.noteTimeout(e.pid, uiaProcessStart(e.pid))
		logSelection(ctx, "msaa outcome=timeout")
		if identified.Load() {
			return Selection{}, err
		}
	case errors.Is(err, errUIASkipped):
		logSelection(ctx, "msaa outcome=slot_busy")
	default:
		msaaBreakers.noteAnswer(e.pid)
		if err != nil {
			return Selection{}, err
		}
		if sel.Text != "" {
			logSelection(ctx, "msaa hit=ia2_range")
		}
		if sel.surface == surfaceObject {
			logSelection(ctx, "msaa outcome=object_selection")
		}
		return sel, nil
	}
	return Selection{}, nil
}

func msaaFocusedSelection(ctx context.Context, hwnd uintptr, identified *atomic.Bool) (Selection, error) {
	const objidClient = 0xfffffffc
	var root unsafe.Pointer
	if ctx.Err() != nil {
		return Selection{}, ctx.Err()
	}
	hr, _, _ := procAccessibleObjectFromWindow.Call(hwnd, objidClient, uintptr(unsafe.Pointer(iidAccessible)), uintptr(unsafe.Pointer(&root)))
	if hr != 0 || root == nil {
		return Selection{}, nil
	}
	defer comCall(root, vtblRelease)
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	var focus ole.VARIANT
	defer focus.Clear()
	node := root
	child := ole.NewVariant(ole.VT_I4, 0) // CHILDID_SELF
	if comCall(root, accFocus, uintptr(unsafe.Pointer(&focus))) == nil {
		switch focus.VT {
		case ole.VT_DISPATCH:
			node = queryAccessibleInterface(unsafe.Pointer(focus.ToIDispatch()), iidAccessible)
			if node == nil {
				return Selection{}, nil
			}
			defer comCall(node, vtblRelease)
		case ole.VT_I4:
			child.Val = int64(int32(focus.Val))
		}
	}
	if ctx.Err() != nil {
		return Selection{}, ctx.Err()
	}
	state := func() (bool, error) {
		focused, err := accessibleFocusState(node, child)
		if focused || err != nil {
			identified.Store(true)
		}
		return focused, err
	}
	var readText func() (string, error)
	if child.Val == 0 {
		readText = func() (string, error) { return ia2SelectedText(ctx, node) }
	}
	return readAccessibleSelection(ctx, state, readText, func() bool {
		return hasSelectedObjects(node) || node != root && ctx.Err() == nil && hasSelectedObjects(root)
	})
}

func accessibleFocusState(node unsafe.Pointer, child ole.VARIANT) (bool, error) {
	// Both supported Windows ABIs pass a by-value 24-byte VARIANT indirectly.
	var state ole.VARIANT
	defer state.Clear()
	const focused, protected = 0x4, 0x20000000
	if comCall(node, accState, uintptr(unsafe.Pointer(&child)), uintptr(unsafe.Pointer(&state))) != nil || state.VT != ole.VT_I4 {
		return false, nil
	}
	if state.Val&protected != 0 {
		return false, ErrProtectedSelection
	}
	return state.Val&focused != 0, nil
}

func hasSelectedObjects(node unsafe.Pointer) bool {
	var objects ole.VARIANT
	defer objects.Clear()
	if comCall(node, accSelection, uintptr(unsafe.Pointer(&objects))) != nil {
		return false
	}
	return msaaObjectSelection(objects)
}

func msaaObjectSelection(objects ole.VARIANT) bool {
	switch objects.VT {
	case ole.VT_I4:
		// CHILDID_SELF (0) selects the object itself. VT_EMPTY means none.
		return int32(objects.Val) >= 0
	case ole.VT_DISPATCH, ole.VT_UNKNOWN:
		return objects.Val != 0
	default:
		return false
	}
}

func queryAccessibleInterface(node unsafe.Pointer, iid *ole.GUID) unsafe.Pointer {
	var out unsafe.Pointer
	if node == nil || comCall(node, 0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out))) != nil {
		return nil
	}
	return out
}

func ia2SelectedText(ctx context.Context, node unsafe.Pointer) (string, error) {
	service := queryAccessibleInterface(node, iidServiceProvider)
	if service == nil {
		return "", nil
	}
	defer comCall(service, vtblRelease)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// IA2 requires QueryService(IID_IAccessible, IID_IAccessible2)
	// before querying the optional text interface.
	var accessible unsafe.Pointer
	if comCall(service, 3, uintptr(unsafe.Pointer(iidAccessible)), uintptr(unsafe.Pointer(iidAccessible2)), uintptr(unsafe.Pointer(&accessible))) != nil || accessible == nil {
		return "", nil
	}
	defer comCall(accessible, vtblRelease)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	text := queryAccessibleInterface(accessible, iidAccessibleText)
	if text == nil {
		return "", nil
	}
	defer comCall(text, vtblRelease)
	return readAccessibleRange(ctx, func() (int32, int32, bool) {
		var count, start, end int32
		if comCall(text, ia2SelectionCount, uintptr(unsafe.Pointer(&count))) != nil || count != 1 || ctx.Err() != nil {
			return 0, 0, false
		}
		if comCall(text, ia2Selection, 0, uintptr(unsafe.Pointer(&start)), uintptr(unsafe.Pointer(&end))) != nil {
			return 0, 0, false
		}
		return start, end, true
	}, func(start, end int32) string {
		var bstr uintptr
		err := comCall(text, ia2Text, uintptr(start), uintptr(end), uintptr(unsafe.Pointer(&bstr)))
		if bstr == 0 {
			return ""
		}
		defer ole.SysFreeString((*int16)(native(bstr)))
		if err != nil || ctx.Err() != nil || ole.SysStringLen((*int16)(native(bstr))) != uint32(end-start) {
			return ""
		}
		return bstrText(bstr)
	})
}
