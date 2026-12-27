package settings

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/languages"
	"sotto/internal/plugin"
	"sotto/internal/service/synthesis"
	"sotto/internal/ui/shared"
)

// The editor shares one immutable catalog across all language rows. A
// provider can return thousands of entries, including duplicate handles.
type voiceCatalog struct {
	list []synthesis.Voice
	byID map[string]int
}

func newVoiceCatalog(voices []synthesis.Voice) *voiceCatalog {
	c := &voiceCatalog{list: make([]synthesis.Voice, 0, len(voices)), byID: make(map[string]int, len(voices))}
	for _, voice := range voices {
		voice.ID = strings.TrimSpace(voice.ID)
		if _, exists := c.byID[voice.ID]; exists || voice.ID == "" || strings.TrimSpace(voice.Name) == "" {
			continue
		}
		c.byID[voice.ID] = len(c.list)
		c.list = append(c.list, voice)
	}
	return c
}

type voiceFields struct {
	manual, automatic, busy bool
	draft                   *speechEditor
	preview                 *speechPreview
	play                    func(previewTarget)
}

func (f voiceFields) current(lang, id string) synthesis.Voice {
	if id == "" {
		switch {
		case lang != "":
			return synthesis.Voice{Name: "使用默认音色"}
		case f.automatic:
			return synthesis.Voice{Name: "自动匹配语言"}
		default:
			return synthesis.Voice{}
		}
	}
	if i, ok := f.draft.voices.byID[id]; ok {
		return f.draft.voices.list[i]
	}
	name := id
	if f.draft.edit.Service.ID == config.SystemSpeech {
		name = "音色不可用，将自动匹配"
	}
	return synthesis.Voice{ID: id, Name: name}
}

func (f voiceFields) options(lang string, current synthesis.Voice) []synthesis.Voice {
	voices := f.draft.voices
	if lang == "" && !f.automatic {
		return voices.list
	}
	options := []synthesis.Voice{f.current(lang, "")}
	if lang == "" {
		return append(options, voices.list...)
	}
	// An override imported from another device may be absent or tagged
	// with a different locale. Keep it visible until explicitly replaced.
	for _, voice := range voices.list {
		if voice.ID == current.ID || voice.Lang == "" || config.SpeechLanguage(voice.Lang) == lang {
			options = append(options, voice)
		}
	}
	if _, found := voices.byID[current.ID]; current.ID != "" && !found {
		options = append(options, current)
	}
	return options
}

func (f voiceFields) defaultReady() bool {
	return f.automatic || strings.TrimSpace(f.draft.edit.Service.Voice) != ""
}

func (v *View) renderVoiceField(c *ui.Context, p settingsPalette, f voiceFields, lang, label, id string, set func(string)) {
	fresh := lang != "" && f.draft.openLanguage == lang
	target := previewTarget{lang: lang, voice: f.current(lang, strings.TrimSpace(id))}
	if f.manual {
		value, placeholder := id, "填写音色 ID"
		if lang != "" {
			placeholder = "使用默认音色"
		}
		input := settingsTextInput(c.Key("voice-id"), &value).Label("编辑" + label).
			Placeholder(placeholder).PlaceholderColor(p.placeholder).Grow(1).MinWidth(0).Disabled(f.busy)
		if fresh {
			input.Focus().ScrollIntoView()
		}
		if input.Changed() {
			set(value)
		}
	} else {
		selected := target.voice.ID
		parts := ui.SelectBase(c.Key("voice"), &selected)
		opts := selectOptions{label: label, popup: "选择音色", placeholder: "选择音色", menuWidth: 336, maxHeight: 270, disabled: f.busy}
		name := target.voice.Name
		if f.draft.loading {
			name = "正在读取系统音色…"
		}
		styleSelectTrigger(c, p, parts.Trigger, name, opts)
		parts.Trigger.Grow(1).MinWidth(0).OnChange(func() { set(selected) })
		if fresh && !f.busy {
			parts.Trigger.Focus().ScrollIntoView()
			parts.SetOpen(true)
		}
		v.renderVoiceMenu(c, p, parts, opts, f, target)
	}
	if f.busy || (!f.defaultReady() && target.voice.ID == "") {
		// Keep the field width stable while entering a required ID.
		ui.Box(c.Key("play")).Size(26, 26)
	} else if voicePreviewButton(c.Key("play"), p, label, f.preview.matching(target)) {
		f.play(target)
	}
}

