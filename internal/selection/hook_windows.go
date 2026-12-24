//go:build windows

package selection

import (
	"fmt"
	"log"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

// A WH_MOUSE_LL hook sees presses before their target window receives
// them. The callback hands off work to a goroutine because delivery of
// mouse input waits for it to return.

const whMouseLL = 14

const eventSystemForeground = 0x0003

const (
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	wmRButtonDown = 0x0204
	wmMButtonDown = 0x0207
	wmMouseWheel  = 0x020A
	wmXButtonDown = 0x020B
	wmMouseHWheel = 0x020E
	wmQuit        = 0x0012
)

// msllHookStruct is what the low-level mouse hook hands over.
type msllHookStruct struct {
	X         int32
	Y         int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

// msg is the MSG structure GetMessageW fills, 48 bytes on amd64; the
// pads place every field where Win32 expects it.
type msg struct {
	hwnd    uintptr
	message uint32
	_       uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
	_       uint32
}

var (
	procSetWindowsHookExW       = modUser32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx     = modUser32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx          = modUser32.NewProc("CallNextHookEx")
	procPeekMessageW            = modUser32.NewProc("PeekMessageW")
	procGetMessageW             = modUser32.NewProc("GetMessageW")
	procPostThreadMessageW      = modUser32.NewProc("PostThreadMessageW")
	procWindowFromPhysicalPoint = modUser32.NewProc("WindowFromPhysicalPoint")
	procGetAncestor             = modUser32.NewProc("GetAncestor")
	procGetWindow               = modUser32.NewProc("GetWindow")
	procSetWinEventHook         = modUser32.NewProc("SetWinEventHook")
	procUnhookWinEvent          = modUser32.NewProc("UnhookWinEvent")
	procGetCursorInfo           = modUser32.NewProc("GetCursorInfo")
	procLoadCursor              = modUser32.NewProc("LoadCursorW")
	procGetPhysicalCursorPos    = modUser32.NewProc("GetPhysicalCursorPos")
	procGetSystemMetrics        = modUser32.NewProc("GetSystemMetrics")
)

// windowHooks shares mouse and foreground hooks across visible bubbles.
// The hook can read the callbacks without taking startMu.
type windowHooks struct {
	mu      sync.Mutex
	handle  uintptr
	thread  uint32
	done    chan struct{} // closed once the hook thread has unhooked both hooks
	outside atomic.Value  // immutable []*windowLeaveWatch
}

type windowLeaveWatch struct {
	hwnd    uintptr
	changed func(PrimaryPress)
	pointer func(SelectionPointer)
}

var watch windowHooks

var lastPrimaryMousePress atomic.Pointer[PrimaryPress]

var selectionKeyboardCallback = syscall.NewCallback(selectionKeyboardHookProc)

// WatchPrimaryMousePresses keeps the shared hook installed while the native
// tray menu is open, when there may be no window to watch for focus changes.
func WatchPrimaryMousePresses() (func(), error) { return WatchWindowLeave(0, nil) }

// CapturePrimaryPress can outlive the release: Windows can deliver blur after
// mouse-up. Keep the same snapshot until the queued dismissal uses it.
func CapturePrimaryPress() PrimaryPress {
	if press := lastPrimaryMousePress.Load(); press != nil {
		return *press
	}
	return PrimaryPress{}
}

func ClearPrimaryMousePress() { lastPrimaryMousePress.Store(nil) }

// CursorDragBounds uses the same physical pixels as the mouse hook. The shell
// click already identifies the tray icon, including when it is in overflow.
func CursorDragBounds() mygo.Rectangle {
	var cursor struct{ X, Y int32 }
	if ok, _, _ := procGetPhysicalCursorPos.Call(uintptr(unsafe.Pointer(&cursor))); ok == 0 {
		return mygo.Rectangle{}
	}
	const smCXDrag, smCYDrag = 68, 69
	x, _, _ := procGetSystemMetrics.Call(smCXDrag)
	y, _, _ := procGetSystemMetrics.Call(smCYDrag)
	return mygo.Rectangle{X: int(cursor.X) - int(x), Y: int(cursor.Y) - int(y), Width: 2*int(x) + 1, Height: 2*int(y) + 1}
}

// startMu serializes starts and stops, so two racing starts cannot
// install duplicate hooks; mu stays for the hook thread's state access.
var startMu sync.Mutex

// WatchWindowLeave calls changed on a goroutine after outside presses and
// foreground changes. The caller rechecks current focus, including owned popups,
// and guards any in-flight callback after unregistering.
func WatchWindowLeave(hwnd uintptr, changed func(PrimaryPress)) (stop func(), err error) {
	return watchWindowEvents(&windowLeaveWatch{hwnd: hwnd, changed: changed})
}

func WatchSelectionPointer(pointer func(SelectionPointer)) (func(), error) {
	// Resolve the cursor API before dispatching time-sensitive hook events.
	if err := procGetCursorInfo.Find(); err != nil {
		return nil, fmt.Errorf("resolve GetCursorInfo: %w", err)
	}
	if err := procDoubleClickTime.Find(); err != nil {
		return nil, fmt.Errorf("resolve GetDoubleClickTime: %w", err)
	}
	stop, err := watchWindowEvents(&windowLeaveWatch{pointer: pointer})
	if err != nil {
		return nil, err
	}
	// Install on the UI thread, which pumps messages for this optional hook.
	// Use only the fact that a key was pressed to dismiss the saved selection.
	keyboard, _, err := procSetWindowsHookExW.Call(whKeyboardLL, selectionKeyboardCallback, 0, 0)
	if keyboard == 0 {
		stop()
		return nil, fmt.Errorf("watch selection button keyboard: %w", err)
	}
	return func() {
		procUnhookWindowsHookEx.Call(keyboard)
		stop()
	}, nil
}

func selectionKeyboardHookProc(code int, message, input uintptr) uintptr {
	const wmKeyDown, wmSysKeyDown = 0x0100, 0x0104
	if code == 0 && (message == wmKeyDown || message == wmSysKeyDown) {
		key := (*keyboardHookInput)(native(input))
		// The simulated copy must not dismiss the selection being read.
		copyInput := activeCopyInput.Load()
		if copyInput == nil || key.flags&0x10 == 0 || key.extra != copyInput.marker { // LLKHF_INJECTED
			watches, _ := watch.outside.Load().([]*windowLeaveWatch)
			for _, w := range watches {
				if w.pointer != nil {
					w.pointer(SelectionPointer{})
				}
			}
		}
	}
	result, _, _ := procCallNextHookEx.Call(0, uintptr(code), message, input)
	return result
}

func watchWindowEvents(w *windowLeaveWatch) (func(), error) {
	startMu.Lock()
	defer startMu.Unlock()
	if err := ensureWindowHooks(); err != nil {
		return nil, err
	}
	current, _ := watch.outside.Load().([]*windowLeaveWatch)
	watch.outside.Store(append(slices.Clone(current), w))
	return func() {
		startMu.Lock()
		defer startMu.Unlock()
		current, _ := watch.outside.Load().([]*windowLeaveWatch)
		watch.outside.Store(slices.DeleteFunc(slices.Clone(current), func(candidate *windowLeaveWatch) bool {
			return candidate == w
		}))
		stopWindowHooksIfIdle()
	}, nil
}

// ensureWindowHooks and stopWindowHooksIfIdle run under startMu.
func ensureWindowHooks() error {
	watch.mu.Lock()
	running := watch.handle != 0
	watch.mu.Unlock()
	if running {
		return nil
	}
	ready := make(chan error, 1)
	go runWindowHooks(ready)
	// Waiting here is safe: the hook goroutine takes only mu.
	return <-ready
}

func stopWindowHooksIfIdle() {
	outside, _ := watch.outside.Load().([]*windowLeaveWatch)
	if len(outside) != 0 {
		return
	}
	watch.mu.Lock()
	if watch.handle == 0 {
		watch.mu.Unlock()
		return
	}
	thread, done := watch.thread, watch.done
	watch.mu.Unlock()
	if posted, _, err := procPostThreadMessageW.Call(uintptr(thread), wmQuit, 0, 0); posted == 0 {
		log.Printf("stop mouse hook: PostThreadMessageW: %v", err)
		return
	}
	<-done
}

// runWindowHooks installs both hooks and pumps its thread's messages
// until a quit arrives, then unhooks both and reports itself gone.
func runWindowHooks(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// A low-level hook needs no module handle and calls back into this
	// thread, which the message pump below keeps alive.
	callback := syscall.NewCallback(mouseHookProc)
	h, _, err := procSetWindowsHookExW.Call(whMouseLL, callback, 0, 0)
	if h == 0 {
		ready <- fmt.Errorf("SetWindowsHookExW: %w", err)
		return
	}
	// Out-of-context events arrive on this message-pump thread. Unhook them on
	// the same thread; do not skip our process, since another bubble can activate.
	const wineventOutOfContext = 0
	foreground, _, err := procSetWinEventHook.Call(eventSystemForeground, eventSystemForeground, 0, syscall.NewCallback(foregroundHookProc), 0, 0, wineventOutOfContext)
	if foreground == 0 {
		procUnhookWindowsHookEx.Call(h)
		ready <- fmt.Errorf("SetWinEventHook: %w", err)
		return
	}
	// Create the message queue before the owner can post WM_QUIT.
	var m msg
	procPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 0)
	watch.mu.Lock()
	watch.handle = h
	watch.thread = windows.GetCurrentThreadId()
	watch.done = make(chan struct{})
	done := watch.done
	watch.mu.Unlock()
	ready <- nil

	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		// 0 on WM_QUIT, -1 on error; both end the pump.
		if int32(r) <= 0 {
			break
		}
	}
	procUnhookWinEvent.Call(foreground)
	procUnhookWindowsHookEx.Call(h)
	watch.mu.Lock()
	watch.handle = 0
	watch.thread = 0
	watch.mu.Unlock()
	close(done)
}

