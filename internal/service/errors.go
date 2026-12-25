package service

import (
	"errors"

	"sotto/internal/usermessage"
)

func UserMessage(err error) string {
	switch {
	case errors.Is(err, ErrUnsupportedDirection):
		return "不支持该翻译方向"
	case errors.Is(err, ErrQuota):
		return "本月额度已用完"
	case errors.Is(err, ErrAuth):
		return "凭证无效，请检查设置"
	case errors.Is(err, ErrAccess):
		return "请在服务商控制台开通翻译服务并检查调用权限"
	case errors.Is(err, ErrNotConfigured):
		return "未配置"
	case errors.Is(err, ErrGenerationTimeout):
		return "生成超时，请重试"
	case err == nil:
		return ""
	default:
		if message := usermessage.Text(err); message != "" {
			return message
		}
		return "翻译失败，请稍后重试"
	}
}
