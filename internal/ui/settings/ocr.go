package settings

import (
	"context"
	"maps"
	"net/url"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/plugin"
	"sotto/internal/ui/shared"
	"sotto/internal/usermessage"
)

type ocrEditor struct {
	magpie   bool
	edit     OCREdit
	saving   bool
	deleting bool
	probe    context.Context
	cancel   context.CancelFunc
	result   string
	failed   bool
}

func (e *ocrEditor) stopProbe() {
	if e.cancel != nil {
		e.cancel()
		e.probe, e.cancel = nil, nil
	}
}

func (v *View) closeOCREditorLocked() {
	if v.ocrEditor != nil {
		v.ocrEditor.stopProbe()
	}
	v.ocrEditor = nil
}

func (v *View) editOCR(s config.OCRService) {
	defer v.postReadback()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.closeOCREditorLocked()
	v.ocrEditor = &ocrEditor{edit: newEngineEdit(s)}
	if _, exists := v.settings.OCR.Find(s.ID); !exists && s.Provider == config.OCROpenAI {
		v.ensureMagpieLocked()
	}
}

func (v *View) refreshOCRCredentialsLocked() {
	read := v.actions.OCRCredentialIssues
	if read == nil {
		return
	}
	generation := v.windowGeneration
	// Keep the last result while refreshing. Engine changes always recheck
	// credentials against the current endpoint on the settings writer.
	v.enqueueTaskLocked(func() {
		issues := read()
		v.mu.Lock()
		if v.disposed || generation != v.windowGeneration || v.activeTab != TabOCR {
			v.mu.Unlock()
			return
		}
		v.ocrIssues = issues
		v.mu.Unlock()
		v.notify()
	})
}

func (v *View) renderOCR(p settingsPalette, goos string) {
	type engines struct {
		cfg    config.OCRSettings
		issues map[string]EngineCredentialStatus
	}
	selected := setting(v, func() string { return v.settings.OCR.Engine })
	state := snapshot(v, func() engines {
		cfg := v.settings.OCR
		cfg.Engine = ""
		return engines{cfg, v.ocrIssues}
	})
	ui.Dynamic(func() {
		data := state.Get()
		cfg, issues := data.cfg, data.issues
		loading := issues == nil && v.actions.OCRCredentialIssues != nil
		renderSettingsHeading(p, "文字识别", "截图识字和截图翻译共用同一引擎，切换后立即生效", settingsPageTitleSize)
		option := func(id, name, detail string, available bool, edit func()) {
			renderEngineOption(p, selected, id, name, detail, available, func() {
				v.changeSetting(func(next *config.Settings) { next.OCR.Engine = id })
			}, nil, edit)
		}
		renderSettingsSection(p, "本机识别", "图片仅在本机处理", func() {
			ui.RadioGroup(func() {
				if goos == "darwin" {
					option(config.EngineVision, "Apple Vision", "使用 macOS 内置的文字识别功能", true, nil)
					return
				}
				option(config.EnginePPOCR, "PP-OCR v6 Small（推荐）", "支持中文、英文、日文等，启动失败时使用 Windows OCR", true, nil)

				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.border))
				option(config.EngineWinRT, "Windows OCR", "使用系统已安装的 OCR 语言包", true, nil)
			}).Style(style.Width(style.Fill), style.Gap(0)).Label("本机识别")
		})
		ui.Column().Style(style.Width(style.Fill), style.Gap(settingsSectionGap)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
				ui.Column().Style(style.Grow(1)).Children(func() {
					renderSettingsHeading(p, "在线识别", "框选的图片会发送给所选服务，可能产生费用", settingsSectionTitleSize)
				})

				p.button("＋ 添加服务", false, func() { v.editOCR(config.OCRService{}) }).Label("添加在线识别服务")
			})
			renderSettingsCard(p, func() {
				if len(cfg.Services) == 0 {
					var names []string
					for _, d := range config.OCRProviders() {
						names = append(names, d.Name)
					}
					settingsDescription("支持 "+strings.Join(names, "、"), p.muted).Style(style.Padding(12, 16))
					return
				}
				// Keep cloud radios outside the local arrow-key group so navigating
				// local engines cannot accidentally switch to uploading screenshots.

				for i, s := range cfg.Services {
					if i > 0 {
						ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.border))
					}
					if s.Provider == plugin.Provider && !s.Supported() {
						option(s.ID, s.DisplayName(), "插件 · 未安装或已更改，请在插件页重新导入", false, nil)
						continue
					}
					if !s.Supported() {
						option(s.ID, s.DisplayName(), "当前版本不支持此识别服务", false, nil)
						continue
					}
					summary, _ := ocrServiceHint(s)
					issue := issues[s.ID].Issue
					if err := s.Validate(); err != nil {
						issue = usermessage.Format("配置不完整", err)
					} else if loading && !s.CredentialFields().Complete(nil) {
						issue = "正在检查凭证…"
					}
					if issue != "" {
						summary = issue + " · " + summary
					}
					option(s.ID, s.DisplayName(), summary, issue == "", func() { v.editOCR(s) })
				}
			})
		})
	})
}

