package httpx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"sotto/internal/service"
	"sotto/internal/usermessage"
)

// DoTranslation decodes successful JSON replies. Error bodies can echo
// the source text or credentials, so only use the HTTP status on failure.
func DoTranslation(client *http.Client, name string, r *http.Request, out any) error {
	resp, err := Client(client).Do(r)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			return service.ErrAuth
		}
		return StatusError(name, resp.StatusCode)
	}
	body, err := ReadResponse(resp.Body)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if err = json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func Translation(def service.ServiceDefinition, text, detected string) (service.Result, error) {
	if strings.TrimSpace(text) == "" {
		return service.Result{}, usermessage.New(def.Name + "未返回译文，请稍后重试")
	}
	return service.Result{Service: def.ID, Text: text, DetectedLang: detected}, nil
}
