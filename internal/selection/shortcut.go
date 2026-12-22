package selection

import "context"

// A target may support a best-effort manual replacement without exposing
// an editable selection suitable for one-click actions.
func (s Selection) CanEdit() bool {
	return s.Replacement != nil && !s.Replacement.readOnly
}

func (s Selection) CanPaste() bool {
	// Explicit Paste uses the current clipboard, including an intact ownerless copy.
	return s.CanEdit() && s.ClipboardRestore != ClipboardRestoreFailed
}

// runClipboardShortcut leaves format negotiation and clipboard ownership to the
// source application. Never stage text or simulate another copy to verify paste.
func (s Selection) runClipboardShortcut(ctx context.Context, paste bool, check func(context.Context) error, send func() error) error {
	select {
	case <-clipboardMu:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { clipboardMu <- struct{}{} }()
	if paste {
		if err := check(ctx); err != nil {
			return err
		}
		if !s.CanPaste() {
			return ErrPasteUnavailable
		}
		_, validate, release := s.Replacement.take()
		if release != nil {
			defer release()
		}
		if validate == nil {
			return ErrSourceChanged
		}
		if err := validate(WithAutomaticReplacement(ctx)); err != nil {
			return err
		}
	}
	// Reading an editor can block while the user switches windows or types.
	if err := check(ctx); err != nil {
		return err
	}
	return send()
}