func ocrServiceHint(s config.OCRService) (summary, action string) {
	d := s.Definition()
	if !d.Vision {
		return d.Summary, d.Action
	}
	if u, err := url.Parse(s.BaseURL); err == nil && u.Host != "" {
		return s.Model + " · " + u.Host, ""
	}
	return s.Model, ""
}

func (v *View) renderOCRDialog(p settingsPalette) {
	type formState struct {
		editor                   *ocrEditor
		saving, deleting, magpie bool

		cleared   map[string]bool
		status    EngineCredentialStatus
		discovery gatewayState
	}
	state := snapshot(v, func() formState {
		e := v.ocrEditor
		if e == nil {
			return formState{}
		}
		service := e.edit.Service
		st := formState{editor: e, saving: e.saving, deleting: e.deleting, magpie: e.magpie, cleared: maps.Clone(e.edit.Cleared), status: v.ocrIssues[service.ID]}
		if _, exists := v.settings.OCR.Find(service.ID); !exists && service.Provider == config.OCROpenAI {
			st.discovery = v.gatewayLocked()
		}
		return st
	})
	ui.Dynamic(func() {
		state.Get()

		v.mu.Lock()
		editor, cfg, magpie, status := v.ocrEditor, v.settings.OCR, v.magpie, v.ocrIssues
		var draft ocrEditor
		if editor != nil {
			draft = *editor
			draft.edit = editor.edit.clone()
		}
		v.mu.Unlock()
		if editor == nil {
			return
		}
		closeDialog := func() {
			defer v.postReadback()
			v.mu.Lock()
			defer v.mu.Unlock()
			if v.ocrEditor == editor && !editor.saving {
				v.closeOCREditorLocked()
			}
		}
		s := draft.edit.Service
		old, exists := cfg.Find(s.ID)
		s.BaseURL = normalizedBaseURL(s.BaseURL)
		if draft.deleting && exists {
			v.renderOCRDeletion(p, old, editor)
			return
		}
		title := "添加在线识别服务"
		if exists {
			title = "编辑 " + old.DisplayName()
		} else if s.ID != "" {
			title = "添加 " + s.DisplayName()
		}

		renderServiceDialog(title, s.ID == "", closeDialog, func(cols int, maxH func() float32) {
			if s.ID == "" {
				v.renderOCRCatalog(p, cfg, cols, maxH, closeDialog)
				return
			}
			var back func()
			if !exists {
				back = func() { v.editOCR(config.OCRService{}) }
			}
			busy := draft.saving
			renderServiceFormHeader(p, title, busy, back, closeDialog)
			// Keep the sample notice and actions in view even when fields scroll.

			ui.ScrollView().Key("ocr-fields:"+s.ID).Style(style.Width(style.Fill), style.MaxHeight(func() float32 { return max(100, maxH()-178) })).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(2, 12, 2, 2), style.Gap(10)).Children(func() {
					v.renderOCRFields(p, old, editor, draft, magpie, status[s.ID])
				})
			})

			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.divider))
			message, color := "测试仅发送内置示例图，可能产生费用。凭证保存在系统密钥环中。", p.muted
			type notice struct {
				clearing, failed bool
				result           string
			}
			footer := setting(v, func() notice {
				svc := editor.edit.Service
				svc.BaseURL = normalizedBaseURL(svc.BaseURL)
				return notice{v.settings.OCR.Engine == svc.ID && len(editor.edit.Cleared) > 0 && svc.CredentialFields().ClearsRequired(editor.edit.Cleared), editor.failed, editor.result}
			})
			ui.DynamicOn(footer.Get, func(info notice) {
				message, color := message, color
				if info.clearing {
					message, color = "保存后将清除必填凭证，并切回本机识别", p.warning
				}
				if info.result != "" {
					message, color = info.result, p.success
					if info.failed {
						color = p.error
					}
				}
				statusText := settingsDescription(message, color).Style(style.SingleLine(true), style.Ellipsis("…"))
				statusText.TooltipTruncated()
			})
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				if exists {
					p.button("删除服务", busy, func() { v.confirmOCRDeletion(editor, true) })
				}
				ui.Spacer()
				p.button("取消", busy, closeDialog)
				probe := setting(v, func() context.Context { return editor.probe })
				ui.DynamicOn(probe.Get, func(current context.Context) {
					if current != nil {
						p.button("取消测试", busy, func() {
							defer v.postReadback()
							v.mu.Lock()
							defer v.mu.Unlock()
							if editor == v.ocrEditor && editor.probe == current {
								editor.stopProbe()
							}
						})
					} else {
						p.button("测试识别", busy, func() { v.testOCR(editor) })
					}
				})
				p.saveButton("保存配置", busy, false, func() { v.writeOCR(editor, false) })
			})
		})
	})
}

