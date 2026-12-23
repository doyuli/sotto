//go:build windows

package selection

import (
	"context"
	"crypto/sha256"
	"fmt"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procEditThreadInfo     = modUser32.NewProc("GetGUIThreadInfo")
	procEditWindowStyle    = modUser32.NewProc("GetWindowLongPtrW")
	procEditWindowEnabled  = modUser32.NewProc("IsWindowEnabled")
	procEditWindowUnicode  = modUser32.NewProc("IsWindowUnicode")
	procEditSendMessage    = modUser32.NewProc("SendMessageTimeoutW")
	procEditGiveForeground = modUser32.NewProc("SetForegroundWindow")
)

const (
	editMessageNull       = 0x0000
	editMessageGetText    = 0x000D
	editMessageTextLength = 0x000E
	editMessageGetSel     = 0x00B0
	editMessageReplaceSel = 0x00C2
	editMessageTextLimit  = 0x00D5
	editStyleMultiline    = 0x0004
	editTextLimit         = 256 * 1024 // UTF-16 code units
)

type winEdit struct {
	window, control uintptr
	pid, thread     uint32
	readRange       nativeRangeReader
}

func threadFocus(thread uint32) uintptr {
	var info struct {
		size, flags                               uint32
		active, focus, capture, menu, move, caret uintptr
		caretRect                                 [4]int32
	}
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, _ := procEditThreadInfo.Call(uintptr(thread), uintptr(unsafe.Pointer(&info)))
	if ok == 0 || info.flags&0x001E != 0 { // move/size and menu modes
		return 0
	}
	return info.focus
}

func windowThread(hwnd uintptr) (uint32, uint32) {
	var pid uint32
	thread, _, _ := procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return uint32(thread), pid
}

func (e winEdit) sourceWindowPresent() bool {
	thread, pid := windowThread(e.window)
	return e.thread != 0 && thread == e.thread && pid == e.pid &&
		(e.control == 0 || windowContains(e.window, e.control))
}

func (e winEdit) focusedControl() bool {
	if !e.sourceWindowPresent() {
		return false
	}
	focus := threadFocus(e.thread)
	return windowContains(e.window, focus) && (e.control == 0 || focus == e.control)
}

func (e winEdit) sourceAvailable(bubble uintptr) bool {
	if !e.sourceWindowPresent() {
		return false
	}
	focus := threadFocus(e.thread)
	if sameForeground(e.window, e.pid) {
		return windowContains(e.window, focus) && (e.control == 0 || focus == e.control)
	}
	// Inactive threads can report no focus. Activation must restore the
	// exact original control before any write.
	return WindowOwnsForeground(bubble) && (focus == 0 || windowContains(e.window, focus) && (e.control == 0 || focus == e.control))
}

// For native Edit controls the style gives an explicit read-only or password
// signal even when UI Automation cannot describe the selection.
func (e winEdit) editStyle() (style uintptr, enabled, known bool) {
	if e.control == 0 {
		return 0, false, false
	}
	thread, pid := windowThread(e.control)
	root, _, _ := procGetAncestor.Call(e.control, 2) // GA_ROOT
	if root != e.window || thread != e.thread || pid != e.pid || windowClass(e.control) != "Edit" {
		return 0, false, false
	}
	index := int32(-16) // GWL_STYLE
	style, _, _ = procEditWindowStyle.Call(e.control, uintptr(index))
	active, _, _ := procEditWindowEnabled.Call(e.control)
	return style, active != 0, style != 0
}

const editStylePassword = 0x0020
const editStyleReadOnly = 0x0800

// Unknown control styles are common in custom editors that support Ctrl+V.
func (e winEdit) editBlocked() bool {
	style, enabled, known := e.editStyle()
	return known && (!enabled || style&(editStyleReadOnly|editStylePassword) != 0)
}

func (e winEdit) style() (uintptr, bool) {
	style, enabled, known := e.editStyle()
	unicode, _, _ := procEditWindowUnicode.Call(e.control)
	const unsupported = 0x0008 | 0x0010 | editStylePassword | editStyleReadOnly | 0x2000 // case, password, read-only, numeric
	return style, known && enabled && unicode != 0 && style&unsupported == 0
}

// The system marshals these system messages between processes. Keep their
// buffers alive through the call and bound waits for an unresponsive editor.
//
//go:uintptrescapes
func editMessage(hwnd, message, wp, lp uintptr) (uintptr, error) {
	const flags = 0x01 | 0x02 | 0x20 // SMTO_BLOCK, SMTO_ABORTIFHUNG, SMTO_ERRORONEXIT
	var result uintptr
	if ok, _, err := procEditSendMessage.Call(hwnd, message, wp, lp, flags, 150, uintptr(unsafe.Pointer(&result))); ok == 0 {
		return 0, fmt.Errorf("send edit message 0x%x: %w", message, err)
	}
	return result, nil
}

func (e winEdit) readText() []uint16 {
	n, err := editMessage(e.control, editMessageTextLength, 0, 0)
	if err != nil || n > editTextLimit {
		return nil
	}
	buffer := make([]uint16, n+1)
	got, err := editMessage(e.control, editMessageGetText, uintptr(len(buffer)), uintptr(unsafe.Pointer(&buffer[0])))
	runtime.KeepAlive(buffer)
	if err != nil || got != n {
		return nil
	}
	return buffer[:got]
}

func (e winEdit) selectionOffsets() (start, end uint32, ok bool) {
	_, err := editMessage(e.control, editMessageGetSel, uintptr(unsafe.Pointer(&start)), uintptr(unsafe.Pointer(&end)))
	return start, end, err == nil
}

