package settings

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/languages"
	"sotto/internal/plugin"
	"sotto/internal/service/synthesis"
	"sotto/internal/ui/shared"
	"sotto/internal/usermessage"
)

func normalizedSpeechEdit(e SpeechEdit) SpeechEdit {
	e = e.snapshot()
	s := &e.Service
	s.Region = strings.ToLower(strings.TrimSpace(s.Region))
	s.Name = strings.TrimSpace(s.Name)
	s.Model = strings.TrimSpace(s.Model)
	s.BaseURL = normalizedBaseURL(s.BaseURL)
	s.Voice = strings.TrimSpace(s.Voice)
	s.Languages = maps.Clone(s.Languages)
	for lang, id := range s.Languages {
		if strings.TrimSpace(id) == "" {
			delete(s.Languages, lang)
		} else {
			s.Languages[lang] = strings.TrimSpace(id)
		}
	}
	if len(s.Languages) == 0 {
		s.Languages = nil
	}
	return e
}

type speechEditor struct {
	edit                      SpeechEdit
	voices                    *voiceCatalog
	message, openLanguage     string
	failed                    previewTarget
	voiceTab                  bool
	saving, deleting, loading bool
	manual, canLoad           bool
	load                      context.Context
	cancel                    context.CancelFunc
}

// A row and its menu can preview the same voice independently. An empty
// language identifies the default field, whose sample follows the voice.
type previewTarget struct {
	lang  string
	voice synthesis.Voice
	menu  bool
}

type speechPreview struct {
	id      string
	target  previewTarget
	waiting atomic.Bool
	stop    func()
}

func (p *speechPreview) matching(target previewTarget) *speechPreview {
	if p != nil && p.target == target {
		return p
	}
	return nil
}

func (v *View) stopPreviewLocked() {
	prev := v.preview
	v.preview = nil
	if prev != nil && prev.stop != nil {
		prev.stop()
	}
}

func (v *View) closeSpeechLocked() {
	v.stopPreviewLocked()
	if v.speechEditor != nil {
		v.speechEditor.stopLoading()
	}
	v.speechEditor = nil
}

func (v *View) refreshSpeechLocked() {
	if read := v.actions.SpeechIssues; read != nil {
		generation := v.windowGeneration
		v.enqueueTaskLocked(func() {
			issues := read()
			v.mu.Lock()
			if !v.disposed && generation == v.windowGeneration && v.activeTab == TabSpeech {
				v.speechIssues = issues
			}
			v.mu.Unlock()
			v.notify()
		})
	}
}

func (v *View) editSpeech(s config.SpeechService) {
	defer v.postReadback()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.closeSpeechLocked()
	s.Languages = maps.Clone(s.Languages)
	_, exists := v.settings.Speech.Find(s.ID)
	editor := &speechEditor{
		edit:     newEngineEdit(s),
		voices:   newVoiceCatalog(s.Voices()),
		voiceTab: exists || s.ID == config.SystemSpeech,
	}
	v.speechEditor = editor
	editor.canLoad = s.Provider == config.SpeechAzure
	if pack := s.Plugin.Package("tts"); pack != nil && pack.Source != plugin.SourceBob {
		go func() {
			available := pack.HasVoices()
			v.mu.Lock()
			if v.speechEditor != editor {
				v.mu.Unlock()
				return
			}
			editor.canLoad = available
			v.mu.Unlock()
			v.notify()
		}()
	}
	if read := v.actions.Voices; s.ID == config.SystemSpeech && read != nil {
		editor.loading = true
		go func() {
			voices, err := read()
			catalog := newVoiceCatalog(voices)
			v.mu.Lock()
			if v.speechEditor != editor {
				v.mu.Unlock()
				return
			}
			editor.voices, editor.loading = catalog, false
			if err != nil || len(catalog.list) == 0 {
				editor.message = "未找到可选音色，将自动匹配系统语音"
			}
			v.mu.Unlock()
			v.notify()
		}()
	}
}

var speechSamples = map[string]string{
	"zh-HANS": "今天天气不错，我们出去走走吧。",
	"en":      "It's a beautiful day. Shall we go for a walk?",
	"ja":      "今日はいい天気ですね。散歩に行きませんか？",
	"ko":      "오늘 날씨가 정말 좋네요. 산책하러 갈까요?",
	"fr":      "Il fait beau aujourd’hui. On va se promener ?",
	"de":      "Heute ist schönes Wetter. Gehen wir spazieren?",
	"ru":      "Сегодня прекрасная погода. Пойдём гулять?",
	"es":      "Hoy hace buen tiempo. ¿Salimos a caminar?",
	"pt":      "Hoje está um dia lindo. Vamos dar uma volta?",
	"it":      "Oggi è una bella giornata. Facciamo una passeggiata?",
}

