package settings

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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
	sample                  *ui.Signal[voiceSample]
	ready                   *ui.Signal[bool]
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

func (v *View) renderVoiceField(p settingsPalette, f voiceFields, lang, label, id string, set func(string)) {
	fresh := lang != "" && f.draft.openLanguage == lang
	target := previewTarget{lang: lang, voice: f.current(lang, strings.TrimSpace(id))}
	if f.manual {
		value, placeholder := ui.NewSignal(id), "填写音色 ID"
		if lang != "" {
			placeholder = "使用默认音色"
		}

		input := settingsTextInput(value).Placeholder(placeholder).Label("编辑"+label).Style(style.PlaceholderColor(p.placeholder), style.Grow(1), style.MinWidth(0)).Disabled(f.busy)
		if fresh {
			input.AutoFocus()
			input.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Center, NearestContainer: true})
		}

		input.OnChange(func() { set(value.Peek()) })
		ui.Dynamic(func() {
			current := previewTarget{lang: lang, voice: f.current(lang, strings.TrimSpace(value.Get()))}
			disabled := f.busy || (!f.ready.Get() && current.voice.ID == "")
			v.voicePreviewButton(p, label, f.sampleState(current), disabled, func() { f.play(current) })
		})
		return
	} else {
		selected := ui.NewSignal(target.voice.ID)
		open := ui.NewSignal(false)

		parts := ui.SelectBaseOpen(selected, open)
		opts := selectOptions{label: label, popup: "选择音色", placeholder: "选择音色", menuWidth: 336, maxHeight: 270, disabled: f.busy}
		name := target.voice.Name
		if f.draft.loading {
			name = "正在读取系统音色…"
		}
		styleSelectTrigger(p, parts.Trigger, func() string { return name }, opts)

		parts.Trigger.Style(style.Grow(1), style.MinWidth(0)).OnChange(func() { set(selected.Peek()) })
		if fresh && !f.busy {
			parts.Trigger.AutoFocus()
			parts.Trigger.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Center, NearestContainer: true})
			ui.Current().Post(func() { open.Set(true) })
		}
		v.renderVoiceMenu(p, parts, opts, f, target)
	}
	disabled := f.busy || (!f.defaultReady() && target.voice.ID == "")

	if disabled {
		ui.Box().Key("play").Style(style.Width(26), style.Height(26))
	} else {
		v.voicePreviewButton(p, label, f.sampleState(target), false, func() { f.play(target) })
	}
}