// Read-only Edit controls can still supply text. Never send WM_GETTEXT to
// a password field, an unrelated control, or a custom editor.
func (e winEdit) readEditFallback(ctx context.Context) (editSelection, error) {
	style, enabled, known := e.editStyle()
	if !known {
		return editSelection{}, ErrSourceChanged
	}
	if style&editStylePassword != 0 {
		return editSelection{}, ErrProtectedSelection
	}
	unicode, _, _ := procEditWindowUnicode.Call(e.control)
	if !enabled || unicode == 0 {
		return editSelection{}, nil
	}
	if !e.focusedControl() {
		return editSelection{}, ErrSourceChanged
	}
	sel, content, err := readEditRange(ctx, e.selectionOffsets, e.readText)
	if !e.focusedControl() {
		return editSelection{}, ErrSourceChanged
	}
	if wantsReplacement(ctx) && style&editStyleReadOnly == 0 {
		sel.fingerprint(content)
	}
	return sel, err
}

// Only replacement needs a digest of the entire field. The button never
// retains the unselected text.
func (sel *editSelection) fingerprint(content []uint16) {
	if len(content) != 0 {
		bytes := unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(content))), 2*len(content))
		sel.digest = sha256.Sum256(bytes)
	}
}

func (e winEdit) readReplacementRange(ctx context.Context) (editSelection, []uint16, error) {
	if _, ok := e.style(); !ok {
		return editSelection{}, nil, nil
	}
	sel, content, err := readEditRange(ctx, e.selectionOffsets, e.readText)
	sel.fingerprint(content)
	return sel, content, err
}

func (e winEdit) replacement(ctx context.Context, original Selection, native editSelection) *Replacement {
	if e.thread == 0 || original.Text == "" || original.uiaReplacementBlocked || e.editBlocked() {
		return nil
	}
	if native.text == "" {
		if e.focusedControl() && sameForeground(e.window, e.pid) {
			var err error
			native, _, err = e.readReplacementRange(ctx)
			if err != nil {
				// Never turn a moved range into an unverified paste target.
				return nil
			}
		}
	} else if _, writable := e.style(); !writable {
		// A readable Edit may still require the existing paste path.
		native = editSelection{}
	}
	return &Replacement{
		focus:         e.requestReplacementFocus,
		validatePaste: func(ctx context.Context) error { return e.validatePaste(ctx, original, native) },
		apply: func(ctx context.Context, text string, protectClipboard bool) error {
			if err := e.verifyReplacementFocus(ctx); err != nil {
				return err
			}
			if e.control == 0 {
				// Pin the control for the duration of the paste even if it
				// could not be identified at the time of the original grab.
				e.control = threadFocus(e.thread)
				if e.control == 0 {
					return ErrSourceChanged
				}
			}
			if e.editBlocked() {
				return ErrSourceChanged
			}
			if sameWindowsText(native.text, original.Text) {
				return e.replace(ctx, native, text)
			}
			select {
			case original.uiaLocation = <-original.uiaOrigin:
			default:
				// A slow or unsupported UIA provider may omit the range.
			}
			return e.paste(ctx, original, text, protectClipboard)
		},
	}
}

func (e winEdit) requestReplacementFocus(bubble uintptr) error {
	if !e.sourceAvailable(bubble) {
		return ErrSourceChanged
	}
	if !sameForeground(e.window, e.pid) {
		if !WindowOwnsForeground(bubble) {
			return ErrSourceChanged
		}
		if ok, _, _ := procEditGiveForeground.Call(e.window); ok == 0 {
			return ErrSourceChanged
		}
	}
	return nil
}

func (e winEdit) verifyReplacementFocus(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !sameForeground(e.window, e.pid) {
		return ErrSourceChanged
	}
	// Activation runs on the target thread. Wait for it to restore focus
	// before verifying the editor, without blocking the UI thread.
	if _, err := editMessage(e.window, editMessageNull, 0, 0); err != nil {
		return err
	}
	if !e.focusedControl() || !sameForeground(e.window, e.pid) {
		return ErrSourceChanged
	}
	return nil
}

func (e winEdit) replace(ctx context.Context, sel editSelection, text string) error {
	style, ok := e.style()
	if !ok {
		return ErrSourceChanged
	}
	if err := checkEditLines(text, style&editStyleMultiline != 0); err != nil {
		return err
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	replacement, err := windows.UTF16FromString(text)
	if err != nil {
		return fmt.Errorf("encode replacement: %w: %w", errReplacementUnavailable, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := e.verifyReplacementFocus(ctx); err != nil {
		return err
	}
	limit, err := editMessage(e.control, editMessageTextLimit, 0, 0)
	if err != nil {
		return err
	}
	current, content, err := e.readReplacementRange(ctx)
	if err != nil {
		return err
	}
	if current != sel || threadFocus(e.thread) != e.control || !sameForeground(e.window, e.pid) {
		return ErrSourceChanged
	}
	if err := sel.checkEditLength(len(content), len(replacement)-1, min(limit, editTextLimit)); err != nil {
		return err
	}
	expected := windows.UTF16ToString(content[:sel.start]) + text + windows.UTF16ToString(content[sel.end:])
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err = editMessage(e.control, editMessageReplaceSel, 1, uintptr(unsafe.Pointer(&replacement[0])))
	runtime.KeepAlive(replacement)
	if err != nil {
		return err
	}
	if actual := e.readText(); actual == nil || windows.UTF16ToString(actual) != expected {
		return fmt.Errorf("could not verify the new edit contents: %w", ErrReplacementUnconfirmed)
	}
	return nil
}