type voiceMenu struct {
	options    []synthesis.Voice
	search     string
	searchText []string
}

func (m *voiceMenu) matches(i int, query string) bool {
	if query == "" {
		return true
	}
	if m.searchText == nil {
		m.searchText = make([]string, len(m.options))
		for j, voice := range m.options {
			m.searchText[j] = strings.ToLower(voice.Name + " " + voice.ID)
		}
	}
	return strings.Contains(m.searchText[i], query)
}

func (v *View) renderVoiceMenu(c *ui.Context, p settingsPalette, parts ui.SelectParts[string], opts selectOptions, f voiceFields, current previewTarget) {
	parts.Popup(func(panel ui.Element) {
		// Rebuild the language subset only when the source or choice changes.
		// Preview animation and typing can otherwise copy the list every frame.
		key := struct {
			catalog *voiceCatalog
			current previewTarget
		}{f.draft.voices, current}
		menu := ui.Local(panel, key, func() voiceMenu {
			return voiceMenu{options: f.options(current.lang, current.voice)}
		})
		height := styleSelectPopup(c, p, parts.Trigger, panel, len(menu.options), opts)
		if len(menu.options) > 11 {
			ui.Box(c).FillWidth().Padding(3, 3, 6, 3).Children(func() {
				settingsTextInput(c.Key("search"), &menu.search).Label("搜索音色名称或 ID").FillWidth().
					Placeholder("搜索音色名称或 ID").PlaceholderColor(p.placeholder)
			})
			height -= settingsFieldHeight + 9
		}
		query := strings.ToLower(strings.TrimSpace(menu.search))
		ui.Scroll(c.Key("options:" + query)).MaxHeight(height).FillWidth().Children(func() {
			matched := false
			for i, voice := range menu.options {
				if !menu.matches(i, query) {
					continue
				}
				matched = true
				candidate := previewTarget{lang: current.lang, voice: voice, menu: true}
				v.renderVoiceOption(c, p, parts.Item(voice.ID), f, candidate, voice.ID == current.voice.ID)
			}
			if !matched {
				settingsDescription(c, "没有找到匹配的音色", p.muted).Padding(8)
			}
		})
	})
}

