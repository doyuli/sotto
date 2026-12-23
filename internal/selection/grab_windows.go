//go:build windows

package selection

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Capture the foreground identity on the UI thread. All process lookups,
// native reads and guarded copy operations run on the read worker.
func prepare(_ string, protectClipboard bool, gesture *pointerGesture) (func(context.Context) (Selection, error), func(context.Context) error) {
	hwnd, pid, class := foregroundWindow()
	self := pid != 0 && pid == windows.GetCurrentProcessId()
	check := func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if self {
			return ErrSelfWindow
		}
		if !sameForeground(hwnd, pid) {
			return ErrSourceChanged
		}
		return nil
	}
	read := func(ctx context.Context) (Selection, error) {
		logSelection(ctx, "event=source pid=%d self=%t hwnd=%x class=%q", pid, self, hwnd, class)
		if err := check(ctx); err != nil {
			return Selection{}, fmt.Errorf("foreground before UIA: %w", err)
		}
		policy, appID, err := gesture.sourcePolicy(ctx, func() string { return processExecutable(pid) })
		if err != nil {
			return Selection{}, err
		}
		if gesture != nil {
			point := gesture.release
			_, hitPID := windowThread(windowAtPhysicalPoint(int32(point.X), int32(point.Y)))
			if hitPID != 0 && hitPID != pid && policyForApp(processExecutable(hitPID)).skipRead(ctx) {
				return Selection{}, ErrNoSelection
			}
			if err := check(ctx); err != nil {
				return Selection{}, err
			}
		}
		source := winEdit{window: hwnd, pid: pid}
		var capture chan Selection
		var edit func(context.Context) (editSelection, error)
		switch class {
		case "ConsoleWindowClass", "mintty", "CASCADIA_HOSTING_WINDOW_CLASS":
			// Terminal selections are for copying, not editing.
		default:
			thread, _ := windowThread(hwnd)
			source.thread, source.control = thread, threadFocus(thread)
			if wantsReplacement(ctx) || gesture != nil {
				capture = make(chan Selection, 1)
			}
			if style, enabled, known := source.editStyle(); known {
				if style&editStylePassword != 0 {
					return Selection{}, ErrProtectedSelection
				}
				if automatic(ctx) && (!enabled || style&editStyleReadOnly != 0) {
					return Selection{}, ErrNoSelection
				}
				if enabled {
					edit = source.readEditFallback
				}
			}
		}
		probe := ctx
		if gesture != nil {
			var cancel context.CancelFunc
			probe, cancel = context.WithTimeout(ctx, 120*time.Millisecond)
			defer cancel()
		}
		sel, err := grabUIAFrom(probe, pid, capture, policy)
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			err = errUIATimeout
		}
		if sourceErr := check(ctx); sourceErr != nil {
			return Selection{}, fmt.Errorf("foreground after UIA: %w", sourceErr)
		}
		var document documentControl
		if sel.Text == "" {
			document = windowsDocumentControl(appID, source.controlClass, source.readWordSelection)
		}
		sel, native, err := finishWindowsNative(ctx, sel, err, edit, source.readMSAA, document.readRange)
		if err != nil {
			return Selection{}, err
		}
		if !source.current() {
			return Selection{}, ErrSourceChanged
		}
		sel.SourceAppID = appID
		sel.CopyUnavailable = windowsCopyKey(class) == 0
		sel.shortcut = &shortcutTarget{check: source.checkShortcut}
		if source.thread == 0 || sel.uiaReplacementBlocked || source.editBlocked() {
			sel.Editable = Denied
		} else if _, writable := source.style(); writable {
			sel.Editable = Allowed
		}
		if sel.Text != "" {
			if wantsReplacement(ctx) && sel.Editable != Denied {
				sel.Replacement = source.replacement(ctx, sel, native)
			}
			return sel, nil
		}
		if automatic(ctx) && (capture == nil || sel.Editable == Denied) {
			return Selection{}, ErrNoSelection
		}
		copyText := func(action context.Context) (Selection, error) {
			if err := source.checkShortcut(action, false); err != nil {
				return Selection{}, err
			}
			copied, err := source.grabClipboard(action, class, protectClipboard)
			copied.SourceAppID, copied.Editable, copied.shortcut = appID, sel.Editable, sel.shortcut
			copied.uiaLocation, copied.uiaOrigin = sel.uiaLocation, sel.uiaOrigin
			copied.uiaReplacementBlocked = sel.uiaReplacementBlocked
			if err == nil && capture != nil && sel.Editable != Denied {
				copied.Replacement = source.replacement(action, copied, editSelection{})
			}
			return copied, err
		}
		if gesture != nil {
			down, up := windowsCursors(gesture.downCursor, gesture.upCursor)
			if sel.CopyUnavailable || !policy.canDefer(sel.surface, down, up) {
				return Selection{}, ErrNoSelection
			}
			sel.Deferred = &DeferredSelection{Read: copyText}
			return sel, nil
		}
		if err := policy.checkCopy(ctx, sel.surface, cursorUnknown, cursorUnknown); err != nil {
			return Selection{}, err
		}
		return copyText(ctx)
	}
	return read, check
}

func grab(ctx context.Context) (Selection, error) { return Prepare("", false)(ctx) }

func sameForeground(hwnd uintptr, pid uint32) bool {
	current, process, _ := foregroundWindow()
	return hwnd != 0 && current == hwnd && process == pid
}

// Query the captured PID on the read worker, never in the input hook.
func processExecutable(pid uint32) string {
	path := processImagePath(pid)
	if path == "" {
		return ""
	}
	return filepath.Base(path)
}

func processImagePath(pid uint32) string {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(process)
	for n := uint32(512); n <= 32768; n *= 2 {
		path := make([]uint16, n)
		size := n
		err := windows.QueryFullProcessImageName(process, 0, &path[0], &size)
		if err == nil {
			return windows.UTF16ToString(path[:size])
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
			break
		}
	}
	return ""
}

func processParent(pid uint32) uint32 {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(process)
	var info windows.PROCESS_BASIC_INFORMATION
	if windows.NtQueryInformationProcess(process, windows.ProcessBasicInformation, unsafe.Pointer(&info), uint32(unsafe.Sizeof(info)), nil) != nil {
		return 0
	}
	return uint32(info.InheritedFromUniqueProcessId)
}

func sameInstallDirectory(host, editor string) bool {
	return filepath.IsAbs(host) && filepath.IsAbs(editor) && strings.EqualFold(filepath.Dir(host), filepath.Dir(editor))
}

func editorChild(host, editor uint32) bool {
	return host != 0 && editor != 0 && host != editor && processParent(editor) == host &&
		sameInstallDirectory(processImagePath(host), processImagePath(editor))
}
