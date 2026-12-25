package caiyun

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"sotto/internal/langdetect"
	"sotto/internal/providers/internal/httpx"
	"sotto/internal/providers/internal/langcode"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

type Provider struct{ Client *http.Client }

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "caiyun", Name: "彩云小译", Direction: direction,
		Credentials: service.CredentialFields{{Name: "token", Label: "Token", Placeholder: "小译访问令牌"}},
		Console:     "https://platform.caiyunapp.com/",
		Note:        "支持中英、中日、中韩互译，其他已列语种仅支持译入中文",
	}
}

// Only explicit language codes are safe to check again on individual chunks.
func pair(source, target string) service.DirectionSupport {
	switch target {
	case "zh-HANS":
		if source == "" || source == "auto" {
			return service.DirectionUnknown
		}
		if source != "zh-HANS" {
			return service.DirectionSupported
		}
	case "en", "ja", "ko":
		switch source {
		case "zh-HANS":
			return service.DirectionSupported
		case "", "auto":
			return service.DirectionUnknown
		}
	}
	return service.DirectionUnsupported
}

func direction(req service.Request) service.DirectionSupport {
	support := pair(req.SourceLang, req.TargetLang)
	if support != service.DirectionUnknown || req.TargetLang == "zh-HANS" {
		return support
	}
	// A sentence containing kana can still be Japanese when it contains
	// kanji. A separate Han or Latin sentence may belong to another language,
	// so keep mixed documents eligible and leave their source on auto. Latin
	// script alone is deliberately inconclusive because it cannot distinguish
	// English from the other Latin-script languages supported by the app.
	unsupported, eligible, han := false, false, false
	for sentence := range strings.FieldsFuncSeq(req.Text, func(r rune) bool {
		return strings.ContainsRune("。！？.!?\n\r；;", r)
	}) {
		script, _ := langdetect.Detect(sentence)
		switch script {
		case "ja", "ko", "ru", "ar", "th", "he", "el":
			unsupported = true
		case "zh", "latin":
			eligible = true
			if script == "zh" {
				han = true
			}
		}
	}
	if unsupported && !eligible {
		return service.DirectionUnsupported
	}
	// Caiyun only translates Chinese into Japanese or Korean. A Latin-only
	// automatic source therefore cannot be eligible for those targets, while
	// English remains inconclusive because it is a supported source to Chinese.
	if req.TargetLang != "en" && eligible && !han && !unsupported {
		return service.DirectionUnsupported
	}
	return service.DirectionUnknown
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
	if pair(req.SourceLang, req.TargetLang) == service.DirectionUnsupported {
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
		RC     int
	}
	if err := httpx.DoTranslation(p.Client, def.Name, r, &out); err != nil {
		return service.Result{}, err
	}
	if out.RC != 0 {
		return service.Result{}, usermessage.New("彩云小译请求失败，请检查令牌和剩余额度")
	}
	return httpx.Translation(def, strings.Join(out.Target, "\n"), "")
}