func foregroundHookProc(hook, event, hwnd, object, child, thread, timestamp uintptr) uintptr {
	if event != eventSystemForeground || hwnd == 0 {
		return 0
	}
	outside, _ := watch.outside.Load().([]*windowLeaveWatch)
	press := CapturePrimaryPress()
	for _, w := range outside {
		if w.pointer != nil {
			w.pointer(SelectionPointer{Kind: SelectionPointerSourceChanged})
		}
		// Avoid dispatching internal activation changes. The caller still
		// rechecks live focus because this event may already be stale.
		if w.changed != nil && !windowContains(w.hwnd, hwnd) {
			go w.changed(press)
		}
	}
	return 0
}

// mouseHookProc dispatches presses for outside-click detection and
// passes every event on untouched.
func mouseHookProc(code int, wparam uintptr, lparam uintptr) uintptr {
	if code >= 0 {
		switch wparam {
		case wmLButtonDown, wmLButtonUp, wmRButtonDown, wmMButtonDown, wmXButtonDown, wmMouseWheel, wmMouseHWheel:
			dispatchSelectionPointer(wparam, (*msllHookStruct)(native(lparam)))
		}
		switch wparam {
		case wmLButtonDown, wmRButtonDown, wmMButtonDown, wmXButtonDown:
			h := (*msllHookStruct)(native(lparam))
			if outside, _ := watch.outside.Load().([]*windowLeaveWatch); len(outside) != 0 {
				var press PrimaryPress
				if wparam == wmLButtonDown {
					press = PrimaryPress{At: time.Now(), Point: mygo.Point{X: int(h.X), Y: int(h.Y)}}
					lastPrimaryMousePress.Store(&press)
				}
				// A menu-only watch just needs the press and has no window to hit-test.
				for _, w := range outside {
					if w.changed != nil {
						go notifyOutside(outside, h.X, h.Y, press)
						break
					}
				}
			}
		}
	}
	r, _, _ := procCallNextHookEx.Call(0, uintptr(code), wparam, lparam)
	return r
}

