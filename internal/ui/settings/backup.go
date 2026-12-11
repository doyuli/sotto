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

func (v *View) renderBackupSettings(c *ui.Context, p settingsPalette) {
	if v.actions.ExportBackup == nil || v.actions.OpenBackup == nil || v.actions.RestoreBackup == nil {
		return
	}
	renderSettingsSection(c, p, "设置备份", "", func() {
		v.renderSettingRow(c, p, "备份与恢复", "包含偏好、服务配置和快捷键。翻译历史和本地词典需在本机另行管理。", false, func() {
			ui.Row(c).Gap(8).Children(func() {
				v.renderSecondaryButton(c.Key("export"), p, "备份设置", func() {
					v.mu.Lock()
					defer v.mu.Unlock()
					if !v.disposed && v.backupCancel == nil {
						v.backupForm = &backupForm{}
					}
				})
				v.renderSecondaryButton(c.Key("restore"), p, "从备份恢复", v.openBackup)
			})
		})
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
					ui.TextInput(c.Key("password"), &form.password).Label("备份密码").Placeholder("备份密码").Password().FillWidth()
				}
				if form.file == nil && form.includeKeys {
					ui.TextInput(c.Key("repeat"), &form.repeat).Label("确认密码").Placeholder("确认密码").Password().FillWidth()
					ui.Text(c, fmt.Sprintf("请使用至少 %d 个字符。恢复时需要此密码。", config.BackupPasswordMin)).FillWidth().FontSize(12).TextColor(p.muted)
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
					return nil, "已保存设置备份", err
				}
				return nil, "", err
			}, "无法保存设置备份", false)
		},
	})
}

func (v *View) openBackup() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.runBackupLocked(func(ctx context.Context) (*backupForm, string, error) {
		file, err := v.actions.OpenBackup(ctx)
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
			v.RefreshOpenAtLogin()
		}
		v.invalidate()
	})
}
