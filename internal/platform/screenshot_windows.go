//go:build windows

package platform

import "golang.org/x/sys/windows"

var getScreenshotForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("GetForegroundWindow")

// ForegroundSource identifies the foreground window while an entry is pending.
func ForegroundSource() uintptr {
	hwnd, _, _ := getScreenshotForegroundWindow.Call()
	return hwnd
}
