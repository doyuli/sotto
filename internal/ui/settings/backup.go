package settings

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/usermessage"
)

type backupForm struct {
	file             *config.BackupFile
	undo             bool
	data             config.BackupData
	translationHosts string
	available        config.BackupScope
	credentialGroups config.BackupScope
	selection        config.BackupSelection
	savedOnly        bool
	password         string
	passwordStep     bool
	repeat           string
}

func (v *View) cancelBackupLocked() {
	if v.backupCancel != nil {
		v.backupCancel()
		v.backupCancel = nil
	}
	v.backupForm = nil
}

// Validate the snapshot off the UI thread. Reopen it on click in case it changed.
func (v *View) RefreshPreviousBackup() {
	read := v.actions.PreviousBackup
	if read == nil {
		return
	}
	v.enqueueTask(func() {
		file, err := read(context.Background())
		label := ""
		if err == nil && file != nil {
			label = "本机加密"
			if !file.CreatedAt.IsZero() {
				label = file.CreatedAt.Local().Format("2006-01-02 15:04") + " · " + label
			}
		}
		v.mu.Lock()
		v.previousBackupLabel = label
		v.mu.Unlock()
		v.notify()
	})
}

func (v *View) renderBackupSettings(p settingsPalette) {
	if v.actions.ExportBackup == nil || v.actions.OpenBackup == nil || v.actions.RestoreBackup == nil {
		return
	}
	previousLabel := setting(v, func() string { return v.previousBackupLabel })
	renderSettingsSection(p, "设置备份", "", func() {
		renderSettingRow(p, "备份与恢复", "备份偏好、服务配置和快捷键，不含翻译历史和本地词典", false, func() {
			ui.Row().Style(style.Gap(8)).Children(func() {
				p.button("备份设置", false, func() {
					defer v.publish()
					v.mu.Lock()
					defer v.mu.Unlock()
					if !v.disposed && v.backupCancel == nil {
						v.backupForm = &backupForm{
							available:        config.BackupAll,
							credentialGroups: config.BackupKeyGroups,
							selection:        config.BackupSelection{Sections: config.BackupAll},
						}
					}
				})

				p.button("从备份恢复", false, v.openBackup)
			})
		})
		ui.DynamicOn(previousLabel.Get, func(previous string) {
			if previous != "" && v.actions.UndoBackup != nil {
				renderSettingRow(p, "恢复前的自动备份", previous, false, func() {
					p.button("还原自动备份", false, func() { v.openBackupWith(v.actions.PreviousBackup, true) })
				})
			}
		})
	})
}

func (v *View) runBackupLocked(job func(context.Context) (*backupForm, string, error), errorSummary string, restoring config.BackupSelection) {
	if v.disposed || v.backupCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	v.backupCancel = cancel
	v.enqueueTaskLocked(func() {
		defer cancel()
		if ctx.Err() != nil {
			return
		}
		form, message, err := job(ctx)
		v.mu.Lock()
		if ctx.Err() != nil {
			v.mu.Unlock()
			return
		}
		v.backupCancel = nil
		v.backupForm = form
		// A failed rollback may also change credentials and the undo snapshot.
		refresh := restoring.Sections != 0 && (err != nil || message != "")
		refreshServices := false
		if refresh && err == nil && restoring.Sections.Has(config.BackupPreferences) && !restoring.KeepHotkeys {
			clear(v.hotkeyConflicts)
		}
		if refresh && restoring.Sections.Has(config.BackupSpeech) {
			v.speechIssues = nil
			if v.activeTab == TabSpeech {
				v.refreshSpeechLocked()
			}
		}
		if refresh && restoring.Sections.Has(config.BackupOCR) {
			v.ocrIssues = nil
			if v.activeTab == TabOCR {
				v.refreshOCRCredentialsLocked()
			}
		}
		if refresh && restoring.Sections.Has(config.BackupServices) {
			v.credentialsLoaded = false
			v.credentials = CredentialStatus{}
			clear(v.credentialErrors)
			v.resetServiceProbesLocked("")
			v.resetUsageLocked()
			// The dialog lives on the General page, but a restore can finish
			// after the user returns to the Services page.
			refreshServices = v.activeTab == TabServices
		}
		if err != nil {
			v.pendingToast = usermessage.Format(errorSummary, err)
		} else if message != "" {
			v.pendingToast = message
		}
		v.mu.Unlock()
		if refreshServices {
			v.RefreshCredentialsAsync()
		}
		if refresh {
			v.RefreshPreviousBackup()
		}
		v.notify()
	})
}