func (v *View) renderSpeechVoices(c *ui.Context, p settingsPalette, editor *speechEditor, draft speechEditor, preview *speechPreview, height float32, update func(func(*speechEditor))) {
	s := draft.edit.Service
	local := s.ID == config.SystemSpeech
	voices := draft.voices
	busy := draft.saving || draft.loading
	fields := voiceFields{
		preview: preview, draft: &draft,
		automatic: local || s.Provider == config.SpeechAzure || s.Provider == config.SpeechYoudao || s.Provider == plugin.Provider,
		manual:    !local && (len(voices.list) == 0 || draft.manual),
		busy:      busy,
		play:      func(target previewTarget) { v.togglePreview(editor, draft.edit, target) },
	}
	var available []string
	for _, lang := range languages.List {
		if _, ok := s.Languages[lang]; !ok {
			available = append(available, lang)
		}
	}
	ui.Scroll(c.Key("fields")).FillWidth().MaxHeight(height).Children(func() {
		ui.Column(c).FillWidth().Gap(8).Padding(2, 6, 2, 2).Children(func() {
			ui.Row(c.Key("default")).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, "默认音色").FontSize(13).FontWeight(500).TextColor(p.fg).Width(84)
				v.renderVoiceField(c, p, fields, "", "默认音色", s.Voice, func(value string) { update(func(e *speechEditor) { e.edit.Service.Voice = value }) })
				if len(s.Languages) > 0 {
					ui.Box(c).Size(26, 26)
				}
			})
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, "未单独设置的语言使用默认音色").FontSize(12).TextColor(p.muted).Grow(1).MinWidth(0)
				if !local && len(voices.list) > 0 {
					label := "手动填写"
					if fields.manual {
						label = "选择音色"
					}
					p.button(c.Key("manual"), label, busy, func() { update(func(e *speechEditor) { e.manual = !e.manual }) })
				}
				if draft.canLoad && v.actions.SpeechVoices != nil {
					label := "获取音色"
					if draft.cancel != nil {
						label = "取消获取"
					}
					p.button(c.Key("fetch-voices"), label, busy, func() { v.loadSpeechVoices(editor) })
				}
			})
			header := ui.Row(c.Key("language-header")).FillWidth().AlignItems(ui.Center).Height(30)
			header.Children(func() {
				renderServiceFieldLabel(c, p, "按语言指定音色", false)
				ui.Spacer(c)
				if len(available) == 0 {
					return
				}
				open := ui.Local(header, "add-language", func() bool { return false })
				if lang := addSpeechLanguageMenu(c, p, open, available, busy); lang != "" {
					update(func(e *speechEditor) {
						if e.edit.Service.Languages == nil {
							e.edit.Service.Languages = make(map[string]string)
						}
						e.edit.Service.Languages[lang] = ""
						e.openLanguage = lang
					})
				}
			})
			for _, lang := range languages.List {
				id, ok := s.Languages[lang]
				if !ok {
					continue
				}
				label := languages.Names[lang] + "音色"
				ui.Row(c.Key("voice-" + lang)).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, languages.Names[lang]).FontSize(13).TextColor(p.fg).Width(84)
					v.renderVoiceField(c, p, fields, lang, label, id, func(value string) {
						update(func(e *speechEditor) {
							if value == "" && !fields.manual {
								delete(e.edit.Service.Languages, lang)
							} else {
								e.edit.Service.Languages[lang] = value
							}
						})
					})
					remove := ui.ButtonBase(c.Key("remove")).Size(26, 26).Center().Radius(6).Label("移除" + label).Tooltip("移除" + label).Disabled(busy).FocusRing(true).Cursor(ui.CursorPointer)
					if remove.Hovered() {
						remove.Background(p.hover)
					}
					remove.Children(func() { ui.Icon(c, shared.MinusIcon).Size(14, 14).TextColor(p.muted) })
					if remove.Clicked() {
						update(func(e *speechEditor) { delete(e.edit.Service.Languages, lang) })
					}
				})
			}
		})
	})
}

func addSpeechLanguageMenu(c *ui.Context, p settingsPalette, open *bool, available []string, busy bool) string {
	menu := ui.MenuBase(c, open)
	trigger := menu.Trigger.Label("添加语言").Disabled(busy).Cursor(ui.CursorPointer).Height(28).Padding(0, 7).Radius(5).Center()
	if busy {
		trigger.Opacity(.5)
	} else if trigger.Hovered() || menu.Open() {
		trigger.Background(p.accentSoft)
	}
	trigger.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
			ui.Icon(c, shared.PlusIcon).Size(14, 14).TextColor(p.accentText)
			ui.Text(c, "添加语言").FontSize(13).TextColor(p.accentText)
		})
	})
	var selected string
	menu.Popup(func(panel ui.Element) {
		shared.StylePopup(panel.Label("选择语言").Width(132), p.panel, p.border)
		ui.Scroll(c).MaxHeight(240).Children(func() {
			for _, lang := range available {
				name := languages.Names[lang]
				item := menu.Item().Label(name).FillWidth().Height(settingsFieldHeight).Padding(0, 9).AlignItems(ui.Center).Radius(5).Cursor(ui.CursorPointer)
				if item.Highlighted() {
					item.Background(p.hover)
				}
				item.Children(func() { ui.Text(c, name).FontSize(13).TextColor(p.fg).SingleLine() })
				if item.Clicked() {
					selected = lang
				}
			}
		})
	})
	return selected
}

// Resolve the default without accidentally picking the override being edited.
func inheritedVoiceName(s config.SpeechService, voices *voiceCatalog, lang string) string {
	s.Languages = nil
	id := s.Voice
	if s.ID != config.SystemSpeech {
		id = s.For(lang)
	}
	if i, ok := voices.byID[id]; ok {
		name, _, _ := strings.Cut(voices.list[i].Name, " · ")
		return name
	}
	for _, voice := range s.Voices() {
		if voice.ID == id {
			name, _, _ := strings.Cut(voice.Name, " · ")
			return name
		}
	}
	if s.ID == config.SystemSpeech {
		return "自动匹配"
	}
	return id
}

