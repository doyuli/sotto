package settings

import (
	"context"
	"errors"
	"fmt"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/ui/shared"
	"sotto/internal/usermessage"
)

type backupForm struct {
	file        *config.BackupFile
	includeKeys bool
	password    string
	repeat      string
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
			label = "不含服务凭证"
			if !file.CreatedAt.IsZero() {
				label = file.CreatedAt.Local().Format("2006-01-02 15:04") + " · " + label
			}
		}
		v.mu.Lock()
		v.previousBackupLabel = label
		v.mu.Unlock()
		v.invalidate()
	})
}

func (v *View) renderBackupSettings(c *ui.Context, p settingsPalette) {
	if v.actions.ExportBackup == nil || v.actions.OpenBackup == nil || v.actions.RestoreBackup == nil {
		return
	}
	v.mu.Lock()
	previous := v.previousBackupLabel
	v.mu.Unlock()
	renderSettingsSection(c, p, "设置备份", "", func() {
		renderSettingRow(c, p, "备份与恢复", "备份偏好、服务配置和快捷键，不含翻译历史和本地词典", false, func() {
			ui.Row(c).Gap(8).Children(func() {
				p.button(c.Key("export"), "备份设置", false, func() {
					v.mu.Lock()
					defer v.mu.Unlock()
					if !v.disposed && v.backupCancel == nil {
						v.backupForm = &backupForm{}
					}
				})
				p.button(c.Key("restore"), "从备份恢复", false, v.openBackup)
			})
		})
		if previous != "" {
			renderSettingRow(c, p, "恢复前的自动备份", previous, false, func() {
				p.button(c.Key("previous"), "恢复此备份", false, func() { v.openBackupWith(v.actions.PreviousBackup) })
			})
		}
	})
}

func (v *View) renderBackupForm(c *ui.Context, p settingsPalette) {
	v.mu.Lock()
	form := v.backupForm
	v.mu.Unlock()
	if form == nil {
		return
	}
	open := true
	title, label := "备份设置", "保存备份"
	disabled := form.includeKeys && (!config.ValidBackupPassword(form.password) || form.password != form.repeat)
	if form.file != nil {
		title, label = "解锁备份", "继续"
		disabled = form.password == ""
	}
	shared.ConfirmDialog(c.Key(title), &open, shared.ConfirmDialogOptions{
		Title: title, CancelLabel: "取消", ConfirmLabel: label, Disabled: disabled,
		Colors: shared.ConfirmDialogColors{Dark: p.dark, Panel: p.panel, Border: p.border, Text: p.fg, Muted: p.muted},
		Content: func() {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				if form.file == nil {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
						ui.Text(c, "包含服务凭证").Grow(1).FontSize(13).TextColor(p.fg)
						ui.Switch(c.Key("credentials"), &form.includeKeys).Label("切换是否包含服务凭证")
					})
				}
				if form.file != nil || form.includeKeys {
					settingsTextInput(c.Key("password"), &form.password).Label("备份密码").Placeholder("备份密码").Password().FillWidth()
				}
				if form.file == nil && form.includeKeys {
					settingsTextInput(c.Key("repeat"), &form.repeat).Label("确认密码").Placeholder("确认密码").Password().FillWidth()
					ui.Text(c, fmt.Sprintf("密码至少 %d 个字符，忘记密码后无法找回", config.BackupPasswordMin)).FillWidth().FontSize(12).TextColor(p.muted)
				}
			})
		},
		OnCancel: func() {
			v.mu.Lock()
			defer v.mu.Unlock()
			if v.backupForm == form {
				v.backupForm = nil
			}
		},
		OnConfirm: func() {
			v.mu.Lock()
			defer v.mu.Unlock()
			if v.backupForm != form {
				return
			}
			password := form.password
			form.password, form.repeat = "", ""
			v.backupForm = nil
			if form.file != nil {
				v.runBackupLocked(func(ctx context.Context) (*backupForm, string, error) {
					return v.restoreBackup(ctx, form.file, password)
				}, "无法恢复设置", true)
				return
			}
			if !form.includeKeys {
				password = ""
			}
			v.runBackupLocked(func(ctx context.Context) (*backupForm, string, error) {
				saved, err := v.actions.ExportBackup(ctx, password)
				if saved {
					return nil, "备份已保存", err
				}
				return nil, "", err
			}, "无法保存备份", false)
		},
	})
}

func (v *View) openBackup() {
	v.openBackupWith(v.actions.OpenBackup)
}

func (v *View) openBackupWith(open func(context.Context) (*config.BackupFile, error)) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.runBackupLocked(func(ctx context.Context) (*backupForm, string, error) {
		// Run after queued writes so successful saves don't block restore and failed drafts survive.
		v.mu.Lock()
		global, services := v.unsavedPagesLocked()
		editingOCR := v.ocrEditor != nil && v.ocrEditor.edit.Service.ID != ""
		v.mu.Unlock()
		switch {
		case editingOCR:
			return nil, "", usermessage.New("请先保存或放弃「文字识别」中的修改")
		case global && services:
			return nil, "", usermessage.New("请先保存或放弃「翻译行为」和「翻译服务」中的修改")
		case global:
			return nil, "", usermessage.New("请先保存或放弃「翻译行为」中的全局指令修改")
		case services:
			return nil, "", usermessage.New("请先保存或放弃「翻译服务」中的修改")
		}
		file, err := open(ctx)
		if file == nil || err != nil || ctx.Err() != nil {
			return nil, "", err
		}
		if file.Encrypted() {
			return &backupForm{file: file}, "", nil
		}
		return v.restoreBackup(ctx, file, "")
	}, "无法恢复设置", true)
}

func (v *View) restoreBackup(ctx context.Context, file *config.BackupFile, password string) (*backupForm, string, error) {
	msg, err := v.actions.RestoreBackup(ctx, file, password)
	if errors.Is(err, config.ErrBackupUnlock) {
		return &backupForm{file: file}, "", err
	}
	return nil, msg, err
}

func (v *View) runBackupLocked(job func(context.Context) (*backupForm, string, error), errorSummary string, restoring bool) {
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
		refresh := restoring && err == nil && message != ""
		if refresh {
			v.credentialsLoaded = false
			v.credentials = CredentialStatus{}
			v.globalInstructionsDraft = nil
			clear(v.credentialErrors)
			clear(v.hotkeyConflicts)
			v.resetServiceProbesLocked()
			v.resetUsageLocked()
		}
		if err != nil {
			v.pendingToast = usermessage.Format(errorSummary, err)
		} else if message != "" {
			v.pendingToast = message
		}
		v.mu.Unlock()
		if refresh {
			v.RefreshPreviousBackup()
		}
		v.invalidate()
	})
}