func (v *View) renderOCRCatalog(p settingsPalette, cfg config.OCRSettings, cols int, maxH func() float32, closeDialog func()) {
	renderCatalogHeader(p, "添加在线识别服务", "识别凭证与翻译服务分开保存，添加后可在列表中选择使用", closeDialog)
	providers := config.OCRProviders()
	renderServiceCatalog(p, cols, maxH, closeDialog, func() {
		for _, pack := range plugin.Installed("ocr") {
			renderCatalogTile(p, pack.Name, "添加 "+pack.Name, "插件 · "+pack.Version, func() { v.editOCR(config.NewPluginOCR(pack)) })
		}
		for _, d := range providers {
			if d.Vision {
				renderCatalogTile(p, d.Name, "添加 "+d.Name, d.AddHint, func() { v.editOCR(config.NewOCRService(d.Provider)) })
			}
		}
	}, func(cols int) {
		var available []config.OCRService
		for _, d := range providers {
			if d.Vision {
				continue
			}
			item := config.NewOCRService(d.Provider)
			if _, exists := cfg.Find(item.ID); !exists {
				available = append(available, item)
			}
		}
		if len(available) == 0 {
			settingsDescription("内置识别服务均已配置", p.muted)
			return
		}
		ui.Box().Style(style.Width(style.Fill), style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(8)).Children(func() {
			for _, item := range available {
				title := item.DisplayName()
				hint := catalogCredentialHint(item.CredentialFields(), nil, item.Definition().AddHint)

				renderCatalogTile(p, title, "添加 "+title, hint, func() { v.editOCR(item) })
			}
		})
	})
}