// Keep the handle until the worker resolves it outside the mouse hook.
type cursorSample = uintptr

var procDoubleClickTime = modUser32.NewProc("GetDoubleClickTime")

func dispatchSelectionPointer(message uintptr, mouse *msllHookStruct) {
	// Remote-control software can inject the user's mouse gestures.
	watches, _ := watch.outside.Load().([]*windowLeaveWatch)
	for _, w := range watches {
		if w.pointer == nil {
			continue
		}
		event := SelectionPointer{At: time.Now(), Point: mygo.Point{X: int(mouse.X), Y: int(mouse.Y)}}
		switch message {
		case wmRButtonDown:
			event.Kind = SelectionPointerContext
		case wmLButtonDown:
			event.Kind = SelectionPointerDown
		case wmLButtonUp:
			event.Kind = SelectionPointerUp
		}
		if message == wmLButtonDown || message == wmLButtonUp {
			event.Shift = keyDown(0x10)
			interval, _, _ := procDoubleClickTime.Call()
			event.ClickInterval = time.Duration(interval) * time.Millisecond
			var info struct {
				size, flags uint32
				cursor      uintptr
				x, y        int32
			}
			info.size = uint32(unsafe.Sizeof(info))
			if ok, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&info))); ok != 0 && info.flags == 1 {
				event.cursor = info.cursor
			}
		}
		w.pointer(event)
	}
}

