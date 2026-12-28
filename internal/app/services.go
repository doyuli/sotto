package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/platform"
	"sotto/internal/plugin"
	"sotto/internal/providers/deepl"
	"sotto/internal/service"
	"sotto/internal/translate"
	"sotto/internal/ui/settings"
	"sotto/internal/usermessage"
)

type credentialStore interface {
	Snapshot([]string) keys.Snapshot
	Set(string, string) error
}

// ConfigSvc reads and writes the settings and credentials for the native settings UI.
type ConfigSvc struct{ app *application }

func (s ConfigSvc) Get() config.Settings { return s.app.settings() }

// Set normalizes, saves and applies the settings.
func (s ConfigSvc) Set(settings config.Settings) error {
	return s.app.updateSettings(settings)
}

func (s ConfigSvc) SaveGlobalTranslationInstructions(value string) error {
	a := s.app
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()

	cfg := a.settings()
	value = strings.TrimSpace(value)
	if cfg.Translation.Instructions == value {
		return nil
	}
	cfg.Translation.Instructions = value
	return a.saveSettings(cfg)
}

// SaveService commits the changed fields against the latest settings. Credentials
// live in the keyring and are restored if a later write fails.
func (s ConfigSvc) SaveService(name string, changes settings.ServiceChanges) (settings.ServiceSaveResult, error) {
	a := s.app
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()

	previous := a.settings()
	next := previous
	next.Services = previous.Services.Clone()
	def := config.TranslationDefinition(name)
	if changes.Create {
		if !config.IsServiceInstance(name) || next.Services.Find(name) != nil {
			return settings.ServiceSaveResult{}, errors.New("无法新建此服务实例")
		}
		if field, missing := def.Credentials.Missing(func(k string) string { return changes.Credentials[k] }); missing {
			return settings.ServiceSaveResult{}, errors.New("请输入 " + field.Label)
		}
		// A reused ID may still have detached optional credentials. Never
		// attach them to a newly configured destination.
		writes := make(map[string]string, len(def.Credentials))
		for _, field := range def.Credentials {
			writes[field.Name] = ""
		}
		maps.Copy(writes, changes.Credentials)
		changes.Credentials = writes
		row := config.Service{ID: name, Provider: def.Provider}
		if def.Provider == plugin.Provider {
			p := plugin.Lookup(name)
			if p == nil {
				return settings.ServiceSaveResult{}, errors.New("插件未安装")
			}
			row.Plugin = p.Bind("")
			if !row.Plugin.Valid(name) {
				return settings.ServiceSaveResult{}, errors.New("插件实例标识无效")
			}
		}
		next.Services = append(next.Services, row)
	} else if !next.Services.KnowsService(name) {
		return settings.ServiceSaveResult{}, errors.New("服务不存在")
	}

	item := next.Services.Find(name)
	before := *item
	if item.Provider == plugin.Provider {
		p := item.Plugin.Package("translate")
		if p == nil || changes.PluginDigest != "" && p.Digest != changes.PluginDigest {
			return settings.ServiceSaveResult{}, usermessage.New("插件已更改，请重新编辑")
		}
		if changes.PluginValues != nil {
			item.Plugin = item.Plugin.WithValues(*changes.PluginValues)
		}
		if changes.Create || changes.PluginValues != nil {
			if err := p.Validate(item.Plugin.Data().Values); err != nil {
				return settings.ServiceSaveResult{}, err
			}
		}
	}
	if changes.Name != nil {
		if def.InstancePrefix == "" {
			return settings.ServiceSaveResult{}, errors.New("该服务不支持修改名称或 Base URL")
		}
		item.Name = *changes.Name
	}
	if changes.BaseURL != nil {
		if def.Address.Resolve == nil {
			return settings.ServiceSaveResult{}, errors.New("该服务不支持修改名称或 Base URL")
		}
		item.BaseURL = *changes.BaseURL
	}
	allowed := keys.ForServices(name)
	var addedRequired, removedRequired, settingCredential bool
	for key, value := range changes.Credentials {
		if !slices.Contains(allowed, key) {
			return settings.ServiceSaveResult{}, errors.New("该服务不支持此凭证")
		}
		settingCredential = settingCredential || value != ""
		if def.Credentials.Required(key) {
			if value == "" {
				item.Enabled = false
				removedRequired = true
			} else {
				addedRequired = true
			}
		}
	}

	// A missing address must not prevent revoking an existing credential.
	if changes.Create || changes.BaseURL != nil || (def.Address.Required && settingCredential) {
		if err := item.ValidateEndpoint(); err != nil {
			return settings.ServiceSaveResult{}, err
		}
		if def.Address.Required {
			item.HasAccount = true
		}
	}
	if addedRequired || removedRequired {
		item.HasAccount = addedRequired
	}
	if changes.Port != nil {
		if !def.Port {
			return settings.ServiceSaveResult{}, errors.New("该服务不支持修改端口")
		}
		port := 0
		if value := strings.TrimSpace(*changes.Port); value != "" {
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 1 || parsed > 65535 {
				return settings.ServiceSaveResult{}, errors.New("端口必须是 1 到 65535 之间的整数")
			}
			port = parsed
		}
		item.Port = port
	}
	if err := def.ApplyOptionEdits(&item.ServiceOptions, changes.Model, changes.Selections); err != nil {
		return settings.ServiceSaveResult{}, err
	}
	if changes.Manual != nil {
		item.Manual = *changes.Manual
	}
	if changes.Prompt != nil {
		if !def.Instructions {
			return settings.ServiceSaveResult{}, errors.New("该服务不支持自定义翻译指令")
		}
		item.Prompt = *changes.Prompt
	}
	// A broken local prompt must not prevent turning off automatic execution.
	if changes.Create || changes.Model != nil || before.Model != item.Model || changes.Prompt != nil {
		if err := item.ValidatePrompt(); err != nil {
			return settings.ServiceSaveResult{}, err
		}
	}

	disabled := before.Enabled && !item.Enabled
	if err := a.commitService(next, changes.Create || before != *item, changes.Credentials); err != nil {
		return settings.ServiceSaveResult{}, err
	}
	return settings.ServiceSaveResult{Disabled: disabled}, nil
}