func (v *View) renderOCRFields(p settingsPalette, old config.OCRService, editor *ocrEditor, draft ocrEditor, magpie magpieStatus, status EngineCredentialStatus) {
	s, busy, exists := draft.edit.Service, draft.saving, old.ID != ""
	update := func(change func(*OCREdit)) {
		defer v.postReadback()
		v.mu.Lock()
		defer v.mu.Unlock()
		if editor != v.ocrEditor || editor.saving {
			return
		}
		editor.stopProbe()
		editor.result = ""
		change(&editor.edit)
	}
	s.BaseURL = normalizedBaseURL(s.BaseURL)
	def := s.Definition()
	field := func(f serviceEditorField, set func(*OCREdit, string)) {
		renderServiceField(p, f, busy, func(value string) {
			update(func(e *OCREdit) { set(e, value) })
		})
	}

	if pack := s.Plugin.Package("ocr"); pack != nil {
		field(serviceEditorField{label: "服务名称", optional: true, placeholder: pack.Name, value: s.Name}, func(e *OCREdit, x string) { e.Service.Name = x })

		v.renderPluginFields(p, pack, setting(v, func() plugin.Values { return editor.edit.Service.Plugin.Data().Values }), busy, func(next plugin.Values) {
			update(func(e *OCREdit) { e.Service.Plugin = e.Service.Plugin.WithValues(next) })
		})
	} else if def.Vision {
		field(serviceEditorField{label: "服务名称", optional: true, placeholder: "默认显示服务类型", text: setting(v, func() string { return editor.edit.Service.Name })}, func(e *OCREdit, x string) { e.Service.Name = x })
		base := serviceEditorField{label: "Base URL", placeholder: def.DefaultBaseURL, value: draft.edit.Service.BaseURL}
		if !exists && s.Provider == config.OCROpenAI {
			base.showLink = setting(v, func() bool { return editor.canUseMagpie() })
			v.magpieLink(&base, magpie, draft.magpie, func() {
				update(func(*OCREdit) { editor.useMagpie(magpie.gateway) })
			})
		}
		field(base, func(e *OCREdit, value string) {
			editor.detachMagpie()
			e.Service.BaseURL = value
		})
		modelField := serviceEditorField{label: "视觉模型", placeholder: "支持图片输入的模型 ID", value: s.Model}
		if draft.magpie {
			modelField.models = magpie.modelsFor(s.BaseURL)
			modelField.inlineHint = "请选择支持图片输入的模型"
		}
		field(modelField, func(e *OCREdit, value string) {
			if editor.magpie && e.Service.Name == magpieName(e.Service.Model) {
				e.Service.Name = magpieName(value)
			}
			e.Service.Model = value
		})
	} else {
		hint, action := ocrServiceHint(s)
		if action != "" {
			hint += " · " + action
		}
		settingsDescription(hint, p.muted)
	}
	type endpoint struct{ official, reuse, local, changed bool }
	address := setting(v, func() endpoint {
		next := editor.edit.Service
		next.BaseURL = normalizedBaseURL(next.BaseURL)
		return endpoint{officialOpenAIEndpoint(next.BaseURL), exists && old.CanReuseCredentials(next), def.Vision && next.LocalEndpoint(), normalizedBaseURL(old.BaseURL) != next.BaseURL}
	})
	ui.Dynamic(func() {
		addr := address.Get()
		v.mu.Lock()
		draft := editor.edit.clone()
		v.mu.Unlock()
		s := draft.Service
		s.BaseURL = normalizedBaseURL(s.BaseURL)
		showConsole := def.Console != "" && (s.Provider != config.OCROpenAI || addr.official)
		status := status
		if !addr.reuse {
			status = EngineCredentialStatus{}
		}
		fields := s.CredentialFields()

		hasOptional := false
		for i, spec := range fields {
			hasOptional = hasOptional || spec.Optional
			f := draft.credentialField(spec, status, addr.local, addr.changed, func() {
				update(func(e *OCREdit) { e.toggleRemoval(spec.Name) })
			})
			if showConsole && i == 0 {
				f.link = consoleCaption
				f.onLink = func() { v.openKeyPageAsync(v.actions.OpenOCRKeyPage, s.Provider) }
			}
			field(f, func(e *OCREdit, x string) {
				e.setCredential(spec.Name, x)
			})
		}
		if exists && !addr.reuse && s.Provider == plugin.Provider {
			message := "插件配置已更改"
			if !fields.Complete(nil) {
				message += "，请重新填写必填凭证"
			}
			if hasOptional {
				message += "，选填凭证留空保存将清除原值"
			}
			settingsDescription(message+"，使用中的服务需重新启用", p.warning)
		}
	})
	if def.Vision {
		ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			hint := renderServiceFieldLabel(p, "识别提示词", true)
			prompt := ui.NewSignal(s.Prompt.Recognize)

			input := ui.TextArea(prompt).
				Placeholder("默认只转录原文，保留段落、换行和代码缩进").
				Lines(2, 2).Key("prompt").Label("编辑识别提示词").DescribedBy(hint).
				Style(style.PlaceholderColor(p.placeholder), style.Width(style.Fill), style.Padding(7, 10), style.Radius(6), style.FontSize(13)).Disabled(busy)

			input.OnChange(func() {
				update(func(e *OCREdit) { e.Service.Prompt.Recognize = prompt.Peek() })
			})
		})
	}
}

