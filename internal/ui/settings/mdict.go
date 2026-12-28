package settings

import (
	"context"
	"slices"
	"sotto/internal/dictionary/mdict"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/usermessage"
)

func (v *View) renderMDict(p settingsPalette) {
	type bookState struct {
		books []mdict.Book
		busy  bool
		err   string
	}
	state := settingFunc(v, func() bookState { return bookState{slices.Clone(v.mdictBooks), v.mdictCancel != nil, v.mdictError} }, func(a, b bookState) bool { return a.busy == b.busy && a.err == b.err && slices.Equal(a.books, b.books) })
	ui.Dynamic(func() {
		st := state.Get()
		books, busy, errText := st.books, st.busy, st.err
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Text("离线 MDX 词典").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.fg))

					if len(books) > 0 {
						ui.Textf("已导入 %d 本", len(books)).Style(s.FontSize(12), s.TextColor(p.muted))
					}
				})

				p.button("导入 MDX 词典", busy, func() {
					v.changeMDict(func(ctx context.Context) error { return v.actions.ImportMDict(ctx, "") })
				})
			})

			if busy {
				ui.Text("正在处理词典…").Style(s.FontSize(12), s.TextColor(p.muted))
			} else if errText != "" {
				ui.Text(errText).Style(s.FontSize(12), s.TextColor(p.error))
			}

			if len(books) == 0 {
				ui.Text("尚未导入本地 MDX 词典，当前使用内置英文词典").Style(s.FontSize(12), s.LineHeight(1.5), s.TextColor(p.muted))
				return
			}

			ui.Column().Style(s.Width(s.Fill), s.BorderColor(p.divider), s.Gap(1), s.BorderWidth(1, 0, 0, 0)).Dividers(s.Rule{Width: 1, Color: p.divider}).Children(func() {
				for _, book := range books {
					ui.Row().Key(book.ID).Style(s.Width(s.Fill), s.Padding(4, 0), s.Align(s.Center), s.Gap(8)).Children(func() {
						title := book.DisplayName()
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							ui.Text(title).Tooltip(book.Path).Style(s.MaxLines(2), s.Ellipsis("…"), s.FontSize(13), s.LineHeight(1.4), s.TextColor(p.fg))
							if book.Unavailable {
								path := ui.Text("路径不可用 · "+book.Path).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontSize(12), s.TextColor(p.warning))
								path.TooltipTruncated()
							}
						})
						if book.Unavailable {
							p.button("重新定位", busy, func() {
								v.changeMDict(func(ctx context.Context) error { return v.actions.ImportMDict(ctx, book.ID) })
							}).Label("重新定位" + title)
						}
						remove := ui.ButtonBase().Key("remove").Label("移除"+title).Disabled(busy).Style(s.Padding(0, 8), s.Radius(6), s.Cursor(s.CursorPointer), s.MinHeight(28)).OnClick(func() {
							v.changeMDict(func(context.Context) error { return v.actions.RemoveMDict(book.ID) })
						})
						remove.Group().Style(s.Hover(s.Background(p.hover)), s.Pressed(s.Background(p.pill)))
						remove.Children(func() {
							ui.Text("移除").Style(s.FontSize(12), s.TextColor(p.muted), s.GroupHover(s.TextColor(p.fg)), s.SingleLine(true))
						})
					})
				}
			})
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
		v.notify()
	})
}

func (v *View) changeMDict(change func(context.Context) error) {
	defer v.publish()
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
			v.notify()
		}
	})
}
