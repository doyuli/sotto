package baidu

import (
	"context"
	"net/http"
	"net/url"

	"sotto/internal/ocr/pipeline"
	"sotto/internal/providers/internal/ocrwire"
	"sotto/internal/service"
	"sotto/internal/service/recognition"
)

const OCRID = "baidu"

const baiduLimit = 4 << 20

func OCR() recognition.Provider {
	return recognition.Provider{
		Definition: recognition.Definition{
			ImageLimit: baiduLimit,
			Provider:   OCRID, Name: "百度 OCR",
			Console: "https://console.bce.baidu.com/ai/#/ai/ocr/app/list",
			Summary: "通用文字识别（标准含位置版）",
			Credentials: service.CredentialFields{
				{Name: recognition.OCRAccess, Label: "API Key"},
				{Name: recognition.OCRSecret, Label: "Secret Key"},
			},
		},
		Recognize: baiduOCR,
	}
}

func baiduOCR(ctx context.Context, req recognition.Request, conn recognition.Connection) (recognition.Result, error) {
	c, encoded := conn.Credentials, req.PNG
	image := []byte(url.Values{"image": {encoded}, "probability": {"true"}}.Encode())
	if len(image) > baiduLimit {
		return recognition.Result{}, pipeline.ErrImageLimit
	}
	const host = "https://aip.baidubce.com"
	auth := url.Values{"grant_type": {"client_credentials"}, "client_id": {c[recognition.OCRAccess]}, "client_secret": {c[recognition.OCRSecret]}}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := ocrwire.Post(ctx, conn.Client, host+"/oauth/2.0/token", ocrwire.FormType, []byte(auth.Encode()), nil, &token); err != nil {
		if err == ocrwire.Status(http.StatusBadRequest) {
			return recognition.Result{}, recognition.ErrAuth
		}
		return recognition.Result{}, err
	}
	if token.AccessToken == "" {
		return recognition.Result{}, recognition.ErrAuth
	}
	var out struct {
		Code  int `json:"error_code"`
		Words []struct {
			Words       string
			Location    struct{ Left, Top, Width, Height float64 }
			Probability struct{ Average *float64 }
		} `json:"words_result"`
	}
	err := ocrwire.Post(ctx, conn.Client, host+"/rest/2.0/ocr/v1/general?access_token="+url.QueryEscape(token.AccessToken), ocrwire.FormType, image, nil, &out)
	if err != nil {
		return recognition.Result{}, err
	}
	switch out.Code {
	case 0:
		if out.Words == nil {
			return recognition.Result{}, recognition.ErrResponse
		}
	case 6, 100, 110, 111:
		return recognition.Result{}, recognition.ErrAuth
	case 17, 19:
		return recognition.Result{}, recognition.ErrQuota
	case 18:
		return recognition.Result{}, recognition.ErrRate
	case 216202:
		return recognition.Result{}, pipeline.ErrImageLimit
	default:
		return recognition.Result{}, recognition.ErrResponse
	}
	var t recognition.Result
	for _, w := range out.Words {
		l := w.Location
		t.AddLine(w.Words, ocrwire.Rect{X: l.Left, Y: l.Top, Width: l.Width, Height: l.Height}.Quad(), w.Probability.Average)
	}
	return t, nil
}