func (v *View) confirmOCRDeletion(editor *ocrEditor, open bool) {
	defer v.postReadback()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.ocrEditor == editor {
		editor.deleting = open
	}
}

func (v *View) renderOCRDeletion(p settingsPalette, s config.OCRService, editor *ocrEditor) {
	open := true
	cancel := func() { v.confirmOCRDeletion(editor, false) }
	shared.ConfirmDialog(ui.NewSignal(open), shared.ConfirmDialogOptions{
		Title:        "删除「" + s.DisplayName() + "」？",
		Message:      "将删除此服务及其在系统密钥环中的凭证，若正在使用该服务，将切回本机识别。",
		CancelLabel:  "取消",
		ConfirmLabel: "确认删除",
		Colors:       shared.ConfirmDialogColors{Panel: p.panel, Border: p.border, Text: p.fg, Muted: p.muted},
		OnCancel:     cancel,
		OnConfirm: func() {
			cancel()
			v.writeOCR(editor, true)
		},
	})
}

func normalizedOCREdit(e OCREdit) OCREdit {
	e = e.snapshot()
	e.Service.Name = strings.TrimSpace(e.Service.Name)
	e.Service.BaseURL = normalizedBaseURL(e.Service.BaseURL)
	e.Service.Model = strings.TrimSpace(e.Service.Model)
	e.Service.Prompt.Recognize = strings.TrimSpace(e.Service.Prompt.Recognize)
	return e
}

func (v *View) writeOCR(editor *ocrEditor, remove bool) {
	defer v.postReadback()
	v.mu.Lock()
	defer v.mu.Unlock()
	if editor != v.ocrEditor || editor.saving {
		return
	}
	editor.stopProbe()
	editor.saving = true
	edit := normalizedOCREdit(editor.edit)
	// A restored account may be incomplete. Revoking a credential must
	// preserve untouched fields exactly, including whitespace and slashes.
	if old, ok := v.settings.OCR.Find(edit.Service.ID); ok && len(edit.Cleared) > 0 && old.Equal(editor.edit.Service) {
		edit.Service = old
	}
	v.enqueueSettingsWriteLocked(v.settings, func() error {
		var err error
		action := "保存失败"
		if remove {
			action = "删除失败"
			err = v.actions.DeleteOCR(edit.Service.ID)
		} else {
			err = v.actions.SaveOCR(edit)
		}
		v.mu.Lock()
		defer v.mu.Unlock()
		editor.saving = false
		if v.ocrEditor != editor {
			return err
		}
		if err == nil {
			// Saving can now leave a service incomplete or remove an optional key.
			v.ocrIssues = nil
			v.refreshOCRCredentialsLocked()
			v.closeOCREditorLocked()
		} else {
			editor.result = usermessage.Format(action, err)
			editor.failed = true
		}
		return nil
	})
}

func (v *View) testOCR(editor *ocrEditor) {
	defer v.postReadback()
	v.mu.Lock()
	defer v.mu.Unlock()
	if editor != v.ocrEditor || editor.cancel != nil || editor.saving {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	editor.probe, editor.cancel = ctx, cancel
	editor.result = ""
	edit := normalizedOCREdit(editor.edit)
	go func() {
		defer cancel()
		err := v.actions.TestOCR(ctx, edit)
		v.mu.Lock()
		if editor.probe != ctx || v.ocrEditor != editor {
			v.mu.Unlock()
			return
		}
		editor.probe, editor.cancel = nil, nil
		editor.failed = err != nil
		editor.result = "识别成功"
		if err != nil {
			editor.result = usermessage.Format("测试失败", err)
		}
		v.mu.Unlock()
		v.notify()
	}()
}
