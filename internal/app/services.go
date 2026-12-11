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
	if cfg.Services.GlobalTranslationInstructions == value {
		return nil
	}
	cfg.Services.GlobalTranslationInstructions = value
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
	if changes.Create {
		if name == "openai" || !config.IsOpenAICompatibleID(name) || next.Services.IsOpenAICompatible(name) {
			return settings.ServiceSaveResult{}, errors.New("无法新建此服务实例")
		}
		if strings.TrimSpace(changes.Credentials[keys.OpenAIKeyFor(name)]) == "" {
			return settings.ServiceSaveResult{}, errors.New("请输入 API Key")
		}
		next.Services.OpenAICompatible = append(next.Services.OpenAICompatible, config.OpenAIOptions{ID: name})
	} else if !next.Services.KnowsService(name) {
		return settings.ServiceSaveResult{}, errors.New("服务不存在")
	}

	if changes.Name != nil || changes.BaseURL != nil {
		opts := next.Services.OpenAIOptionsFor(name)
		if opts == nil {
			return settings.ServiceSaveResult{}, errors.New("该服务不支持修改名称或 Base URL")
		}
		if changes.Name != nil {
			opts.Name = *changes.Name
		}
		if changes.BaseURL != nil {
			opts.BaseURL = *changes.BaseURL
		}
	}
	if changes.Port != nil {
		if name != "magpie" {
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
		next.Services.Magpie.Port = port
	}
	if changes.Model != nil {
		model := next.Services.Model(name)
		if model == nil {
			return settings.ServiceSaveResult{}, errors.New("该服务不支持修改模型")
		}
		*model = strings.TrimSpace(*changes.Model)
	}
	if changes.TranslationInstructions != nil {
		if !config.SupportsTranslationInstructions(name) {
			return settings.ServiceSaveResult{}, errors.New("该服务不支持自定义翻译指令")
		}
		if next.Services.TranslationInstructions == nil {
			next.Services.TranslationInstructions = make(map[string]string)
		}
		next.Services.TranslationInstructions[name] = *changes.TranslationInstructions
	}
	allowed := keys.ForServices(name)
	for key := range changes.Credentials {
		if !slices.Contains(allowed, key) {
			return settings.ServiceSaveResult{}, errors.New("该服务不支持此凭证")
		}
		if changes.Credentials[key] == "" && slices.Contains(next.Services.Enabled, name) &&
			!slices.Contains(translate.WithoutCredential(next, key), name) {
			next.Services.Enabled = slices.DeleteFunc(next.Services.Enabled, func(enabled string) bool {
				return enabled == name
			})
		}
	}

	disabled := !slices.Equal(next.Services.Enabled, previous.Services.Enabled)
	optionsChanged := changes.Create || changes.Name != nil || changes.BaseURL != nil || changes.Port != nil || changes.Model != nil || changes.TranslationInstructions != nil
	if err := a.commitService(next, optionsChanged || disabled, changes.Credentials); err != nil {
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
	if !next.Services.KnowsService(name) || (len(allowed) == 0 && name != "magpie") {
		return errors.New("该服务不支持删除")
	}
	next.Services = next.Services.Clone()
	if name != "openai" && next.Services.IsOpenAICompatible(name) {
		next.Services.RemoveOpenAICompatible(name)
	} else {
		next.Services.Enabled = slices.DeleteFunc(next.Services.Enabled, func(id string) bool { return id == name })
		delete(next.Services.TranslationInstructions, name)
		switch name {
		case "openai":
			next.Services.OpenAI = config.OpenAIOptions{}
		case "magpie":
			next.Services.Magpie = config.MagpieOptions{}
		case "siliconflow", "zhipu":
			*next.Services.Model(name) = ""
		}
	}
	clearKeys := make(map[string]string, len(allowed))
	for _, key := range allowed {
		clearKeys[key] = ""
	}
	return a.commitService(next, true, clearKeys)
}

// The caller holds configWriteMu. Restore only completed keyring writes if a
// later key or the settings file fails, so endpoints and credentials stay paired.
func (a *application) commitService(next config.Settings, saveOptions bool, credentials map[string]string) error {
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

// The caller holds configWriteMu and supplies the snapshot used to approve
// the changes, so rollback uses the same credential values.
func (a *application) writeCredentials(original keys.Snapshot, credentials map[string]string, persist func() error) error {
	var written []string
	rollback := func(err error) error {
		for _, key := range slices.Backward(written) {
			if restoreErr := a.keys.Set(key, original.Get(key)); restoreErr != nil {
				err = usermessage.Explain(errors.Join(err, fmt.Errorf("restore previous credential: %w", restoreErr)), "部分凭证未能恢复，请检查服务配置后重试")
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
	return nil
}

// translationCredentials keeps the saved options and credentials in step for
// keyed requests. Keyless requests can use the in-memory config they already have.
func (a *application) translationCredentials(ctx context.Context, services *config.ServiceSettings, retry string) (keys.Snapshot, error) {
	if len(translationCredentialNames(*services, retry)) == 0 {
		return nil, ctx.Err()
	}

	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	*services = a.settings().Services
	names := translationCredentialNames(*services, retry)
	if len(names) == 0 {
		return nil, nil
	}
	return a.keys.Snapshot(names), nil
}

func translationCredentialNames(services config.ServiceSettings, retry string) []string {
	if retry != "" {
		return keys.ForServices(retry)
	}
	return keys.ForServices(services.Enabled...)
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
		names = keys.NamesFor(cfg.Services.OpenAICompatibleIDs()...)
	} else {
		names = keys.ForServices(name)
	}
	credentials := a.keys.Snapshot(names)
	if err := credentials.Err(names...); err != nil {
		return settings.CredentialStatus{}, errors.New(translate.UserMessage(err))
	}
	configured := translate.Configured(cfg, credentials)
	if name != "" {
		configured = slices.DeleteFunc(configured, func(service string) bool { return service != name })
	}
	status := settings.CredentialStatus{Stored: []string{}, Configured: configured}
	for _, key := range names {
		if credentials.Get(key) != "" {
			status.Stored = append(status.Stored, key)
		}
	}
	return status, nil
}

// TestService returns a user-facing error, or an empty string on success.
func (s ConfigSvc) TestService(ctx context.Context, name string) string {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	a := s.app
	cfg := a.settings()
	var credentials keys.Snapshot
	if len(keys.ForServices(name)) != 0 {
		var err error
		credentials, err = a.translationCredentials(ctx, &cfg.Services, name)
		if err != nil {
			return translate.UserMessage(err)
		}
	}
	if err := ctx.Err(); err != nil {
		return translate.UserMessage(err)
	}
	return translate.UserMessage(translate.Test(ctx, name, cfg, credentials))
}

// serviceKeyPages maps a service to the console page where its
// credentials are issued. The whitelist keeps the pages from opening
// anything but these addresses.
var serviceKeyPages = map[string]string{
	"deepl":       "https://www.deepl.com/zh/pro-api",
	"openai":      "https://platform.openai.com/api-keys",
	"siliconflow": "https://cloud.siliconflow.cn/account/ak",
	"zhipu":       "https://bigmodel.cn/usercenter/proj-mgmt/apikeys",
	"baidu":       "https://fanyi-api.baidu.com/manage/repository",
	"tencent":     "https://console.cloud.tencent.com/cam/capi",
	"youdao":      "https://ai.youdao.com/console",
	"azure":       "https://portal.azure.com/#create/Microsoft.CognitiveServicesTextTranslation",
	"volcengine":  "https://console.volcengine.com/iam/keymanage/",
}

// OpenKeyPage opens the service's credential page in the default browser.
func (ConfigSvc) OpenKeyPage(service string) error {
	if config.IsOpenAICompatibleID(service) {
		service = "openai"
	}
	page, ok := serviceKeyPages[service]
	if !ok {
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
	credentials := a.keys.Snapshot([]string{keys.DeeplKey})
	a.configWriteMu.Unlock()
	if err := credentials.Err(); err != nil {
		return settings.DeeplUsage{}, errors.New(translate.UserMessage(err))
	}
	used, limit, err := translate.DeepL{}.Usage(ctx, credentials.Get(keys.DeeplKey))
	return settings.DeeplUsage{Used: used, Limit: limit}, err
}