// DeleteService removes a custom instance or resets a built-in service.
func (s ConfigSvc) DeleteService(name string) error {
	a := s.app
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()

	next := a.settings()
	allowed := keys.ForServices(name)
	if !next.Services.KnowsService(name) || !config.TranslationDefinition(name).Resettable() {
		return errors.New("该服务不支持删除")
	}
	next.Services = next.Services.Clone()
	next.Services.RemoveOrReset(name)
	clearKeys := make(map[string]string, len(allowed))
	for _, key := range allowed {
		clearKeys[key] = ""
	}
	return a.commitService(next, true, clearKeys)
}

type credentialAccount interface {
	ServiceID() string
	CredentialFields() service.CredentialFields
	Validate() error
}

// Read each account independently so a locked entry doesn't hide other engines.
// Only the status, never the credential values, reaches the settings view.
func engineCredentialIssues[T credentialAccount](store credentialStore, accounts []T) map[string]settings.EngineCredentialStatus {
	issues := make(map[string]settings.EngineCredentialStatus)
	for _, account := range accounts {
		fields := account.CredentialFields()
		if len(fields) == 0 {
			continue
		}
		id := account.ServiceID()
		bound := fields.Bind(id)
		names := make([]string, len(bound))
		for i, field := range bound {
			names[i] = field.Name
		}
		stored := store.Snapshot(names)
		var status settings.EngineCredentialStatus
		for i, key := range names {
			if stored.Get(key) != "" {
				status.Stored = append(status.Stored, fields[i].Name)
			}
		}
		if stored.Err() != nil {
			status.Issue = "暂时无法读取系统凭证，请稍后重试"
		} else if !bound.Complete(stored.Get) {
			status.Issue = "待配置，缺少服务凭证"
		}
		if status.Issue != "" || len(status.Stored) > 0 {
			issues[id] = status
		}
	}
	return issues
}