// A completed sample may still be visible until the next UI readback.
// A stop press must never start a new sample or cancel a replacement.
func (v *View) stopPreview(request *speechPreview) {
	v.mu.Lock()
	defer v.unlockAndPublish()
	if v.preview == request {
		v.stopPreviewLocked()
	}
}

func (v *View) startPreview(editor *speechEditor, edit SpeechEdit, target previewTarget) {
	defer v.postReadback()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.disposed || v.speechEditor != editor || editor != nil && editor.saving || v.actions.PreviewSpeech == nil {
		return
	}
	if editor != nil {
		edit = editor.edit
	}
	v.stopPreviewLocked()
	lang := target.lang
	preview := &speechPreview{id: edit.Service.ID, target: target}
	v.preview = preview
	waiting := func(on bool) {
		preview.waiting.Store(on)
		v.notify()
	}
	if editor != nil {
		editor.stopLoading()
		editor.clearMessage()
		// An empty voice means automatic matching in the default menu, but
		// inherits the draft default in a language menu. Ignore saved overrides.
		edit.Service.Languages = nil
		if lang == "" || target.voice.ID != "" {
			edit.Service.Voice = target.voice.ID
		}
		if lang == "" {
			lang = config.SpeechLanguage(target.voice.Lang)
			if speechSamples[lang] == "" {
				lang = cmp.Or(v.speechLanguage, "zh-HANS")
			}
		}
	}
	// Cancellation and replacement may synchronously complete a previous request.
	preview.stop = v.actions.PreviewSpeech(normalizedSpeechEdit(edit), speechSamples[lang], lang, v.settings.Speech.Rate, waiting, func(err error) {
		go func() {
			v.mu.Lock()
			if v.preview != preview {
				v.mu.Unlock()
				return
			}
			v.preview = nil
			if err != nil {
				msg := usermessage.Explicit(err, "试听失败，请检查语音服务和音频输出")
				if editor != nil {
					editor.message, editor.failed = msg, target
				} else {
					v.pendingToast = msg
				}
			}
			v.mu.Unlock()
			v.notify()
		}()
	})
	if preview.stop == nil {
		v.preview = nil
	}
}

func (v *View) writeSpeech(editor *speechEditor, remove bool) {
	defer v.postReadback()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.speechEditor != editor || editor.saving || v.actions.SaveSpeech == nil {
		return
	}
	v.stopPreviewLocked()
	editor.stopLoading()
	editor.clearMessage()
	editor.saving = true
	editor.deleting = false
	edit := normalizedSpeechEdit(editor.edit)
	// Keep credential removal independent of normalization of restored fields.
	if old, ok := v.settings.Speech.Find(edit.Service.ID); ok && len(edit.Cleared) > 0 && old.Equal(editor.edit.Service) {
		edit.Service = old
	}
	v.enqueueSettingsWriteLocked(v.settings, func() error {
		err := v.actions.SaveSpeech(edit, remove)
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.speechEditor != editor {
			return err
		}
		editor.saving = false
		if err != nil {
			editor.message = usermessage.Format("保存失败", err)
			return nil
		}
		v.closeSpeechLocked()
		v.speechIssues = nil
		v.refreshSpeechLocked()
		return nil
	})
}

