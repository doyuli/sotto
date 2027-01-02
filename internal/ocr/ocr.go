// Package ocr recognizes screenshots with online services or local PP-OCR/Windows.Media.Ocr on
// Windows and Vision on macOS. Engines can supply raw lines or formatted text.
package ocr

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"sotto/internal/dictionary/ecdict"
	"sotto/internal/ocr/pipeline"
)

// Text carries a recognition result. Engines with positioned lines leave
// PreserveLayout unset. Engines that know the reading order can supply final
// text (including Markdown), paragraph blocks or ordered lines without boxes.
type Text struct {
	PreserveLayout bool `json:"-"`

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

func Recognize(ctx context.Context, img image.Image) (Text, error) {
	return RecognizeWith(ctx, img, "")
}

// RecognizeWith tries the local model for an empty or supported BCP-47 language
// hint; unsupported explicit languages go directly to system OCR. The hint is
// retained for system fallback. The gate also makes cancellation responsive
// while an earlier native inference is still running.
func RecognizeWith(ctx context.Context, img image.Image, lang string) (result Text, err error) {
	return recognizeRequest(ctx, img, lang, admission, recognizeWith)
}

func recognizeRequest(ctx context.Context, img image.Image, lang string, gate chan struct{}, run recognizeFunc) (result Text, err error) {
	start := time.Now()
	defer func() {
		result.Elapsed = time.Since(start).Round(time.Millisecond).String()
		log.Print(recognitionSummary(result, err))
		if err != nil {
			log.Printf("ocr: failed attempts=%+v", result.Attempts)
		}
	}()
	if err := ctx.Err(); err != nil {
		return Text{}, err
	}
	if err := validateImage(img); err != nil {
		return Text{}, err
	}
	blank, err := solidColor(ctx, img)
	if err != nil {
		return Text{}, err
	}
	if blank {
		return Text{Selection: "solid-color"}, nil
	}
	if gate != nil {
		queued := time.Now()
		select {
		case gate <- struct{}{}:
		case <-ctx.Done():
			return Text{QueueWaitUS: time.Since(queued).Microseconds()}, ctx.Err()
		}
		defer func() { <-gate }()
		wait := time.Since(queued).Microseconds()
		defer func() { result.QueueWaitUS = wait }()
	}
	if err := ctx.Err(); err != nil {
		return Text{}, err
	}
	result, err = run(ctx, img, lang)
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
		return fmt.Errorf("%w: %dx%d", pipeline.ErrImageLimit, w, h)
	}
	return nil
}

// An engine may include both a formatted document and boxes for highlighting.
// Only run the local geometry heuristics on raw observations.
func finish(t Text) (Text, error) {
	if len(t.Lines) > pipeline.MaxLayoutLines || len(t.Blocks) > pipeline.MaxLayoutLines {
		return Text{}, fmt.Errorf("ocr layout: %w", pipeline.ErrTextLimit)
	}
	if t.PreserveLayout || (len(t.Lines) == 0 && (t.Text != "" || len(t.Blocks) > 0)) {
		text, err := providedText(t)
		if err != nil {
			return Text{}, fmt.Errorf("ocr layout: %w", err)
		}
		t.Text = text
		return t, nil
	}
	// Keep raw lines and scores intact for diagnostics.
	t.Risks = pipeline.Assess(pipeline.Result{Lines: t.Lines, Diagnostics: t.Diagnostics}).Risks
	lines := append([]pipeline.Line(nil), t.Lines...)
	for i := range lines {
		lines[i].Text = strings.ReplaceAll(cleanText(lines[i].Text), "\n", " ")
	}
	doc, err := pipeline.Layout(lines, pipeline.LayoutOptions{KnownWord: ecdict.Contains})
	if err != nil {
		return Text{}, fmt.Errorf("ocr layout: %w", err)
	}
	t.Text, t.Blocks = doc.Text, doc.Blocks
	return t, nil
}

// Preserve the most complete representation, including indentation and hard
// breaks. Ordered lines need no synthetic coordinates or confidence scores.
func providedText(t Text) (string, error) {
	var parts []string
	var sep string
	switch {
	case t.Text != "":
		parts = []string{t.Text}
	case len(t.Blocks) > 0:
		parts = make([]string, 0, 2*len(t.Blocks)-1)
		for i, block := range t.Blocks {
			if i > 0 {
				parts = append(parts, pipeline.BlockSeparator(t.Blocks[i-1].Kind, block.Kind))
			}
			parts = append(parts, block.Text)
		}
	default:
		parts, sep = make([]string, len(t.Lines)), "\n"
		for i, line := range t.Lines {
			parts[i] = line.Text
		}
	}
	size := max(0, len(parts)-1) * len(sep)
	for _, part := range parts {
		size += len(part)
		if size > pipeline.MaxLayoutBytes {
			return "", pipeline.ErrTextLimit
		}
		if !utf8.ValidString(part) {
			return "", errors.New("invalid UTF-8 text")
		}
	}
	return strings.Join(parts, sep), nil
}

// FailureFeedback explains recognition errors and whether selecting a new region can help.
func FailureFeedback(err error) (message string, retryRegion bool) {
	var online onlineError
	switch {
	case errors.As(err, &online):
		return online.Error(), false
	case errors.Is(err, context.Canceled):
		return "文字识别已取消", true
	case errors.Is(err, context.DeadlineExceeded):
		return "文字识别超时，请缩小框选范围后重试", true
	case errors.Is(err, pipeline.ErrImageLimit):
		return "图片过大，请缩小框选范围后重试", true
	case errors.Is(err, pipeline.ErrTextLimit):
		return "文字过多，请分段框选", true
	case errors.Is(err, pipeline.ErrLimit):
		return "超出单次识别上限，请分区识别", true
	case errors.Is(err, errVisionLanguage):
		return "当前 macOS OCR 不支持所选语言，请切换语言或使用自动识别", false
	case err != nil && strings.Contains(err.Error(), "language pack"):
		return "系统 OCR 语言包不可用，请在 Windows 设置中安装所需语言的文字识别功能", false
	default:
		return "文字识别失败，请重新框选或直接输入", true
	}
}
