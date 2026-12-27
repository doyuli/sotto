package settings

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"

	"sotto/internal/usermessage"
)

func (v *View) renderMDict(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	books, busy, errText := v.mdictBooks, v.mdictCancel != nil, v.mdictError
	v.mu.Unlock()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, "离线 MDX 词典").FontSize(13).FontWeight(600).TextColor(p.fg)
				if len(books) > 0 {
					ui.Text(c, fmt.Sprintf("已导入 %d 本", len(books))).FontSize(12).TextColor(p.muted)
				}
			})
			p.button(c.Key("import"), "导入 MDX 词典", busy, func() {
				v.changeMDict(func(ctx context.Context) error { return v.actions.ImportMDict(ctx, "") })
			})
		})
		if busy {
			ui.Text(c, "正在处理词典…").FontSize(12).TextColor(p.muted)
		} else if errText != "" {
			ui.Text(c, errText).FontSize(12).TextColor(p.error)
		}
		if len(books) == 0 {
			ui.Text(c, "尚未导入本地 MDX 词典，当前使用内置英文词典").FontSize(12).LineHeight(1.5).TextColor(p.muted)
			return
		}

		ui.Column(c).FillWidth().BorderWidth(1, 0, 0, 0).BorderColor(p.divider).
			Gap(1).Dividers(1, p.divider).Children(func() {
			for _, book := range books {
				ui.Row(c.Key(book.ID)).FillWidth().Padding(4, 0).AlignItems(ui.Center).Gap(8).Children(func() {
					title := book.DisplayName()
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, title).Tooltip(book.Path).MaxLines(2).Ellipsis("…").FontSize(13).LineHeight(1.4).TextColor(p.fg)
						if book.Unavailable {
							path := ui.Text(c, "路径不可用 · "+book.Path).SingleLine().Ellipsis("…").FontSize(12).TextColor(p.warning)
							tooltipIfTruncated(path, book.Path)
						}
					})
					if book.Unavailable {
						p.button(c.Key("relocate"), "重新定位", busy, func() {
							v.changeMDict(func(ctx context.Context) error { return v.actions.ImportMDict(ctx, book.ID) })
						}).Label("重新定位" + title)
					}
					remove := ui.ButtonBase(c.Key("remove")).Label("移除"+title).Disabled(busy).Padding(0, 8).Radius(6).Cursor(ui.CursorPointer).OnClick(func() {
						v.changeMDict(func(context.Context) error { return v.actions.RemoveMDict(book.ID) })
					}).MinHeight(28)
					ink := p.muted
					switch {
					case !busy && remove.Pressed():
						remove.Background(p.pill)
						ink = p.fg
					case !busy && remove.Hovered():
						remove.Background(p.hover)
						ink = p.fg
					}
					remove.Children(func() {
						ui.Text(c, "移除").FontSize(12).TextColor(ink).SingleLine()
					})
				})
			}
		})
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