// Callers validate the service and check account identity under configWriteMu.
// A draft can override individual fields, but only a matching account can
// supply omitted values. Ignore undeclared fields even on explicit edits.
func (a *application) accountCredentials(id string, fields service.CredentialFields, draft map[string]string, cleared map[string]bool, reuse bool) (service.Credentials, error) {
	var missing []string
	creds := fields.Scope(func(field string) string {
		if cleared[field] {
			return ""
		}
		value := strings.TrimSpace(draft[field])
		if reuse && value == "" {
			missing = append(missing, service.CredentialName(id, field))
		}
		return value
	})
	if len(missing) == 0 {
		return creds, nil
	}
	stored := a.keys.Snapshot(missing)
	if stored.Err() != nil {
		return nil, usermessage.New("无法读取系统凭证，请稍后重试")
	}
	for field, value := range creds {
		if value == "" && !cleared[field] {
			creds[field] = stored.Get(service.CredentialName(id, field))
		}
	}
	return creds, nil
}

// Only an explicit removal may leave an existing account incomplete.
// Tests and live requests always require complete credentials.
func (a *application) accountWrites(account credentialAccount, draft map[string]string, cleared map[string]bool, reuse, unchanged bool) (map[string]string, error) {
	id, fields := account.ServiceID(), account.CredentialFields()
	// Leave unchanged keys alone. New accounts must clear detached optional keys.
	writes := make(map[string]string)
	onlyRemoving := unchanged
	for _, field := range fields {
		value := strings.TrimSpace(draft[field.Name])
		if cleared[field.Name] {
			value = ""
		} else if reuse && value == "" {
			continue
		} else {
			onlyRemoving = false
		}
		writes[service.CredentialName(id, field.Name)] = value
	}
	// A restored account may lack a model or voice. Revoking its saved
	// keys should not depend on repairing those settings first.
	if onlyRemoving && len(writes) > 0 {
		return writes, nil
	}
	if err := account.Validate(); err != nil {
		return nil, err
	}
	creds, err := a.accountCredentials(id, fields, draft, cleared, reuse)
	if err != nil {
		return nil, err
	}
	if f, missing := fields.Missing(creds.Get); missing && !(reuse && fields.ClearsRequired(cleared)) {
		return nil, usermessage.New("请填写" + f.Label)
	}
	return writes, nil
}

// The caller holds configWriteMu. Restore only completed keyring writes if a
// later key or the settings file fails, so endpoints and credentials stay paired.
func (a *application) commitService(next config.Settings, saveOptions bool, credentials map[string]string) error {
	// Credential-only edits skip persistSettings and still need its read-only guard.
	if a.cfgPath == "" {
		return errSettingsReadOnly
	}
	names := slices.Sorted(maps.Keys(credentials))
	var original keys.Snapshot
	if len(names) != 0 {
		original = a.keys.Snapshot(names)
		if err := original.Err(names...); err != nil {
			return usermessage.Explain(err, "无法读取系统凭证，请检查系统凭证存储后重试")
		}
	}
	return a.writeCredentials(original, credentials, func() error {
		if saveOptions {
			return a.saveSettings(config.Normalize(next))
		}
		return nil
	})
}

var errCredentialRollback = errors.New("credential rollback incomplete")

// The caller holds configWriteMu and supplies the snapshot used to approve
// the changes, so rollback uses the same credential values.
func (a *application) writeCredentials(original keys.Snapshot, credentials map[string]string, persist func() error) error {
	var written []string
	rollback := func(err error) error {
		for _, key := range slices.Backward(written) {
			if restoreErr := a.keys.Set(key, original.Get(key)); restoreErr != nil {
				err = usermessage.Explain(errors.Join(errCredentialRollback, err, fmt.Errorf("restore previous credential: %w", restoreErr)), "部分凭证未能恢复，请检查服务配置后重试")
			}
		}
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(credentials)) {
		value := strings.TrimSpace(credentials[key])
		if value == "" && credentials[key] != "" {
			return rollback(errors.New("请输入凭证"))
		}
		if value == original.Get(key) {
			continue
		}
		if err := a.keys.Set(key, value); err != nil {
			return rollback(usermessage.Explain(err, "无法写入系统凭证，请检查系统凭证存储后重试"))
		}
		written = append(written, key)
	}
	if err := persist(); err != nil {
		return rollback(err)
	}
	// Restores and undo can replace just the secret, leaving the service
	// snapshot identical. Only committed writes invalidate ongoing requests.
	plugin.CancelCredentials(written)
	return nil
}

