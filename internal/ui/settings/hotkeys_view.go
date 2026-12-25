package settings

import (
	"maps"
	"runtime"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/hotkey"
)

func (v *View) renderHotkeys(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	cfg := v.settings.Hotkeys
	selectionButton := v.settings.Selection.ShowButton
	translateEnabled := v.settings.Selection.Enabled(config.SelectTranslate)
	listening, pending, editor := v.hotkeyListening, v.hotkeyPending, v.hotkeyEditor
	conflicts := maps.Clone(v.hotkeyConflicts)
	draft := v.hotkeyDraft
	v.mu.Unlock()
	if v.actions.HotkeyErrors != nil {
		for id, message := range v.actions.HotkeyErrors() {
			if conflicts[id] == "" && listening != id && pending != id {
				conflicts[id] = "未生效：" + message
			}
		}
	}

	renderSettingsHeading(c, p, "快捷键", "点击组合键开始录制，按 Esc 取消，设置成功后立即生效，失败时保留原快捷键", settingsPageTitleSize)
	ui.Column(c).FillWidth().Gap(settingsSectionGap).Children(func() {
		ui.Column(c).FillWidth().Radius(design.CardRadius).Background(p.card).Border(1, p.border).Children(func() {
			for i, item := range settingsHotkeys {
				current := cfg.Get(item.id)
				recording := listening == item.id
				saving := pending == item.id
				// Lock other rows as a group without dimming their controls.
				ui.Column(c.Key(item.id)).Disabled(pending != "" && !saving).DimDisabled(false).
					FillWidth().Padding(10, 16).Gap(8).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
						ui.Column(c).Grow(1).Gap(3).Children(func() {
							ui.Text(c, item.label).FontSize(13).FontWeight(500).TextColor(p.fg)
							settingsDescription(c, item.description, p.muted)
						})
						text := displayHotkey(current)
						if recording {
							text = "按下组合键…"
						} else if saving {
							text = "正在保存…"
						}
						tip := "点击后按下新组合键"
						if !recording && !saving {
							tip = text + "，" + tip
						}
						btn := ui.ButtonBase(c.Key("recorder")).Bind(v.hotkeyRecorders[item.id]).
							HandleInput(func(ev ui.InputEvent) bool { return v.captureHotkey(item.id, ev) }).
							Label(item.label+"快捷键").Tooltip(tip).Disabled(saving).
							Cursor(ui.CursorPointer).MinWidth(132).MaxWidth(164).Padding(7, 12).Radius(8).Center()
						if recording {
							btn.Background(p.accentSoft).Border(1, p.accent)
						} else if btn.Hovered() {
							btn.Background(p.hover).Border(1, p.border)
						} else {
							btn.Background(p.field).Border(1, p.border)
						}
						if btn.Clicked() {
							v.mu.Lock()
							v.hotkeyListening = item.id
							v.hotkeyEditor = ""
							v.hotkeyConflicts[item.id] = ""
							v.mu.Unlock()
							v.hotkeyRecorders[item.id].Focus(c)
							c.AnimationFrame()
						}
						btn.Children(func() { ui.Text(c, text).FontSize(12).TextColor(p.fg).SingleLine() })
						p.button(c.Key("manual"), "手动设置", saving, func() {
							parsed, err := hotkey.Parse(current, runtime.GOOS)
							if err != nil {
								parsed = hotkey.Shortcut{}
							}
							v.mu.Lock()
							v.hotkeyListening = ""
							v.hotkeyEditor = item.id
							v.hotkeyDraft = parsed
							v.hotkeyConflicts[item.id] = ""
							v.mu.Unlock()
						}).Label(item.label + "手动设置")
						p.button(c.Key("clear"), "清除", current == "" || saving, func() {
							v.mu.Lock()
							v.submitHotkeyLocked(item.id, "")
							v.mu.Unlock()
						}).Label("清除" + item.label + "快捷键")
					})
					if message := conflicts[item.id]; message != "" {
						ui.Text(c, message).FillWidth().FontSize(12).LineHeight(1.6).TextColor(p.error)
					}
					if item.id == "selection" && current == "" && (!selectionButton || !translateEnabled) {
						hint := "可在「划词辅助」中开启「划词后显示工具栏」"
						if selectionButton && !translateEnabled {
							hint = "可在「划词辅助」的划词工具栏中启用「翻译」"
						}
						ui.Text(c, hint).FillWidth().FontSize(12).LineHeight(1.6).TextColor(p.muted)
					}
					if recording {
						ui.Text(c, "按下组合键或单独的功能键，如 F1").FontSize(12).TextColor(p.muted)
					}
					if editor == item.id {
						v.renderHotkeyPicker(c, p, item, draft, saving)
					}
				})
				if i < len(settingsHotkeys)-1 {
					ui.Box(c).FillWidth().Height(1).Background(p.border)
				}
			}
		})
		settingsDescription(c, "部分组合键可能被系统或其他应用占用，无法录制时可用「手动设置」选择键位", p.muted)
	})
}

