package service

import (
	"context"
	"errors"
	"fmt"
)

// Connection is a snapshot for one instance. Instructions is the effective
// template for the selected mode, after applying translation preferences.
type Connection struct {
	InstanceID, Name string
	ServiceOptions
	Mode         PromptMode
	Instructions string
	Credentials  Credentials
}

// Request carries the source and language pair for a translation run.
type Request struct {
	Text            string
	SourceLang      string // app-internal code, "auto" to detect
	TargetLang      string // app-internal code
	PreviewMDict    bool   // include copyable definitions and the first original for a result bubble
	TranslationOnly bool   // require translation without dictionary lookup
}

// Result is one service's answer. Err carries a user-facing message from
// UserMessage when the service failed.
type Result struct {
	Mode                 PromptMode       `json:"mode,omitempty"`
	Dictionary           *DictionaryEntry `json:"dictionary,omitempty"`
	MDict                *MDictResult     `json:"mdict,omitempty"`
	UnsupportedDirection bool             `json:"-"`
	Streaming            bool             `json:"streaming"` // true until the terminal result
	Service              string           `json:"service"`
	Text                 string           `json:"text"`
	DetectedLang         string           `json:"detectedLang"`
	Err                  string           `json:"err"`
}

const MaxResultBytes = 256 << 10

var ErrResultLimit = errors.New("translation result exceeds budget")

// Errors the bubble shows a message for; see UserMessage.
var (
	ErrUnsupportedDirection = errors.New("unsupported translation direction")
	ErrNotConfigured        = errors.New("service not configured")
	ErrQuota                = errors.New("quota exceeded")
	ErrAuth                 = errors.New("invalid credentials")
	ErrAccess               = errors.New("service access denied")
	ErrGenerationTimeout    = errors.New("translation generation timed out")
)

// ErrSkip indicates that a service has no result to publish for this request.
var ErrSkip = errors.New("service skipped")

// Translator is one translation service.
type Translator interface {
	Definition() ServiceDefinition
	Translate(ctx context.Context, req Request, conn Connection) (Result, error)
}

// DirectionUnknown leaves detection to the service without changing its priority.
type DirectionSupport uint8

const (
	DirectionUnknown DirectionSupport = iota
	DirectionSupported
	DirectionUnsupported
)

// StreamingTranslator optionally publishes cumulative text before completion.
// Callbacks run synchronously; the returned result settles success or failure.
type StreamingTranslator interface {
	Stream(context.Context, Request, Connection, func(Result)) (Result, error)
}

// UnsupportedLanguage reports a language the service cannot translate to.
func UnsupportedLanguage(service, code string) error {
	return fmt.Errorf("%s: 不支持的目标语言 %q: %w", service, code, ErrUnsupportedDirection)
}
