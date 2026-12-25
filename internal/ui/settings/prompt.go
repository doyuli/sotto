package settings

import (
	"errors"
	"math"
	"slices"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/service"
	"sotto/internal/ui/shared"
	"sotto/internal/usermessage"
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

// Use the same model and prompt for the mode selector, validation and save eligibility.
func (v *View) renderPrompt(c *ui.Context, p settingsPalette, id string, def config.ServiceDefinition, saved config.ServiceSettings, draft serviceDraft, locked bool) bool {
	item := config.Service{ID: id, ServiceOptions: def.Defaults}
	if current := saved.Find(id); current != nil {
		item = *current
	}
	if draft.prompt != nil {
		item.Prompt = *draft.prompt
	}
	err := def.ApplyOptionEdits(&item.ServiceOptions, draft.model, draft.selections)
	prompt := item.Prompt
	multi := config.SupportsPromptModes(id, item.Model)
	if err == nil {
		err = item.ValidatePrompt()
	}
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		if multi || prompt.Mode != config.Translate {
			modes := []config.PromptMode{config.Translate, config.Polish, config.Summarize, config.Custom}
			selected := slices.Index(modes, prompt.Mode)
			settingsTitle(c, p, "处理模式", 13)
			options := make([]segmentOption, len(modes))
			for i, mode := range modes {
				label := shared.PromptLabel(mode)
				options[i] = segmentOption{label: label, accessLabel: label + "模式", disabled: locked || (!multi && mode != config.Translate)}
			}
			if index := renderSegments(c.Key("modes"), p, "处理模式", selected, true, options); index >= 0 {
				prompt.Mode = modes[index]
				v.editServicePrompt(id, prompt)
			}
		} else if def.ModeFilter != nil {
			ui.Text(c, "当前模型仅支持翻译，换用通用对话模型可选择其他模式").FontSize(12).TextColor(p.muted)
		}
		title, help := "自定义翻译指令", "仅对当前服务生效，留空沿用默认设置"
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
		var hint ui.Element
		header := ui.Row(c.Key("title:" + string(prompt.Mode))).FillWidth().Height(22).AlignItems(ui.Center)
		header.Children(func() {
			hint = renderServiceFieldLabel(c, p, title, prompt.Mode != config.Custom)
			if prompt.Mode == config.Custom {
				ui.Spacer(c)
				open := ui.Local(header, "templates", func() bool { return false })
				template = promptTemplateMenu(c.Key("templates"), p, open, locked)
			}
		})
		value := prompt.ActiveText()
		input := promptTextArea(c.Key("editor:"+string(prompt.Mode)), p, title, value, prompt.Mode, locked).DescribedBy(hint)
		if template != "" && !locked {
			// Replacing a draft from the menu should be undoable in one step.
			input.ReplaceText(0, math.MaxInt, template).Focus()
		}
		renderPromptVariables(c, p, input, locked)
		if input.Changed() && !locked {
			v.editServicePrompt(id, prompt)
		}
		ink := p.muted
		// An empty draft blocks saving but is normal when entering Custom mode.
		if err != nil && !errors.Is(err, config.ErrEmptyCustomPrompt) {
			help, ink = usermessage.Text(err), p.warning
		}
		ui.Text(c, help).FillWidth().FontSize(12).TextColor(ink)
	})
	return err == nil
}

func promptTextArea(c *ui.Context, p settingsPalette, title string, value *string, mode config.PromptMode, locked bool) ui.Element {
	return ui.TextArea(c, value).Label("编辑"+title).
		Placeholder(promptPlaceholder(mode)).PlaceholderColor(p.placeholder).
		Disabled(locked).FillWidth().MinHeight(0).Lines(5, 5).Padding(7, 10).Radius(6).FontSize(13)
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
				template = service.BuiltinTemplate(mode)
			}
		}
	})
	return template
}