func (v *View) renderHotkeyPicker(c *ui.Context, p settingsPalette, item hotkeyItem, draft hotkey.Shortcut, busy bool) {
	ui.Column(c).FillWidth().Padding(12).Gap(10).Radius(8).Background(p.field).Children(func() {
		ui.Text(c, "选择修饰键和主键，功能键可单独使用").FontSize(12).TextColor(p.muted)
		ui.Row(c).Gap(6).Children(func() {
			modifiers := []struct {
				bit   hotkey.Modifiers
				label string
			}{{hotkey.Control, "Ctrl"}, {hotkey.Alt, "Alt"}, {hotkey.Shift, "Shift"}, {hotkey.Win, "Win"}}
			if runtime.GOOS == "darwin" {
				modifiers = []struct {
					bit   hotkey.Modifiers
					label string
				}{{hotkey.Control, "Control"}, {hotkey.Option, "Option"}, {hotkey.Shift, "Shift"}, {hotkey.Command, "Command"}}
			}
			for _, mod := range modifiers {
				chosen := draft.Mods&mod.bit != 0
				btn := ui.ButtonBase(c.Key(mod.label)).Label(item.label+"修饰键"+mod.label).Disabled(busy).Padding(6, 10).Radius(6).Border(1, p.border).Cursor(ui.CursorPointer)
				if chosen {
					btn.Background(p.accentSoft).Border(1, p.accent)
				} else if btn.Hovered() {
					btn.Background(p.hover)
				} else {
					btn.Background(p.card)
				}
				btn.OnClick(func() { v.mu.Lock(); v.hotkeyDraft.Mods ^= mod.bit; v.mu.Unlock() })
				btn.Children(func() { ui.Text(c, mod.label).FontSize(12).TextColor(p.fg) })
			}
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			renderSelect(c, p, draft.Key, hotkey.Keys(runtime.GOOS), func(key string) string { return key }, selectOptions{
				label: item.label + "主键", popup: item.label + "主键选项", placeholder: "选择主键",
				width: 100, menuWidth: 176, maxHeight: 180, disabled: busy,
			}, func(key string) {
				v.mu.Lock()
				v.hotkeyDraft.Key = key
				v.mu.Unlock()
			})
			ui.Spacer(c)
			p.button(c, "取消", busy, func() {
				v.mu.Lock()
				v.hotkeyEditor = ""
				v.hotkeyConflicts[item.id] = ""
				v.mu.Unlock()
			}).Label(item.label + "取消手动设置")
			p.button(c, "保存", busy || draft.Key == "" || draft.Mods == 0 && !hotkey.FunctionKey(draft.Key), func() {
				v.mu.Lock()
				v.submitHotkeyLocked(item.id, v.hotkeyDraft.String())
				v.mu.Unlock()
			}).Label(item.label + "保存快捷键")
		})
	})
}
