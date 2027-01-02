package ocrwire

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"sotto/internal/ocr/pipeline"
	"sotto/internal/service/recognition"
)

// Status preserves an unusual response code for operation-specific handling
// without retaining the URL, image, or response body.
type Status int

func (Status) Error() string { return recognition.ErrResponse.Error() }
func (Status) Unwrap() error { return recognition.ErrResponse }

const FormType = "application/x-www-form-urlencoded"

type Rect struct{ X, Y, Width, Height float64 }

func (r Rect) Quad() pipeline.Quad {
	return pipeline.Quad{{X: r.X, Y: r.Y}, {X: r.X + r.Width, Y: r.Y}, {X: r.X + r.Width, Y: r.Y + r.Height}, {X: r.X, Y: r.Y + r.Height}}
}

func Post(ctx context.Context, client *http.Client, endpoint, contentType string, body []byte, sign func(*http.Request), out any) error {
	return PostWithErrorMapper(ctx, client, endpoint, contentType, body, sign, out, nil)
}

// PostWithErrorMapper lets providers disambiguate HTTP failures before the
// shared status mapping. A nil result keeps the default feedback.
func PostWithErrorMapper(ctx context.Context, client *http.Client, endpoint, contentType string, body []byte, sign func(*http.Request), out any, mapError func(int, io.Reader) error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return recognition.ErrNetwork
	}
	req.Header.Set("Content-Type", contentType)
	if sign != nil {
		sign(req)
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return recognition.ErrNetwork
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && mapError != nil {
		mapped := mapError(resp.StatusCode, resp.Body)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if mapped != nil {
			return mapped
		}
	}
	switch resp.StatusCode {
	case 401, 403:
		return recognition.ErrAuth
	case 402:
		return recognition.ErrQuota
	case 413:
		return pipeline.ErrImageLimit
	case 429:
		return recognition.ErrRate
	}
	if resp.StatusCode != http.StatusOK {
		return Status(resp.StatusCode)
	}
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, out) != nil {
		return recognition.ErrResponse
	}
	return nil
}
