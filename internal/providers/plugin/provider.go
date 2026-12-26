// Package plugin adapts an installed service to the ordinary dispatchers.
package plugin

import (
	"context"
	"encoding/base64"
	"errors"
	"image/png"
	"strings"

	"sotto/internal/langdetect"
	"sotto/internal/languages"
	"sotto/internal/ocr/pipeline"
	js "sotto/internal/plugin"
	"sotto/internal/service"
	"sotto/internal/service/recognition"
	"sotto/internal/usermessage"
)

type Translator struct{}

func (Translator) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{ID: js.Provider}
}

func (t Translator) Translate(ctx context.Context, r service.Request, c service.Connection) (service.Result, error) {
	return t.Stream(ctx, r, c, nil)
}

func (Translator) Stream(ctx context.Context, r service.Request, c service.Connection, emit func(service.Result)) (service.Result, error) {
	detected := r.SourceLang
	if detected == "auto" {
		_, script := langdetect.Detect(r.Text)
		if script == "zh" {
			script = "zh-HANS"
		}
		if languages.Valid(script) {
			detected = script
		}
	}
	input := map[string]any{"text": r.Text, "from": r.SourceLang, "to": r.TargetLang, "detectedFrom": detected, "detectedTo": r.TargetLang}
	res, err := c.Plugin.Run(ctx, "translate", input, c.Credentials, func(text string) {
		if emit != nil {
			emit(service.Result{Text: text})
		}
	})
	if errors.Is(err, context.DeadlineExceeded) && res.Text != "" {
		err = service.ErrGenerationTimeout
	}
	if err == js.ErrDirection {
		err = service.ErrUnsupportedDirection
	}
	if !languages.Valid(res.DetectedLang) {
		res.DetectedLang = ""
	}
	if err == nil && strings.TrimSpace(res.Text) == "" {
		err = usermessage.New("插件未返回译文")
	}
	return service.Result{Text: res.Text, DetectedLang: res.DetectedLang}, err
}

func Recognize(ctx context.Context, r recognition.Request, c recognition.Connection) (recognition.Result, error) {
	size, err := png.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(r.PNG)))
	if err != nil {
		return recognition.Result{}, recognition.ErrResponse
	}
	image := map[string]any{"base64": r.PNG, "mimeType": "image/png", "width": size.Width, "height": size.Height}
	res, err := c.Plugin.Run(ctx, "ocr", map[string]any{"image": image}, c.Credentials, nil)
	if err != nil {
		if ctx.Err() != nil {
			return recognition.Result{}, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return recognition.Result{}, recognition.Error("插件识别超时，请重试")
		}
		if msg := usermessage.Text(err); msg != "" {
			return recognition.Result{}, recognition.Error(msg)
		}
		return recognition.Result{}, recognition.ErrResponse
	}
	result := recognition.Result{Text: res.Text, PreserveLayout: res.Text != ""}
	for _, l := range res.Lines {
		result.AddLine(l.Text, quad(l.Box, size.Width, size.Height), nil)
	}
	return result, nil
}

func quad(box []float64, w, h int) pipeline.Quad {
	if len(box) == 4 {
		x, y, r, b := box[0], box[1], box[2], box[3]
		box = []float64{x, y, r, y, r, b, x, b}
	}
	var q pipeline.Quad
	if len(box) != 8 {
		return q
	}
	for i := range q {
		x, y := box[i*2], box[i*2+1]
		if x < 0 || x > float64(w) || y < 0 || y > float64(h) {
			return pipeline.Quad{}
		}
		q[i] = pipeline.Point{X: x, Y: y}
	}
	if !q.Valid() {
		q[2], q[3] = q[3], q[2]
	}
	return q
}
