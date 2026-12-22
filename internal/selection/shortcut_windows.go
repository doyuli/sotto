package selection

import (
	"context"
	"errors"
)

func (s Selection) ClipboardShortcut(ctx context.Context, paste bool, check func(context.Context) error) error {
	hwnd, pid, class := foregroundWindow()
	chord, ok := copyChordFor(class)
	if !ok {
		return ErrSourceChanged
	}
	if paste {
		chord = copyChord{modifiers: []uint16{vkControl}, key: vkV}
	}
	return s.runClipboardShortcut(ctx, paste, check, func() error {
		if copyControlsDown(keyDown) || !sameForeground(hwnd, pid) {
			return ErrSourceChanged
		}
		if !sendCopy(chord, 0) {
			return errors.New("send clipboard shortcut: input rejected")
		}
		return nil
	})
}

func (e winEdit) validatePaste(ctx context.Context, original Selection, native editSelection) error {
	if !e.focusedControl() || !sameForeground(e.window, e.pid) {
		return ErrSourceChanged
	}
	if native.text != "" {
		current, _, err := e.readReplacementRange(ctx)
		if err != nil {
			return err
		}
		if native != current || !sameWindowsText(native.text, original.Text) {
			return ErrSourceChanged
		}
	} else {
		select {
		case original.uiaLocation = <-original.uiaOrigin:
		default:
		}
		current, err := readUIAReplacement(ctx, e.pid, uiaReplacementRead{originalEditor: original.uiaLocation.editor, allowTextless: true})
		if err := validateWindowsShortcut(ctx, original, current, err, e.readMSAA); err != nil {
			return err
		}
	}
	if !e.focusedControl() {
		return ErrSourceChanged
	}
	return nil
}
