package niutrans

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"sotto/internal/providers/internal/httpx"
	"sotto/internal/providers/internal/langcode"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

type Provider struct{ Client *http.Client }

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "niutrans", Name: "小牛翻译",
		Credentials: service.CredentialFields{{Name: "key", Label: "API Key", Placeholder: "小牛翻译 API Key"}},
		Console:     "https://niutrans.com/cloud/api/list",
	}
}

func (p Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	def := p.Definition()
	if !def.Credentials.Complete(conn.Credentials.Get) {
		return service.Result{}, service.ErrNotConfigured
	}
	from, to, err := langcode.ISO(def.Name, req)
	if err != nil {
		return service.Result{}, err
	}
	form := url.Values{"from": {from}, "to": {to}, "apikey": {conn.Credentials["key"]}, "src_text": {req.Text}}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.niutrans.com/NiuTransServer/translation", strings.NewReader(form.Encode()))
	if err != nil {
		return service.Result{}, fmt.Errorf("小牛翻译: %w", err)
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out struct {
		From string
		Text string      `json:"tgt_text"`
		Code json.Number `json:"error_code"`
	}
	if err := httpx.DoTranslation(p.Client, def.Name, r, &out); err != nil {
		return service.Result{}, err
	}
	switch out.Code.String() {
	case "":
		return httpx.Translation(def, out.Text, langcode.DetectedISO(out.From))
	case "10001":
		return service.Result{}, httpx.StatusError(def.Name, http.StatusTooManyRequests)
	case "13002":
		return service.Result{}, service.ErrAuth
	case "13007":
		return service.Result{}, service.ErrUnsupportedDirection
	case "13008":
		return service.Result{}, context.DeadlineExceeded
	case "13001":
		return service.Result{}, usermessage.New("请检查小牛翻译的剩余额度和访问权限")
	default:
		return service.Result{}, httpx.CodeError(def.Name, out.Code.String())
	}
}
