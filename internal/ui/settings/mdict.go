package settings

import (
	"context"

	"github.com/egoist/mygo/ui"

	"sotto/internal/usermessage"
)

func (v *View) renderMDict(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	books, busy, errText := v.mdictBooks, v.mdictCancel != nil, v.mdictError
	v.mu.Unlock()
	ui.Box(c).FillWidth().Height(1).Background(p.border)
	ui.Column(c).FillWidth().Padding(14, 16).Gap(8).Children(func() {
		for _, book := range books {
			ui.Row(c.Key(book.ID)).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				title := book.DisplayName()
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, title).Tooltip(book.Path).SingleLine().Ellipsis("…").FontSize(13).TextColor(p.fg)
					if book.Unavailable {
						ui.Text(c, "路径不可用 · "+book.Path).Tooltip(book.Path).SingleLine().Ellipsis("…").FontSize(12).TextColor(p.warning)
					}
				})
				if book.Unavailable {
					v.renderSecondaryButtonDisabled(c, p, "重新定位", "重新定位"+title, busy, func() {
						v.changeMDict(func(ctx context.Context) error { return v.actions.ImportMDict(ctx, book.ID) })
					})
				}
				v.renderSecondaryButtonDisabled(c, p, "移除", "移除"+title, busy, func() {
					v.changeMDict(func(context.Context) error { return v.actions.RemoveMDict(book.ID) })
				})
			})
		}
		v.renderSecondaryButtonDisabled(c.Key("import"), p, "导入 MDX 词典", "导入 MDX 词典", busy, func() {
			v.changeMDict(func(ctx context.Context) error { return v.actions.ImportMDict(ctx, "") })
		})
		if busy {
			ui.Text(c, "正在处理词典…").FontSize(12).TextColor(p.muted)
		} else if errText != "" {
			ui.Text(c, errText).FontSize(12).TextColor(p.error)
		}
	})
}

// Status checks share the settings queue with mutations, so an earlier check
// cannot overwrite a completed relocation when the file picker returns focus.
func (v *View) RefreshMDictBooks() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.activeTab != TabServices || v.actions.MDictBooks == nil || v.disposed || v.mdictCancel != nil {
		return
	}
	v.enqueueTaskLocked(func() {
		books := v.actions.MDictBooks()
		v.mu.Lock()
		v.mdictBooks = books
		v.mu.Unlock()
		v.invalidate()
	})
}

func (v *View) changeMDict(change func(context.Context) error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.disposed || v.mdictCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	v.mdictCancel, v.mdictError = cancel, ""
	v.serviceSaving["dictionary"] = true
	v.enqueueTaskLocked(func() {
		defer cancel()
		err := ctx.Err()
		if err == nil {
			err = change(ctx)
		}
		books := v.actions.MDictBooks()
		v.mu.Lock()
		v.mdictCancel = nil
		delete(v.serviceSaving, "dictionary")
		v.mdictBooks = books
		if err != nil {
			v.mdictError = usermessage.Format("无法更新词典", err)
		}
		if v.pendingWrites == 0 && v.actions.GetSettings != nil {
			v.setSettingsLocked(v.actions.GetSettings())
		}
		disposed := v.disposed
		v.mu.Unlock()
		if !disposed {
			v.invalidate()
		}
	})
}
