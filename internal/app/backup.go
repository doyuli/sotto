package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"sotto/internal/config"
	"sotto/internal/history"
	"sotto/internal/hotkey"
	"sotto/internal/keys"
	"sotto/internal/ui/shared"
	"sotto/internal/usermessage"
)

const previousSettingsBackup = "settings-before-restore.sotto-backup"

var backupFileFilters = []mygo.FileFilter{{Name: "Sotto 设置备份", Extensions: []string{config.BackupExtension}}}

func backupDialogFilename(now time.Time, goos string) string {
	name := "Sotto-" + now.Format(time.DateOnly)
	// NSSavePanel supplies the extension from the selected content type.
	if goos == "darwin" {
		return name
	}
	return name + "." + config.BackupExtension
}

func (a *application) backupParent(ctx context.Context) *mygo.Window {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil || a.quitting {
		return nil
	}
	return a.settingsWin
}

func (a *application) exportSettingsBackup(ctx context.Context, password string) (bool, error) {
	parent := a.backupParent(ctx)
	if parent == nil {
		return false, nil
	}
	if a.cfgPath == "" {
		return false, usermessage.New("未能读取设置，请重启 Sotto 后重试")
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: parent, Title: "保存设置备份", ButtonLabel: "保存备份",
		DefaultPath: backupDialogFilename(time.Now(), runtime.GOOS),
		Filters:     backupFileFilters, CreateDirectories: true,
	})
	if err != nil || path == "" || ctx.Err() != nil {
		return false, err
	}
	a.configWriteMu.Lock()
	cfg := a.settings()
	var credentials map[string]string
	if password != "" {
		names := keys.NamesFor(cfg.Services.OpenAICompatibleIDs()...)
		current := a.keys.Snapshot(names)
		err = current.Err(names...)
		credentials = make(map[string]string)
		for _, name := range names {
			if value := current.Get(name); value != "" {
				credentials[name] = value
			}
		}
	}
	a.configWriteMu.Unlock()
	if err != nil {
		return false, usermessage.Explain(err, "无法读取系统凭证，请稍后重试")
	}
	if ctx.Err() != nil {
		return false, nil
	}
	if err := config.SaveBackup(path, cfg, credentials, password); err != nil {
		return false, fmt.Errorf("export settings backup: %w", err)
	}
	return true, nil
}

func (a *application) openSettingsBackup(ctx context.Context) (*config.BackupFile, error) {
	parent := a.backupParent(ctx)
	if parent == nil {
		return nil, nil
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: parent, Title: "选择设置备份", ButtonLabel: "打开备份", Filters: backupFileFilters,
	})
	if err != nil || len(paths) == 0 || ctx.Err() != nil {
		return nil, err
	}
	return config.OpenBackup(paths[0])
}

type backupChoices struct {
	keepHotkeys bool
	replace     map[string]bool // A missing entry requires a new decision.
	history     int64
}

type backupCredentialConflicts []string

func (backupCredentialConflicts) Error() string { return "备份中的服务已有本机凭证" }

func restoreBackupPrompt(source, target string, hasCredentials bool) mygo.MessageOptions {
	detail := "恢复前会自动保存当前设置，快照不含服务凭证"
	if hasCredentials {
		detail += "\n覆盖本机凭证前会再次确认"
	}
	return mygo.MessageOptions{
		Type: mygo.MessageQuestion, Title: "从备份恢复",
		Message: "要用备份替换当前设置吗？", Detail: detail, Buttons: []string{"继续恢复", "取消"},
		DefaultButton: 1, CancelButton: 1, CheckboxLabel: "保留本机快捷键",
		CheckboxChecked: source != "" && source != target,
	}
}

