package chat

import (
	"encoding/json"
	"fmt"
	"net/http"

	"sotto/internal/service"
)

// ErrorMapper translates trusted business codes. Returning nil falls back to HTTP status.
type ErrorMapper func(code, kind string) error

const maxChatErrorBytes = 16 << 10

// chatResponseError maps documented codes before HTTP status: a 429 may mean
// exhausted credits rather than a temporary rate limit. Never echo messages,
// which compatible gateways may fill with credentials, input text, or HTML.
func chatResponseError(label string, classify ErrorMapper, status int, anonymous bool, body []byte) error {
	message := ""
	if anonymous {
		// Anonymous users cannot fix the gateway's model, billing, or credentials.
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			message = "暂时无法匿名访问，请稍后重试或切换翻译服务"
		}
	} else if classify != nil && len(body) <= maxChatErrorBytes {
		var envelope struct{ Error json.RawMessage }
		if json.Unmarshal(body, &envelope) == nil && len(envelope.Error) > 0 && string(envelope.Error) != "null" {
			body = envelope.Error
		}
		var detail struct {
			Code json.RawMessage
			Type string
		}
		if json.Unmarshal(body, &detail) == nil {
			var code string
			if json.Unmarshal(detail.Code, &code) != nil {
				code = string(detail.Code) // SiliconFlow also returns numeric codes.
			}
			if err := classify(code, detail.Type); err != nil {
				return fmt.Errorf("%s：%w", label, err)
			}
		}
	}
	if message == "" {
		switch {
		case status == http.StatusUnauthorized:
			return fmt.Errorf("%s：%w", label, service.ErrAuth)
		case status == http.StatusPaymentRequired && !anonymous:
			message = "账户余额不足，请前往控制台充值"
		case status == http.StatusForbidden:
			message = "无调用权限，请检查服务配置"
		case status == http.StatusTooManyRequests:
			message = "请求过于频繁，请稍后重试"
		case status >= http.StatusInternalServerError:
			message = "服务暂时不可用，请稍后重试"
		case status == http.StatusOK:
			message = "生成中断，请重试"
		default:
			message = fmt.Sprintf("请求失败（HTTP %d）", status)
		}
	}
	return fmt.Errorf("%s：%s", label, message)
}
