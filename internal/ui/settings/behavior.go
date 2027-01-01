package settings

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/languages"
	"sotto/internal/ui/shared"
)

var targetLanguageOptions = append([]string{"auto"}, languages.List...)

func targetLanguageLabel(code string) string {
	if code == "auto" {
		return "自动（中文↔英文）"
	}
	return shared.LanguageName(code)
}

var bubblePositionOptions = map[string]struct{ label, help string }{
	config.BubblePositionAuto:   {"自动", "靠近选区或截图显示，输入翻译时在屏幕中上方打开"},
	config.BubblePositionMouse:  {"跟随鼠标", "在触发翻译时的鼠标位置附近打开"},
	config.BubblePositionLast:   {"记住上次位置", "拖动未钉住的气泡，下次在同一位置打开"},
	config.BubblePositionCenter: {"屏幕居中", "在当前屏幕中央打开，译文变长时保持顶边不动"},
}

func bubblePositionLabel(position string) string {
	return bubblePositionOptions[position].label
}

func (v *View) renderBehavior(p settingsPalette) {
	target := setting(v, func() string { return v.settings.Translation.TargetLanguage })
	size := setting(v, func() float64 { return float64(config.NormalizeBodyFontSize(v.settings.Appearance.BodyFontSize)) })
	position := setting(v, func() string { return v.settings.Translation.Bubble.Position })
	autoHide := setting(v, func() bool { return v.settings.Translation.Bubble.AutoHide })
	minimal := setting(v, func() bool { return v.settings.Translation.IsMinimal() })
	hideMinimal := setting(v, func() bool { return v.settings.Translation.Minimal.AutoHide })
	renderSettingsHeading(p, "翻译偏好", "", settingsPageTitleSize)
	renderSettingsSection(p, "语言与指令", "", func() {
		renderSettingRow(p, "默认翻译到", "未指定目标语言时使用", true, func() {
			renderBoundSelect(p, target, targetLanguageOptions, targetLanguageLabel, selectOptions{
				label: "选择默认翻译语言", popup: "默认翻译语言选项", width: 176,
			}, func(code string) {
				v.changeSetting(func(next *config.Settings) { next.Translation.TargetLanguage = code })
			})
		})

		v.renderGlobalInstructions(p)
	})
	renderSettingsSection(p, "气泡与浮层", "", func() {
		renderSettingRow(p, "正文字号", "应用于气泡、词典和简约浮层", true, func() {
			ui.Column().Style(s.Width(176), s.NoShrink(true)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text("译文示例").Style(s.Grow(1), s.FontSize(func() float32 { return float32(size.Get()) }), s.TextColor(p.fg), s.SingleLine(true)).AccessHidden(true)

					ui.Text(func() string { return fmt.Sprintf("%d DIP", int(size.Get())) }).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true)).AccessHidden(true)
				})

				ui.StepSlider(size, config.MinBodyFontSize, config.MaxBodyFontSize, 1).Key("body-font-size").
					Style(s.Width(s.Fill), s.Cursor(s.CursorPointer)).Label("调整正文字号").
					OnChange(func() { v.setBodyFontSize(int(size.Peek())) })
			})
		})

		renderSettingRow(p, "气泡位置", func() string { return bubblePositionOptions[position.Get()].help }, true, func() {
			renderBoundSelect(p, position, config.BubblePositions, bubblePositionLabel, selectOptions{
				label: "选择气泡位置", popup: "气泡位置选项", width: 176,
			}, func(value string) {
				v.changeSetting(func(next *config.Settings) { next.Translation.Bubble.Position = value })
			})
		})

		renderSwitchRow(p, "气泡失焦自动隐藏", "未钉住的气泡失去焦点即隐藏", "切换气泡失焦自动隐藏", autoHide, true, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Translation.Bubble.AutoHide = on })
		})

		renderSwitchRow(p, "简约翻译模式", "划词和截图时按顺序使用自动翻译服务，若不支持该翻译方向且尚无译文，会尝试下一项", "切换简约翻译模式", minimal, true, false, func(on bool) {
			v.mu.Lock()
			defer v.unlockAndPublish()
			next := v.settings
			next.Translation.SetMinimal(on)
			v.enqueueToggleLocked(next, on, v.actions.SaveMinimalTranslation)
		})
		ui.DynamicOn(minimal.Get, func(enabled bool) {
			help := "简约浮层失去焦点时隐藏"
			if !enabled {
				help = "开启简约翻译模式后生效"
			}
			renderSwitchRow(p, "简约浮层自动隐藏", help, "切换简约浮层自动隐藏", hideMinimal, false, false, func(on bool) {
				v.changeSetting(func(next *config.Settings) { next.Translation.Minimal.AutoHide = on })
			})
		})
	})
}

func (v *View) renderGlobalInstructions(p settingsPalette) {
	type instructionState struct {
		saved           string
		editing, saving bool
	}
	state := setting(v, func() instructionState {
		return instructionState{v.settings.Translation.Instructions, v.editingGlobal, v.savingGlobalInstructions}
	})
	dirty := setting(v, func() bool { return v.globalInstructionsDraft != nil })
	value := setting(v, func() string { return draftValue(v.globalInstructionsDraft, v.settings.Translation.Instructions) })
	ui.DynamicOn(state.Get, func(st instructionState) {
		saved, editing, saving := st.saved, st.editing, st.saving
		if !editing {
			summary := "未设置 · 仅对支持指令的翻译服务生效"
			if saved != "" {
				line, _, more := strings.Cut(saved, "\n")
				runes := []rune(line)
				summary = "已设置 · " + string(runes[:min(len(runes), 30)])
				if more || len(runes) > 30 {
					summary += "…"
				}
			}
			renderSettingRow(p, "全局翻译指令", summary, false, func() {
				p.button("编辑指令", false, func() {
					v.mu.Lock()
					v.editingGlobal = true
					v.mu.Unlock()
					v.publish()
				})
			})
			return
		}
		ui.Column().Key("editor").Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8)).Children(func() {
			settingsTitle(p, "全局翻译指令", 13)

			input := promptTextArea(p, "全局翻译指令", value, config.Translate, saving)
			input.AutoFocus()
			input.OnChange(func() { v.editGlobalTranslationInstructions(value.Peek()) })
			renderPromptVariables(p, input, saving)
			settingsDescription("仅用于翻译模式，服务单独设置的指令优先", p.muted)

			ui.DynamicOn(dirty.Get, func(changed bool) {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					if changed && !saving {
						ui.Text("未保存").Style(s.FontSize(12), s.TextColor(p.accentText))
					}
					ui.Spacer()
					cancel := "收起"
					if changed {
						cancel = "放弃更改"
					}

					p.button(cancel, saving, func() {
						v.mu.Lock()
						v.editingGlobal = false
						v.globalInstructionsDraft = nil
						v.mu.Unlock()
						v.publish()
					})

					p.saveButton("保存指令", saving, !changed || v.actions.SaveGlobalInstructions == nil,
						v.saveGlobalTranslationInstructions).Label("保存全局翻译指令")
				})
			})
		})
	})
}