func (a *application) restoreSettingsBackup(ctx context.Context, file *config.BackupFile, password string) (string, error) {
	if a.cfgPath == "" {
		return "", usermessage.New("未能读取设置，请重启 Sotto 后重试")
	}
	cfg, credentials, err := file.Decode(password)
	if err != nil {
		return "", err
	}
	allowed := keys.NamesFor(cfg.Services.OpenAICompatibleIDs()...)
	for name, value := range credentials {
		if strings.TrimSpace(value) == "" || !slices.Contains(allowed, name) {
			return "", usermessage.New("备份包含无效的服务凭证")
		}
	}
	confirm := func(opts mygo.MessageOptions) (mygo.MessageResult, error) {
		opts.Parent = a.backupParent(ctx)
		if opts.Parent == nil {
			return mygo.MessageResult{Button: opts.CancelButton}, nil
		}
		return mygo.Dialog.Message(opts)
	}
	answer, err := confirm(restoreBackupPrompt(file.Platform, runtime.GOOS, len(credentials) != 0))
	if err != nil || answer.Button != 0 {
		return "", err
	}
	choices := backupChoices{keepHotkeys: answer.CheckboxChecked, replace: make(map[string]bool)}
	for ctx.Err() == nil {
		result, err := a.commitSettingsBackup(ctx, cfg, credentials, choices)
		var conflicts backupCredentialConflicts
		var retention *history.Confirmation
		switch {
		case errors.As(err, &conflicts):
			names := make([]string, 0, len(conflicts))
			current := a.settings()
			for _, id := range conflicts {
				name := shared.ServiceDisplayName(cfg.Services, id)
				if local := shared.ServiceDisplayName(current.Services, id); local != name && current.Services.KnowsService(id) {
					name = fmt.Sprintf("%s（本机为 %s）", name, local)
				}
				names = append(names, name)
			}
			reply, err := confirm(mygo.MessageOptions{
				Type: mygo.MessageWarning, Title: "服务凭证冲突",
				Message:      "要覆盖以下服务的本机凭证吗？",
				Detail:       strings.Join(names, "、") + "\n覆盖后将使用备份中的整组凭证，原凭证无法从快照找回\n保留凭证时，地址不同的服务会沿用本机配置",
				Buttons:      []string{"保留本机凭证", "覆盖已有凭证", "取消恢复"},
				CancelButton: 2, DestructiveButtons: []int{1},
			})
			if err != nil || (reply.Button != 0 && reply.Button != 1) {
				return "", err
			}
			for _, service := range conflicts {
				choices.replace[service] = reply.Button == 1
			}
		case errors.As(err, &retention):
			reply, err := confirm(mygo.MessageOptions{
				Type: mygo.MessageWarning, Title: "缩短历史保留期限",
				Message: fmt.Sprintf("缩短保留期限将永久删除 %d 条原文及其译文", retention.Count),
				Buttons: []string{"删除并恢复", "取消恢复"}, DefaultButton: 1, CancelButton: 1,
				DestructiveButtons: []int{0},
			})
			if err != nil || reply.Button != 0 {
				return "", err
			}
			choices.history = retention.Count
		default:
			return result, err
		}
	}
	return "", nil
}

func (a *application) commitSettingsBackup(ctx context.Context, cfg config.Settings, credentials map[string]string, choices backupChoices) (string, error) {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	previous := a.settings()
	original, writes, err := a.backupCredentialWrites(previous.Services, cfg.Services, credentials, choices.replace)
	if err != nil {
		return "", err
	}
	// Disabling alone still allows probes and a later restore to use the old key.
	var skipped, disabled []string
	services := make(config.ServiceSettings, 0, len(cfg.Services))
	for _, next := range cfg.Services {
		key := keys.OpenAIKeyFor(next.ID)
		if endpointChanged(previous.Services, next) && writes[key] == "" {
			name := shared.ServiceDisplayName(cfg.Services, next.ID)
			if original.Get(key) != "" {
				skipped = append(skipped, name)
				old := previous.Services.Find(next.ID)
				if old == nil {
					// The key outlived its custom service. Its endpoint is unknown.
					continue
				}
				next = *old
			} else if next.Enabled {
				next.Enabled = false
				disabled = append(disabled, name)
			}
		}
		services = append(services, next)
	}
	cfg.Services = services
	if choices.keepHotkeys {
		cfg.Hotkeys = previous.Hotkeys
	}
	var staged string
	persist := func() error {
		return a.commitBackupHotkeys(&cfg, previous.Hotkeys, func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			var err error
			staged, err = config.StagePreviousSettings(filepath.Dir(a.cfgPath), previous)
			if err != nil {
				return usermessage.Explain(err, "无法保存当前设置，已取消恢复")
			}
			return a.writeCredentials(original, writes, func() error { return a.persistSettings(cfg) })
		})
	}
	var cleanupErr error
	if cfg.History == previous.History {
		err = persist()
	} else if a.history == nil {
		err = history.ErrUnavailable
	} else {
		saved := false
		err = a.history.UpdatePolicy(context.Background(), historyPolicy(cfg.History), choices.history, func() error {
			err := persist()
			saved = err == nil
			return err
		})
		if saved {
			cleanupErr, err = err, nil
		}
	}
	if err != nil {
		if staged != "" {
			_ = os.Remove(staged)
		}
		return "", err
	}
	a.applySettings(cfg)
	message := "已恢复设置"
	if err := os.Rename(staged, filepath.Join(filepath.Dir(a.cfgPath), previousSettingsBackup)); err != nil {
		message += "，恢复前的设置已另存为 " + filepath.Base(staged)
	}
	if len(skipped) != 0 {
		message += "，已跳过地址不同的服务 " + strings.Join(skipped, "、")
	}
	if len(disabled) != 0 {
		message += "，请检查凭证后启用 " + strings.Join(disabled, "、")
	}
	if cleanupErr != nil {
		message += "，历史清理未完成"
	}
	if mygo.App.IsReady() {
		if cfg.App.OpenAtLogin != mygo.App.OpenAtLogin() && mygo.App.SetOpenAtLogin(cfg.App.OpenAtLogin) != nil {
			message += "，请在系统设置中检查启动项"
		}
		mygo.RunOnMain(a.refreshTrayMenu)
	}
	return message, nil
}

