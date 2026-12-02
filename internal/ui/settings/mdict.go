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
				ui.Text(c, title).Tooltip(book.Path).Grow(1).FontSize(13).TextColor(p.fg)
				v.renderSecondaryButtonDisabled(c, p, "移除", "移除"+title, busy, func() { v.changeMDict(book.ID) })
			})
		}
		v.renderSecondaryButtonDisabled(c.Key("import"), p, "导入 MDX 词典", "导入 MDX 词典", busy, func() { v.changeMDict("") })
		if busy {
			ui.Text(c, "正在处理词典…").FontSize(12).TextColor(p.muted)
		} else if errText != "" {
			ui.Text(c, errText).FontSize(12).TextColor(p.error)
		}
	})
}

func (v *View) changeMDict(remove string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	change := v.actions.ChangeMDict
	if change == nil || v.disposed || v.mdictCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	v.mdictCancel, v.mdictError = cancel, ""
	v.serviceSaving["dictionary"] = true
	v.enqueueTaskLocked(func() {
		defer cancel()
		books, err := change(ctx, remove)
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
