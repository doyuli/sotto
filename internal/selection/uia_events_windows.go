//go:build windows

package selection

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
)

// Chromium handles WM_POINTER directly. Its document can change selection
// without ever producing a matching pair of low-level mouse events.
const (
	uiaTextSelectionChanged          = 20014
	vtblElementFromHandle            = 6
	vtblAddAutomationEventHandler    = 32
	vtblRemoveAutomationEventHandler = 33
)

var (
	touchSubscriptions        = make(chan struct{}, 1)
	iidAutomationEventHandler = ole.NewGUID("{146c3c17-f12e-4e22-8c27-f894b9b79c69}")
	touchHandlerTable         [4]uintptr
	initTouchHandler          = sync.OnceFunc(func() {
		touchHandlerTable = [4]uintptr{
			windows.NewCallback(touchQueryInterface),
			windows.NewCallback(touchAddRef),
			windows.NewCallback(touchRelease),
			windows.NewCallback(touchSelectionChanged),
		}
	})
)

// Serialize subscriptions across rapid setting changes. A stalled provider
// cannot block the UI or leave a queue of disabled watchers behind it.
func (w *touchWatch) run() {
	select {
	case <-w.done:
		return
	case touchSubscriptions <- struct{}{}:
		defer func() { <-touchSubscriptions }()
	}
	for {
		select {
		case <-w.done:
			return
		default:
		}
		hwnd, pid, class := foregroundWindow()
		if pid != windows.GetCurrentProcessId() && strings.HasPrefix(class, "Chrome_WidgetWin_") {
			// Keep the MTA and client only while this window is active.
			_, err := onSelectionMTA(func() (Selection, error) {
				return Selection{}, w.watchWindow(hwnd, pid)
			})
			if err == nil {
				continue
			}
			log.Printf("selection: watch touch: %v", err)
		}
		select {
		case <-w.done:
			return
		case <-w.refresh:
		}
	}
}

// UIA may retain a handler after removal. Its native allocation contains
// no Go references and survives until the last COM Release.
type touchHandler struct {
	table uintptr
	hwnd  uintptr
	refs  atomic.Uint32
}

func (w *touchWatch) watchWindow(hwnd uintptr, pid uint32) error {
	unk, err := ole.CreateInstance(clsidCUIAutomation, iidIUIAutomation)
	if err != nil {
		return fmt.Errorf("create touch UI Automation client: %w", err)
	}
	auto := unsafe.Pointer(unk)
	defer comCall(auto, vtblRelease)
	var element unsafe.Pointer
	if err := comCall(auto, vtblElementFromHandle, hwnd, uintptr(unsafe.Pointer(&element))); err != nil {
		return fmt.Errorf("get touch window: %w", err)
	}
	if element == nil {
		return ErrSourceChanged
	}
	defer comCall(element, vtblRelease)
	handler, err := newTouchHandler(hwnd)
	if err != nil {
		return err
	}
	defer touchRelease(handler)
	address := uintptr(unsafe.Pointer(handler))
	const treeScopeSubtree = 7
	if err := comCall(auto, vtblAddAutomationEventHandler, uiaTextSelectionChanged, uintptr(element), treeScopeSubtree, 0, address); err != nil {
		return fmt.Errorf("subscribe to text selection: %w", err)
	}
	w.handler.Store(address)
	defer func() {
		w.handler.Store(0)
		if err := comCall(auto, vtblRemoveAutomationEventHandler, uiaTextSelectionChanged, uintptr(element), address); err != nil {
			log.Printf("selection: remove touch subscription: %v", err)
		}
	}()
	log.Printf("selection: touch subscribed hwnd=%x", hwnd)
	for sameForeground(hwnd, pid) {
		select {
		case <-w.done:
			return nil
		case <-w.refresh:
		}
	}
	return nil
}

func newTouchHandler(hwnd uintptr) (*touchHandler, error) {
	initTouchHandler()
	address, err := windows.LocalAlloc(0, uint32(unsafe.Sizeof(touchHandler{})))
	if err != nil {
		return nil, fmt.Errorf("allocate touch event handler: %w", err)
	}
	handler := (*touchHandler)(native(address))
	handler.table = uintptr(unsafe.Pointer(&touchHandlerTable[0]))
	handler.hwnd = hwnd
	handler.refs.Store(1)
	return handler, nil
}

func touchQueryInterface(h *touchHandler, iid *ole.GUID, out *uintptr) uintptr {
	if out == nil || iid == nil {
		return 0x80004003 // E_POINTER
	}
	if *iid != *ole.IID_IUnknown && *iid != *iidAutomationEventHandler {
		*out = 0
		return 0x80004002 // E_NOINTERFACE
	}
	touchAddRef(h)
	*out = uintptr(unsafe.Pointer(h))
	return 0
}

func touchAddRef(h *touchHandler) uintptr { return uintptr(h.refs.Add(1)) }

func touchRelease(h *touchHandler) uintptr {
	refs := h.refs.Add(^uint32(0))
	if refs == 0 {
		windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(h))))
	}
	return uintptr(refs)
}

func touchSelectionChanged(h *touchHandler, _ uintptr, event int32) uintptr {
	if event != uiaTextSelectionChanged {
		return 0
	}
	watches, _ := watch.outside.Load().([]*windowLeaveWatch)
	for _, w := range watches {
		if w.touch != nil && w.touch.handler.Load() == uintptr(unsafe.Pointer(h)) {
			w.dispatchTouchChange(h.hwnd, uintptr(unsafe.Pointer(h)), 0)
			break
		}
	}
	return 0
}
