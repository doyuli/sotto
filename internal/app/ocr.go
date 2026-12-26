package app

import (
	"context"
	"slices"
	"strings"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/ocr"
	"sotto/internal/plugin"
	"sotto/internal/ui/settings"
	"sotto/internal/usermessage"
)

func (ConfigSvc) OpenOCRKeyPage(provider string) error {
	return openCredentialPage(config.OCRService{Provider: provider}.Definition().Console, provider)
}

// Read each account independently so a locked entry doesn't hide other engines.
// Only the status, never the credential values, reaches the settings view.
func (a *application) ocrCredentialIssues() map[string]string {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	issues := make(map[string]string)
	for _, s := range a.settings().OCR.Services {
		if s.CredentialFields().Complete(nil) || s.Validate() != nil {
			continue
		}
		names := keys.ForOCR(s)
		stored := a.keys.Snapshot(names)
		if stored.Err() != nil {
			issues[s.ID] = "暂时无法读取系统凭证，请稍后重试"
		} else if !s.Complete(stored.Get) {
			issues[s.ID] = "待配置，缺少服务凭证"
		}
	}
	return issues
}

func (a *application) screenshotEngine(cfg config.OCRSettings) *ocr.Screenshot {
	service, ok := cfg.Find(cfg.Engine)
	if !ok {
		return ocr.NewScreenshot(cfg.Engine)
	}
	return ocr.NewOnlineScreenshot(service, func(ctx context.Context) (ocr.Credentials, error) {
		a.configWriteMu.Lock()
		defer a.configWriteMu.Unlock()
		current := a.settings().OCR
		// A selection can outlive an engine switch, deletion or endpoint edit.
		selected, ok := current.Find(current.Engine)
		if service.Provider == plugin.Provider {
			selected.Name = service.Name
		}
		if !ok || selected != service {
			return nil, usermessage.New("文字识别服务已更改")
		}
		return a.ocrCredentials(ctx, settings.OCREdit{Service: service})
	})
}

// The caller holds configWriteMu. Built-in endpoint changes and different
// plugin packages must not inherit stored credentials.
func (a *application) ocrCredentials(ctx context.Context, edit settings.OCREdit) (ocr.Credentials, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := edit.Service
	if err := s.Validate(); err != nil {
		return nil, err
	}
	old, exists := a.settings().OCR.Find(s.ID)
	reuse := exists && old.CanReuseCredentials(s)
	fields := s.CredentialFields()
	creds := make(ocr.Credentials, len(fields))
	var missing []string
	for _, f := range fields {
		value := strings.TrimSpace(edit.Credentials[f.Name])
		if value == "" && reuse {
			missing = append(missing, s.CredentialName(f.Name))
		}
		creds[f.Name] = value
	}
	if len(missing) > 0 {
		stored := a.keys.Snapshot(missing)
		if stored.Err() != nil {
			return nil, usermessage.New("无法读取系统凭证，请稍后重试")
		}
		for _, f := range fields {
			if creds[f.Name] == "" {
				creds[f.Name] = stored.Get(s.CredentialName(f.Name))
			}
		}
	}
	if !fields.Complete(func(name string) string { return creds[name] }) {
		if exists && !reuse {
			if !s.Plugin.IsZero() {
				return nil, usermessage.New("插件配置已更改，请重新填写必填凭证")
			}
			return nil, usermessage.New("更改地址后请重新输入 API Key")
		}
		return nil, usermessage.New("请填写完整的文字识别服务凭证")
	}
	return creds, nil
}

func (a *application) saveOCR(edit settings.OCREdit) error {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	creds, err := a.ocrCredentials(context.Background(), edit)
	if err != nil {
		return err
	}
	next := a.settings()
	next.OCR.Services = slices.Clone(next.OCR.Services)
	s := edit.Service
	idx := slices.IndexFunc(next.OCR.Services, func(item config.OCRService) bool { return item.ID == s.ID })
	reuse := idx >= 0 && next.OCR.Services[idx].CanReuseCredentials(s)
	if p := s.Plugin.Package("ocr"); p != nil {
		var before plugin.Values
		if idx >= 0 {
			before = next.OCR.Services[idx].Plugin.Data().Values
		}
		if err := addPluginOrigins(&next, p, p.EditedEndpoints(before, s.Plugin.Data().Values)...); err != nil {
			return err
		}
	}
	if idx < 0 {
		next.OCR.Services = append(next.OCR.Services, s)
	} else {
		if next.OCR.Engine == s.ID && !reuse {
			next.OCR.Engine = config.Default().OCR.Engine
		}
		next.OCR.Services[idx] = s
	}
	// Omitted fields reuse saved credentials without writing a snapshot back
	// over newer keyring values. A different account must clear any old local key.
	writes := map[string]string{}
	for _, f := range s.CredentialFields() {
		if !reuse || strings.TrimSpace(edit.Credentials[f.Name]) != "" {
			writes[s.CredentialName(f.Name)] = creds[f.Name]
		}
	}
	return a.commitService(next, true, writes)
}

func (a *application) deleteOCR(id string) error {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	next := a.settings().Clone()
	s, ok := next.OCR.Find(id)
	if !ok {
		return usermessage.New("文字识别服务不存在")
	}
	next.OCR.Services = slices.DeleteFunc(next.OCR.Services, func(item config.OCRService) bool { return item.ID == id })
	clearKeys := map[string]string{}
	for _, name := range keys.ForOCR(s) {
		clearKeys[name] = ""
	}
	return a.commitService(next, true, clearKeys)
}

func (a *application) testOCR(ctx context.Context, edit settings.OCREdit) error {
	var cancel context.CancelFunc
	if edit.Service.Provider == plugin.Provider {
		ctx, cancel = plugin.WithProbeTimeout(ctx, "ocr")
	} else {
		ctx, cancel = context.WithTimeout(ctx, ocr.RecognitionTimeout(edit.Service.Provider))
	}
	defer cancel()
	a.configWriteMu.Lock()
	if p := edit.Service.Plugin.Package("ocr"); p != nil {
		old, _ := a.settings().OCR.Find(edit.Service.ID)
		ctx = p.WithDraftEndpoints(ctx, old.Plugin.Data().Values, edit.Service.Plugin.Data().Values)
	}
	creds, err := a.ocrCredentials(ctx, edit)
	a.configWriteMu.Unlock()
	if err != nil {
		return err
	}
	if err := ocr.TestService(ctx, edit.Service, creds); err != nil {
		msg, _ := ocr.FailureFeedback(err)
		return usermessage.New(msg)
	}
	return nil
}
