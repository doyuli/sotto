package settings

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/ui/shared"
)

func (v *View) renderSelection(p settingsPalette) {
	show := setting(v, func() bool { return v.settings.Selection.ShowButton })
	protect := setting(v, func() bool { return v.settings.Selection.ProtectClipboard })
	filter := snapshot(v, func() config.SelectionAppFilter {
		f := v.settings.Selection.AppFilter
		f.Include = slices.Clone(f.Include)
		f.Exclude = slices.Clone(f.Exclude)
		return f
	})
	renderSettingsHeading(p, "划词辅助", "", settingsPageTitleSize)
	renderSettingsSection(p, "划词工具栏", "", func() {
		renderSwitchRow(p, "划词后显示工具栏", "用鼠标选中文字后，在选区附近显示快捷操作", "切换划词工具栏", show, false, false, func(on bool) { v.changeSetting(func(next *config.Settings) { next.Selection.ShowButton = on }) })
		ui.Show(show, func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.border))
			v.renderSelectionActions(p)
		})
	})
	ui.Dynamic(func() { v.renderAppFilter(p, filter.Get()) })
	renderSettingsSection(p, "剪贴板", "", func() {
		renderSwitchRow(p, "保护剪贴板", "取词或替换原文时，若无法备份剪贴板，将取消本次操作", "切换剪贴板保护", protect, false, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Selection.ProtectClipboard = on })
		})
	})
}

type selectionDrag string

func (v *View) renderSelectionActions(p settingsPalette) {
	ids := settingFunc(v, func() []string {
		var ids []string
		for _, a := range v.settings.Selection.Actions {
			if _, ok := shared.SelectionToolFor(a.ID); ok {
				ids = append(ids, a.ID)
			}
		}
		return ids
	}, slices.Equal[[]string])
	count := setting(v, func() int {
		n := 0
		for _, a := range v.settings.Selection.Actions {
			if _, ok := shared.SelectionToolFor(a.ID); ok && a.Enabled {
				n++
			}
		}
		return n
	})
	ui.Column().Style(s.Width(s.Fill), s.Padding(8, 16)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Height(28)).Children(func() {
			ui.Text("快捷操作").Style(s.FontSize(12), s.TextColor(p.muted))
			ui.Spacer()

			ui.Text("拖动调整顺序").Style(s.FontSize(12), s.TextColor(p.muted))
		})
		ui.For(ids, func(id string) string { return id }, func(id string) {
			tool, _ := shared.SelectionToolFor(id)
			over := ui.NewSignal(false)
			row := ui.Row().Key(id).Style(s.Width(s.Fill), s.Height(36), s.Align(s.Center), s.Gap(10), s.Radius(6))

			row.OnDrop(func(source selectionDrag, _ ui.Point) {
				if string(source) == id {
					return
				}
				v.changeSetting(func(next *config.Settings) {
					actions := next.Selection.Actions
					from := selectionActionIndex(actions, string(source))
					to := selectionActionIndex(actions, id)
					next.Selection.Actions = moveOntoRow(actions, from, to)
				})
			})
			row.OnDragOver(func(source selectionDrag, hover bool) { over.Set(hover && string(source) != id) })
			row.Style(s.Background(func() s.Color {
				if over.Get() {
					return p.accentSoft
				}
				return s.Transparent
			}))
			row.Children(func() {
				grip := ui.Row().Key(id).Style(s.Grow(1), s.Height(34), s.Align(s.Center), s.Gap(10), s.Cursor(s.CursorPointer)).Label("拖动划词" + tool.Label).Drag(selectionDrag(id))

				dragging := ui.NewSignal(false)
				grip.OnDragging(dragging.Set).Style(ui.LiveOpacity(func() float32 {
					if dragging.Get() {
						return .45
					}
					return 1
				}))
				grip.Children(func() {
					ui.Text("⠿").Style(s.FontSize(14), s.TextColor(p.muted))

					ui.Icon(tool.Icon).Style(s.Width(design.ActionIconSize), s.Height(design.ActionIconSize), s.TextColor(p.fg))

					ui.Text(tool.Label).Style(s.FontSize(13), s.TextColor(p.fg))
				})
				on := setting(v, func() bool { return v.settings.Selection.Enabled(id) })
				last := func() bool { return on.Get() && count.Get() == 1 }
				toggle := ui.Switch(on, "").Label("切换划词" + tool.Label).Disabled(last)
				toggle.Tooltip(func() string {
					if last() {
						return "至少保留一个快捷操作"
					}
					return ""
				})
				toggle.OnChange(func() {
					v.changeSetting(func(next *config.Settings) {
						if i := selectionActionIndex(next.Selection.Actions, id); i >= 0 {
							next.Selection.Actions[i].Enabled = on.Peek()
						}
					})
				})
			})
		})
	})
}

func selectionActionIndex(actions []config.SelectionAction, id string) int {
	return slices.IndexFunc(actions, func(a config.SelectionAction) bool { return a.ID == id })
}
