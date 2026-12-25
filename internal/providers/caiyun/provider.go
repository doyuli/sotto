package caiyun

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"sotto/internal/providers/internal/httpx"
	"sotto/internal/providers/internal/langcode"
	"sotto/internal/service"
)

type Provider struct{ Client *http.Client }

var languageCodes = service.LanguageCodes{
	Source: langcode.ISO("auto", "zh-HANS", "en", "ja", "ko", "fr", "de", "ru", "es", "pt", "it"),
	Target: langcode.ISO("zh-HANS", "en", "ja", "ko"),
	// Let Caiyun detect mixed text. Explicit pairs must include Chinese.
	AllowPair: func(source, target string) bool {
		return source == "auto" || (source != target && (source == "zh-HANS" || target == "zh-HANS"))
	},
}

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "caiyun", Name: "彩云小译", Languages: &languageCodes,
		Credentials: service.CredentialFields{{Name: "token", Label: "Token", Placeholder: "小译访问令牌"}},
		Console:     "https://platform.caiyunapp.com/",
		Note:        "支持中英、中日、中韩互译，其他已列语种仅支持译入中文",
	}
}

func (p Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	def := p.Definition()
	if !def.Credentials.Complete(conn.Credentials.Get) {
		return service.Result{}, service.ErrNotConfigured
	}
	from, to, ok := def.Languages.Resolve(req.SourceLang, req.TargetLang)
	if !ok {
		return service.Result{}, service.ErrUnsupportedDirection
	}
	payload := map[string]any{"source": []string{req.Text}, "trans_type": from + "2" + to, "detect": from == "auto"}
	data, err := json.Marshal(payload)
	if err != nil {
		return service.Result{}, fmt.Errorf("彩云小译: %w", err)
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.interpreter.caiyunai.com/v1/translator", bytes.NewReader(data))
	if err != nil {
		return service.Result{}, fmt.Errorf("彩云小译: %w", err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Authorization", "token "+conn.Credentials["token"])
	var out struct {
		Target []string
		RC     json.Number
	}
	if err := httpx.DoTranslation(p.Client, def.Name, r, &out); err != nil {
		return service.Result{}, err
	}
	if out.RC != "" && out.RC != "0" {
		return service.Result{}, httpx.CodeError(def.Name, out.RC.String())
	}
	return httpx.Translation(def, strings.Join(out.Target, "\n"), "")
}