func (v *View) renderSpeech(p settingsPalette, goos string) {
	type engines struct {
		cfg    config.SpeechSettings
		issues map[string]EngineCredentialStatus
	}
	playing := setting(v, func() sampleState {
		if sample := v.preview; sample != nil && v.speechEditor == nil {
			return sampleState{sample, sample.waiting.Load()}
		}
		return sampleState{}
	})
	selected := setting(v, func() string { return v.settings.Speech.Engine })
	lang := setting(v, func() string { return cmp.Or(v.speechLanguage, "zh-HANS") })
	state := snapshot(v, func() engines {
		cfg := v.settings.Speech.Clone()
		cfg.Engine = ""
		cfg.Rate = 0
		cfg.Fallback = false
		return engines{cfg, v.speechIssues}
	})
	ui.Dynamic(func() {
		data := state.Get()
		cfg, issues := data.cfg, data.issues
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				renderSettingsHeading(p, "语音合成", "划词、翻译气泡和历史记录共用同一朗读服务", settingsPageTitleSize)
			})

			ui.Text("试听语言").Style(style.FontSize(13), style.TextColor(p.muted))

			renderBoundSelect(p, lang, languages.List, func(code string) string { return languages.Names[code] },
				selectOptions{label: "选择试听语言", popup: "试听语言列表", width: 124}, func(code string) {
					v.mu.Lock()
					defer v.mu.Unlock()
					v.stopPreviewLocked()
					v.speechLanguage = code
					v.postReadback()
				})
		})
		option := func(s config.SpeechService, name, detail, issue string) {
			renderEngineOption(p, selected, s.ID, name, cmp.Or(issue, detail), issue == "", func() {
				v.changeSetting(func(next *config.Settings) { next.Speech.Engine = s.ID })
			}, func() {
				ui.DynamicOn(func() *speechPreview {
					if request := playing.Get().request; request != nil && request.id == s.ID {
						return request
					}
					return nil
				}, func(request *speechPreview) {
					if request == nil {
						p.button("试听", issue != "", func() {
							v.startPreview(nil, SpeechEdit{Service: s}, previewTarget{lang: lang.Peek()})
						}).Label("试听 " + name)
						return
					}
					caption := func() string {
						if playing.Get().waiting {
							return "取消"
						}
						return "停止"
					}
					tip := func() string {
						if playing.Get().waiting {
							return "取消合成"
						}
						return ""
					}
					p.button(caption, false, func() { v.stopPreview(request) }).
						Label(func() string { return cmp.Or(tip(), "停止") + " " + name }).Tooltip(tip)
				})
			}, func() { v.editSpeech(s) })
		}
		renderSettingsSection(p, "本机合成", "文本仅在本机处理", func() {
			platform := "Windows"
			if goos == "darwin" {
				platform = "macOS"
			}
			option(cfg.SystemService(), "系统语音", "使用 "+platform+" 已安装的语音", "")
		})
		ui.Column().Style(style.Width(style.Fill), style.Gap(settingsSectionGap)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
				ui.Column().Style(style.Grow(1)).Children(func() {
					renderSettingsHeading(p, "在线合成", "朗读的文本会发送给所选服务，可能产生费用", settingsSectionTitleSize)
				})

				p.button("＋ 添加服务", false, func() { v.editSpeech(config.SpeechService{}) }).Label("添加在线语音服务")
			})
			renderSettingsCard(func() {
				if len(cfg.Services) == 0 {
					settingsDescription("支持微软 Azure、火山引擎、有道智云、硅基流动、OpenAI 兼容服务和插件", p.muted).Style(style.Padding(12, 16))
				}

				for i, s := range cfg.Services {
					if i > 0 {
						ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.border))
					}
					issue := issues[s.ID].Issue
					if issues == nil && v.actions.SpeechIssues != nil && !s.CredentialFields().Complete(nil) {
						issue = "正在检查凭证…"
					}
					if err := s.Validate(); err != nil {
						issue = usermessage.Format("配置不完整", err)
					}
					if !s.Supported() {
						detail := "当前版本不支持此语音服务"
						if s.Provider == plugin.Provider {
							detail = "插件未安装或已更改，请在插件页重新导入"
						}
						renderEngineOption(p, selected, s.ID, s.DisplayName(), detail, false, nil, nil, nil)
						continue
					}
					detail := s.Destination()
					if s.Model != "" {
						detail = s.Model + " · " + detail
					}
					option(s, s.DisplayName(), detail, issue)
				}
			})
		})
	})
	renderSettingsSection(p, "朗读偏好", "", func() {
		renderSettingRow(p, "朗读速度", "", true, func() {
			rate := setting(v, func() float64 { return v.settings.Speech.Rate })

			ui.StepSlider(rate, 0.5, 2, 0.1).Key("speed").Style(style.Width(180)).Label("调整朗读速度").OnChange(func() {
				v.changeSetting(func(next *config.Settings) { next.Speech.Rate = math.Round(rate.Peek()*10) / 10 })
			})

			ui.Text(func() string { return fmt.Sprintf("%.1f×", rate.Get()) }).Style(style.Width(38), style.FontSize(13), style.TextColor(p.fg))
		})
		renderSwitchRow(p, "在线合成失败时使用系统语音", "", "在线合成失败时使用系统语音", setting(v, func() bool { return v.settings.Speech.Fallback }), false, false, func(on bool) { v.changeSetting(func(next *config.Settings) { next.Speech.Fallback = on }) })
	})
}

