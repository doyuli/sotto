package settings

import (
	"fmt"
	"strings"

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

func (v *View) renderBehavior(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	cfg := v.settings
	v.mu.Unlock()
	renderSettingsHeading(c, p, "翻译偏好", "", settingsPageTitleSize)
	renderSettingsSection(c, p, "语言与指令", "", func() {
		renderSettingRow(c, p, "默认翻译到", "未指定目标语言时使用", true, func() {
			renderSelect(c.Key("target-language"), p, cfg.Translation.TargetLanguage, targetLanguageOptions, targetLanguageLabel, selectOptions{
				label: "选择默认翻译语言", popup: "默认翻译语言选项", width: 176,
			}, func(code string) {
				v.changeSetting(func(next *config.Settings) { next.Translation.TargetLanguage = code })
			})
		})

		v.renderGlobalInstructions(c.Key("instructions"), p)
	})
	renderSettingsSection(c, p, "气泡与浮层", "", func() {
		renderSettingRow(c, p, "正文字号", "应用于气泡、词典和简约浮层", true, func() {
			currentSize := config.NormalizeBodyFontSize(cfg.Appearance.BodyFontSize)
			size := float64(currentSize)
			ui.Column(c).Width(176).Shrink(0).Children(func() {
				ui.Row(c).FillWidth().Height(32).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, "译文示例").Grow(1).FontSize(float32(currentSize)).TextColor(p.fg).SingleLine().AccessHidden(true)
					ui.Text(c, fmt.Sprintf("%d DIP", currentSize)).FontSize(12).TextColor(p.muted).SingleLine().AccessHidden(true)
				})
				ui.StepSlider(c.Key("body-font-size"), &size, config.MinBodyFontSize, config.MaxBodyFontSize, 1).
					FillWidth().Label("调整正文字号").Cursor(ui.CursorPointer).
					OnChange(func() { v.setBodyFontSize(int(size)) })
			})
		})

		renderSettingRow(c, p, "截图翻译方式", "在翻译气泡中展示，或在截图文字位置原位覆盖译文", true, func() {
			modes := []string{config.ScreenshotModeBubble, config.ScreenshotModeOverlay}
			current := 0
			if cfg.Translation.IsScreenshotOverlay() {
				current = 1
			}
			if next := renderSegments(c.Key("screenshot-mode"), p, "选择截图翻译方式", current, false, []segmentOption{
				{label: "气泡模式"},
				{label: "原位覆盖"},
			}); next >= 0 {
				mode := modes[next]
				v.changeSetting(func(s *config.Settings) { s.Translation.ScreenshotMode = mode })
			}
		})

		renderSwitchRow(c, p, "气泡失焦自动隐藏", "未钉住的气泡失去焦点即隐藏", "切换气泡失焦自动隐藏", cfg.Translation.Bubble.AutoHide, true, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Translation.Bubble.AutoHide = on })
		})
		minimal := cfg.Translation.IsMinimal()
		renderSwitchRow(c, p, "简约翻译模式", "划词和截图时按顺序使用自动翻译服务，若不支持该翻译方向且尚无译文，会尝试下一项", "切换简约翻译模式", minimal, true, false, func(on bool) {
			v.mu.Lock()
			defer v.mu.Unlock()
			next := v.settings
			next.Translation.SetMinimal(on)
			v.enqueueToggleLocked(next, on, v.actions.SaveMinimalTranslation)
		})
		help := "简约浮层失去焦点时隐藏"
		if !minimal {
			help = "开启简约翻译模式后生效"
		}
		renderSwitchRow(c, p, "简约浮层自动隐藏", help, "切换简约浮层自动隐藏", cfg.Translation.Minimal.AutoHide, false, false, func(on bool) {
			v.changeSetting(func(next *config.Settings) { next.Translation.Minimal.AutoHide = on })
		})
	})
}

func (v *View) renderGlobalInstructions(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	saved := v.settings.Translation.Instructions
	draft, saving, editing := v.globalInstructionsDraft, v.savingGlobalInstructions, v.editingGlobal
	v.mu.Unlock()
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
		renderSettingRow(c, p, "全局翻译指令", summary, false, func() {
			p.button(c, "编辑指令", false, func() {
				v.mu.Lock()
				v.editingGlobal = true
				v.mu.Unlock()
			})
		})
		return
	}
	value := saved
	if draft != nil {
		value = *draft
	}
	ui.Column(c.Key("editor")).FillWidth().Padding(12, 16).Gap(8).Children(func() {
		settingsTitle(c, p, "全局翻译指令", 13)
		input := promptTextArea(c.Key("text"), p, "全局翻译指令", &value, config.Translate, saving).AutoFocus()
		renderPromptVariables(c, p, input, saving)
		settingsDescription(c, "仅用于翻译模式，服务单独设置的指令优先", p.muted)
		if input.Changed() && !saving {
			v.editGlobalTranslationInstructions(value)
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			if draft != nil && !saving {
				ui.Text(c, "未保存").FontSize(12).TextColor(p.accentText)
			}
			ui.Spacer(c)
			cancel := "收起"
			if draft != nil {
				cancel = "放弃更改"
			}
			p.button(c.Key("cancel"), cancel, saving, func() {
				v.mu.Lock()
				v.editingGlobal = false
				v.globalInstructionsDraft = nil
				v.mu.Unlock()
			})
			p.saveButton(c.Key("save"), "保存指令", saving, draft == nil || v.actions.SaveGlobalInstructions == nil,
				v.saveGlobalTranslationInstructions).Label("保存全局翻译指令")
		})
	})
}
