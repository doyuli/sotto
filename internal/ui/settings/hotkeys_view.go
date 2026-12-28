package settings

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/hotkey"
)

func (v *View) renderHotkeys(p settingsPalette) {
	type shortcutRow struct {
		current, conflict                                                  string
		recording, saving, busy, manual, selectionButton, translateEnabled bool
		draft                                                              hotkey.Shortcut
	}
	renderSettingsHeading(p, "快捷键", "点击组合键开始录制，按 Esc 取消，设置成功后立即生效，失败时保留原快捷键", settingsPageTitleSize)
	renderGroup := func(title string, items []hotkeyItem) {
		renderSettingsSection(p, title, "", func() {
			for i, item := range items {
				state := setting(v, func() shortcutRow {
					row := shortcutRow{current: v.settings.Hotkeys.Get(item.id), conflict: v.hotkeyConflicts[item.id], recording: v.hotkeyListening == item.id, saving: v.hotkeyPending == item.id, busy: v.hotkeyPending != "", manual: v.hotkeyEditor == item.id}
					if row.manual {
						row.draft = v.hotkeyDraft
					}
					if item.id == "selection" {
						row.selectionButton = v.settings.Selection.ShowButton
						row.translateEnabled = v.settings.Selection.Enabled(config.SelectTranslate)
					}
					return row
				})
				ui.DynamicOn(state.Get, func(row shortcutRow) {
					current, recording, saving := row.current, row.recording, row.saving
					conflict := row.conflict
					if v.actions.HotkeyErrors != nil && conflict == "" && !recording && !saving {
						if message := v.actions.HotkeyErrors()[item.id]; message != "" {
							conflict = "未生效：" + message
						}
					}
					// Lock other rows as a group without dimming their controls.
					ui.Column().Key(item.id).Disabled(row.busy && !saving).DimDisabled(false).
						Style(s.Width(s.Fill), s.Padding(10, 16), s.Gap(8)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
							ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
								ui.Text(item.label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.fg))
								settingsDescription(item.description, p.muted)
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

							btn := ui.ButtonBase().Key("recorder").
								OnKey(func(ev ui.KeyEvent) bool {
									if ev.Repeat {
										return recording
									}
									return v.captureHotkey(item.id, ev)
								}).
								Label(item.label+"快捷键").Tooltip(tip).Disabled(saving).
								Style(s.Cursor(s.CursorPointer), s.MinWidth(132), s.MaxWidth(164), s.Padding(7, 12), s.Radius(8), s.Align(s.Center), s.Justify(s.Center))

							btn.Style(s.BorderWidth(1), s.BorderColor(p.border))
							if recording {
								btn.Style(s.Background(p.accentSoft), s.BorderColor(p.accent))
								btn.AutoFocus()
							} else {
								btn.Style(s.Background(p.field), s.Hover(s.Background(p.hover)))
							}
							btn.OnClick(func() {
								v.mu.Lock()
								v.hotkeyListening = item.id
								v.hotkeyEditor = ""
								v.hotkeyConflicts[item.id] = ""
								v.mu.Unlock()
								v.publish()
							})
							btn.Children(func() {
								ui.Text(text).Style(s.FontSize(12), s.TextColor(p.fg), s.SingleLine(true))
							})

							manual := p.button("手动设置", saving, func() {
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
								v.publish()
							}).Label(item.label + "手动设置")

							clearButton := p.button("清除", current == "" || saving, func() {
								v.mu.Lock()
								v.submitHotkeyLocked(item.id, "")
								v.mu.Unlock()
								v.publish()
							}).Label("清除" + item.label + "快捷键")
							if row.busy && !saving {
								manual.Style(s.Disabled(s.Opacity(1)))
								if current != "" {
									clearButton.Style(s.Disabled(s.Opacity(1)))
								}
							}
						})
						if message := conflict; message != "" {
							ui.Text(message).Style(s.Width(s.Fill), s.FontSize(12), s.LineHeight(1.6), s.TextColor(p.error))
						}
						if item.id == "selection" && current == "" && (!row.selectionButton || !row.translateEnabled) {
							hint := "可在「划词辅助」中开启「划词后显示工具栏」"
							if row.selectionButton && !row.translateEnabled {
								hint = "可在「划词辅助」的划词工具栏中启用「翻译」"
							}

							ui.Text(hint).Style(s.Width(s.Fill), s.FontSize(12), s.LineHeight(1.6), s.TextColor(p.muted))
						}
						if recording {
							ui.Text("按下组合键或单独的功能键，如 F1").Style(s.FontSize(12), s.TextColor(p.muted))
						}
						if row.manual {
							v.renderHotkeyPicker(p, item, row.draft, saving)
						}
					})
				})
				if i < len(items)-1 {
					ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.border))
				}
			}
		})
	}
	renderGroup("翻译", translationHotkeys)
	renderGroup("截图", screenshotHotkeys)
	settingsDescription("部分组合键可能被系统或其他应用占用，无法录制时可用「手动设置」选择键位", p.muted)
}

func (v *View) renderHotkeyPicker(p settingsPalette, item hotkeyItem, draft hotkey.Shortcut, busy bool) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(10), s.Radius(8), s.Background(p.field)).Children(func() {
		ui.Text("选择修饰键和主键，功能键可单独使用").Style(s.FontSize(12), s.TextColor(p.muted))
		ui.Row().Style(s.Gap(6)).Children(func() {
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

				btn := ui.ButtonBase().Key(mod.label).Label(item.label+"修饰键"+mod.label).Disabled(busy).Style(s.Padding(6, 10), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.border), s.Cursor(s.CursorPointer))

				if chosen {
					btn.Style(s.Background(p.accentSoft), s.BorderColor(p.accent))
				} else {
					btn.Style(s.Background(p.card), s.Hover(s.Background(p.hover)))
				}
				btn.OnClick(func() {
					v.mu.Lock()
					v.hotkeyDraft.Mods ^= mod.bit
					v.mu.Unlock()
					v.publish()
				})
				btn.Children(func() {
					ui.Text(mod.label).Style(s.FontSize(12), s.TextColor(p.fg))
				})
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			renderSelect(p, draft.Key, hotkey.Keys(runtime.GOOS), func(key string) string { return key }, selectOptions{
				label: item.label + "主键", popup: item.label + "主键选项", placeholder: "选择主键",
				width: 100, menuWidth: 176, maxHeight: 180, disabled: busy,
			}, func(key string) {
				v.mu.Lock()
				v.hotkeyDraft.Key = key
				v.mu.Unlock()
				v.publish()
			})
			ui.Spacer()
			p.button("取消", busy, func() {
				v.mu.Lock()
				v.hotkeyEditor = ""
				v.hotkeyConflicts[item.id] = ""
				v.mu.Unlock()
				v.publish()
			}).Label(item.label + "取消手动设置")
			p.button("保存", busy || draft.Key == "" || draft.Mods == 0 && !hotkey.FunctionKey(draft.Key), func() {
				v.mu.Lock()
				v.submitHotkeyLocked(item.id, v.hotkeyDraft.String())
				v.mu.Unlock()
				v.publish()
			}).Label(item.label + "保存快捷键")
		})
	})
}
