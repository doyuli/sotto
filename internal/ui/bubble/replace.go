package bubble

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/selection"
	"sotto/internal/ui/shared"
)

var replaceIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M12 4h6a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-6M3 12h11m-4-4 4 4-4 4" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))

func (v *bubbleView) revokeEditedSelection(text string) {
	if v.replacementSource == "" || text == v.replacementSource {
		return
	}
	v.replacementSource = ""
	if v.actions.discardReplacement != nil {
		v.actions.discardReplacement(v.sessionID, v.showID)
	}
}

func (v *bubbleView) canReplaceOriginal() bool {
	return v.replacementSource != "" && v.composerText == v.replacementSource &&
		v.actions.replaceText != nil
}

func (v *bubbleView) renderReplaceButton(c *ui.Context, p bubblePalette, title, text string) {
	btn := ui.ButtonBase(c).Label("替换原文（"+title+"）").
		Tooltip("替换原应用中选中的文字").Cursor(ui.CursorPointer).
		Size(shared.IconButtonSize, shared.IconButtonSize).Radius(shared.IconButtonRadius).Center().OnClick(func() { v.replaceOriginal(text) })
	color := p.icon
	if btn.Hovered() {
		btn.Background(p.hover)
		color = p.iconStrong
	}
	btn.Children(func() {
		ui.Icon(c, replaceIcon).Size(shared.ActionIconSize, shared.ActionIconSize).TextColor(color)
	})
}

func (v *bubbleView) replaceOriginal(text string) {
	if !v.canReplaceOriginal() {
		return
	}
	v.replacementSource = ""
	v.actions.replaceText(v.sessionID, v.showID, text)
}

// The bubble owns the target until a click claims it or the session ends.
func (b *bubble) discardReplacement() {
	b.replacement.Close()
	b.replacement = nil
	b.replacementContext = nil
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
	switch {
	case errors.Is(err, selection.ErrReplacementUnconfirmed):
		return "未能确认替换结果，请检查原应用"
	case errors.Is(err, selection.ErrPasteUnavailable):
		return "当前位置无法粘贴译文"
	case errors.Is(err, selection.ErrClipboardVerification):
		return "无法核实剪贴板来源或内容，已取消替换"
	case errors.Is(err, selection.ErrSourceChanged):
		return "原选区已变化，请重新划词"
	}
	return "未能确认替换结果，请检查原应用"
}
