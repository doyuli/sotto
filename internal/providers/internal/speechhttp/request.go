// Package speechhttp bounds requests carrying private text and credentials.
package speechhttp

import (
	"fmt"
	"io"
	"net/http"
	"time"

	"sotto/internal/service/synthesis"
	"sotto/internal/usermessage"
)

func MP3(req *http.Request) ([]byte, error) {
	data, err := Read(req, synthesis.MaxAudio)
	if err != nil {
		return nil, err
	}
	return synthesis.MP3(data)
}

func Read(req *http.Request, limit int64) ([]byte, error) {
	return Decode(req, limit, func(body io.Reader) ([]byte, error) {
		data, err := io.ReadAll(body)
		if err != nil {
			return nil, usermessage.Explain(err, "语音下载失败，请稍后重试")
		}
		return data, nil
	})
}

var client = &http.Client{
	Timeout:       45 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Decode keeps the wire limit and redirect policy identical for binary
// responses and providers whose protocol delivers a stream of JSON events.
func Decode(req *http.Request, limit int64, decode func(io.Reader) ([]byte, error)) ([]byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, usermessage.Explain(err, "无法连接语音服务，请检查网络和地址")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 401, 403:
		return nil, usermessage.New("请检查服务凭证和模型权限")
	case 429:
		return nil, usermessage.New("请求过于频繁或服务额度不足")
	case 400, 422:
		return nil, usermessage.New("请检查语音模型、音色和语速")
	default:
		return nil, usermessage.New(fmt.Sprintf("语音服务返回 HTTP %d，请检查服务地址", resp.StatusCode))
	}

	reader := &io.LimitedReader{R: resp.Body, N: limit + 1}
	data, err := decode(reader)
	if reader.N == 0 {
		return nil, usermessage.New("语音文件过大")
	}
	return data, err
}
