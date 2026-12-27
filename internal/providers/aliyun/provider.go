package aliyun

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"sotto/internal/providers/internal/httpx"
	"sotto/internal/providers/internal/langcode"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

type Provider struct{ Client *http.Client }

var languageCodes = service.LanguageCodes{
	Source: langcode.ISO("auto", "zh-HANS", "en", "ja", "ko", "fr", "de", "ru", "es", "pt", "it"),
}

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{
		ID: "aliyun", Name: "阿里云翻译", Languages: &languageCodes,
		Credentials: service.CredentialFields{
			{Name: "id", Label: "AccessKey ID", Placeholder: "AccessKey ID"},
			{Name: "secret", Label: "AccessKey Secret", Placeholder: "AccessKey Secret"},
		},
		Console: "https://mt.console.aliyun.com/",
		AddHint: "AccessKey（ID / Secret）",
		Note:    "需开通通用版翻译引擎，建议使用仅授予机器翻译权限的 RAM 用户",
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
	form := url.Values{"FormatType": {"text"}, "Scene": {"general"}, "SourceLanguage": {from}, "TargetLanguage": {to}, "SourceText": {req.Text}}.Encode()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://mt.aliyuncs.com/", strings.NewReader(form))
	if err != nil {
		return service.Result{}, fmt.Errorf("阿里云翻译: %w", err)
	}
	sign(r, form, conn.Credentials, time.Now(), rand.Text())
	resp, err := httpx.Client(p.Client).Do(r)
	if err != nil {
		return service.Result{}, fmt.Errorf("阿里云翻译: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 || resp.StatusCode == 429 {
		return service.Result{}, httpx.StatusError(def.Name, resp.StatusCode)
	}
	body, err := httpx.ReadResponse(resp.Body)
	if err != nil {
		return service.Result{}, fmt.Errorf("阿里云翻译: %w", err)
	}
	// RPC gateway failures use string codes, while TranslateGeneral returns numbers.
	var out struct {
		Code json.RawMessage
		Data struct{ Translated, DetectedLanguage string }
	}
	if err = json.Unmarshal(body, &out); err != nil {
		return service.Result{}, fmt.Errorf("阿里云翻译: %w", err)
	}
	code := strings.Trim(string(out.Code), "\"")
	switch code {
	case "InvalidAccessKeyId.NotFound", "InvalidAccessKeyId", "SignatureDoesNotMatch", "IncompleteSignature":
		return service.Result{}, service.ErrAuth
	case "Forbidden.RAM", "Forbidden", "10009", "10010":
		return service.Result{}, service.ErrAccess
	case "10013":
		return service.Result{}, usermessage.New("请检查阿里云翻译的开通状态和账户余额")
	case "10005":
		return service.Result{}, service.ErrUnsupportedDirection
	}
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == 401 {
			return service.Result{}, service.ErrAuth
		}
		if resp.StatusCode == 403 {
			return service.Result{}, service.ErrAccess
		}
		return service.Result{}, httpx.StatusError(def.Name, resp.StatusCode)
	}
	if code != "200" {
		return service.Result{}, httpx.CodeError(def.Name, code)
	}
	return httpx.Translation(def, out.Data.Translated, langcode.DetectedISO(out.Data.DetectedLanguage))
}

// TranslateGeneral uses ACS3 with a form body and an empty query string.
// Hash the exact encoded bytes sent on the wire, including escaped spaces.
func sign(r *http.Request, body string, credentials service.Credentials, now time.Time, nonce string) {
	const algorithm = "ACS3-HMAC-SHA256"
	const signed = "content-type;host;x-acs-action;x-acs-content-sha256;x-acs-date;x-acs-signature-nonce;x-acs-version"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("X-Acs-Action", "TranslateGeneral")
	r.Header.Set("X-Acs-Version", "2018-10-12")
	r.Header.Set("X-Acs-Date", now.UTC().Format(time.RFC3339))
	r.Header.Set("X-Acs-Signature-Nonce", nonce)
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	r.Header.Set("X-Acs-Content-Sha256", hash)
	var headers strings.Builder
	for _, name := range strings.Split(signed, ";") {
		value := r.Header.Get(name)
		if name == "host" {
			value = r.URL.Host
		}
		fmt.Fprintf(&headers, "%s:%s\n", name, value)
	}
	canonical := strings.Join([]string{r.Method, r.URL.Path, "", headers.String(), signed, hash}, "\n")
	mac := hmac.New(sha256.New, []byte(credentials["secret"]))
	fmt.Fprintf(mac, "%s\n%x", algorithm, sha256.Sum256([]byte(canonical)))
	r.Header.Set("Authorization", algorithm+" Credential="+credentials["id"]+",SignedHeaders="+signed+",Signature="+hex.EncodeToString(mac.Sum(nil)))
}
