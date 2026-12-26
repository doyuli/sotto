// Package recognition defines online OCR independently of screenshot scheduling.
package recognition

import (
	"context"
	"net/http"
	"strings"

	"sotto/internal/ocr/pipeline"
	"sotto/internal/plugin"
	"sotto/internal/service"
)

const (
	OCRSecret = "secret"
	OCRAccess = "access"
)

// OCR credentials use provider-local field names. Only the keyring boundary
// prefixes them with the instance ID, keeping translation accounts separate.
type Definition struct {
	Provider, Name, Console        string
	Summary, Action, AddHint       string
	Vision                         bool
	InstancePrefix, DefaultBaseURL string
	Credentials                    service.CredentialFields
	ImageLimit                     int
	LocalOptional                  string
}

type Request struct {
	PNG    string // base64 encoded final crop or probe
	Prompt string
}

type Connection struct {
	Plugin         plugin.Binding
	BaseURL, Model string
	Credentials    service.Credentials
	Client         *http.Client
}

type Result struct {
	Text           string
	Lines          []pipeline.Line
	PreserveLayout bool
}

// Online providers all have one operation. Keep the function and its
// declaration together without requiring a separate receiver for each.
type Provider struct {
	Definition
	Recognize func(context.Context, Request, Connection) (Result, error)
}

// Only fixed messages may cross the online boundary. HTTP errors can contain
// access tokens in URLs and provider responses can echo the submitted image.
type Error string

func (e Error) Error() string { return string(e) }

const (
	ErrAuth     Error = "请检查文字识别服务的凭证和访问权限"
	ErrNetwork  Error = "无法连接文字识别服务，请检查网络和服务地址"
	ErrResponse Error = "文字识别服务返回异常，请检查服务配置或稍后重试"
	ErrQuota    Error = "文字识别额度不足，请检查账户余额或配额"
	ErrRate     Error = "文字识别请求过于频繁，请稍后重试"
	ErrModel    Error = "请检查接口地址和模型名称，确认模型支持图片输入"
)

// Mixing positioned and unpositioned lines can silently drop text during
// layout. Keep provider order for the whole response if any box is missing.
func (t *Result) AddLine(text string, q pipeline.Quad, score *float64) {
	if strings.TrimSpace(text) == "" {
		return
	}
	line := pipeline.Line{Text: text, Quad: q}
	if !q.Valid() {
		t.PreserveLayout = true
	}
	if score != nil && *score >= 0 && *score <= 1 {
		line.Score = *score
		line.HasScore = true
	}
	t.Lines = append(t.Lines, line)
}