func (v *View) renderSpeechDialog(p settingsPalette) {
	type formState struct {
		editor                                                         *speechEditor
		saving, deleting, voiceTab, manual, loading, fetching, canLoad bool
		voices                                                         *voiceCatalog
		cleared                                                        map[string]bool
		langs                                                          map[string]string
		voice                                                          string
		status                                                         EngineCredentialStatus
	}
	state := snapshot(v, func() formState {
		e := v.speechEditor
		if e == nil {
			return formState{}
		}
		svc := e.edit.Service
		st := formState{editor: e, saving: e.saving, deleting: e.deleting, voiceTab: e.voiceTab, manual: e.manual, canLoad: e.canLoad, loading: e.loading, fetching: e.cancel != nil, cleared: maps.Clone(e.edit.Cleared), status: v.speechIssues[svc.ID]}
		if e.voiceTab {
			st.voices = e.voices
			st.langs = maps.Clone(svc.Languages)
			st.voice = svc.Voice
			if e.manual || len(e.voices.list) == 0 {
				st.voice = ""
				for lang := range st.langs {
					st.langs[lang] = ""
				}
			}
		}
		return st
	})
	ui.Dynamic(func() {
		state.Get()

		v.mu.Lock()
		editor := v.speechEditor
		if editor == nil {
			v.mu.Unlock()
			return
		}
		draft := *editor
		// Focus the new row once, so dismissing its popup keeps it closed.
		editor.openLanguage = ""
		draft.edit = editor.edit.clone()
		draft.edit.Service.Languages = maps.Clone(editor.edit.Service.Languages)
		s := draft.edit.Service
		old, exists := v.settings.Speech.Find(s.ID)
		status, active := v.speechIssues[s.ID], v.settings.Speech.Engine == s.ID
		v.mu.Unlock()
		local := s.ID == config.SystemSpeech
		update := func(change func(*speechEditor)) {
			defer v.postReadback()
			v.mu.Lock()
			defer v.mu.Unlock()
			if v.speechEditor != editor || editor.saving {
				return
			}
			v.stopPreviewLocked()
			editor.clearMessage()
			editor.stopLoading()
			before := editor.edit.clone()
			change(editor)
			next := editor.edit.Service
			credentialsChanged := !maps.Equal(before.Credentials, editor.edit.Credentials) ||
				!maps.Equal(before.Cleared, editor.edit.Cleared)
			if before.Service.Model != next.Model || !before.Service.SameEndpoint(next) || credentialsChanged {
				editor.voices = newVoiceCatalog(next.Voices())
			}
		}
		closeDialog := func() { update(func(*speechEditor) { v.closeSpeechLocked() }) }
		if draft.deleting {
			shared.ConfirmDialog(ui.NewSignal(true), shared.ConfirmDialogOptions{
				Title: "删除「" + old.DisplayName() + "」？", Message: "将删除此服务及其凭证，若正在使用该服务，将切回系统语音",
				CancelLabel: "取消", ConfirmLabel: "确认删除",
				Colors:   shared.ConfirmDialogColors{Panel: p.panel, Border: p.border, Text: p.fg, Muted: p.muted},
				OnCancel: func() { update(func(e *speechEditor) { e.deleting = false }) }, OnConfirm: func() { v.writeSpeech(editor, true) },
			})

			return
		}
		title := "添加 " + s.ProviderName()
		if s.ID == "" {
			title = "添加在线语音服务"
		}
		if local {
			title = "系统语音"
		} else if exists {
			title = "编辑 " + old.DisplayName()
		}
		busy := draft.saving

		renderServiceDialog(title, s.ID == "", closeDialog, func(cols int, maxH func() float32) {
			if s.ID == "" {
				v.renderSpeechCatalog(p, cols, maxH, closeDialog)
				return
			}
			var back func()
			if !exists && !local {
				back = func() { v.editSpeech(config.SpeechService{}) }
			}
			renderServiceFormHeader(p, title, busy, back, closeDialog)
			hasVoices := s.Provider != plugin.Provider || s.Plugin.Data().Source != plugin.SourceBob
			inset := float32(178)
			tabbed := !local && hasVoices
			if tabbed {
				current := 0
				if draft.voiceTab {
					current = 1
				}
				tabs := []segmentOption{{label: "服务配置", disabled: busy}, {label: "音色设置", disabled: busy}}

				renderSegments(p, "语音设置", ui.NewSignal(current), true, tabs, func(tab int) {
					update(func(e *speechEditor) { e.voiceTab = tab == 1 })
				})
				inset += settingsFieldHeight + 12
			}
			bodyH := func() float32 { return max(maxH()-inset, 100) }
			voiceTab := hasVoices && draft.voiceTab
			key := "speech-fields:" + s.ID
			if voiceTab {
				key = "voice-settings:" + s.ID
			}
			body := ui.ScrollView().Key(key).Style(style.Width(style.Fill), style.MaxHeight(bodyH))
			if tabbed {
				// Reserve room for the four standard fields on both tabs. Longer
				// plugin forms and language lists scroll without moving the controls.

				body.Style(style.Height(func() float32 { return min(bodyH(), 256) }))
			}
			body.Children(func() {
				if voiceTab {
					v.renderSpeechVoices(p, editor, draft, update)
					return
				}
				ui.Column().Style(style.Width(style.Fill), style.Gap(10), style.Padding(2, 12, 2, 2)).Children(func() {
					v.renderSpeechFields(p, old, editor, draft, status, update)
				})
			})

			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.divider))
			msg, ink := "凭证保存在系统密钥环中", p.muted
			if local {
				msg = "点播放按钮试听，点音色名称选用"
			} else if voiceTab {
				msg = "试听仅发送内置例句，可能产生费用"
			} else if hasVoices && s.Provider == config.SpeechOpenAI && s.Voice == "" {
				msg = "请在「音色设置」中填写默认音色 ID"
			}
			clearing := setting(v, func() bool {
				effective := editor.edit.Service
				effective.BaseURL = normalizedBaseURL(effective.BaseURL)
				return active && len(editor.edit.Cleared) > 0 && effective.CredentialFields().ClearsRequired(editor.edit.Cleared)
			})
			message := setting(v, func() string { return editor.message })
			ui.Dynamic(func() {
				text := message.Get()
				msg, ink := msg, ink
				if clearing.Get() {
					msg, ink = "保存后将清除必填凭证，并切回系统语音", p.warning
				}
				if text != "" {
					msg, ink = text, p.error
				}
				settingsDescription(msg, ink).Style(style.SingleLine(true), style.Ellipsis("…")).TooltipTruncated()
			})
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				if exists {
					p.button("删除服务", busy, func() { update(func(e *speechEditor) { e.deleting = true }) })
				}
				ui.Spacer()

				p.button("取消", busy, closeDialog)
				p.saveButton("保存配置", busy, false, func() { v.writeSpeech(editor, false) })
			})
		})
	})
}

