package settings

import (
	"errors"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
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

func renderPromptVariables(p settingsPalette, input *ui.TextAreaElement, locked bool) {
	ui.Row().Key("variables").Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(5)).Children(func() {
		for _, variable := range []struct{ token, help string }{
			{"{{source}}", "源语言，自动检测时为 auto"},
			{"{{target}}", "实际目标语言"},
			{"{{text}}", "本次输入的原文"},
		} {
			btn := ui.ButtonBase().Key(variable.token).KeepFocus().Disabled(locked).Label("插入"+variable.token).Tooltip(variable.help).Style(s.Padding(2, 6), s.Radius(5), s.Cursor(s.CursorPointer), s.Background(p.field))

			btn.Style(s.Hover(s.Background(p.accentSoft)))
			btn.Children(func() {
				ui.Text(variable.token).Style(s.FontSize(11.5), s.TextColor(p.accentText), s.SingleLine(true))
			})

			btn.OnClick(func() {
				start, end := input.TextSelection()

				input.ReplaceText(start, end, variable.token).Focus()
			})
		}
	})
}

// Use the same model and prompt for the mode selector, validation and save eligibility.
func servicePrompt(id string, def config.ServiceDefinition, saved config.ServiceSettings, draft serviceDraft) (config.PromptSettings, bool, error) {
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
	return prompt, multi, err
}

func (v *View) renderPrompt(p settingsPalette, id string, def config.ServiceDefinition, saved config.ServiceSettings, locked bool) *ui.Memo[bool] {
	type modeState struct {
		mode         config.PromptMode
		multi, valid bool
		warning      string
	}
	state := setting(v, func() modeState {
		prompt, multi, err := servicePrompt(id, def, saved, v.serviceDrafts[id])
		st := modeState{mode: prompt.Mode, multi: multi, valid: err == nil}
		if err != nil && !errors.Is(err, config.ErrEmptyCustomPrompt) {
			st.warning = usermessage.Text(err)
		}
		return st
	})
	ui.DynamicOn(func() config.PromptMode { return state.Get().mode }, func(mode config.PromptMode) {
		value := setting(v, func() string {
			prompt, _, _ := servicePrompt(id, def, saved, v.serviceDrafts[id])
			return *prompt.ActiveText()
		})
		change := func(edit func(*config.PromptSettings)) {
			v.mu.Lock()
			prompt, _, _ := servicePrompt(id, def, saved, v.serviceDrafts[id])
			v.mu.Unlock()
			edit(&prompt)
			v.editServicePrompt(id, prompt)
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.DynamicOn(func() bool { return state.Get().multi }, func(multi bool) {
				if multi || mode != config.Translate {
					modes := []config.PromptMode{config.Translate, config.Polish, config.Summarize, config.Custom}
					selected := slices.Index(modes, mode)
					settingsTitle(p, "处理模式", 13)
					options := make([]segmentOption, len(modes))
					for i, mode := range modes {
						label := shared.PromptLabel(mode)
						options[i] = segmentOption{label: label, accessLabel: label + "模式", disabled: locked || (!multi && mode != config.Translate)}
					}

					renderSegments(p, "处理模式", ui.NewSignal(selected), true, options, func(index int) {
						change(func(p *config.PromptSettings) { p.Mode = modes[index] })
					})
				} else if def.ModeFilter != nil {
					ui.Text("当前模型仅支持翻译，换用通用对话模型可选择其他模式").Style(s.FontSize(12), s.TextColor(p.muted))
				}
			})
			title, help := "自定义翻译指令", "仅对当前服务生效，留空沿用默认设置"
			switch mode {
			case config.Polish:
				title, help = "润色补充指令", "保留原文语言，改善语法、措辞和表达"
			case config.Summarize:
				title, help = "总结补充指令", "默认使用原文语言，可在指令中指定输出语言"
			case config.Custom:
				title, help = "自定义提示词", "完全替代内置提示词，省略 {{text}} 时自动附加原文"
			}
			// Reserve the same header and editing area for every mode, including long templates.
			var input *ui.TextAreaElement
			var hint ui.Element
			header := ui.Row().Key("title:"+string(mode)).Style(s.Width(s.Fill), s.Height(22), s.Align(s.Center))
			header.Children(func() {
				hint = renderServiceFieldLabel(p, title, mode != config.Custom)
				if mode == config.Custom {
					ui.Spacer()

					promptTemplateMenu(p, locked, func(template string) {
						input.ReplaceText(0, math.MaxInt, template).Focus()
					})
				}
			})

			input = promptTextArea(p, title, value, mode, locked)
			input.DescribedBy(hint)
			renderPromptVariables(p, input, locked)
			input.OnChange(func() { change(func(p *config.PromptSettings) { *p.ActiveText() = value.Peek() }) })
			ui.DynamicOn(func() string { return state.Get().warning }, func(warning string) {
				text, ink := help, p.muted
				if warning != "" {
					text, ink = warning, p.warning
				}
				ui.Text(text).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(ink))
			})
		})
	})
	return ui.NewMemo(func() bool { return state.Get().valid })
}

func promptTextArea(p settingsPalette, title string, value *ui.Signal[string], mode config.PromptMode, locked bool) *ui.TextAreaElement {
	input := ui.TextArea(value).Placeholder(promptPlaceholder(mode)).Lines(5, 5)
	input.Label("编辑"+title).Style(s.PlaceholderColor(p.placeholder), s.Width(s.Fill), s.MinHeight(0), s.Padding(7, 10), s.Radius(6), s.FontSize(13)).Disabled(locked)
	return input
}

func promptTemplateMenu(p settingsPalette, locked bool, choose func(string)) {
	open := ui.NewSignal(false)
	menu := ui.MenuBase(open)
	trigger := menu.Trigger.Label("填入内置模板").Tooltip("用模板替换当前提示词，可撤销").Disabled(locked).Style(s.Cursor(s.CursorPointer), s.Height(22), s.Padding(0, 5), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(p.accentSoft)), s.Background(func() s.Color {
		if open.Get() {
			return p.accentSoft
		}
		return s.Transparent
	}))
	if locked {
		trigger.Style(ui.LiveOpacity(.5))
	}
	trigger.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(3)).Children(func() {
			ui.Text("填入内置模板").Style(s.FontSize(12), s.TextColor(p.accentText), s.SingleLine(true))

			ui.Icon(shared.ChevronDown).Style(s.Width(11), s.Height(11), s.TextColor(p.accentText))
		})
	})

	menu.Popup(func(panel ui.Element) {
		shared.StylePopup(panel.Label("内置提示词模板").Style(s.Width(trigger.Bounds().W)), p.panel, p.border)
		for _, mode := range []config.PromptMode{config.Translate, config.Polish, config.Summarize} {
			label := shared.PromptLabel(mode) + "模板"

			item := menu.Item().Label(label).Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 9), s.Align(s.Center), s.Radius(5), s.Cursor(s.CursorPointer), s.Focused(s.Background(p.hover)))
			item.OnClick(func() { choose(service.BuiltinTemplate(mode)) })
			item.Children(func() { ui.Text(label).Style(s.FontSize(13), s.TextColor(p.fg), s.SingleLine(true)) })
		}
	})
}
