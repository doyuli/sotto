package selection

import "context"

func (s Selection) ClipboardShortcut(ctx context.Context, paste bool, check func(context.Context) error) error {
	hwnd, pid, class := foregroundWindow()
	key := windowsCopyKey(class)
	if key == 0 {
		return ErrSourceChanged
	}
	if paste {
		key = vkV
	}
	return s.runClipboardShortcut(ctx, paste, check, clipboardSeq, func() (bool, error) {
		if copyControlsDown(keyDown) || !sameForeground(hwnd, pid) {
			return false, ErrSourceChanged
		}
		return sendClipboardKey(key, 0)
	})
}

func (e winEdit) validatePaste(ctx context.Context, original Selection, native editSelection) error {
	// A fully identified UIA range can establish the editor even if Win32
	// could not report the focus during capture. Pin it through the recheck.
	select {
	case original.uiaLocation = <-original.uiaOrigin:
	default:
	}
	if e.control == 0 && original.uiaLocation.editor != "" {
		e.control = threadFocus(e.thread)
	}
	if e.control == 0 || !e.focusedControl() || !sameForeground(e.window, e.pid) {
		return ErrSourceChanged
	}
	if native.text != "" {
		if _, writable := e.style(); !writable {
			return ErrSourceChanged
		}
		current, _, err := readEditRange(ctx, e.selectionOffsets, e.readText)
		if err != nil {
			return err
		}
		if !native.matchesPaste(current, original.Text) {
			return ErrSourceChanged
		}
	} else {
		if e.editBlocked() {
			return ErrSourceChanged
		}
		if err := e.verifyShortcutSelection(ctx, original); err != nil {
			return err
		}
	}
	if !e.focusedControl() {
		return ErrSourceChanged
	}
	return nil
}

func (source winEdit) verifyShortcutSelection(ctx context.Context, original Selection) error {
	if source.readRange != nil {
		return source.readRange.recheck(ctx, original)
	}
	current, err := readUIAReplacement(ctx, source.pid, uiaReplacementRead{originalEditor: original.uiaLocation.editor, allowTextless: true})
	return validateWindowsShortcut(ctx, original, current, err, source.readMSAA)
}
