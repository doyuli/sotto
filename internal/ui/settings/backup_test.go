package settings

import (
	"context"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
)

func TestSettingsBackupPasswordOptIn(t *testing.T) {
	// An ordinary backup must not ask for or pass a password. Including credentials
	// must wait until the password has been entered twice.
	var passwords []string
	v := NewView(TabGeneral, config.Default(), Actions{
		ExportBackup: func(_ context.Context, password string) (bool, error) {
			passwords = append(passwords, password)
			return true, nil
		},
		OpenBackup: func(context.Context) (*config.BackupFile, error) { return nil, nil },
		RestoreBackup: func(context.Context, *config.BackupFile, string) (string, error) {
			t.Error("export invoked restore")
			return "", nil
		},
	})
	t.Cleanup(v.Dispose)
	const width, height = 860, 660
	tt := ui.NewTester(v.Render, width, height)

	settingsScrollClick(t, tt, "备份设置", width, height)
	settingsClick(t, tt, "保存备份")
	drainSettingsTasks(v)
	tt.Frame()
	if len(passwords) != 1 || passwords[0] != "" {
		t.Fatal("default export included a password")
	}

	settingsScrollClick(t, tt, "备份设置", width, height)
	settingsClick(t, tt, "切换是否包含服务凭证")
	settingsClick(t, tt, "备份密码")
	const password = "sample"
	tt.Type(password)
	tt.Frame()
	if bounds, ok := tt.Find("保存备份"); ok {
		tt.ClickAt(bounds.X+bounds.W/2, bounds.Y+bounds.H/2)
	}
	drainSettingsTasks(v)
	if len(passwords) != 1 {
		t.Fatal("unconfirmed password started an export")
	}
	settingsClick(t, tt, "确认密码")
	tt.Type(password)
	tt.Frame()
	settingsClick(t, tt, "保存备份")
	drainSettingsTasks(v)
	if len(passwords) != 2 || passwords[1] != password {
		t.Fatal("encrypted export did not receive the confirmed password")
	}
}

func TestSettingsBackupRetriesOnlyUnlockErrors(t *testing.T) {
	// A storage failure after unlock used to send the user back to password entry.
	attempt := 0
	v := NewView(TabGeneral, config.Default(), Actions{
		OpenBackup: func(context.Context) (*config.BackupFile, error) {
			return &config.BackupFile{Ciphertext: []byte{1}}, nil
		},
		ExportBackup: func(context.Context, string) (bool, error) { return false, nil },
		RestoreBackup: func(context.Context, *config.BackupFile, string) (string, error) {
			attempt++
			if attempt == 1 {
				return "", config.ErrBackupUnlock
			}
			return "", errors.New("disk unavailable")
		},
	})
	t.Cleanup(v.Dispose)
	const width, height = 860, 660
	tt := ui.NewTester(v.Render, width, height)
	settingsScrollClick(t, tt, "从备份恢复", width, height)
	drainSettingsTasks(v)
	tt.Frame()
	for range 2 {
		settingsClick(t, tt, "备份密码")
		tt.Type("password")
		tt.Frame()
		settingsClick(t, tt, "继续")
		drainSettingsTasks(v)
		tt.Frame()
	}
	if _, ok := tt.Find("备份密码"); ok || attempt != 2 {
		t.Fatal("non-password error restarted the unlock dialog")
	}
}