func (v *View) renderVoiceOption(c *ui.Context, p settingsPalette, item ui.Element, f voiceFields, target previewTarget, selected bool) {
	voice := target.voice
	preview := f.preview.matching(target)
	item.Height(settingsFieldHeight).Padding(0, 8).Radius(6).Cursor(ui.CursorPointer)
	if item.Highlighted() {
		item.Background(p.hover)
	}
	if preview != nil {
		// A dismissed popup owns only its own sample, never a later preview.
		item.OnUnmount(func() {
			v.mu.Lock()
			defer v.mu.Unlock()
			if v.preview == preview {
				v.stopPreviewLocked()
			}
		})
	}
	item.Label(voice.Name).AlignItems(ui.Center).Gap(7).Children(func() {
		name, detail, _ := strings.Cut(voice.Name, " · ")
		if voice.ID == "" && target.lang != "" {
			detail = inheritedVoiceName(f.draft.edit.Service, f.draft.voices, target.lang)
		} else if detail == "" && voice.Lang != "" {
			detail = shared.LanguageName(voice.Lang)
		}
		if selected {
			ui.Icon(c, shared.CheckIcon).Size(14, 14).TextColor(p.accentText)
		} else {
			ui.Box(c).Size(14, 14)
		}
		ink := p.fg
		if preview != nil {
			ink = p.accentText
		}
		title := ui.Text(c, name).Grow(1).MinWidth(0).FontSize(13).TextColor(ink).SingleLine().Ellipsis("…")
		tooltipIfTruncated(title, voice.Name)
		// The popup can cover the dialog's error message.
		if f.draft.failed == target {
			ui.Text(c, "试听失败").FontSize(12).TextColor(p.error).Tooltip(f.draft.message)
		} else if detail != "" {
			subtitle := ui.Text(c, detail).MaxWidth(112).FontSize(12).TextColor(p.muted).SingleLine().Ellipsis("…")
			tooltipIfTruncated(subtitle, detail)
		}
		if voice.ID == "" {
			ui.Box(c).Absolute().Left(8).Right(8).Bottom(0).Height(1).Background(p.divider)
			if !f.defaultReady() {
				return
			}
		}
		if preview != nil && !preview.waiting.Load() && !c.Preferences().ReduceMotion {
			renderVoiceActivity(c, p)
		}
		if voicePreviewButton(c, p, voice.Name, preview) {
			f.play(target)
		}
	})
}

func renderVoiceActivity(c *ui.Context, p settingsPalette) {
	ui.Box(c).Size(11, 14).Draw(func(painter *ui.Painter, r ui.Rect) {
		phase := float64(painter.Now().UnixNano()%int64(time.Second)) / float64(time.Second)
		for i := range 3 {
			h := float32(7 + 4*math.Sin(2*math.Pi*(phase+float64(i)/3)))
			painter.Fill(ui.Rect{X: r.X + float32(i*4), Y: r.Y + (r.H-h)/2, W: 2, H: h}, p.accentText, 1)
		}
		painter.After(time.Second / 24)
	})
}

func voicePreviewButton(c *ui.Context, p settingsPalette, name string, preview *speechPreview) bool {
	active := preview != nil
	waiting := active && preview.waiting.Load()
	label := "试听 " + name
	if waiting {
		label = "取消合成 " + name
	} else if active {
		label = "停止试听 " + name
	}
	button := ui.ButtonBase(c).Size(26, 26).Center().Radius(13).KeepFocus().FocusRing(true).
		Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	ink := p.muted
	if button.Pressed() {
		button.Background(p.accent.Alpha(0.24))
		ink = p.accentText
	} else if active || button.Hovered() || button.Focused() {
		button.Background(p.accentSoft)
		ink = p.accentText
	}
	button.Children(func() {
		switch {
		case waiting:
			ui.Spinner(c).Size(14, 14).TextColor(p.accentText).Role(ui.RoleNone)
		case active:
			ui.Box(c).Size(10, 10).Radius(2).Background(p.accentText)
		default:
			ui.Icon(c, shared.PlayIcon).Size(15, 15).TextColor(ink)
		}
	})
	return button.Clicked()
}
