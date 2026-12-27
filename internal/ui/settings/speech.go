package settings

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/languages"
	"sotto/internal/plugin"
	"sotto/internal/service/synthesis"
	"sotto/internal/ui/shared"
	"sotto/internal/usermessage"
)

type SpeechEdit struct {
	Service     config.SpeechService
	Credentials map[string]string
}

func (e SpeechEdit) normalized() SpeechEdit {
	e.Credentials = maps.Clone(e.Credentials)
	s := &e.Service
	s.Region = strings.ToLower(strings.TrimSpace(s.Region))
	s.Name = strings.TrimSpace(s.Name)
	s.Model = strings.TrimSpace(s.Model)
	s.BaseURL = strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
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
	voices                    []synthesis.Voice
	lang, message             string
	saving, deleting, loading bool
	manual, canLoad           bool
	load                      context.Context
	cancel                    context.CancelFunc
}

type speechPreview struct {
	id   string
	stop func()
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
			v.invalidate()
		})
	}
}

func (v *View) editSpeech(s config.SpeechService) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.closeSpeechLocked()
	s.Languages = maps.Clone(s.Languages)
	editor := &speechEditor{edit: SpeechEdit{Service: s, Credentials: map[string]string{}}, lang: "zh-HANS"}
	v.speechEditor = editor
	editor.canLoad = s.Kind() == config.SpeechAzure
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
			v.invalidate()
		}()
	}
	if read := v.actions.Voices; s.ID == config.SystemSpeech && read != nil {
		editor.loading = true
		go func() {
			voices, err := read()
			v.mu.Lock()
			if v.speechEditor != editor {
				v.mu.Unlock()
				return
			}
			editor.voices, editor.loading = voices, false
			if err != nil || len(voices) == 0 {
				editor.message = "未找到可选音色，将自动匹配系统语音"
			}
			v.mu.Unlock()
			v.invalidate()
		}()
	}
}

var speechSamples = map[string]string{
	"zh-HANS": "你好，这是 Sotto 的语音试听。", "en": "Hello, this is a voice preview from Sotto.",
	"ja": "こんにちは、音声を確認しましょう。", "ko": "안녕하세요. 음성 미리 듣기입니다.",
	"fr": "Bonjour, voici un exemple de voix.", "de": "Hallo, dies ist eine Hörprobe.",
	"ru": "Здравствуйте, это пример звучания голоса.", "es": "Hola, esta es una prueba de voz.",
	"pt": "Olá, este é um exemplo de voz.", "it": "Ciao, questa è una prova vocale.",
}

func (v *View) togglePreview(editor *speechEditor, edit SpeechEdit, lang string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.disposed || v.speechEditor != editor || v.actions.PreviewSpeech == nil {
		return
	}
	active := v.preview != nil && v.preview.id == edit.Service.ID
	v.stopPreviewLocked()
	if active {
		return
	}
	if editor != nil {
		editor.stopLoading()
		editor.message = ""
	}
	preview := &speechPreview{id: edit.Service.ID}
	v.preview = preview
	// Cancellation and replacement may synchronously complete a previous request.
	preview.stop = v.actions.PreviewSpeech(edit.normalized(), speechSamples[lang], lang, v.settings.Speech.Rate, func(err error) {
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
					editor.message = msg
				} else {
					v.pendingToast = msg
				}
			}
			v.mu.Unlock()
			v.invalidate()
		}()
	})
	if preview.stop == nil {
		v.preview = nil
	}
}