func SelectionPointerScreenPoint(point mygo.Point) mygo.Point {
	r, _ := physRectToDIP(float64(point.X), float64(point.Y), 1, 1)
	return mygo.Point{X: r.X, Y: r.Y}
}

// Resolve system handles once per gesture off the hook thread. A cursor
// scheme change between gestures must not leave cached handles behind.
func windowsCursors(down, up uintptr) (cursorShape, cursorShape) {
	if down == 0 && up == 0 {
		return cursorUnknown, cursorUnknown
	}
	shape := func(handle uintptr) cursorShape {
		if handle == 0 {
			return cursorUnknown
		}
		return cursorCustom
	}
	first, last := shape(down), shape(up)
	for _, ref := range []struct {
		id    uintptr
		shape cursorShape
	}{
		{32513, cursorText},                        // IDC_IBEAM
		{32512, cursorArrow}, {32649, cursorArrow}, // IDC_ARROW, IDC_HAND
		{32515, cursorCrosshair},                                 // IDC_CROSS
		{32514, cursorManipulation}, {32650, cursorManipulation}, // WAIT, APPSTARTING
		{32516, cursorManipulation}, {32651, cursorManipulation}, // UPARROW, HELP
		{32640, cursorManipulation}, {32641, cursorManipulation}, // SIZE, ICON
		{32642, cursorManipulation}, {32643, cursorManipulation}, // SIZENWSE, SIZENESW
		{32644, cursorManipulation}, {32645, cursorManipulation}, // SIZEWE, SIZENS
		{32646, cursorManipulation}, {32648, cursorManipulation}, // SIZEALL, NO
	} {
		h, _, _ := procLoadCursor.Call(0, ref.id)
		if h != 0 && h == down {
			first = ref.shape
		}
		if h != 0 && h == up {
			last = ref.shape
		}
		if first != cursorCustom && last != cursorCustom {
			break
		}
	}
	return first, last
}

func windowAtPhysicalPoint(x, y int32) uintptr {
	point := uint64(uint32(x)) | uint64(uint32(y))<<32
	hit, _, _ := procWindowFromPhysicalPoint.Call(uintptr(point))
	return hit
}

func notifyOutside(watches []*windowLeaveWatch, x, y int32, press PrimaryPress) {
	// The hook reports physical screen pixels. Resolve the child surface
	// to its top-level window before deciding whether the click is outside.
	hit := windowAtPhysicalPoint(x, y)
	for _, w := range watches {
		if w.changed != nil && !windowContains(w.hwnd, hit) {
			w.changed(press)
		}
	}
}

// WindowOwnsForeground includes owned popups and child surfaces of the bubble.
// Other app windows must still dismiss it.
func WindowOwnsForeground(hwnd uintptr) bool {
	foreground, _, _ := procGetForegroundWindow.Call()
	return windowContains(hwnd, foreground)
}

func windowContains(hwnd, hit uintptr) bool {
	if hwnd == 0 || hit == 0 {
		return false
	}
	if hit == hwnd {
		return true
	}
	const gaRoot, gwOwner = 2, 4
	root, _, _ := procGetAncestor.Call(hit, gaRoot)
	for root != 0 {
		if root == hwnd {
			return true
		}
		root, _, _ = procGetWindow.Call(root, gwOwner)
	}
	return false
}
