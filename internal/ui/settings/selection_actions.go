package settings

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/ui/shared"
)

func (v *View) renderSelection(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	cfg := v.settings
	v.mu.Unlock()
	renderSettingsHeading(c, p, "划词辅助", "", settingsPageTitleSize)
	renderSettingsSection(c, p, "划词工具栏", "", func() {
		renderSwitchRow(c, p, "划词后显示工具栏", "用鼠标选中文字后，在选区附近显示快捷操作", "切换划词工具栏", cfg.Selection.ShowButton, cfg.Selection.ShowButton, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Selection.ShowButton = on })
		})
		if cfg.Selection.ShowButton {
			v.renderSelectionActions(c.Key("selection-actions"), p, cfg.Selection)
		}
	})
	v.renderAppFilter(c, p, cfg.Selection.AppFilter)
	renderSettingsSection(c, p, "取词保护", "", func() {
		renderSwitchRow(c, p, "取词时保护剪贴板", "需要模拟复制时，若无法备份剪贴板，将跳过本次取词", "切换取词剪贴板保护", cfg.Selection.ProtectClipboard, false, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Selection.ProtectClipboard = on })
		})
	})
}

type selectionDrag string

func (v *View) renderSelectionActions(c *ui.Context, p settingsPalette, sel config.SelectionSettings) {
	count := 0
	for _, a := range sel.Actions {
		if _, ok := shared.SelectionToolFor(a.ID); ok && a.Enabled {
			count++
		}
	}
	ui.Column(c).FillWidth().Padding(8, 16).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Height(28).Children(func() {
			ui.Text(c, "快捷操作").FontSize(12).TextColor(p.muted)
			ui.Spacer(c)
			ui.Text(c, "拖动调整顺序").FontSize(12).TextColor(p.muted)
		})
		for _, a := range sel.Actions {
			tool, ok := shared.SelectionToolFor(a.ID)
			if !ok {
				continue
			}
			key := c.Key(a.ID)
			row := ui.Row(key).FillWidth().Height(36).AlignItems(ui.Center).Gap(10).Radius(6)
			if id, ok := ui.Drop[selectionDrag](row); ok && string(id) != a.ID {
				v.changeSetting(func(next *config.Settings) {
					actions := next.Selection.Actions
					from := selectionActionIndex(actions, string(id))
					to := selectionActionIndex(actions, a.ID)
					next.Selection.Actions = moveSliceItem(actions, from, to)
				})
			}
			if id, ok := ui.DragOver[selectionDrag](row); ok && string(id) != a.ID {
				row.Background(p.accentSoft)
			}
			row.Children(func() {
				grip := ui.Row(key).Grow(1).Height(34).AlignItems(ui.Center).Gap(10).Label("拖动划词" + tool.Label).Cursor(ui.CursorPointer).Drag(selectionDrag(a.ID))
				if grip.Dragging() {
					grip.Opacity(0.45)
				}
				grip.Children(func() {
					ui.Text(key, "⠿").FontSize(14).TextColor(p.muted)
					ui.Icon(key, tool.Icon).Size(design.ActionIconSize, design.ActionIconSize).TextColor(p.fg)
					ui.Text(key, tool.Label).FontSize(13).TextColor(p.fg)
				})
				on := a.Enabled
				toggle := ui.Switch(key, &on).Label("切换划词" + tool.Label)
				if a.Enabled && count == 1 {
					toggle.Disabled(true).Tooltip("至少保留一个快捷操作")
					return
				}
				toggle.OnClick(func() {
					v.changeSetting(func(next *config.Settings) {
						if i := selectionActionIndex(next.Selection.Actions, a.ID); i >= 0 {
							next.Selection.Actions[i].Enabled = !a.Enabled
						}
					})
				})
			})
		}
	})
}

func selectionActionIndex(actions []config.SelectionAction, id string) int {
	return slices.IndexFunc(actions, func(a config.SelectionAction) bool { return a.ID == id })
}
