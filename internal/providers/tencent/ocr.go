package tencent

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sotto/internal/cloudsign"
	"sotto/internal/ocr/pipeline"
	"sotto/internal/providers/internal/ocrwire"
	"sotto/internal/service"
	"sotto/internal/service/recognition"
)

const OCRID = "tencent"

func OCR() recognition.Provider {
	return recognition.Provider{
		Definition: recognition.Definition{
			ImageLimit: 10 << 20,
			Provider:   OCRID, Name: "腾讯云 OCR",
			Console: "https://console.cloud.tencent.com/cam/capi",
			Summary: "通用印刷体识别", Action: "GeneralBasicOCR",
			Credentials: service.CredentialFields{
				{Name: recognition.OCRAccess, Label: "SecretId"},
				{Name: recognition.OCRSecret, Label: "SecretKey"},
			},
		},
		Recognize: tencentOCR,
	}
}

func tencentOCR(ctx context.Context, req recognition.Request, conn recognition.Connection) (recognition.Result, error) {
	c, encoded := conn.Credentials, req.PNG
	const host = "ocr.tencentcloudapi.com"
	const action = "GeneralBasicOCR"
	body, _ := json.Marshal(map[string]string{"ImageBase64": encoded, "LanguageType": "auto"})
	var out struct {
		Response struct {
			Error          *struct{ Code string }
			TextDetections []struct {
				DetectedText string
				Polygon      []pipeline.Point
				ItemPolygon  ocrwire.Rect
				Confidence   *float64
			}
		}
	}
	err := ocrwire.Post(ctx, conn.Client, "https://"+host+"/", "application/json; charset=utf-8", body, func(r *http.Request) {
		now := time.Now()
		r.Header.Set("X-TC-Action", action)
		r.Header.Set("X-TC-Version", "2018-11-19")
		r.Header.Set("X-TC-Timestamp", strconv.FormatInt(now.Unix(), 10))
		r.Header.Set("Authorization", cloudsign.TC3Authorization(c[recognition.OCRAccess], c[recognition.OCRSecret], "ocr", host, action, body, now))
	}, &out)
	if err != nil {
		return recognition.Result{}, err
	}
	if e := out.Response.Error; e != nil {
		switch {
		case strings.HasPrefix(e.Code, "AuthFailure"), strings.HasPrefix(e.Code, "UnauthorizedOperation"):
			return recognition.Result{}, recognition.ErrAuth
		case strings.HasPrefix(e.Code, "RequestLimitExceeded"):
			return recognition.Result{}, recognition.ErrRate
		case strings.HasPrefix(e.Code, "LimitExceeded"), e.Code == "FailedOperation.ArrearsError":
			return recognition.Result{}, recognition.ErrQuota
		case e.Code == "FailedOperation.ImageNoText":
			return recognition.Result{}, nil
		default:
			return recognition.Result{}, recognition.ErrResponse
		}
	}
	if out.Response.TextDetections == nil {
		return recognition.Result{}, recognition.ErrResponse
	}
	var t recognition.Result
	for _, line := range out.Response.TextDetections {
		q := line.ItemPolygon.Quad()
		if len(line.Polygon) == 4 {
			copy(q[:], line.Polygon)
		}
		if line.Confidence != nil {
			*line.Confidence /= 100
		}
		t.AddLine(line.DetectedText, q, line.Confidence)
	}
	return t, nil
}