func (v *View) writeSpeech(editor *speechEditor, remove bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.speechEditor != editor || editor.saving || v.actions.SaveSpeech == nil {
		return
	}
	v.stopPreviewLocked()
	editor.stopLoading()
	editor.saving = true
	editor.deleting = false
	edit := editor.edit.normalized()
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

func (v *View) renderSpeech(c *ui.Context, p settingsPalette, goos string) {
	v.mu.Lock()
	cfg, issues, preview := v.settings.Speech, v.speechIssues, v.preview
	v.mu.Unlock()
	renderSettingsHeading(c, p, "语音合成", "划词、翻译气泡和历史记录共用同一朗读服务", settingsPageTitleSize)
	option := func(s config.SpeechService, name, detail, issue string) {
		active := preview != nil && preview.id == s.ID
		renderEngineOption(c, p, cfg.Engine, s.ID, name, cmp.Or(issue, detail), issue == "", func() {
			v.changeSetting(func(next *config.Settings) { next.Speech.Engine = s.ID })
		}, func() {
			label := "试听"
			if active {
				label = "停止"
			}
			p.button(c.Key("preview-"+s.ID), label, issue != "" && !active, func() { v.togglePreview(nil, SpeechEdit{Service: s}, "zh-HANS") }).Label(label + " " + name)
		}, func() { v.editSpeech(s) })
	}
	renderSettingsSection(c, p, "本机合成", "文本仅在本机处理", func() {
		platform := "Windows"
		if goos == "darwin" {
			platform = "macOS"
		}
		option(config.SpeechService{ID: config.SystemSpeech, VoiceSettings: cfg.System}, "系统语音", "使用 "+platform+" 已安装的语音", "")
	})
	ui.Column(c).FillWidth().Gap(settingsSectionGap).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Column(c).Grow(1).Children(func() {
				renderSettingsHeading(c, p, "在线合成", "朗读的文本会发送给所选服务，可能产生费用", settingsSectionTitleSize)
			})
			p.button(c.Key("add-speech"), "＋ 添加服务", false, func() { v.editSpeech(config.SpeechService{}) }).Label("添加在线语音服务")
		})
		renderSettingsCard(c, p, func() {
			if len(cfg.Services) == 0 {
				settingsDescription(c, "支持微软 Azure、火山引擎、有道智云、硅基流动、OpenAI 兼容服务和插件", p.muted).Padding(12, 16)
			}
			for i, s := range cfg.Services {
				if i > 0 {
					ui.Box(c).FillWidth().Height(1).Background(p.border)
				}
				issue := issues[s.ID]
				if issues == nil && v.actions.SpeechIssues != nil && !s.CredentialFields().Complete(nil) {
					issue = "正在检查凭证…"
				}
				if err := s.Validate(); err != nil {
					issue = usermessage.Format("配置不完整", err)
				}
				if s.Provider == plugin.Provider && s.Plugin.Package("tts") == nil {
					renderEngineOption(c, p, cfg.Engine, s.ID, s.DisplayName(), "插件未安装或已更改，请在插件页重新导入", false, nil, nil, nil)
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
	renderSettingsSection(c, p, "朗读偏好", "", func() {
		renderSettingRow(c, p, "朗读速度", "", true, func() {
			rate := cfg.Rate
			if ui.StepSlider(c.Key("speed"), &rate, 0.5, 2, 0.1).Width(180).Label("朗读速度").Changed() {
				v.changeSetting(func(next *config.Settings) { next.Speech.Rate = math.Round(rate*10) / 10 })
			}
			ui.Text(c, fmt.Sprintf("%.1f×", rate)).Width(38).FontSize(13).TextColor(p.fg)
		})
		renderSwitchRow(c, p, "在线合成失败时使用系统语音", "", "在线合成失败时使用系统语音", cfg.Fallback, false, false, func(on bool) { v.changeSetting(func(next *config.Settings) { next.Speech.Fallback = on }) })
	})
}

func (v *View) renderSpeechDialog(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	editor := v.speechEditor
	if editor == nil {
		v.mu.Unlock()
		return
	}
	draft := *editor
	draft.edit.Credentials = maps.Clone(editor.edit.Credentials)
	draft.edit.Service.Languages = maps.Clone(editor.edit.Service.Languages)
	s := draft.edit.Service
	old, exists := v.settings.Speech.Find(s.ID)
	playing := v.preview != nil
	v.mu.Unlock()
	local := s.ID == config.SystemSpeech
	update := func(change func(*speechEditor)) {
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.speechEditor != editor || editor.saving {
			return
		}
		v.stopPreviewLocked()
		editor.message = ""
		editor.stopLoading()
		change(editor)
		if !s.SameEndpoint(editor.edit.Service) || !maps.Equal(draft.edit.Credentials, editor.edit.Credentials) {
			editor.voices = nil
		}
	}
	closeDialog := func() { update(func(*speechEditor) { v.closeSpeechLocked() }) }
	if draft.deleting {
		open := true
		shared.ConfirmDialog(c.Key("speech-delete"), &open, shared.ConfirmDialogOptions{
			Title: "删除「" + old.DisplayName() + "」？", Message: "将删除此服务及其凭证，若正在使用该服务，将切回系统语音",
			CancelLabel: "取消", ConfirmLabel: "确认删除",
			Colors:   shared.ConfirmDialogColors{Dark: p.dark, Panel: p.panel, Border: p.border, Text: p.fg, Muted: p.muted},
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
	renderServiceDialog(c.Key("speech-dialog"), p, title, s.ID == "", closeDialog, func(panelW, maxH float32) {
		if s.ID == "" {
			v.renderSpeechCatalog(c, p, panelW, maxH, closeDialog)
			return
		}
		var back func()
		if !exists && !local {
			back = func() { v.editSpeech(config.SpeechService{}) }
		}
		renderServiceFormHeader(c, p, title, busy, back, closeDialog)
		ui.Scroll(c.Key("speech-fields:" + s.ID)).FillWidth().MaxHeight(max(float32(100), maxH-178)).Children(func() {
			ui.Column(c).FillWidth().Gap(10).Padding(2, 12, 2, 2).Children(func() {
				if !local {
					v.renderSpeechFields(c, p, old, draft, update)
				}
				if s.Provider == plugin.Provider && s.Plugin.Data().Source == plugin.SourceBob {
					return
				}
				voices := draft.voices
				if len(voices) == 0 {
					voices = s.Voices()
				}
				auto := local || s.Kind() == config.SpeechAzure || s.Kind() == config.SpeechYoudao || s.Provider == plugin.Provider
				voiceInput := func(c *ui.Context, label, id, empty, lang string, set func(string)) {
					if local || len(voices) > 0 && !draft.manual {
						voiceLabel := func(v synthesis.Voice) string { return v.Name }
						var options []synthesis.Voice
						if auto || lang != "" {
							options = append(options, synthesis.Voice{Name: empty})
						}
						for _, voice := range voices {
							if lang == "" || voice.Lang == "" || config.SpeechLanguage(voice.Lang) == lang || voice.ID == id {
								options = append(options, voice)
							}
						}
						current := synthesis.Voice{ID: id, Name: id}
						if local {
							current.Name = "音色不可用，将自动匹配"
						}
						for _, voice := range options {
							if voice.ID == id {
								current = voice
								break
							}
						}
						if draft.loading {
							current.Name = "正在读取系统音色…"
						}
						renderSelect(c, p, current, options, voiceLabel, selectOptions{label: label, popup: "选择音色", disabled: busy || draft.loading, maxHeight: 270}, func(v synthesis.Voice) { set(v.ID) }).Grow(1).MinWidth(0)
					} else {
						if settingsTextInput(c, &id).Label("编辑" + label).Placeholder("填写音色 ID").PlaceholderColor(p.placeholder).Grow(1).MinWidth(0).Disabled(busy).Changed() {
							set(id)
						}
					}
				}
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						renderServiceFieldLabel(c, p, "默认音色", !local && auto)
						ui.Spacer(c)
						if !local && len(voices) > 0 {
							label := "手动填写"
							if draft.manual {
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
					ui.Row(c).FillWidth().Children(func() {
						voiceInput(c.Key("default"), "默认音色", s.Voice, "自动匹配语言", "", func(id string) { update(func(e *speechEditor) { e.edit.Service.Voice = id }) })
					})
				})
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					renderServiceFieldLabel(c, p, "按语言指定音色", true)
					ui.Spacer(c)
					var available []string
					for _, lang := range languages.List {
						if _, ok := s.Languages[lang]; !ok {
							available = append(available, lang)
						}
					}
					if len(available) > 0 {
						renderSelect(c.Key("add-language"), p, "", available, func(lang string) string { return cmp.Or(languages.Names[lang], "＋ 添加语言") }, selectOptions{label: "添加语言", popup: "选择语言", width: 126, disabled: busy}, func(lang string) {
							update(func(e *speechEditor) {
								if e.edit.Service.Languages == nil {
									e.edit.Service.Languages = make(map[string]string)
								}
								e.edit.Service.Languages[lang] = ""
								e.lang = lang
							})
						})
					}
				})
				for _, lang := range languages.List {
					id, ok := s.Languages[lang]
					if !ok {
						continue
					}
					name := languages.Names[lang]
					row := c.Key("voice-" + lang)
					ui.Row(row).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(row, name).FontSize(13).TextColor(p.fg).Width(90)
						voiceInput(row.Key("voice"), name+"音色", id, "使用默认音色", lang, func(value string) { update(func(e *speechEditor) { e.edit.Service.Languages[lang] = value }) })
						p.button(row.Key("remove"), "移除", busy, func() { update(func(e *speechEditor) { delete(e.edit.Service.Languages, lang) }) }).Label("移除" + name + "音色")
					})
				}
			})
		})
		ui.Box(c).FillWidth().Height(1).Background(p.divider)
		msg, ink := "试听仅发送内置示例，可能产生费用，凭证保存在系统密钥环中", p.muted
		if local {
			msg = "未单独设置的语言将使用默认音色"
		}
		if draft.message != "" {
			msg, ink = draft.message, p.error
		}
		tooltipIfTruncated(settingsDescription(c, msg, ink).SingleLine().Ellipsis("…"), msg)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			if exists {
				p.button(c.Key("delete"), "删除服务", busy, func() { update(func(e *speechEditor) { e.deleting = true }) })
			}
			renderSelect(c.Key("sample"), p, draft.lang, languages.List, func(lang string) string { return languages.Names[lang] }, selectOptions{label: "试听语言", popup: "选择试听语言", width: 118, disabled: busy}, func(lang string) { update(func(e *speechEditor) { e.lang = lang }) })
			caption := "试听"
			if playing {
				caption = "停止"
			}
			p.button(c.Key("preview"), caption, busy, func() { v.togglePreview(editor, draft.edit, draft.lang) })
			ui.Spacer(c)
			p.button(c.Key("cancel"), "取消", busy, closeDialog)
			p.saveButton(c, "保存配置", busy, false, func() { v.writeSpeech(editor, false) })
		})
	})
}

