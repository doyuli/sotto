//go:build windows

package platform

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	focusUser32              = windows.NewLazySystemDLL("user32.dll")
	getForegroundWindow      = focusUser32.NewProc("GetForegroundWindow")
	setForegroundWindow      = focusUser32.NewProc("SetForegroundWindow")
	getWindowThreadProcessID = focusUser32.NewProc("GetWindowThreadProcessId")
)

// ForegroundSource identifies the foreground window while an entry is pending.
func ForegroundSource() uintptr {
	hwnd, _, _ := getForegroundWindow.Call()
	return hwnd
}

// FocusReturnTo remembers the window owner before focus changes. Only
// invoke it while the presenting window still has keyboard focus.
func FocusReturnTo(hwnd uintptr) func() {
	pid := windowPID(hwnd)
	if pid == 0 || pid == uint32(os.Getpid()) {
		return nil
	}
	return func() {
		if windowPID(hwnd) == pid {
			setForegroundWindow.Call(hwnd)
		}
	}
}

func windowPID(hwnd uintptr) uint32 {
	var pid uint32
	getWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid
}
