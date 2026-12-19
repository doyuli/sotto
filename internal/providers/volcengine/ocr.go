package volcengine

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"sotto/internal/cloudsign"
	"sotto/internal/ocr/pipeline"
	"sotto/internal/providers/internal/ocrwire"
	"sotto/internal/service"
	"sotto/internal/service/recognition"
)

const OCRID = "volcengine"

const volcLimit = 8 << 20

func OCR() recognition.Provider {
	return recognition.Provider{
		Definition: recognition.Definition{
			ImageLimit: volcLimit,
			Provider:   OCRID, Name: "火山引擎 OCR",
			Console: "https://console.volcengine.com/iam/keymanage/",
			Summary: "通用文字识别", Action: "OCRNormal",
			AddHint: "Access Key（AK / SK）",
			Credentials: service.CredentialFields{
				{Name: recognition.OCRAccess, Label: "Access Key ID"},
				{Name: recognition.OCRSecret, Label: "Secret Access Key"},
			},
		},
		Recognize: volcOCR,
	}
}

func volcOCR(ctx context.Context, req recognition.Request, conn recognition.Connection) (recognition.Result, error) {
	c, encoded := conn.Credentials, req.PNG
	const endpoint = "https://visual.volcengineapi.com/?Action=OCRNormal&Version=2020-08-26"
	body := []byte(url.Values{"image_base64": {encoded}}.Encode())
	if len(body) > volcLimit {
		return recognition.Result{}, pipeline.ErrLimit
	}
	var out struct {
		Code int
		Data struct {
			Texts    []string       `json:"line_texts"`
			Rects    []ocrwire.Rect `json:"line_rects"`
			Probs    []*float64     `json:"line_probs"`
			Polygons [][][2]float64
		}
	}
	err := ocrwire.Post(ctx, conn.Client, endpoint, ocrwire.FormType, body, func(r *http.Request) {
		cloudsign.Volcengine(r, body, c[recognition.OCRAccess], c[recognition.OCRSecret], "cv", ocrwire.FormType, time.Now())
	}, &out)
	if err != nil {
		return recognition.Result{}, err
	}
	d := out.Data
	if out.Code != 10000 || d.Texts == nil {
		return recognition.Result{}, recognition.ErrResponse
	}
	var t recognition.Result
	for i, text := range d.Texts {
		var q pipeline.Quad
		if i < len(d.Polygons) && len(d.Polygons[i]) == 4 {
			for j, xy := range d.Polygons[i] {
				q[j] = pipeline.Point{X: xy[0], Y: xy[1]}
			}
		} else if i < len(d.Rects) {
			q = d.Rects[i].Quad()
		}
		var score *float64
		if i < len(d.Probs) {
			score = d.Probs[i]
		}
		t.AddLine(text, q, score)
	}
	return t, nil
}