func (e *speechEditor) stopLoading() {
	if e.cancel != nil {
		e.cancel()
		e.load, e.cancel = nil, nil
	}
}

func (v *View) loadSpeechVoices(editor *speechEditor) {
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
	editor.message = ""
	ctx, cancel := context.WithCancel(context.Background())
	editor.load, editor.cancel = ctx, cancel
	edit := editor.edit.normalized()
	go func() {
		defer cancel()
		list, err := v.actions.SpeechVoices(ctx, edit)
		v.mu.Lock()
		if v.speechEditor != editor || editor.load != ctx {
			v.mu.Unlock()
			return
		}
		editor.stopLoading()
		if err != nil {
			editor.message = usermessage.Format("获取失败", err)
		} else if len(list) == 0 {
			editor.message = "未找到可用音色"
		} else {
			editor.voices = list
			editor.manual = false
		}
		v.mu.Unlock()
		v.invalidate()
	}()
}

func (v *View) renderSpeechCatalog(c *ui.Context, p settingsPalette, panelW, maxH float32, closeDialog func()) {
	renderCatalogHeader(c, p, "添加在线语音服务", "语音凭证与其他服务分开保存，添加后可在列表中选择使用", closeDialog)
	tile := func(provider, hint string) {
		name := (config.SpeechService{Provider: provider}).ProviderName()
		renderCatalogTile(c.Key(provider), p, name, "添加 "+name, hint, func() { v.editSpeech(config.NewProviderSpeech(provider)) })
	}
	renderServiceCatalog(c, p, panelW, maxH, closeDialog, func() {
		for _, pack := range plugin.Installed("tts") {
			renderCatalogTile(c.Key(pack.Prefix()), p, pack.Name, "添加 "+pack.Name, "插件 · "+pack.Version, func() { v.editSpeech(config.NewPluginSpeech(pack)) })
		}
		tile(config.SpeechOpenAI, "自定义地址、模型和音色")
	}, func(cols int) {
		ui.Grid(c).FillWidth().Columns(cols).Gap(8).Children(func() {
			tile(config.SpeechAzure, "API Key、资源区域")
			tile(config.SpeechVolcengine, "API Key、资源 ID")
			tile(config.SpeechYoudao, "应用 ID、应用密钥")
			tile(config.SpeechSiliconFlow, "API Key · CosyVoice")
		})
	})
}