var backupGroups = []struct {
	scope      config.BackupScope
	name, help string
}{
	{config.BackupPreferences, "应用偏好", "通用设置、翻译偏好、划词辅助、文本与复制和快捷键"},
	{config.BackupServices, "翻译服务", "服务配置、模型、提示词和排序"},
	{config.BackupOCR, "文字识别", "识别引擎和在线服务配置"},
	{config.BackupSpeech, "语音合成", "朗读偏好、音色和在线服务配置"},
}

func (v *View) openBackup() { v.openBackupWith(v.actions.OpenBackup, false) }

func (v *View) openBackupWith(open func(context.Context) (*config.BackupFile, error), undo bool) {
	defer v.publish()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.runBackupLocked(func(ctx context.Context) (*backupForm, string, error) {
		file, err := open(ctx)
		if err != nil || file == nil || ctx.Err() != nil {
			return nil, "", err
		}
		if undo {
			return &backupForm{file: file, undo: true, selection: config.BackupSelection{Sections: config.BackupAll}}, "", nil
		}
		f := &backupForm{file: file}
		if !file.Encrypted() {
			return f.unlock("")
		}
		return f, "", nil
	}, "无法读取备份", config.BackupSelection{})
}

func (f *backupForm) unlock(password string) (*backupForm, string, error) {
	data, err := f.file.Decode(password)
	if errors.Is(err, config.ErrBackupUnlock) {
		return f, "", err
	}
	if err != nil {
		return nil, "", err
	}
	f.data = data
	if data.Sections.Has(config.BackupServices) {
		f.translationHosts = backupTranslationHosts(data.Settings.Services)
	}
	f.available = data.Sections
	if len(data.Credentials) > 0 {
		f.credentialGroups = keys.BackupKeysFor(data.Settings, data.Sections).Present(data.Credentials)
	}
	f.selection = data.DefaultRestore(f.file.Platform, runtime.GOOS)
	return f, "", nil
}

// The preview precedes conflict resolution. List possible automatic
// destinations once, without exposing gateway paths or query parameters.
func backupTranslationHosts(services config.ServiceSettings) string {
	seen := make(map[string]bool)
	var hosts []string
	for _, s := range services {
		if !s.Enabled || s.Manual {
			continue
		}
		host := s.CustomHost()
		if s.Provider == "plugin" && s.Supported() {
			host = "插件「" + s.DisplayName() + "」获准访问的地址"
		}
		if host == "" {
			continue
		}
		if !seen[host] {
			hosts = append(hosts, host)
			seen[host] = true
		}
	}
	return strings.Join(hosts, "、")
}

func (v *View) backupDraftsLocked(scope config.BackupScope) string {
	global, services := v.unsavedPagesLocked()
	var dirty []string
	if global && scope.Has(config.BackupPreferences) {
		dirty = append(dirty, "应用偏好")
	}
	if services && scope.Has(config.BackupServices) {
		dirty = append(dirty, "翻译服务")
	}
	if v.speechEditor != nil && v.speechEditor.edit.Service.ID != "" && scope.Has(config.BackupSpeech) {
		dirty = append(dirty, "语音合成")
	}
	if v.ocrEditor != nil && v.ocrEditor.edit.Service.ID != "" && scope.Has(config.BackupOCR) {
		dirty = append(dirty, "文字识别")
	}
	return strings.Join(dirty, "、")
}

