//go:build windows

package selection

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"sotto/internal/screencoords"

	"golang.org/x/sys/windows"
)

// Win32 plumbing for the selection paths: key synthesis, the raw
// clipboard, the foreground window, and the physical-to-DIP conversion
// that matches mygo's screen coordinates. Everything goes through
// LazyProcs so nothing loads until a grab needs it.

var (
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	modOleAut32 = windows.NewLazySystemDLL("oleaut32.dll")

	procSendInput                  = modUser32.NewProc("SendInput")
	procGetAsyncKeyState           = modUser32.NewProc("GetAsyncKeyState")
	procGetForegroundWindow        = modUser32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId   = modUser32.NewProc("GetWindowThreadProcessId")
	procGetClassNameW              = modUser32.NewProc("GetClassNameW")
	procGetClipboardSequenceNumber = modUser32.NewProc("GetClipboardSequenceNumber")
	procOpenClipboard              = modUser32.NewProc("OpenClipboard")
	procCloseClipboard             = modUser32.NewProc("CloseClipboard")
	procEmptyClipboard             = modUser32.NewProc("EmptyClipboard")
	procEnumClipboardFormats       = modUser32.NewProc("EnumClipboardFormats")
	procGetClipboardData           = modUser32.NewProc("GetClipboardData")
	procSetClipboardData           = modUser32.NewProc("SetClipboardData")
	procGetClipboardOwner          = modUser32.NewProc("GetClipboardOwner")
	procRegisterClipboardFormatW   = modUser32.NewProc("RegisterClipboardFormatW")

	procGlobalAlloc  = modKernel32.NewProc("GlobalAlloc")
	procGlobalFree   = modKernel32.NewProc("GlobalFree")
	procGlobalLock   = modKernel32.NewProc("GlobalLock")
	procGlobalUnlock = modKernel32.NewProc("GlobalUnlock")
	procGlobalSize   = modKernel32.NewProc("GlobalSize")

	procSafeArrayGetLBound  = modOleAut32.NewProc("SafeArrayGetLBound")
	procSafeArrayGetUBound  = modOleAut32.NewProc("SafeArrayGetUBound")
	procSafeArrayGetElement = modOleAut32.NewProc("SafeArrayGetElement")
	procSafeArrayDestroy    = modOleAut32.NewProc("SafeArrayDestroy")
)

// Virtual-key codes and SendInput constants.
const (
	vkControl = 0x11
	vkC       = 0x43
	vkV       = 0x56
	vkInsert  = 0x2D

	inputKeyboard  = 1
	keyeventfKeyUp = 0x0002
	gmemMoveable   = 0x0002
	cfUnicodeText  = 13
)

// keyboardInput is SendInput's INPUT struct for a keyboard event, 40
// bytes on amd64: type, then the union (a KEYBDINPUT at its start,
// padded to the union's MOUSEINPUT width). The pads place every field
// exactly where Win32 expects it; a unit test pins the size.
type keyboardInput struct {
	Type    uint32
	pad1    uint32
	WVk     uint16
	WScan   uint16
	DwFlags uint32
	Time    uint32
	pad2    uint32
	Extra   uintptr
	pad3    [8]byte
}

// Send the entire chord as one batch. Even an incomplete batch may
// include the key-down, so distinguish it from a rejected dispatch.
func sendKeys(events ...keyboardInput) (dispatched bool, err error) {
	if len(events) == 0 {
		return false, nil
	}
	n, _, _ := procSendInput.Call(uintptr(len(events)), uintptr(unsafe.Pointer(&events[0])), unsafe.Sizeof(events[0]))
	if n != uintptr(len(events)) {
		return n != 0, fmt.Errorf("SendInput queued %d of %d events", n, len(events))
	}
	return true, nil
}

func keyEvent(vk uint16, up bool) keyboardInput {
	flags := uint32(0)
	if up {
		flags = keyeventfKeyUp
	}
	return keyboardInput{Type: inputKeyboard, WVk: vk, DwFlags: flags}
}

// Scan the virtual-key range, including mouse buttons and custom shortcuts.
func copyControlsDown(down func(uint16) bool) bool {
	for vk := uint16(0x01); vk <= 0xFE; vk++ {
		if down(vk) {
			return true
		}
	}
	return false
}

func keyDown(vk uint16) bool {
	state, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return int16(state) < 0
}

// copyChord is the key sequence a simulated copy sends. The modifiers go
// down in order and up in reverse.
type copyChord struct {
	modifiers []uint16
	key       uint16
}