type voiceMenu struct {
	options    []synthesis.Voice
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

func (v *View) renderVoiceMenu(p settingsPalette, parts *ui.SelectParts[string], opts selectOptions, f voiceFields, current previewTarget) {
	parts.Popup(func(panel ui.Element) {
		menu := voiceMenu{options: f.options(current.lang, current.voice)}
		search := ui.NewSignal("")
		height := styleSelectPopup(p, parts.Trigger, panel, len(menu.options), opts)

		if len(menu.options) > 11 {
			ui.Box().Style(style.Width(style.Fill), style.Padding(3, 3, 6, 3)).Children(func() {
				settingsTextInput(search).Placeholder("搜索音色名称或 ID").Label("搜索音色名称或 ID").Style(style.Width(style.Fill), style.PlaceholderColor(p.placeholder))
			})
			height -= settingsFieldHeight + 9
		}
		ui.Dynamic(func() {
			query := strings.ToLower(strings.TrimSpace(search.Get()))

			ui.ScrollView().Key("options:"+query).Style(style.MaxHeight(height), style.Width(style.Fill)).Children(func() {
				matched := false
				for i, voice := range menu.options {
					if !menu.matches(i, query) {
						continue
					}
					matched = true
					candidate := previewTarget{lang: current.lang, voice: voice, menu: true}
					v.renderVoiceOption(p, parts.Item(voice.ID), f, candidate, voice.ID == current.voice.ID)
				}
				if !matched {
					settingsDescription("没有找到匹配的音色", p.muted).Style(style.Padding(8))
				}
			})
		})
	})
}

func (v *View) renderSpeechVoices(p settingsPalette, editor *speechEditor, draft speechEditor, update func(func(*speechEditor))) {
	s := draft.edit.Service
	local := s.ID == config.SystemSpeech
	voices := draft.voices
	busy := draft.saving || draft.loading
	fields := voiceFields{
		draft:     &draft,
		automatic: local || s.Provider == config.SpeechAzure || s.Provider == config.SpeechYoudao || s.Provider == plugin.Provider,
		manual:    !local && (len(voices.list) == 0 || draft.manual),
		busy:      busy,
		play:      func(target previewTarget) { v.startPreview(editor, SpeechEdit{}, target) },
	}
	fields.sample = setting(v, func() voiceSample {
		state := voiceSample{failed: editor.failed, message: editor.message}
		if current := v.preview; current != nil && current.id == editor.edit.Service.ID && v.speechEditor == editor {
			state.sampleState = sampleState{current, current.waiting.Load()}
		}
		return state
	})
	fields.ready = setting(v, func() bool { return fields.automatic || strings.TrimSpace(editor.edit.Service.Voice) != "" })
	var available []string
	for _, lang := range languages.List {
		if _, ok := s.Languages[lang]; !ok {
			available = append(available, lang)
		}
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(8), style.Padding(2, 6, 2, 2)).Children(func() {
		ui.Row().Key("default").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
			ui.Text("默认音色").Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.fg), style.Width(84))
			v.renderVoiceField(p, fields, "", "默认音色", s.Voice, func(value string) { update(func(e *speechEditor) { e.edit.Service.Voice = value }) })
			if len(s.Languages) > 0 {
				ui.Box().Style(style.Width(26), style.Height(26))
			}
		})
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			hint := func() string {
				if fields.manual && !fields.ready.Get() {
					return "填好服务配置和音色 ID 后即可试听，无需先保存"
				}
				return "未单独设置的语言使用默认音色"
			}

			ui.Text(hint).Style(style.FontSize(12), style.TextColor(p.muted), style.Grow(1), style.MinWidth(0))
			if !local && len(voices.list) > 0 {
				label := "手动填写"
				if fields.manual {
					label = "选择音色"
				}

				p.button(label, busy, func() { update(func(e *speechEditor) { e.manual = !e.manual }) })
			}
			if draft.canLoad && v.actions.SpeechVoices != nil {
				label := "获取音色"
				if draft.cancel != nil {
					label = "取消获取"
				}

				p.button(label, busy, func() { v.loadSpeechVoices(editor) })
			}
		})
		header := ui.Row().Key("language-header").Style(style.Width(style.Fill), style.Align(style.Center), style.Height(30))
		header.Children(func() {
			renderServiceFieldLabel(p, "按语言指定音色", false)
			ui.Spacer()
			if len(available) == 0 {
				return
			}

			addSpeechLanguageMenu(p, available, busy, func(lang string) {
				update(func(e *speechEditor) {
					if e.edit.Service.Languages == nil {
						e.edit.Service.Languages = make(map[string]string)
					}
					e.edit.Service.Languages[lang] = ""
					e.openLanguage = lang
				})
			})
		})
		for _, lang := range languages.List {
			id, ok := s.Languages[lang]
			if !ok {
				continue
			}
			label := languages.Names[lang] + "音色"
			ui.Row().Key("voice-"+lang).Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
				ui.Text(languages.Names[lang]).Style(style.FontSize(13), style.TextColor(p.fg), style.Width(84))
				v.renderVoiceField(p, fields, lang, label, id, func(value string) {
					update(func(e *speechEditor) {
						if value == "" && !fields.manual {
							delete(e.edit.Service.Languages, lang)
						} else {
							e.edit.Service.Languages[lang] = value
						}
					})
				})
				remove := ui.ButtonBase().Key("remove").Style(style.Width(26), style.Height(26), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Cursor(style.CursorPointer)).Label("移除" + label).Tooltip("移除" + label).Disabled(busy).FocusRing(true)

				remove.Style(style.Hover(style.Background(p.hover)))
				remove.Children(func() {
					ui.Icon(shared.MinusIcon).Style(style.Width(14), style.Height(14), style.TextColor(p.muted))
				})
				remove.OnClick(func() {
					update(func(e *speechEditor) { delete(e.edit.Service.Languages, lang) })
				})
			})
		}
	})
}

