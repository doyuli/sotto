package settings

import (
	"math"
	"slices"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/translate"
	"sotto/internal/ui/shared"
)

func promptPlaceholder(mode config.PromptMode) string {
	switch mode {
	case config.Polish:
		return "例如：使用自然的商务语气，保留原文格式"
	case config.Summarize:
		return "例如：用简体中文列出三个要点"
	case config.Custom:
		return "例如：用 {{target}} 解释下面的代码\n\n{{text}}"
	default:
		return "例如：\n保留专业术语与代码标识符原文\n将 workspace 统一译为「工作区」"
	}
}

func renderPromptVariables(c *ui.Context, p settingsPalette, input ui.Element, locked bool) {
	ui.Row(c.Key("variables")).FillWidth().Wrap().AlignItems(ui.Center).Gap(5).Children(func() {
		for _, variable := range []struct{ token, help string }{
			{"{{source}}", "源语言，自动检测时为 auto"},
			{"{{target}}", "实际目标语言"},
			{"{{text}}", "本次输入的原文"},
		} {
			btn := ui.ButtonBase(c.Key(variable.token)).KeepFocus().Disabled(locked).Label("插入"+variable.token).Tooltip(variable.help).Padding(2, 6).Radius(5).Cursor(ui.CursorPointer).Background(p.field)
			if btn.Hovered() {
				btn.Background(p.accentSoft)
			}
			btn.Children(func() { ui.Text(c, variable.token).FontSize(11.5).TextColor(p.accentText).SingleLine() })
			if btn.Clicked() && !locked {
				start, end := input.TextSelection()
				input.ReplaceText(start, end, variable.token).Focus()
			}
		}
	})
}

func (v *View) renderPrompt(c *ui.Context, p settingsPalette, id string, saved config.ServiceSettings, draft serviceDraft, locked bool) {
	prompt := saved.PromptFor(id)
	if draft.prompt != nil {
		prompt = *draft.prompt
	}
	model := saved.ModelName(id)
	if draft.model != nil {
		model = *draft.model
	}
	multi := config.SupportsPromptModes(id, model)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		if multi || prompt.Mode != config.Translate {
			modes := []config.PromptMode{config.Translate, config.Polish, config.Summarize, config.Custom}
			selected := slices.Index(modes, prompt.Mode)
			if selected < 0 || !multi {
				ui.Text(c, "当前模式不可用，请选择翻译或更换模型").FontSize(12).TextColor(p.warning)
			}
			segments := ui.SegmentedBase(c.Key("modes"), &selected, len(modes))
			track := segments.Track.Label("处理模式").FillWidth().Padding(2).Gap(2).Radius(6).Background(p.field).Border(1, p.inputBorder)
			track.Children(func() {
				for i, mode := range modes {
					disabled := locked || (!multi && mode != config.Translate)
					label := shared.PromptLabel(mode)
					segment := segments.Segment(i).Label(label + "模式").Disabled(disabled).Grow(1).MinHeight(25).Radius(5).Cursor(ui.CursorPointer)
					ink := p.fg
					if mode == prompt.Mode {
						segment.Background(p.primaryBg)
						ink = p.onAccent
					} else if segment.Hovered() {
						segment.Background(p.hover)
					}
					if disabled {
						segment.Opacity(.5)
					}
					segment.Children(func() { ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(ink).SingleLine() })
					// An unknown saved mode has no selected segment, but MyGo clamps the index to zero.
					if segment.Clicked() && !disabled && !slices.Contains(modes, prompt.Mode) {
						prompt.Mode = mode
						v.editServicePrompt(id, prompt)
					}
				}
			})
			if track.Changed() && !locked && modes[selected] != prompt.Mode {
				prompt.Mode = modes[selected]
				v.editServicePrompt(id, prompt)
			}
		} else if id == "siliconflow" {
			ui.Text(c, "当前模型仅支持翻译，换用通用对话模型可选择其他模式").FontSize(12).TextColor(p.muted)
		}
		title, help := "自定义翻译指令", "留空沿用全局翻译指令"
		switch prompt.Mode {
		case config.Polish:
			title, help = "润色补充指令", "保留原文语言，改善语法、措辞和表达"
		case config.Summarize:
			title, help = "总结补充指令", "默认使用原文语言，可在指令中指定输出语言"
		case config.Custom:
			title, help = "自定义提示词", "完全替代内置提示词，省略 {{text}} 时自动附加原文"
		}
		// Reserve the same header and editing area for every mode, including long templates.
		var template string
		header := ui.Row(c.Key("title:" + string(prompt.Mode))).FillWidth().Height(22).AlignItems(ui.Center)
		header.Children(func() {
			ui.Text(c, title).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(13).FontWeight(500).TextColor(p.fg)
			if prompt.Mode == config.Custom {
				open := ui.Local(header, "templates", func() bool { return false })
				template = promptTemplateMenu(c.Key("templates"), p, open, locked)
			}
		})
		value := prompt.ActiveText()
		input := promptTextArea(c.Key("editor:"+string(prompt.Mode)), p, title, value, prompt.Mode, locked).Lines(5, 5)
		if template != "" && !locked {
			// Replacing a draft from the menu should be undoable in one step.
			input.ReplaceText(0, math.MaxInt, template).Focus()
		}
		renderPromptVariables(c, p, input, locked)
		if input.Changed() && !locked {
			v.editServicePrompt(id, prompt)
		}
		ui.Text(c, help).FillWidth().FontSize(11.5).TextColor(p.muted)
	})
}

func promptTextArea(c *ui.Context, p settingsPalette, title string, value *string, mode config.PromptMode, locked bool) ui.Element {
	return ui.TextArea(c, value).Label("编辑"+title).
		Placeholder(promptPlaceholder(mode)).PlaceholderColor(p.placeholder).
		Disabled(locked).FillWidth().MinHeight(0).Padding(7, 10).Radius(6).FontSize(13)
}

func promptTemplateMenu(c *ui.Context, p settingsPalette, open *bool, locked bool) string {
	menu := ui.MenuBase(c, open)
	trigger := menu.Trigger.Label("填入内置模板").Tooltip("用模板替换当前提示词，可撤销").Disabled(locked).
		Cursor(ui.CursorPointer).Height(22).Padding(0, 5).Radius(5).Center()
	if locked {
		trigger.Opacity(.5)
	} else if trigger.Hovered() || menu.Open() {
		trigger.Background(p.accentSoft)
	}
	trigger.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(3).Children(func() {
			ui.Text(c, "填入内置模板").FontSize(12).TextColor(p.accentText).SingleLine()
			ui.Icon(c, shared.ChevronDown).Size(11, 11).TextColor(p.accentText)
		})
	})
	var template string
	menu.Popup(func(panel ui.Element) {
		shared.StylePopup(panel.Label("内置提示词模板").Width(trigger.Bounds().W), p.panel, p.border)
		for _, mode := range []config.PromptMode{config.Translate, config.Polish, config.Summarize} {
			label := shared.PromptLabel(mode) + "模板"
			item := menu.Item().Label(label).FillWidth().Height(30).Padding(0, 9).AlignItems(ui.Center).Radius(5).Cursor(ui.CursorPointer)
			if item.Highlighted() {
				item.Background(p.hover)
			}
			item.Children(func() { ui.Text(c, label).FontSize(13).TextColor(p.fg).SingleLine() })
			if item.Clicked() {
				template = translate.BuiltinTemplate(mode)
			}
		}
	})
	return template
}
