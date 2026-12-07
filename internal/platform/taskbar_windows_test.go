package platform

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestTaskbarPinUsesItsOwnIcon(t *testing.T) {
	// A pin made from a running window needs its own icon and relaunch
	// command so the Shell can keep using that icon after Sotto exits.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()

	user32 := windows.NewLazySystemDLL("user32.dll")
	class, err := windows.UTF16PtrFromString("STATIC")
	if err != nil {
		t.Fatal(err)
	}
	const wsPopup = 0x80000000
	hwnd, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, wsPopup, 0, 0, 1, 1, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatalf("create hidden taskbar test window: %v", err)
	}
	defer user32.NewProc("DestroyWindow").Call(hwnd)

	const exe = `C:\Program Files\Sotto\Sotto.exe`
	const icon = `C:\Program Files\Sotto\taskbar-windows.ico`
	store, err := windowPropertyStore(hwnd)
	if err != nil {
		t.Fatal(err)
	}
	defer store.release()

	// An invalid display name fails after the command and icon were set.
	// A partial pin must not survive a failed configuration.
	if err := store.configure(exe, icon, "invalid\x00name", taskbarAppID); err == nil {
		t.Fatal("accepted a display name containing a NUL")
	}
	for _, id := range []uint32{relaunchCommandProperty, relaunchIconProperty} {
		if got := readTaskbarString(t, store, id); got != "" {
			t.Errorf("property %d survived rollback: %q", id, got)
		}
	}

	if err := store.configure(exe, icon, "Sotto", taskbarAppID); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := store.clear(); err != nil {
			t.Error(err)
		}
	}()
	for _, want := range []struct {
		id   uint32
		text string
	}{
		{relaunchCommandProperty, `"C:\Program Files\Sotto\Sotto.exe"`},
		{relaunchIconProperty, icon + ",0"},
		{relaunchDisplayNameProperty, "Sotto"},
		{appIDProperty, taskbarAppID},
	} {
		if got := readTaskbarString(t, store, want.id); got != want.text {
			t.Errorf("window property %d = %q, want %q", want.id, got, want.text)
		}
	}
}

func readTaskbarString(t *testing.T, store *taskbarPropertyStore, id uint32) string {
	t.Helper()
	key := taskbarPropertyKey{format: appUserModelPropertySet, id: id}
	var value taskbarPropVariant
	hr, _, _ := syscall.SyscallN(store.vtable.getValue, uintptr(unsafe.Pointer(store)), uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&value)))
	if int32(hr) < 0 {
		t.Fatalf("get window property %d: %v", id, windows.Errno(uint32(hr)))
	}
	defer windows.NewLazySystemDLL("ole32.dll").NewProc("PropVariantClear").Call(uintptr(unsafe.Pointer(&value)))
	if value.kind == 0 {
		return ""
	}
	if value.kind != vtLPWSTR {
		t.Fatalf("unexpected type %d for window property %d", value.kind, id)
	}
	return windows.UTF16PtrToString(value.text)
}