// Prepare once for keyless jobs. If the request needs secrets, refresh the
// settings and rebuild the plan under the same lock as the credential snapshot.
func (a *application) translationPlan(ctx context.Context, cfg *config.Settings, req translate.Request) (translate.Plan, keys.Snapshot, error) {
	var plan translate.Plan
	credentials, err := a.translationCredentials(ctx, cfg, func() []string {
		plan = translate.NewPlan(cfg.Services, a.mdict, req)
		return plan.CredentialNames()
	})
	return plan, credentials, err
}

func (a *application) translationCredentials(ctx context.Context, cfg *config.Settings, namesForSnapshot func() []string) (keys.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(namesForSnapshot()) == 0 {
		return nil, ctx.Err()
	}
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	*cfg = a.settings()
	names := namesForSnapshot()
	if len(names) == 0 || ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return a.keys.Snapshot(names), nil
}

// Credentials reports presence and enablement eligibility for one service,
// or for every service when name is empty.
func (s ConfigSvc) Credentials(name string) (settings.CredentialStatus, error) {
	a := s.app
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()

	cfg := a.settings()
	var names []string
	if name == "" {
		names = keys.ForServices(cfg.Services.IDs()...)
	} else {
		names = keys.ForServices(name)
	}
	credentials := a.keys.Snapshot(names)
	if err := credentials.Err(names...); err != nil {
		return settings.CredentialStatus{}, errors.New(translate.UserMessage(err))
	}
	status := settings.CredentialStatus{Stored: []string{}, Configured: []string{}}
	if name == "" {
		status.Configured = translate.Configured(cfg, credentials)
	} else if translate.Available(name, credentials, cfg) {
		status.Configured = []string{name}
	}
	for _, key := range names {
		if credentials.Get(key) != "" {
			status.Stored = append(status.Stored, key)
		}
	}
	return status, nil
}

// TestService returns a user-facing error, or an empty string on success.
func (s ConfigSvc) TestService(ctx context.Context, name string) string {
	var cancel context.CancelFunc
	if plugin.Lookup(name) != nil {
		ctx, cancel = plugin.WithProbeTimeout(ctx, "translate")
	} else {
		ctx, cancel = context.WithTimeout(ctx, 12*time.Second)
	}
	defer cancel()
	a := s.app
	cfg := a.settings()
	credentials, err := a.translationCredentials(ctx, &cfg, func() []string { return keys.ForServices(name) })
	if err != nil {
		return translate.UserMessage(err)
	}
	if err := ctx.Err(); err != nil {
		return translate.UserMessage(err)
	}
	return translate.UserMessage(translate.Test(ctx, name, cfg, credentials))
}

// Only built-in definitions can supply a console URL.
func (ConfigSvc) OpenKeyPage(service string) error {
	return openCredentialPage(config.TranslationDefinition(service).Console, service)
}

func openCredentialPage(page, service string) error {
	if page == "" {
		return fmt.Errorf("%s 没有需要配置的密钥", service)
	}
	err := platform.OpenInBrowser(page)
	if err != nil {
		log.Printf("open service console %s: %v", service, err)
	}
	return usermessage.Explain(err, "请检查默认浏览器设置后重试")
}

// DeeplUsage reports this month's DeepL character count and limit.
func (s ConfigSvc) DeeplUsage(ctx context.Context) (settings.DeeplUsage, error) {
	if err := ctx.Err(); err != nil {
		return settings.DeeplUsage{}, err
	}
	a := s.app
	a.configWriteMu.Lock()
	if err := ctx.Err(); err != nil {
		a.configWriteMu.Unlock()
		return settings.DeeplUsage{}, err
	}
	cfg := a.settings()
	item := cfg.Services.Find("deepl")
	if item == nil || !item.Supported() {
		a.configWriteMu.Unlock()
		return settings.DeeplUsage{}, translate.ErrNotConfigured
	}
	credentials := a.keys.Snapshot([]string{keys.DeeplKey})
	a.configWriteMu.Unlock()
	if err := credentials.Err(); err != nil {
		return settings.DeeplUsage{}, errors.New(translate.UserMessage(err))
	}
	used, limit, err := deepl.Provider{}.Usage(ctx, credentials.Get(keys.DeeplKey), item.BaseURL)
	return settings.DeeplUsage{Used: used, Limit: limit}, err
}