func (e *speechEditor) clearMessage() {
	e.message, e.failed = "", previewTarget{}
}

func (e *speechEditor) stopLoading() {
	if e.cancel != nil {
		e.cancel()
		e.load, e.cancel = nil, nil
	}
}

func (v *View) loadSpeechVoices(editor *speechEditor) {
	defer v.postReadback()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.speechEditor != editor || editor.saving {
		return
	}
	if editor.cancel != nil {
		editor.stopLoading()
		return
	}
	v.stopPreviewLocked()
	editor.clearMessage()
	ctx, cancel := context.WithCancel(context.Background())
	editor.load, editor.cancel = ctx, cancel
	edit := normalizedSpeechEdit(editor.edit)
	go func() {
		defer cancel()
		list, err := v.actions.SpeechVoices(ctx, edit)
		catalog := newVoiceCatalog(list)
		v.mu.Lock()
		if v.speechEditor != editor || editor.load != ctx {
			v.mu.Unlock()
			return
		}
		editor.stopLoading()
		if err != nil {
			editor.message = usermessage.Format("获取失败", err)
		} else if len(catalog.list) == 0 {
			editor.message = "未找到可用音色"
		} else {
			editor.voices = catalog
			editor.manual = false
		}
		v.mu.Unlock()
		v.notify()
	}()
}

