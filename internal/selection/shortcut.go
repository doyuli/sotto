package selection

import (
	"context"
	"errors"
)

// A target may support a best-effort manual replacement without exposing
// an editable selection suitable for one-click actions.
func (s Selection) CanEdit() bool {
	return s.Editable != Denied && s.Replacement != nil && !s.Replacement.readOnly
}

func (s Selection) OffersEditing() bool {
	return s.Editable != Denied && (s.Text != "" || s.Deferred != nil || s.CanEdit())
}

func (s Selection) CanPaste() bool {
	// Explicit Paste uses the current clipboard, including an intact ownerless copy.
	return s.OffersEditing() && s.Paste != Denied && s.ClipboardRestore != ClipboardRestoreFailed
}

// runClipboardShortcut leaves format negotiation and clipboard ownership to the
// source application. Never stage text or simulate another copy to verify paste.
func (s Selection) runClipboardShortcut(ctx context.Context, paste bool, check func(context.Context) error,
	sequence func() uint32, send func() (dispatched bool, err error),
) error {
	select {
	case <-clipboardMu:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { clipboardMu <- struct{}{} }()
	if err := check(ctx); err != nil {
		return err
	}
	if paste && !s.CanPaste() {
		return ErrPasteUnavailable
	}
	if !paste && s.CopyUnavailable {
		return ErrSourceChanged
	}
	if s.shortcut != nil {
		if err := s.shortcut.check(ctx, paste); err != nil {
			return err
		}
	}
	var before uint32
	if !paste {
		before = sequence()
	}
	// Reading an editor can block while the user switches windows or types.
	if err := check(ctx); err != nil {
		return err
	}
	dispatched, err := send()
	if !dispatched {
		return err
	}
	// Posting a key does not mean the editor has consumed it. Cancellation
	// cannot retract queued input, so keep the slot for a bounded interval.
	if paste {
		return awaitPastedText(ctx, err, nil)
	}
	_, settleErr := waitForStableCopy(context.WithoutCancel(ctx), before, func() (uint32, error) {
		return sequence(), nil
	})
	return errors.Join(err, settleErr)
}