func (v *View) renderSpeechFields(c *ui.Context, p settingsPalette, old config.SpeechService, draft speechEditor, update func(func(*speechEditor))) {
	s := draft.edit.Service
	field := func(f serviceEditorField, set func(*SpeechEdit, string)) {
		v.renderServiceField(c.Key(f.label), p, s.ID, f, draft.saving, func(x string) { update(func(e *speechEditor) { set(&e.edit, x) }) })
	}
	field(serviceEditorField{label: "服务名称", optional: true, placeholder: s.ProviderName(), value: s.Name}, func(e *SpeechEdit, x string) { e.Service.Name = x })
	switch s.Kind() {
	case config.SpeechOpenAI:
		field(serviceEditorField{label: "Base URL", value: s.BaseURL, placeholder: "https://example.com/v1", inlineHint: "自动追加 /audio/speech"}, func(e *SpeechEdit, x string) { e.Service.BaseURL = x })
	case config.SpeechAzure:
		field(serviceEditorField{label: "资源区域", value: s.Region, placeholder: "例如 eastasia", inlineHint: "与 Azure 语音资源所在区域一致"}, func(e *SpeechEdit, x string) { e.Service.Region = x })
	case plugin.Provider:
		if pack := s.Plugin.Package("tts"); pack != nil {
			v.renderPluginFields(c.Key("plugin"), p, pack, s.Plugin.Data().Values, draft.saving, func(values plugin.Values) {
				update(func(e *speechEditor) { e.edit.Service.Plugin = s.Plugin.WithValues(values) })
			})
		}
	}
	normalized := draft.edit.normalized().Service
	reuse := old.ID != "" && old.SameEndpoint(normalized)
	for _, f := range normalized.CredentialFields() {
		hint := cmp.Or(f.Placeholder, "请输入 "+f.Label)
		if reuse {
			hint = "已保存凭证时可留空沿用"
		} else if normalized.Local() {
			hint = "仅在本机服务需要认证时填写"
		}
		field(serviceEditorField{label: f.Label, credential: f.Name, help: f.Help, optional: f.Optional, value: draft.edit.Credentials[f.Name], placeholder: hint}, func(e *SpeechEdit, x string) { e.Credentials[f.Name] = x })
	}
	if old.ID != "" && !reuse {
		settingsDescription(c, "服务地址或插件配置已更改，请重新填写凭证，保存后需重新选用", p.warning)
	}
	switch s.Kind() {
	case config.SpeechOpenAI, config.SpeechSiliconFlow:
		field(serviceEditorField{label: "语音模型", value: s.Model, placeholder: "填写服务支持的模型 ID"}, func(e *SpeechEdit, x string) { e.Service.Model = x })
	case config.SpeechVolcengine:
		field(serviceEditorField{label: "资源 ID", value: s.Model, placeholder: "seed-tts-2.0", inlineHint: "需与所选音色匹配"}, func(e *SpeechEdit, x string) { e.Service.Model = x })
	}
}