// copyChordFor picks the copy chord for a window class, and reports whether
// a simulated copy is safe there at all. Ctrl+C is the copy in almost every
// app; the classic consoles use Ctrl+Insert. Windows Terminal has no safe
// chord: its Ctrl+Shift+C copies a selection but, with none, reaches the
// terminal as Ctrl+C and interrupts the running program. Its UIA answers a
// selection reliably, so skipping the copy costs nothing.
func copyChordFor(class string) (copyChord, bool) {
	switch class {
	case "ConsoleWindowClass", "mintty": // legacy conhost, Git Bash
		return copyChord{modifiers: []uint16{vkControl}, key: vkInsert}, true
	case "CASCADIA_HOSTING_WINDOW_CLASS": // Windows Terminal
		return copyChord{}, false
	default:
		return copyChord{modifiers: []uint16{vkControl}, key: vkC}, true
	}
}

// sendCopy sends one copy chord.
func sendCopy(chord copyChord, marker uintptr) bool {
	_, err := sendKeys(copyKeyEvents(chord, marker, keyDown)...)
	return err == nil
}

func copyKeyEvents(chord copyChord, marker uintptr, down func(uint16) bool) []keyboardInput {
	events := []keyboardInput{}
	// Do not release a modifier the user is physically holding.
	for _, mod := range chord.modifiers {
		if !down(mod) {
			events = append(events, keyEvent(mod, false))
		}
	}
	events = append(events, keyEvent(chord.key, false), keyEvent(chord.key, true))
	for i := len(events) - 3; i >= 0; i-- {
		events = append(events, keyEvent(events[i].WVk, true))
	}
	for i := range events {
		events[i].Extra = marker
	}
	return events
}

// foregroundWindow identifies the foreground window: its handle, the
// process id that owns it, and its window class, read as one snapshot.
func foregroundWindow() (hwnd uintptr, pid uint32, class string) {
	hwnd, _, _ = procGetForegroundWindow.Call()
	if hwnd == 0 {
		return 0, 0, ""
	}
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return hwnd, pid, windowClass(hwnd)
}

func windowClass(hwnd uintptr) string {
	var buf [128]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n > 0 && n < uintptr(len(buf)) {
		return syscall.UTF16ToString(buf[:n])
	}
	return ""
}

// clipboardSeq is the clipboard's change counter.
func clipboardSeq() uint32 {
	seq, _, _ := procGetClipboardSequenceNumber.Call()
	return uint32(seq)
}

// A missing owner window permits reading a stable copy, but cannot authorize restoration.
func checkClipboardOwner(sourcePID uint32) (bool, error) {
	// A null HWND can also signal an API error. Callers hold the OS thread.
	procSetLastError.Call(0)
	hwnd, _, callErr := procGetClipboardOwner.Call()
	if hwnd == 0 && callErr != syscall.Errno(0) {
		return false, fmt.Errorf("get clipboard owner: %w: %w", ErrClipboardVerification, callErr)
	}
	var pid uint32
	if hwnd != 0 {
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	}
	return classifyClipboardOwner(sourcePID, hwnd, pid)
}

func classifyClipboardOwner(sourcePID uint32, hwnd uintptr, pid uint32) (bool, error) {
	if hwnd == 0 {
		return false, nil
	}
	if pid == 0 || pid != sourcePID {
		return false, fmt.Errorf("clipboard owner hwnd=%x pid=%d source_pid=%d: %w: %w", hwnd, pid, sourcePID, ErrClipboardVerification, ErrSourceChanged)
	}
	return true, nil
}

// Called with the clipboard open immediately before replacing its contents.
func checkCopiedClipboard(pid uint32, sequence uint32, wasOwned bool) error {
	if clipboardSeq() != sequence {
		return ErrClipboardVerification
	}
	owned, err := checkClipboardOwner(pid)
	if err != nil {
		return err
	}
	if owned != wasOwned {
		return ErrClipboardVerification
	}
	return nil
}

// openClipboard opens the clipboard, retrying: another process can hold
// it briefly, and a grab must not fail over that.
func openClipboard() bool { return openClipboardFor(0) }

