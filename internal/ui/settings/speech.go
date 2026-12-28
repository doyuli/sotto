package settings

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"strings"
	"sync/atomic"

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
	Cleared     map[string]bool
}

func (e SpeechEdit) normalized() SpeechEdit {
	e.Credentials, e.Cleared = credentialSnapshot(e.Credentials, e.Cleared)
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
			v.invalidate()
		})
	}
}

func (v *View) editSpeech(s config.SpeechService) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.closeSpeechLocked()
	s.Languages = maps.Clone(s.Languages)
	_, exists := v.settings.Speech.Find(s.ID)
	editor := &speechEditor{
		edit:     SpeechEdit{Service: s, Credentials: map[string]string{}, Cleared: map[string]bool{}},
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
			v.invalidate()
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
			v.invalidate()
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

func (v *View) togglePreview(editor *speechEditor, edit SpeechEdit, target previewTarget) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.disposed || v.speechEditor != editor || editor != nil && editor.saving || v.actions.PreviewSpeech == nil {
		return
	}
	active := v.preview.matching(target)
	v.stopPreviewLocked()
	if active != nil && active.id == edit.Service.ID {
		return
	}
	lang := target.lang
	preview := &speechPreview{id: edit.Service.ID, target: target}
	v.preview = preview
	waiting := func(on bool) {
		preview.waiting.Store(on)
		v.invalidate()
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
	preview.stop = v.actions.PreviewSpeech(edit.normalized(), speechSamples[lang], lang, v.settings.Speech.Rate, waiting, func(err error) {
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
	editor.clearMessage()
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
	lang := cmp.Or(v.speechLanguage, "zh-HANS")
	editing := v.speechEditor != nil
	v.mu.Unlock()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			renderSettingsHeading(c, p, "语音合成", "划词、翻译气泡和历史记录共用同一朗读服务", settingsPageTitleSize)
		})
		ui.Text(c, "试听语言").FontSize(13).TextColor(p.muted)
		renderSelect(c.Key("sample-language"), p, lang, languages.List, func(code string) string { return languages.Names[code] },
			selectOptions{label: "选择试听语言", popup: "试听语言列表", width: 124}, func(code string) {
				v.mu.Lock()
				defer v.mu.Unlock()
				v.stopPreviewLocked()
				v.speechLanguage = code
			})
	})
	option := func(s config.SpeechService, name, detail, issue string) {
		active := !editing && preview != nil && preview.id == s.ID
		renderEngineOption(c, p, cfg.Engine, s.ID, name, cmp.Or(issue, detail), issue == "", func() {
			v.changeSetting(func(next *config.Settings) { next.Speech.Engine = s.ID })
		}, func() {
			caption, label := "试听", "试听"
			if active && preview.waiting.Load() {
				caption, label = "取消", "取消合成"
			} else if active {
				caption, label = "停止", "停止"
			}
			button := p.button(c.Key("preview-"+s.ID), caption, issue != "" && !active, func() {
				v.togglePreview(nil, SpeechEdit{Service: s}, previewTarget{lang: lang})
			}).Label(label + " " + name)
			if caption != label {
				button.Tooltip(label)
			}
		}, func() { v.editSpeech(s) })
	}
	renderSettingsSection(c, p, "本机合成", "文本仅在本机处理", func() {
		platform := "Windows"
		if goos == "darwin" {
			platform = "macOS"
		}
		option(cfg.SystemService(), "系统语音", "使用 "+platform+" 已安装的语音", "")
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
					renderEngineOption(c, p, cfg.Engine, s.ID, s.DisplayName(), detail, false, nil, nil, nil)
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
			if ui.StepSlider(c.Key("speed"), &rate, 0.5, 2, 0.1).Width(180).Label("调整朗读速度").Changed() {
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
	// Focus the new row once, so dismissing its popup keeps it closed.
	editor.openLanguage = ""
	draft.edit.Credentials = maps.Clone(editor.edit.Credentials)
	draft.edit.Cleared = maps.Clone(editor.edit.Cleared)
	draft.edit.Service.Languages = maps.Clone(editor.edit.Service.Languages)
	s := draft.edit.Service
	old, exists := v.settings.Speech.Find(s.ID)
	status, active := v.speechIssues[s.ID], v.settings.Speech.Engine == s.ID
	preview := v.preview
	v.mu.Unlock()
	local := s.ID == config.SystemSpeech
	update := func(change func(*speechEditor)) {
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.speechEditor != editor || editor.saving {
			return
		}
		v.stopPreviewLocked()
		editor.clearMessage()
		editor.stopLoading()
		change(editor)
		next := editor.edit.Service
		if s.Model != next.Model || !s.SameEndpoint(next) || !maps.Equal(draft.edit.Credentials, editor.edit.Credentials) || !maps.Equal(draft.edit.Cleared, editor.edit.Cleared) {
			editor.voices = newVoiceCatalog(next.Voices())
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
		hasVoices := s.Provider != plugin.Provider || s.Plugin.Data().Source != plugin.SourceBob
		bodyH := maxH - 178
		tabbed := !local && hasVoices
		if tabbed {
			current := 0
			if draft.voiceTab {
				current = 1
			}
			tabs := []segmentOption{{label: "服务配置", disabled: busy}, {label: "音色设置", disabled: busy}}
			if tab := renderSegments(c.Key("speech-tabs"), p, "语音设置", current, true, tabs); tab >= 0 {
				update(func(e *speechEditor) { e.voiceTab = tab == 1 })
			}
			bodyH -= settingsFieldHeight + 12
		}
		bodyH = max(bodyH, 100)
		voiceTab := hasVoices && draft.voiceTab
		key := "speech-fields:" + s.ID
		if voiceTab {
			key = "voice-settings:" + s.ID
		}
		body := ui.Scroll(c.Key(key)).FillWidth().MaxHeight(bodyH)
		if tabbed {
			// Reserve room for the four standard fields on both tabs. Longer
			// plugin forms and language lists scroll without moving the controls.
			body.Height(min(bodyH, 256))
		}
		body.Children(func() {
			if voiceTab {
				v.renderSpeechVoices(c, p, editor, draft, preview, update)
				return
			}
			ui.Column(c).FillWidth().Gap(10).Padding(2, 12, 2, 2).Children(func() {
				v.renderSpeechFields(c, p, old, draft, status, update)
			})
		})
		ui.Box(c).FillWidth().Height(1).Background(p.divider)
		msg, ink := "凭证保存在系统密钥环中", p.muted
		if local {
			msg = "点播放按钮试听，点音色名称选用"
		} else if voiceTab {
			msg = "试听仅发送内置例句，可能产生费用"
		} else if hasVoices && s.Provider == config.SpeechOpenAI && s.Voice == "" {
			msg = "请在「音色设置」中填写默认音色 ID"
		}
		if active && s.CredentialFields().ClearsRequired(draft.edit.Cleared) {
			msg, ink = "保存后将清除必填凭证，并切回系统语音", p.warning
		}
		if draft.message != "" {
			msg, ink = draft.message, p.error
		}
		tooltipIfTruncated(settingsDescription(c, msg, ink).SingleLine().Ellipsis("…"), msg)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			if exists {
				p.button(c.Key("delete"), "删除服务", busy, func() { update(func(e *speechEditor) { e.deleting = true }) })
			}
			ui.Spacer(c)
			p.button(c.Key("cancel"), "取消", busy, closeDialog)
			p.saveButton(c, "保存配置", busy, false, func() { v.writeSpeech(editor, false) })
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
	edit := editor.edit.normalized()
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

func (v *View) renderSpeechFields(c *ui.Context, p settingsPalette, old config.SpeechService, draft speechEditor, status EngineCredentialStatus, update func(func(*speechEditor))) {
	s := draft.edit.Service
	field := func(f serviceEditorField, set func(*SpeechEdit, string)) {
		renderServiceField(c.Key(f.label), p, f, draft.saving, func(x string) { update(func(e *speechEditor) { set(&e.edit, x) }) })
	}
	field(serviceEditorField{label: "服务名称", optional: true, placeholder: s.ProviderName(), value: s.Name}, func(e *SpeechEdit, x string) { e.Service.Name = x })
	switch s.Provider {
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
	reuse := old.ID != "" && old.CanReuseCredentials(normalized)
	if !reuse {
		status = EngineCredentialStatus{}
	}
	changed := old.BaseURL != normalized.BaseURL || old.Region != normalized.Region
	for _, spec := range normalized.CredentialFields() {
		f := status.field(spec, draft.edit.Credentials[spec.Name], draft.edit.Cleared[spec.Name], normalized.Local(), changed, func() {
			update(func(e *speechEditor) { toggleCleared(e.edit.Cleared, spec.Name) })
		})
		field(f, func(e *SpeechEdit, x string) {
			delete(e.Cleared, spec.Name)
			e.Credentials[spec.Name] = x
		})
	}
	if old.ID != "" && !reuse {
		settingsDescription(c, "服务已更换，请重新填写凭证，保存后需重新选用", p.warning)
	}
	switch s.Provider {
	case config.SpeechOpenAI, config.SpeechSiliconFlow:
		field(serviceEditorField{label: "语音模型", value: s.Model, placeholder: "填写服务支持的模型 ID"}, func(e *SpeechEdit, x string) { e.Service.Model = x })
	case config.SpeechVolcengine:
		field(serviceEditorField{label: "资源 ID", value: s.Model, placeholder: "seed-tts-2.0", inlineHint: "需与所选音色匹配"}, func(e *SpeechEdit, x string) { e.Service.Model = x })
	}
}
