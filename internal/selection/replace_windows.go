//go:build windows

package selection

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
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
}

type editSelection struct {
	start, end uint32
	text       string
	digest     [sha256.Size]byte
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
		windowContains(e.window, e.control)
}

func (e winEdit) focusedControl() bool {
	return e.sourceWindowPresent() && threadFocus(e.thread) == e.control
}

func (e winEdit) sourceAvailable(bubble uintptr) bool {
	if !e.sourceWindowPresent() {
		return false
	}
	focus := threadFocus(e.thread)
	if sameForeground(e.window, e.pid) {
		return focus == e.control
	}
	// Inactive threads can report no focus. Activation must restore the
	// exact original control before any write.
	return WindowOwnsForeground(bubble) && (focus == 0 || focus == e.control)
}

func (e winEdit) style() (uintptr, bool) {
	if e.control == 0 {
		return 0, false
	}
	thread, pid := windowThread(e.control)
	root, _, _ := procGetAncestor.Call(e.control, 2) // GA_ROOT
	if root != e.window || thread != e.thread || pid != e.pid || windowClass(e.control) != "Edit" {
		return 0, false
	}
	enabled, _, _ := procEditWindowEnabled.Call(e.control)
	unicode, _, _ := procEditWindowUnicode.Call(e.control)
	const unsupported = 0x0008 | 0x0010 | 0x0020 | 0x0800 | 0x2000 // ES_UPPERCASE, ES_LOWERCASE, ES_PASSWORD, ES_READONLY, ES_NUMBER
	index := int32(-16)                                            // GWL_STYLE
	style, _, _ := procEditWindowStyle.Call(e.control, uintptr(index))
	return style, style != 0 && enabled != 0 && unicode != 0 && style&unsupported == 0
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

func (e winEdit) readSelection() (sel editSelection, content []uint16) {
	if _, ok := e.style(); !ok {
		return editSelection{}, nil
	}
	_, err := editMessage(e.control, editMessageGetSel, uintptr(unsafe.Pointer(&sel.start)), uintptr(unsafe.Pointer(&sel.end)))
	if err != nil || sel.start >= sel.end {
		return editSelection{}, nil
	}
	content = e.readText()
	if sel.end > uint32(len(content)) {
		return editSelection{}, nil
	}
	sel.text = windows.UTF16ToString(content[sel.start:sel.end])
	// Keep the selection and a fingerprint while the card is open. The
	// remainder of the field's text is needed only during the native calls.
	bytes := unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(content))), 2*len(content))
	sel.digest = sha256.Sum256(bytes)
	return sel, content
}

func (e winEdit) replacement(original Selection) *Replacement {
	fromClipboard := original.Via == "clipboard"
	if e.control == 0 || original.uiaOrigin == nil || (!fromClipboard && original.uiaPoint == 0) {
		return nil
	}
	var native editSelection
	return &Replacement{
		check: func(ctx context.Context, bubble uintptr) (err error) {
			started := time.Now()
			defer func() {
				if err != nil && !errors.Is(err, context.Canceled) {
					logSelection(ctx, "replacement check elapsed=%s err=%v", time.Since(started).Round(time.Millisecond), err)
				}
			}()
			select {
			case original.uiaLocation = <-original.uiaOrigin:
				if original.uiaLocation.editor == "" {
					return fmt.Errorf("identify original UIA range: %w", ErrNoSelection)
				}
			case <-ctx.Done():
				return fmt.Errorf("await original UIA range: %w", ctx.Err())
			}
			if !e.sourceAvailable(bubble) {
				return ErrSourceChanged
			}
			if fromClipboard {
				if !clipboardMatchesWindowsRange(original.uiaLocation, original.Text) {
					return fmt.Errorf("clipboard text does not match the original UIA range: %w", ErrSourceChanged)
				}
				// Some providers only expose the selected range while focused.
				// The paste worker checks both endpoints before staging text.
				if !sameForeground(e.window, e.pid) {
					return nil
				}
				return e.checkPasteSelection(ctx, original)
			}
			var point uintptr
			if !sameForeground(e.window, e.pid) {
				point = original.uiaPoint
				hit, _, _ := procWindowFromPhysicalPoint.Call(point)
				if !windowContains(e.window, hit) {
					return ErrSourceChanged
				}
			}

			current, err := readUIAReplacement(ctx, e.pid, uiaReplacementRead{previewEditor: original.uiaLocation.editor, point: point})
			if err != nil {
				return fmt.Errorf("read writable UIA selection (from point=%t): %w", point != 0, err)
			}
			if !e.sourceAvailable(bubble) {
				return ErrSourceChanged
			}
			if windowsReplacementPreview(original, current) {
				return nil // Paste rechecks the original provider after focus returns.
			}
			if !matchesWindowsRange(original, current, original.Text) {
				return fmt.Errorf("UIA range mismatch (same provider=%t): %w", original.uiaLocation.editor == current.uiaLocation.editor, ErrSourceChanged)
			}
			if windowClass(e.control) == "Edit" {
				native, _ = e.readSelection()
				if !sameWindowsText(native.text, original.Text) {
					return ErrSourceChanged
				}
			}
			return nil
		},
		focus: e.requestReplacementFocus,
		apply: func(ctx context.Context, text string) error {
			if native.text != "" {
				return e.replace(ctx, native, text)
			}
			return e.paste(ctx, original, text)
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
	if style&editStyleMultiline == 0 && strings.ContainsAny(text, "\r\n") {
		return fmt.Errorf("cannot insert multiline text into a single-line edit")
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	replacement, err := windows.UTF16FromString(text)
	if err != nil {
		return fmt.Errorf("encode replacement: %w", err)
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
	current, content := e.readSelection()
	if current != sel || threadFocus(e.thread) != e.control || !sameForeground(e.window, e.pid) {
		return ErrSourceChanged
	}
	if length := len(content) - int(sel.end-sel.start) + len(replacement) - 1; length > editTextLimit || uintptr(length) > limit {
		return fmt.Errorf("replacement exceeds the editor's text limit")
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
		return fmt.Errorf("could not verify the new edit contents")
	}
	return nil
}