func openClipboardFor(owner uintptr) bool {
	for attempt := 0; attempt < 10; attempt++ {
		ok, _, _ := procOpenClipboard.Call(owner)
		if ok != 0 {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func closeClipboard() { procCloseClipboard.Call() }

// prepareClipboardRestore allocates every handle before simulated copy can
// replace the original. Successful SetClipboardData transfers its handle;
// only untransferred handles may be freed or retried.
type preparedClipboard struct {
	owner   uintptr
	formats []clipboardFormat
	handles []uintptr
}

func prepareClipboardRestore(snap *clipboardSnapshot) (*preparedClipboard, error) {
	formats := append([]clipboardFormat(nil), snap.formats...)
	markers := []struct {
		name string
		data []byte
	}{
		{"CanIncludeInClipboardHistory", []byte{0, 0, 0, 0}},
		{"CanUploadToCloudClipboard", []byte{0, 0, 0, 0}},
		{"ExcludeClipboardContentFromMonitorProcessing", []byte{1}},
	}
	var protected []clipboardFormat
	for _, marker := range markers {
		name, _ := syscall.UTF16PtrFromString(marker.name)
		id, _, err := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(name)))
		if id == 0 {
			return nil, fmt.Errorf("register clipboard protection %s: %w", marker.name, err)
		}
		protected = append(protected, clipboardFormat{id: uint16(id), data: marker.data})
		filtered := formats[:0]
		for _, f := range formats {
			if f.id != uint16(id) {
				filtered = append(filtered, f)
			}
		}
		formats = filtered
	}
	owner, err := newClipboardOwner()
	if err != nil {
		return nil, err
	}
	p := &preparedClipboard{owner: owner, formats: append(protected, formats...)}
	p.handles = make([]uintptr, len(p.formats))
	for i, f := range p.formats {
		h, err := prepareClipboardFormat(f)
		if err != nil {
			p.free()
			return nil, fmt.Errorf("prepare clipboard format %d (%s), bytes=%d: %w", f.id, clipboardFormatName(f.id), len(f.data), err)
		}
		p.handles[i] = h
		// The native handle now owns a copy. Restoration only needs the format ID.
		p.formats[i].data = nil
	}
	return p, nil
}

func (p *preparedClipboard) free() {
	if p.owner != 0 {
		procDestroyWindow.Call(p.owner)
		p.owner = 0
	}
	for i, h := range p.handles {
		if h != 0 {
			if p.formats[i].id == cfPalette {
				procDeleteObject.Call(h)
			} else {
				procGlobalFree.Call(h)
			}
			p.handles[i] = 0
		}
	}
}

// Closing a write can publish more formats. Accept sequence changes only
// while the window created for this transaction still owns the clipboard.
func (p *preparedClipboard) ownedSequence() (uint32, error) {
	seq := clipboardSeq()
	owner, _, _ := procGetClipboardOwner.Call()
	if owner != p.owner {
		return 0, ErrSourceChanged
	}
	return seq, nil
}

// Caller pins the OS thread through Open/CloseClipboard and owns a real HWND.
// A changed clipboard is deliberately untouched; all other failures are surfaced.
func (p *preparedClipboard) restore(unchanged func() bool) error {
	_, _, err := p.write(func() error {
		if !unchanged() {
			return ErrSourceChanged
		}
		return nil
	})
	return err
}

// Keep the last known owned sequence for cleanup if publishing fails. A
// paste waits for publication to settle after CloseClipboard before dispatch.
func (p *preparedClipboard) write(check func() error) (sequence uint32, changed bool, err error) {
	if !openClipboardFor(p.owner) {
		return 0, false, fmt.Errorf("open clipboard for write: clipboard remained unavailable")
	}
	defer closeClipboard()
	err = restoreClipboardFormats(len(p.formats), 3, check, func() error {
		if ok, _, err := procEmptyClipboard.Call(); ok == 0 {
			return fmt.Errorf("empty clipboard: %w", err)
		}
		changed = true
		return nil
	}, func(i int) error {
		if ok, _, err := procSetClipboardData.Call(uintptr(p.formats[i].id), p.handles[i]); ok == 0 {
			return fmt.Errorf("restore clipboard format %d (%s): %w", p.formats[i].id, clipboardFormatName(p.formats[i].id), err)
		}
		p.handles[i] = 0
		return nil
	})
	return clipboardSeq(), changed, err
}

// readClipboardText returns the clipboard's Unicode text. Windows
// synthesizes it from the older text formats, so one format covers all.
func readClipboardText() string {
	if !openClipboard() {
		return ""
	}
	defer closeClipboard()
	return readOpenClipboardText()
}

func readOpenClipboardText() string {
	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return ""
	}
	size, _, _ := procGlobalSize.Call(h)
	if size < 2 {
		return ""
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return ""
	}
	defer procGlobalUnlock.Call(h)
	runes := unsafe.Slice((*uint16)(native(p)), size/2)
	return syscall.UTF16ToString(runes)
}

// physRectToDIP uses the same display selection as screen capture, so an
// off-screen or cross-display UIA rectangle cannot pick an arbitrary monitor.
func physRectToDIP(x, y, w, h float64) (Rect, bool) {
	if w <= 0 || h <= 0 {
		return Rect{}, false
	}
	r, ok := screencoords.Current().PixelsToDIP(x, y, w, h)
	return Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}, ok
}
