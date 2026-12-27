package youdao

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sotto/internal/providers/internal/speechhttp"
	"sotto/internal/service/synthesis"
	"sotto/internal/usermessage"
)

func Speech(ctx context.Context, appKey, secret string, r synthesis.Request) ([]byte, error) {
	salt := rand.Text()
	now := strconv.FormatInt(time.Now().Unix(), 10)
	form := url.Values{
		"q": {r.Text}, "appKey": {appKey}, "salt": {salt}, "curtime": {now}, "signType": {"v3"},
		"sign":      {youdaoSign(appKey, r.Text, salt, now, secret)},
		"voiceName": {r.Voice}, "format": {"mp3"}, "speed": {strconv.FormatFloat(r.Rate, 'f', -1, 64)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://openapi.youdao.com/ttsapi", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("create Youdao speech request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	data, err := speechhttp.Read(req, synthesis.MaxAudio)
	if err != nil {
		return nil, err
	}
	if len(data) > 0 && data[0] == '{' {
		return nil, usermessage.New("有道合成失败，请检查应用凭证、语音权限和音色")
	}
	return synthesis.MP3(data)
}
