package ocr

import (
	"context"
	_ "embed"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"net/http"
	"strings"
	"time"

	"sotto/internal/config"
	"sotto/internal/ocr/pipeline"
	js "sotto/internal/plugin"
	"sotto/internal/providers"
	plugins "sotto/internal/providers/plugin"
	"sotto/internal/service"
	"sotto/internal/service/recognition"
	"sotto/internal/usermessage"
)

type Credentials = service.Credentials
type onlineError = recognition.Error

var onlineHTTP = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Stop encoding a canceled or oversized crop before allocating a request
// body. Form providers also check the final size after URL escaping.
type cropBuffer struct {
	ctx   context.Context
	limit int
	data  strings.Builder
}

func (b *cropBuffer) Write(p []byte) (int, error) {
	if err := b.ctx.Err(); err != nil {
		return 0, err
	}
	if b.limit > 0 && b.data.Len()+len(p) > b.limit {
		return 0, pipeline.ErrImageLimit
	}
	return b.data.Write(p)
}

func encodeCrop(ctx context.Context, img image.Image, limit int) (string, error) {
	buf := cropBuffer{ctx: ctx, limit: limit}
	enc := base64.NewEncoder(base64.StdEncoding, &buf)
	err := png.Encode(enc, img)
	if err == nil {
		err = enc.Close()
	}
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case errors.Is(err, pipeline.ErrImageLimit):
		return "", pipeline.ErrImageLimit
	case err != nil:
		return "", onlineError("无法编码截图")
	}
	return buf.data.String(), nil
}

// NewOnlineScreenshot defers credential access and all network work until
// the final crop is submitted. It never starts or falls back to a local worker.
func NewOnlineScreenshot(s config.OCRService, read func(context.Context) (Credentials, error)) *Screenshot {
	engine := func(ctx context.Context, img image.Image, _ string) (Text, error) {
		if s.Validate() != nil {
			return Text{}, recognition.ErrResponse
		}

		if s.Provider == js.Provider {
			var stop func()
			ctx, stop = js.Watch(ctx, s.ID)
			defer stop()
		}
		data, err := encodeCrop(ctx, img, s.Definition().ImageLimit)
		if err != nil {
			return Text{}, err
		}
		creds, err := read(ctx)
		if err != nil {
			return Text{}, onlineError("文字识别服务已更改或缺少凭证，请检查设置")
		}
		return requestOnline(ctx, s, creds, data)
	}
	return &Screenshot{online: true, provider: s.Provider, onDemand: func(ctx context.Context, img image.Image, lang string) (Text, error) {
		result, err := runEngine(ctx, img, lang, engine)
		result.Engine = s.Provider
		return result, err
	}}
}

func requestOnline(ctx context.Context, s config.OCRService, creds Credentials, data string) (Text, error) {
	fields := s.CredentialFields()
	if !fields.Complete(creds.Get) {
		return Text{}, recognition.ErrAuth
	}
	if s.Provider == js.Provider {
		if !s.Supported() {
			return Text{}, recognition.ErrResponse
		}
		result, err := plugins.Recognize(ctx, recognition.Request{PNG: data}, recognition.Connection{Plugin: s.Plugin, Credentials: fields.Scope(creds.Get)})
		return Text{Lines: result.Lines, Text: result.Text, PreserveLayout: result.PreserveLayout}, err
	}
	for _, p := range providers.OCRProviders() {
		if p.Provider != s.Provider {
			continue
		}
		scoped := fields.Scope(creds.Get)
		req := recognition.Request{PNG: data, Prompt: s.Prompt.Recognize}
		conn := recognition.Connection{BaseURL: s.BaseURL, Model: s.Model, Credentials: scoped, Client: onlineHTTP}
		result, err := p.Recognize(ctx, req, conn)
		return Text{Lines: result.Lines, Text: result.Text, PreserveLayout: result.PreserveLayout}, err
	}
	return Text{}, recognition.ErrResponse
}

//go:embed testdata/probe.png
var samplePNG []byte

// The probe only needs a nonblank response. Skip screenshot processing and layout.
func TestService(ctx context.Context, s config.OCRService, creds Credentials) error {
	if s.Validate() != nil {
		return recognition.ErrResponse
	}
	if s.Provider == js.Provider {
		var stop func()
		ctx, stop = js.Watch(ctx, s.ID)
		defer stop()
		fields := s.CredentialFields()
		if !fields.Complete(creds.Get) {
			return recognition.ErrAuth
		}
		if handled, err := s.Plugin.Probe(ctx, "ocr", fields.Scope(creds.Get)); handled {
			if err != nil {
				return recognition.Error(usermessage.Format("插件测试失败", err))
			}
			return nil
		}
	}
	result, err := requestOnline(ctx, s, creds, base64.StdEncoding.EncodeToString(samplePNG))
	if err != nil {
		return err
	}
	// Cloud providers discard blank lines in AddLine. Vision models return plain text.
	if len(result.Lines) == 0 && strings.TrimSpace(result.Text) == "" {
		return onlineError("未识别到测试图片中的文字")
	}
	return nil
}
