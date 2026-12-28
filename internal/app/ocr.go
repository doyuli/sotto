package app

import (
	"context"
	"slices"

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

func (a *application) ocrCredentialIssues() map[string]settings.EngineCredentialStatus {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	return engineCredentialIssues(a.keys, a.settings().OCR.Services)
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

// Callers hold configWriteMu while resolving the account and its saved credentials.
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
	creds, err := a.accountCredentials(s.ID, fields, edit.Credentials, edit.Cleared, reuse)
	if err != nil {
		return nil, err
	}
	if !fields.Complete(creds.Get) {
		return nil, usermessage.New("请填写完整的文字识别服务凭证")
	}
	return creds, nil
}

func (a *application) saveOCR(edit settings.OCREdit) error {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	next := a.settings()
	next.OCR.Services = slices.Clone(next.OCR.Services)
	s := edit.Service
	idx := slices.IndexFunc(next.OCR.Services, func(item config.OCRService) bool { return item.ID == s.ID })
	reuse := idx >= 0 && next.OCR.Services[idx].CanReuseCredentials(s)
	unchanged := idx >= 0 && next.OCR.Services[idx] == s
	writes, err := a.accountWrites(s, edit.Credentials, edit.Cleared, reuse, unchanged)
	if err != nil {
		return err
	}
	if idx < 0 {
		next.OCR.Services = append(next.OCR.Services, s)
	} else {
		if next.OCR.Engine == s.ID && (!reuse || s.CredentialFields().ClearsRequired(edit.Cleared)) {
			next.OCR.Engine = config.Default().OCR.Engine
		}
		next.OCR.Services[idx] = s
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
