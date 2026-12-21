package selection

import (
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

// Chromium's BrowserAccessibilityManagerWin also fires this WinEvent on
// DOCUMENT_SELECTION_CHANGED (IAccessible2 AccessibleEventID.idl).
const ia2CaretMoved = 0x11b

var (
	touchCaretCallback = windows.NewCallback(touchCaretMoved)
	procLastInputInfo  = modUser32.NewProc("GetLastInputInfo")
	procSelectionTicks = modKernel32.NewProc("GetTickCount64")
)

type touchWatch struct {
	refresh, done              chan struct{}
	handler                    atomic.Uintptr
	lastFinger, lastOtherInput atomic.Uint32
}

func newTouchWatch() *touchWatch {
	const smDigitizer, touchScreens = 94, 0x03 // NID_INTEGRATED_TOUCH | NID_EXTERNAL_TOUCH
	devices, _, _ := procGetSystemMetrics.Call(smDigitizer)
	if devices&touchScreens == 0 {
		return nil
	}
	return &touchWatch{refresh: make(chan struct{}, 1), done: make(chan struct{})}
}

// A caret event is only a wakeup, not evidence of selected text. Never
// call into an accessibility provider on the WinEvent delivery thread.
func touchCaretMoved(_, event, hwnd, _, _, _, timestamp uintptr) uintptr {
	if event != ia2CaretMoved || hwnd == 0 {
		return 0
	}
	root, _, _ := procGetAncestor.Call(hwnd, 2) // GA_ROOT
	foreground, pid, class := foregroundWindow()
	if root != foreground || !strings.HasPrefix(class, "Chrome_WidgetWin_") {
		return 0
	}
	if _, owner := windowThread(hwnd); owner != pid {
		return 0
	}
	watches, _ := watch.outside.Load().([]*windowLeaveWatch)
	for _, w := range watches {
		if w.touch != nil {
			w.dispatchTouchChange(foreground, 0, uint32(timestamp))
		}
	}
	return 0
}

func (w *windowLeaveWatch) dispatchTouchChange(hwnd, handler uintptr, eventTick uint32) {
	input := struct{ size, tick uint32 }{size: 8}
	if ok, _, _ := procLastInputInfo.Call(uintptr(unsafe.Pointer(&input))); ok == 0 {
		return
	}
	cursor := currentSelectionCursor()
	now, _, _ := procSelectionTicks.Call()
	const cursorSuppressed = 2
	if !touchChangeEligible(uint32(now), input.tick, w.touch.lastOtherInput.Load(), w.touch.lastFinger.Load(), eventTick, cursor.flags&cursorSuppressed != 0) {
		return
	}
	foreground, _, _ := procGetForegroundWindow.Call()
	if foreground != hwnd || handler != 0 && handler != w.touch.handler.Load() {
		return
	}
	w.pointer(SelectionPointer{
		Kind: SelectionTouchChanged, Touch: true, source: hwnd,
		At: time.Now(), Point: mygo.Point{X: int(cursor.x), Y: int(cursor.y)},
	})
}