func endpointChanged(previous config.ServiceSettings, next config.Service) bool {
	if !config.IsOpenAICompatibleID(next.ID) {
		return false
	}
	old := previous.OpenAIOptionsFor(next.ID)
	return old == nil || old.BaseURL != next.BaseURL
}

func (a *application) backupCredentialWrites(previous, services config.ServiceSettings, incoming map[string]string, replace map[string]bool) (keys.Snapshot, map[string]string, error) {
	var affected, names []string
	for _, service := range services {
		group := keys.ForServices(service.ID)
		if slices.ContainsFunc(group, func(name string) bool { return incoming[name] != "" }) {
			affected = append(affected, service.ID)
		} else if !endpointChanged(previous, service) {
			continue
		}
		names = append(names, group...)
	}
	if len(names) == 0 {
		return nil, nil, nil
	}
	original := a.keys.Snapshot(names)
	if err := original.Err(names...); err != nil {
		return nil, nil, usermessage.Explain(err, "无法读取本机凭证，请稍后重试")
	}
	var conflicts backupCredentialConflicts
	writes := make(map[string]string)
	for _, service := range affected {
		group := keys.ForServices(service)
		if slices.ContainsFunc(group, func(name string) bool { return original.Get(name) != "" }) {
			overwrite, decided := replace[service]
			if !decided {
				conflicts = append(conflicts, service)
			}
			if !overwrite {
				continue
			}
		}
		for _, name := range group {
			// Keep account IDs, regions and secrets from the same snapshot.
			writes[name] = incoming[name]
		}
	}
	if len(conflicts) != 0 {
		return nil, nil, conflicts
	}
	return original, writes, nil
}

func (a *application) commitBackupHotkeys(cfg *config.Settings, previous config.HotkeySettings, persist func() error) error {
	if cfg.Hotkeys == previous {
		return persist()
	}
	cfg.Hotkeys = canonicalHotkeys(cfg.Hotkeys)
	a.mu.Lock()
	old := a.hotkeys
	a.mu.Unlock()
	desired := make(map[string]string, len(old))
	maps.Copy(desired, old)
	for _, action := range hotkeyActions {
		value := cfg.Hotkeys.Get(action)
		if value == previous.Get(action) {
			continue
		}
		if value == "" {
			delete(desired, action)
			continue
		}
		parsed, err := hotkey.Parse(value, runtime.GOOS)
		if err != nil {
			return usermessage.Explain(err, fmt.Sprintf("%s快捷键不适用于本机，请勾选「保留本机快捷键」后重试", hotkeyLabels[action]))
		}
		if err := checkHotkeyConflict(cfg.Hotkeys, action, parsed.String()); err != nil {
			return err
		}
		desired[action] = parsed.String()
	}
	return commitHotkeys(old, desired, func(value string) error {
		if err := a.shortcutBackend.Register(value, a.onShortcut(value)); err != nil {
			return usermessage.Explain(err, "快捷键注册失败，请勾选「保留本机快捷键」后重试")
		}
		return nil
	}, a.shortcutBackend.Unregister, persist, func(active map[string]string) {
		a.mu.Lock()
		a.hotkeys = active
		for _, action := range hotkeyActions {
			if cfg.Hotkeys.Get(action) != previous.Get(action) {
				delete(a.hotkeyErrors, action)
			}
		}
		a.mu.Unlock()
	})
}
