// Package ocr recognizes screenshots locally with PP-OCR/Windows.Media.Ocr on
// Windows and Vision on macOS. All engines share one layout and text output.
package ocr

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"strings"
	"time"

	"sotto/internal/ocr/pipeline"
)

type Text struct {
	Lines       []pipeline.Line      `json:"lines"`
	Blocks      []pipeline.Block     `json:"blocks"`
	Text        string               `json:"text"`
	Engine      string               `json:"engine"`
	Elapsed     string               `json:"elapsed,omitempty"`
	Diagnostics pipeline.Diagnostics `json:"diagnostics"`
	Risks       []pipeline.Risk      `json:"risks,omitempty"`
	RetryCount  int                  `json:"retryCount"`
	Selection   string               `json:"selection,omitempty"`
	QueueWaitUS int64                `json:"queueWaitUs"`
	Attempts    []EngineAttempt      `json:"attempts,omitempty"`
	timings     EngineTimings
}

// Attempts retain both engines' costs even when fallback replaces the local
// result. They contain no recognized text or image data and are safe to log.
type EngineAttempt struct {
	Engine      string               `json:"engine"`
	ElapsedUS   int64                `json:"elapsedUs"`
	Timings     EngineTimings        `json:"timings"`
	Diagnostics pipeline.Diagnostics `json:"diagnostics"`
	Risks       []string             `json:"risks,omitempty"`
	Error       string               `json:"error,omitempty"`
}

type EngineTimings struct {
	InitializationUS   int64            `json:"initializationUs"`
	LayoutUS           int64            `json:"layoutUs"`
	SystemPreprocessUS int64            `json:"systemPreprocessUs"`
	SystemRequestUS    int64            `json:"systemRequestUs"`
	Pipeline           pipeline.Timings `json:"pipeline"`
}

var admission = make(chan struct{}, 1)
var idle = newIdleCoordinator(admission, wallIdleClock{}, configuredIdleTimeout("SOTTO_OCR_WINRT_IDLE", defaultSystemIdleTimeout), releaseIdleWinRT)

func Recognize(ctx context.Context, img image.Image) (Text, error) {
	return RecognizeWith(ctx, img, "")
}

// RecognizeWith tries the local model for an empty or supported BCP-47 language
// hint; unsupported explicit languages go directly to system OCR. The hint is
// retained for system fallback. The gate also makes cancellation responsive
// while an earlier native inference is still running.
func RecognizeWith(ctx context.Context, img image.Image, lang string) (result Text, err error) {
	return recognizeRequest(ctx, img, lang, idle, recognizeWith, winRTLoaded)
}

func recognizeRequest(ctx context.Context, img image.Image, lang string, coordinator *idleCoordinator,
	run func(context.Context, image.Image, string, *idleRequest) (Text, error), resources func() bool,
) (result Text, err error) {
	start := time.Now()
	defer func() {
		result.Elapsed = time.Since(start).Round(time.Millisecond).String()
		log.Print(recognitionSummary(result, err))
		if err != nil {
			log.Printf("ocr: failed attempts=%+v", result.Attempts)
		}
	}()
	request := coordinator.begin()
	select {
	case coordinator.admission <- struct{}{}:
	case <-ctx.Done():
		request.done(nil)
		return Text{QueueWaitUS: time.Since(start).Microseconds()}, ctx.Err()
	}
	queueWaitUS := time.Since(start).Microseconds()
	defer func() { result.QueueWaitUS = queueWaitUS }()
	defer func() {
		snapshot := resources()
		request.done(&snapshot)
	}()
	if err := ctx.Err(); err != nil {
		return Text{}, err
	}
	if err := validateImage(img); err != nil {
		return Text{}, err
	}
	result, err = run(ctx, img, lang, request)
	if cancel := ctx.Err(); cancel != nil {
		return Text{Attempts: result.Attempts}, cancel
	}
	return result, err
}
func validateImage(img image.Image) error {
	if img == nil {
		return fmt.Errorf("ocr: empty image")
	}
	b := img.Bounds()
	return validateImageSize(b.Dx(), b.Dy())
}

func validateImageSize(w, h int) error {
	if w <= 0 || h <= 0 {
		return fmt.Errorf("ocr: empty image")
	}
	c := pipeline.DefaultConfig()
	if w > c.MaxImageSide || h > c.MaxImageSide || w > c.MaxImagePixels/h {
		return fmt.Errorf("%w: image dimensions", pipeline.ErrLimit)
	}
	return nil
}

// Raw lines and scores remain available for diagnostics; only the copy passed
// to layout is cleaned. Text is always regenerated from that same layout.
func finish(t Text) (Text, error) {
	t.Risks = pipeline.Assess(pipeline.Result{Lines: t.Lines, Diagnostics: t.Diagnostics}).Risks
	lines := append([]pipeline.Line(nil), t.Lines...)
	for i := range lines {
		lines[i].Text = strings.ReplaceAll(cleanText(lines[i].Text), "\n", " ")
	}
	doc, err := pipeline.Layout(lines, pipeline.LayoutOptions{})
	if err != nil {
		return Text{}, fmt.Errorf("ocr layout: %w", err)
	}
	t.Text, t.Blocks = doc.Text, doc.Blocks
	return t, nil
}

// FailureFeedback explains recognition errors and whether selecting a new region can help.
func FailureFeedback(err error) (message string, retryRegion bool) {
	switch {
	case errors.Is(err, context.Canceled):
		return "文字识别已取消", true
	case errors.Is(err, context.DeadlineExceeded):
		return "文字识别超时，请缩小框选范围后重试", true
	case errors.Is(err, pipeline.ErrLimit):
		return "截图内容过大或文字行过长，请缩小框选范围后重试", true
	case errors.Is(err, errVisionLanguage):
		return "当前 macOS OCR 不支持所选语言，请切换语言或使用自动识别", false
	case err != nil && strings.Contains(err.Error(), "language pack"):
		return "系统 OCR 语言包不可用，请在 Windows 设置中安装所需语言的文字识别功能", false
	default:
		return "文字识别失败，请重新框选或直接输入", true
	}
}