func (v *View) renderBackupForm(p settingsPalette) {
	type backupState struct {
		form                    *backupForm
		passwordStep, savedOnly bool
		selection               config.BackupSelection
	}
	state := setting(v, func() backupState {
		if f := v.backupForm; f != nil {
			return backupState{f, f.passwordStep, f.savedOnly, f.selection}
		}
		return backupState{}
	})
	ui.DynamicOn(state.Get, func(st backupState) {
		f := st.form
		if f == nil {
			return
		}
		restore := f.file != nil
		unlock := restore && !f.undo && f.data.Sections == 0
		showPassword := unlock || f.passwordStep
		configurePassword := !restore && !showPassword && f.selection.Credentials
		title, action := "备份设置", "保存备份"
		if f.undo {
			title, action = "还原自动备份", "确认还原"
		} else if unlock {
			title, action = "解锁备份", "继续"
		} else if restore {
			title, action = "从备份恢复", "恢复设置"
		} else if f.passwordStep {
			title = "设置备份密码"
		} else if configurePassword {
			action = "设置密码"
		}
		closeForm := func() {
			defer v.publish()
			v.mu.Lock()
			defer v.mu.Unlock()
			if v.backupForm == f {
				v.backupForm = nil
			}
		}

		renderServiceDialog(title, false, closeForm, func(_ int, maxH func() float32) {
			ui.Text(title).Style(style.FontSize(16), style.FontWeight(600), style.TextColor(p.fg))
			var valid *ui.Signal[bool]
			confirm := func() {
				if !valid.Peek() {
					return
				}
				if configurePassword {
					f.passwordStep = true
					v.publish()
					return
				}
				v.submitBackup(f, unlock)
			}
			ui.ScrollView().Key("backup-scroll").Style(style.Width(style.Fill), style.MaxHeight(func() float32 { return maxH() - 132 })).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(9)).Children(func() {
					if f.undo {
						settingsDescription("将还原 "+f.file.CreatedAt.Local().Format("2006-01-02 15:04")+" 的应用偏好、服务设置及相关凭证", p.muted)
						settingsDescription("此后新增的服务及凭证将被删除，其他更改也会被覆盖，此操作无法撤销", p.warning)
						valid = ui.NewSignal(true)
					} else if showPassword {
						valid = ui.NewSignal(unlock && f.password != "" || !unlock && f.password == f.repeat && config.ValidBackupPassword(f.password))
						f.renderPassword(p, unlock, valid, confirm)
					} else {
						ui.Themed(func() *ui.Theme {
							compact := *currentSettingsTheme()
							compact.Spacing = 3.5
							return &compact
						}).Style(style.Background(style.Transparent), style.Width(style.Fill), style.Gap(9)).Children(func() { valid = ui.NewSignal(v.renderBackupOptions(p, f)) })
					}
				})
			})
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Spacer()
				if f.passwordStep {
					p.button("返回", false, func() { f.passwordStep = false; v.publish() })
				} else {
					p.button("取消", false, closeForm)
				}
				ui.DynamicOn(valid.Get, func(ok bool) { p.saveButton(action, false, !ok, confirm) })
			})
		})
	})
}

func (f *backupForm) renderPassword(p settingsPalette, unlock bool, valid *ui.Signal[bool], confirm func()) {
	if !unlock {
		settingsDescription("请设置密码以加密整份备份，恢复时需输入此密码", p.muted)
	}
	password, repeat := ui.NewSignal(f.password), ui.NewSignal(f.repeat)
	update := func() {
		f.password, f.repeat = password.Peek(), repeat.Peek()
		if unlock {
			valid.Set(f.password != "")
		} else {
			valid.Set(f.password == f.repeat && config.ValidBackupPassword(f.password))
		}
	}
	settingsTextInput(password).Placeholder("备份密码").Password(true).OnSubmit(confirm).OnChange(update).Label("备份密码").Style(style.Width(style.Fill)).AutoFocus()
	if unlock {
		return
	}
	settingsTextInput(repeat).Placeholder("确认密码").Password(true).OnSubmit(confirm).OnChange(update).Label("确认密码").Style(style.Width(style.Fill))
	ui.Show(func() bool { return repeat.Get() != "" && password.Get() != repeat.Get() }, func() {
		settingsDescription("两次输入的密码不一致", p.warning)
	}, func() {
		settingsDescription(fmt.Sprintf("密码至少 %d 个字符，忘记密码将无法恢复此备份", config.BackupPasswordMin), p.muted)
	})
}