func addSpeechLanguageMenu(p settingsPalette, available []string, busy bool, choose func(string)) {
	open := ui.NewSignal(false)
	menu := ui.MenuBase(open)
	trigger := menu.Trigger.Label("添加语言").Disabled(busy).Style(style.Cursor(style.CursorPointer), style.Height(28), style.Padding(0, 7), style.Radius(5), style.Align(style.Center), style.Justify(style.Center), style.Hover(style.Background(p.accentSoft)), style.Background(func() style.Color {
		if open.Get() {
			return p.accentSoft
		}
		return style.Transparent
	}))
	if busy {
		trigger.Style(ui.LiveOpacity(.5))
	}
	trigger.Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
			ui.Icon(shared.PlusIcon).Style(style.Width(14), style.Height(14), style.TextColor(p.accentText))

			ui.Text("添加语言").Style(style.FontSize(13), style.TextColor(p.accentText))
		})
	})

	menu.Popup(func(panel ui.Element) {
		shared.StylePopup(panel.Label("选择语言").Style(style.Width(132)), p.panel, p.border)
		ui.ScrollView().Style(style.MaxHeight(240)).Children(func() {
			for _, lang := range available {
				name := languages.Names[lang]

				item := menu.Item().Label(name).Style(style.Width(style.Fill), style.Height(settingsFieldHeight), style.Padding(0, 9), style.Align(style.Center), style.Radius(5), style.Cursor(style.CursorPointer), style.Focused(style.Background(p.hover)))
				item.OnClick(func() { choose(lang) })
				item.Children(func() { ui.Text(name).Style(style.FontSize(13), style.TextColor(p.fg), style.SingleLine(true)) })
			}
		})
	})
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

func (v *View) renderVoiceOption(p settingsPalette, item ui.Element, f voiceFields, target previewTarget, selected bool) {
	c := ui.Current()
	voice := target.voice
	item.Style(style.Height(settingsFieldHeight), style.Padding(0, 8), style.Radius(6), style.Cursor(style.CursorPointer), style.Focused(style.Background(p.hover)))
	ui.OnCleanup(func() {
		v.mu.Lock()
		if current := v.preview.matching(target); current != nil && current.id == f.draft.edit.Service.ID {
			v.stopPreviewLocked()
			v.postReadback()
		}
		v.mu.Unlock()
	})
	state := f.sampleState(target)
	item.Label(voice.Name).Style(style.Align(style.Center), style.Gap(7)).Children(func() {
		name, detail, _ := strings.Cut(voice.Name, " · ")
		if voice.ID == "" && target.lang != "" {
			detail = inheritedVoiceName(f.draft.edit.Service, f.draft.voices, target.lang)
		} else if detail == "" && voice.Lang != "" {
			detail = shared.LanguageName(voice.Lang)
		}
		if selected {
			ui.Icon(shared.CheckIcon).Style(style.Width(14), style.Height(14), style.TextColor(p.accentText))
		} else {
			ui.Box().Style(style.Width(14), style.Height(14))
		}
		ink := func() style.Color {
			if state.Get().request != nil {
				return p.accentText
			}
			return p.fg
		}

		title := ui.Text(name).Style(style.Grow(1), style.MinWidth(0), style.FontSize(13), style.TextColor(ink), style.SingleLine(true), style.Ellipsis("…"))
		title.TooltipTruncated()
		// The popup can cover the dialog's error message.
		problem := ui.NewMemo(func() string {
			sample := f.sample.Get()
			if sample.failed == target {
				return sample.message
			}
			return ""
		})
		ui.DynamicOn(problem.Get, func(message string) {
			if message != "" {
				ui.Text("试听失败").Style(style.FontSize(12), style.TextColor(p.error)).Tooltip(message)
			} else if detail != "" {
				subtitle := ui.Text(detail).Style(style.MaxWidth(112), style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true), style.Ellipsis("…"))
				subtitle.TooltipTruncated()
			}
		})
		if voice.ID == "" {
			ui.Box().Style(style.Position(style.Absolute), style.Left(8), style.Right(8), style.Bottom(0), style.Height(1), style.Background(p.divider))
			if !f.defaultReady() {
				return
			}
		}
		ui.Show(func() bool { a := state.Get(); return a.request != nil && !a.waiting && !c.Preferences().ReduceMotion }, func() { renderVoiceActivity(p) })
		v.voicePreviewButton(p, voice.Name, state, false, func() { f.play(target) })
	})
}