func (v *View) renderSpeechCatalog(p settingsPalette, cols int, maxH func() float32, closeDialog func()) {
	renderCatalogHeader(p, "添加在线语音服务", "语音凭证与其他服务分开保存，添加后可在列表中选择使用", closeDialog)
	tile := func(provider, hint string) {
		name := (config.SpeechService{Provider: provider}).ProviderName()

		renderCatalogTile(p, name, "添加 "+name, hint, func() { v.editSpeech(config.NewProviderSpeech(provider)) })
	}
	renderServiceCatalog(p, cols, maxH, closeDialog, func() {
		for _, pack := range plugin.Installed("tts") {
			renderCatalogTile(p, pack.Name, "添加 "+pack.Name, "插件 · "+pack.Version, func() { v.editSpeech(config.NewPluginSpeech(pack)) })
		}
		tile(config.SpeechOpenAI, "自定义地址、模型和音色")
	}, func(cols int) {
		ui.Box().Style(style.Width(style.Fill), style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(8)).Children(func() {
			tile(config.SpeechAzure, "API Key、资源区域")
			tile(config.SpeechVolcengine, "API Key、资源 ID")
			tile(config.SpeechYoudao, "应用 ID、应用密钥")
			tile(config.SpeechSiliconFlow, "API Key · CosyVoice")
		})
	})
}

func (v *View) renderSpeechFields(p settingsPalette, old config.SpeechService, editor *speechEditor, draft speechEditor, status EngineCredentialStatus, update func(func(*speechEditor))) {
	s := draft.edit.Service
	field := func(f serviceEditorField, set func(*SpeechEdit, string)) {
		renderServiceField(p, f, draft.saving, func(x string) { update(func(e *speechEditor) { set(&e.edit, x) }) })
	}
	field(serviceEditorField{label: "服务名称", optional: true, placeholder: s.ProviderName(), value: s.Name}, func(e *SpeechEdit, x string) { e.Service.Name = x })
	switch s.Provider {
	case config.SpeechOpenAI:
		field(serviceEditorField{label: "Base URL", value: s.BaseURL, placeholder: "https://example.com/v1", inlineHint: "自动追加 /audio/speech"}, func(e *SpeechEdit, x string) { e.Service.BaseURL = x })
	case config.SpeechAzure:
		field(serviceEditorField{label: "资源区域", value: s.Region, placeholder: "例如 eastasia", inlineHint: "与 Azure 语音资源所在区域一致"}, func(e *SpeechEdit, x string) { e.Service.Region = x })
	case plugin.Provider:
		if pack := s.Plugin.Package("tts"); pack != nil {
			v.renderPluginFields(p, pack, setting(v, func() plugin.Values { return editor.edit.Service.Plugin.Data().Values }), draft.saving, func(values plugin.Values) {
				update(func(e *speechEditor) { e.edit.Service.Plugin = s.Plugin.WithValues(values) })
			})
		}
	}
	type endpoint struct{ reuse, local, changed bool }
	address := setting(v, func() endpoint {
		s := editor.edit.Service
		s.BaseURL = normalizedBaseURL(s.BaseURL)
		return endpoint{old.ID != "" && old.CanReuseCredentials(s), s.Local(), normalizedBaseURL(old.BaseURL) != s.BaseURL || old.Region != strings.ToLower(strings.TrimSpace(s.Region))}
	})
	ui.Dynamic(func() {
		addr := address.Get()
		v.mu.Lock()
		edit := editor.edit.clone()
		v.mu.Unlock()
		s := edit.Service
		s.BaseURL = normalizedBaseURL(s.BaseURL)
		status := status
		if !addr.reuse {
			status = EngineCredentialStatus{}
		}
		for _, spec := range s.CredentialFields() {
			f := edit.credentialField(spec, status, addr.local, addr.changed, func() {
				update(func(e *speechEditor) { e.edit.toggleRemoval(spec.Name) })
			})
			field(f, func(e *SpeechEdit, x string) {
				e.setCredential(spec.Name, x)
			})
		}
		if old.ID != "" && !addr.reuse {
			settingsDescription("服务已更换，请重新填写凭证，保存后需重新选用", p.warning)
		}
	})
	switch s.Provider {
	case config.SpeechOpenAI, config.SpeechSiliconFlow:
		field(serviceEditorField{label: "语音模型", value: s.Model, placeholder: "填写服务支持的模型 ID"}, func(e *SpeechEdit, x string) { e.Service.Model = x })
	case config.SpeechVolcengine:
		field(serviceEditorField{label: "资源 ID", value: s.Model, placeholder: "seed-tts-2.0", inlineHint: "需与所选音色匹配"}, func(e *SpeechEdit, x string) { e.Service.Model = x })
	}
}