func (v *View) renderBackupOptions(p settingsPalette, f *backupForm) bool {
	if f.file != nil {
		platform := "Windows"
		if f.file.Platform == "darwin" {
			platform = "macOS"
		}
		source := []string{platform}
		if f.file.AppVersion != "" {
			source = append(source, "Sotto "+f.file.AppVersion)
		}
		if !f.file.CreatedAt.IsZero() {
			source = append(source, f.file.CreatedAt.Local().Format("2006-01-02 15:04"))
		}
		settingsDescription(strings.Join(source, " · "), p.muted)
	}
	v.renderSections(p, f)
	for _, g := range backupGroups {
		if err := f.data.Validate(g.scope); err != nil && f.selection.Sections.Has(g.scope) {
			message := usermessage.Format(g.name, err)
			if f.available != g.scope {
				message += "，可取消勾选后恢复其他设置"
			}
			settingsDescription(message, p.warning)
			return false
		}
	}
	v.mu.Lock()
	dirty := v.backupDraftsLocked(f.selection.Sections)
	v.mu.Unlock()
	if dirty == "" {
		return f.selection.Valid()
	}
	if f.file != nil {
		settingsDescription("请先保存或放弃「"+dirty+"」的修改，或取消勾选对应功能", p.warning)
		return false
	}

	v.backupCheckbox(&f.savedOnly, "仅备份已保存的设置，忽略「"+dirty+"」的草稿")
	return f.selection.Valid() && f.savedOnly
}

func (v *View) backupCheckbox(checked *bool, label string) ui.Element {
	value := ui.NewSignal(*checked)
	return ui.Checkbox(value, label).Style(style.Gap(8), style.MinHeight(20)).OnChange(func() { *checked = value.Peek(); v.publish() })
}

