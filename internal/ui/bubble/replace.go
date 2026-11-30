package bubble

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/selection"
)

var replaceIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M12 4h6a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-6M3 12h11m-4-4 4 4-4 4" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))

func (v *bubbleView) revokeEditedSelection(text string) {
	if v.replacementSource == "" || text == v.replacementSource {
		return
	}
	v.clearReplacement()
	if v.actions.discardReplacement != nil {
		v.actions.discardReplacement(v.sessionID, v.showID)
	}
}

func (v *bubbleView) clearReplacement() {
	v.replacementSource = ""
	v.replacementReady = false
}

func (v *bubbleView) canReplaceOriginal() bool {
	return v.replacementReady && v.replacementSource != "" && v.composerText == v.replacementSource &&
		v.actions.replaceText != nil
}

func (v *bubbleView) renderReplaceButton(c *ui.Context, p bubblePalette, title, text string) {
	btn := ui.ButtonBase(c).Label("替换原文（"+title+"）").
		Tooltip("替换原应用中选中的文字").Cursor(ui.CursorPointer).
		Size(24, 24).Radius(6).Center().OnClick(func() { v.replaceOriginal(text) })
	color := p.icon
	if btn.Hovered() {
		btn.Background(p.hover)
		color = p.iconStrong
	}
	btn.Children(func() {
		ui.Icon(c, replaceIcon).Size(14, 14).TextColor(color)
	})
}

func (v *bubbleView) replaceOriginal(text string) {
	if !v.canReplaceOriginal() {
		return
	}
	v.clearReplacement()
	v.actions.replaceText(v.sessionID, v.showID, text)
}

// discardReplacement runs under the manager lock. The worker owns the native
// target once it has started, so cancellation never waits for another app.
func (b *bubble) discardReplacement() {
	b.replacementCandidate.Close()
	b.replacementCandidate = nil
	if b.cancelReplacementCheck != nil {
		b.cancelReplacementCheck()
		b.cancelReplacementCheck = nil
	}
	b.replacement.Close()
	b.replacement = nil
	b.replacementContext = nil
}

// A completed card is published before probing the editor. The worker takes
// ownership of the candidate so a close or a new entry only needs to cancel.
func (m *Manager) checkReplacement(b *bubble, session string, showID int64, msg TranslationUpdateMsg) {
	m.mu.Lock()
	if b.sessionID != session || b.showID != showID || b.closeClaimed || b.pinned ||
		b.serviceRequests[msg.Service] != msg.ReqID || b.replacementCandidate == nil {
		m.mu.Unlock()
		return
	}
	candidate := b.replacementCandidate
	b.replacementCandidate = nil
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	b.cancelReplacementCheck = cancel
	m.mu.Unlock()

	win := b.win
	handle := win.NativeHandle()
	go func() {
		target, err := candidate.Resolve(ctx, handle)
		cancel()
		defer func() { target.Close() }()
		// Use synchronous dispatch so a rejected callback on shutdown still
		// leaves the target owned by this worker.
		mygo.RunOnMain(func() {
			m.mu.Lock()
			view := b.view
			current := m.byID[b.id] == b && b.sessionID == session && b.showID == showID &&
				!b.closeClaimed && !b.pinned && b.cancelReplacementCheck != nil
			if current {
				b.cancelReplacementCheck = nil
				if err == nil && view.replacementSource != "" && view.composerText == view.replacementSource {
					b.replacement, target = target, nil
					view.replacementReady = true
				}
			}
			m.mu.Unlock()
			if current && err == nil {
				win.Invalidate()
			}
		})
	}()
}

// Commit the dismissal and transfer the target before the presentation's
// normal cleanup. The entry context still cancels writes on a new entry.
func (m *Manager) claimReplacement(b *bubble, session string, showID int64) (*selection.Replacement, context.Context, RunStoppedMsg) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.byID[b.id] != b || b.sessionID != session || b.showID != showID ||
		!b.presentationShown || b.closeClaimed || b.pinned || b.replacement == nil {
		return nil, nil, RunStoppedMsg{}
	}
	target, entry := b.replacement, b.replacementContext
	b.replacement = nil
	return target, entry, b.stopPresentation()
}

func (m *Manager) replaceSelection(b *bubble, session string, showID int64, text string) {
	m.mu.Lock()
	valid := b.canShow
	m.mu.Unlock()
	win := b.win
	if (valid != nil && !valid()) || !win.IsVisible() {
		return
	}
	target, entry, stopped := m.claimReplacement(b, session, showID)
	if target == nil {
		return
	}
	if entry == nil {
		entry = context.Background()
	}
	focusErr := target.RequestFocus(win.NativeHandle())
	m.hideStopped(b, b.view, stopped)
	go func() {
		defer target.Close()
		ctx, cancel := context.WithTimeout(entry, 2*time.Second)
		defer cancel()
		err := focusErr
		if err == nil {
			err = target.Apply(ctx, text)
		}
		if err == nil {
			return
		}
		log.Printf("replace selection: %v", err)
		mygo.RunOnMain(func() {
			if entry.Err() == nil && (valid == nil || valid()) &&
				(m.isQuitting == nil || !m.isQuitting()) && m.actions.ReplacementFeedback != nil {
				m.actions.ReplacementFeedback(replacementErrorMessage(err))
			}
		})
	}()
}

func replacementErrorMessage(err error) string {
	if errors.Is(err, selection.ErrSourceChanged) && !errors.Is(err, selection.ErrReplacementUnconfirmed) {
		return "原选区已变化，请重新划词"
	}
	return "未能确认替换结果，请检查原应用"
}