func renderVoiceActivity(p settingsPalette) {
	ui.Box().Style(style.Width(11), style.Height(14)).Draw(func(painter *ui.Painter, r ui.Rect) {
		phase := float64(painter.Now().UnixNano()%int64(time.Second)) / float64(time.Second)
		for i := range 3 {
			h := float32(7 + 4*math.Sin(2*math.Pi*(phase+float64(i)/3)))
			painter.Fill(ui.Rect{X: r.X + float32(i*4), Y: r.Y + (r.H-h)/2, W: 2, H: h}, p.accentText, 1)
		}
		painter.RepaintAfter(time.Second / 24)
	})
}

type sampleState struct {
	request *speechPreview
	waiting bool
}

// Share a single readback across all the rows of a potentially large catalog.
type voiceSample struct {
	sampleState
	failed  previewTarget
	message string
}

func (f voiceFields) sampleState(target previewTarget) *ui.Memo[sampleState] {
	return ui.NewMemo(func() sampleState {
		s := f.sample.Get()
		if s.request.matching(target) == nil {
			return sampleState{}
		}
		return s.sampleState
	})
}

func (v *View) voicePreviewButton(p settingsPalette, name string, state ui.Reader[sampleState], disabled bool, play func()) {
	ui.DynamicOn(func() *speechPreview { return state.Get().request }, func(request *speechPreview) {
		button := ui.ButtonBase().Style(style.Width(26), style.Height(26), style.Align(style.Center), style.Justify(style.Center), style.Radius(13),
			style.Cursor(style.CursorPointer), style.Disabled(style.Cursor(style.CursorDefault))).KeepFocus().FocusRing(true)
		button.Group().Style(style.Pressed(style.Background(p.accent.Alpha(.24))), style.Hover(style.Background(p.accentSoft)), style.Focused(style.Background(p.accentSoft)))
		if request == nil {
			label := "试听 " + name
			if !disabled {
				button.Tooltip(label)
			}
			button.Label(label).Disabled(disabled).OnClick(play).Children(func() {
				ui.Icon(shared.PlayIcon).Style(style.Width(15), style.Height(15), style.TextColor(p.muted))
			})
			return
		}
		label := func() string {
			if state.Get().waiting {
				return "取消合成 " + name
			}
			return "停止试听 " + name
		}
		button.Label(label).Tooltip(label).Style(style.Background(p.accentSoft)).OnClick(func() { v.stopPreview(request) }).Children(func() {
			ui.Show(func() bool { return state.Get().waiting }, func() {
				ui.Spinner().Style(style.Width(14), style.Height(14), style.TextColor(p.accentText)).Role(ui.RoleNone)
			}, func() {
				ui.Box().Style(style.Width(10), style.Height(10), style.Radius(2), style.Background(p.accentText))
			})
		})
	})
}