func (v *View) renderSections(p settingsPalette, f *backupForm) {
	restore := f.file != nil
	sel := &f.selection
	verb := "备份"
	if restore {
		verb = "恢复"
	}

	ui.Column().Key("groups").Style(style.Width(style.Fill), style.Radius(9), style.Background(p.card), style.BorderWidth(1), style.BorderColor(p.border), style.Padding(4, 14)).Children(func() {
		first := true

		for _, g := range backupGroups {
			if !f.available.Has(g.scope) {
				continue
			}
			if !first {
				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.border))
			}
			first = false
			on := sel.Sections.Has(g.scope)
			ui.Row().Key(g.name).Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12), style.Padding(8, 0)).Children(func() {
				value := ui.NewSignal(on)
				ui.Checkbox(value, g.name).Style(style.Gap(8), style.MinHeight(20), style.Width(94), style.NoShrink(true)).Label(verb + g.name).OnChange(func() { sel.Sections ^= g.scope; v.publish() })
				help := g.help
				if restore && g.scope == config.BackupOCR && !f.data.HasOCRServices() {
					help = "仅恢复引擎选择"
				} else if restore && g.scope == config.BackupSpeech && !f.data.HasSpeechServices() {
					help = "仅恢复备份中的朗读设置"
				} else if restore && g.scope.Has(config.BackupKeyGroups) && !f.credentialGroups.Has(g.scope) {
					help = "不含服务凭证"
				}
				settingsDescription(help, p.muted).Style(style.Grow(1), style.MinWidth(0))
			})
		}
	})
	if restore && sel.Sections.Has(config.BackupPreferences) && f.data.HasHotkeys() {
		v.backupCheckbox(&sel.KeepHotkeys, "保留本机快捷键")
	}
	available := sel.Sections.Has(f.credentialGroups)
	if !available {
		sel.Credentials = false
	}
	if !restore {
		v.backupCheckbox(&sel.Credentials, "包含服务凭证").Disabled(!available)
		if sel.Credentials {
			settingsDescription("下一步设置密码，加密整份备份", p.muted)
			settingsDescription("恢复时需要输入此密码", p.muted)
		} else {
			if available {
				settingsDescription("恢复时，若备份缺少必要凭证，将保留该服务在本机的完整配置", p.muted)
			}
			settingsDescription("备份不会加密，分享前请检查是否含有敏感信息", p.muted)
		}
		return
	}
	if (sel.Sections.Has(config.BackupSpeech) && f.data.HasSpeechServices()) || sel.Sections.Has(config.BackupServices) || (sel.Sections.Has(config.BackupOCR) && f.data.HasOCRServices()) {
		settingsDescription("同一服务优先采用完整配置，冲突时由你决定是否覆盖本机配置", p.muted)
		if available {
			settingsDescription("备份中的凭证会随对应服务一起导入", p.muted)
		}
	}
	if sel.Sections.Has(config.BackupServices) && f.translationHosts != "" {
		settingsDescription("恢复后，自动翻译可能将原文发送至 "+f.translationHosts, p.warning)
	}
	if sel.Sections.Has(config.BackupOCR) && f.data.HasOCREngine() {
		ocr := f.data.Settings.OCR
		if service, ok := ocr.Find(ocr.Engine); ok {
			target := service.DisplayName()
			if service.Definition().Vision {
				target, _ = ocrServiceHint(service)
			}
			settingsDescription("若恢复后使用「"+target+"」，截图识字和截图翻译会将图片发送给该服务", p.warning)
		}
	}
	if sel.Sections.Has(config.BackupSpeech) && f.file.Platform != runtime.GOOS {
		settingsDescription("备份来自其他系统，将保留本机系统音色", p.muted)
	}
	if sel.Sections.Has(config.BackupSpeech) && f.data.HasSpeechEngine() {
		speech := f.data.Settings.Speech
		if s, ok := speech.Find(speech.Engine); ok {
			settingsDescription("恢复后，朗读的文本可能会发送至 "+s.Destination(), p.warning)
		}
	}
	settingsDescription("恢复前会在本机加密备份当前设置和服务凭证，自动备份只保留最近一份", p.muted)
}

func (v *View) submitBackup(f *backupForm, unlock bool) {
	defer v.publish()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.backupForm != f {
		return
	}
	var password string
	if unlock || f.selection.Credentials {
		password = f.password
	}
	f.password, f.repeat = "", ""
	v.backupForm = nil
	if unlock {
		v.runBackupLocked(func(context.Context) (*backupForm, string, error) { return f.unlock(password) }, "无法解锁备份", config.BackupSelection{})
		return
	}
	selection := f.selection
	restore := f.file != nil
	var restoring config.BackupSelection
	failure := "无法保存备份"
	if restore {
		restoring = selection
		restoring.KeepHotkeys = !f.undo && (selection.KeepHotkeys || !f.data.HasHotkeys())
		failure = "无法恢复设置"
		if f.undo {
			failure = "无法还原自动备份"
		}
	}
	v.runBackupLocked(func(ctx context.Context) (*backupForm, string, error) {
		// Recheck after queued writes; a failed save may have left a draft.
		v.mu.Lock()
		dirty := v.backupDraftsLocked(selection.Sections)
		v.mu.Unlock()
		if dirty != "" && (restore || !f.savedOnly) {
			return f, "", usermessage.New("请先处理「" + dirty + "」的未保存修改")
		}
		var msg string
		var err error
		if f.undo {
			msg, err = v.actions.UndoBackup(ctx, f.file)
		} else if restore {
			msg, err = v.actions.RestoreBackup(ctx, f.data, selection)
		} else {
			msg, err = v.actions.ExportBackup(ctx, selection, password)
		}
		if err != nil {
			return f, "", err
		}
		return nil, msg, nil
	}, failure, restoring)
}
