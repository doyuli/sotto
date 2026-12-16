package selection

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWindowsNativeEditRange(t *testing.T) {
	// A read-only Unicode Edit can supply selection text even without UIA.
	// Keep the control hidden and never move the user's keyboard focus.
	host := newHookTestWindow(t)(0, 0x80000000) // WS_POPUP
	class, err := windows.UTF16PtrFromString("Edit")
	if err != nil {
		t.Fatal(err)
	}
	text, err := windows.UTF16PtrFromString("a🙂中z")
	if err != nil {
		t.Fatal(err)
	}
	const wsChild = 0x40000000
	control, _, err := modUser32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)),
		uintptr(unsafe.Pointer(text)), wsChild|editStyleReadOnly, 0, 0, 100, 20, host, 0, 0, 0)
	runtime.KeepAlive(class)
	runtime.KeepAlive(text)
	if control == 0 {
		t.Fatalf("create Edit: %v", err)
	}
	// Destroying the test host also destroys its child.
	thread, pid := windowThread(host)
	e := winEdit{window: host, control: control, pid: pid, thread: thread}
	const emSetSel = 0x00B1
	if _, err := editMessage(control, emSetSel, 1, 4); err != nil {
		t.Fatal(err)
	}
	sel, _, err := readEditRange(t.Context(), e.selectionOffsets, e.readText)
	if err != nil || sel.text != "🙂中" {
		t.Fatalf("selection = %q, err = %v", sel.text, err)
	}
	if target := e.replacement(t.Context(), Selection{Text: sel.text}, sel); target != nil {
		t.Fatal("offered replacement for a read-only Edit")
	}
}
