package pipeline

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"time"
)

type Recognizer struct {
	det, rec Runner
	labels   []string
	config   Config
	closed   bool
}

// New takes ownership of two distinct runners on success. The caller retains
// ownership on failure and must clean up any partially initialized sessions.
func New(det, rec Runner, dictionary []byte, c Config) (*Recognizer, error) {
	if det == nil || rec == nil {
		return nil, fmt.Errorf("ocr pipeline: both runners are required")
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	labels, err := ParseDictionary(dictionary)
	if err != nil {
		return nil, err
	}
	return &Recognizer{det: det, rec: rec, labels: labels, config: c}, nil
}

// Close consumes both runners' ownership, even if one closer fails. The
// owner must serialize Close with Recognize; a closed recognizer is terminal.
func (r *Recognizer) Close() error {
	if r.closed {
		return nil
	}
	r.closed = true
	var errs []error
	for _, runner := range []struct {
		name string
		run  Runner
	}{{"detector", r.det}, {"recognizer", r.rec}} {
		if closer, ok := runner.run.(io.Closer); ok {
			if err := closer.Close(); err != nil {
				errs = append(errs, fmt.Errorf("ocr close %s: %w", runner.name, err))
			}
		}
	}
	r.det, r.rec, r.labels = nil, nil, nil
	return errors.Join(errs...)
}

// Recognize retains low-confidence lines. An error never returns a partial
// success; diagnostics accumulated before failure are still available.
func (r *Recognizer) Recognize(ctx context.Context, img image.Image) (Result, error) {
	var result Result
	if r.closed {
		return result, fmt.Errorf("ocr pipeline: recognizer closed")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	stage := time.Now()
	src, err := source(img, r.config)
	if err != nil {
		return result, fmt.Errorf("ocr input: %w", err)
	}
	input, tr, err := detectorInput(ctx, src, r.config)
	result.Timings.DetectionPreprocessUS = time.Since(stage).Microseconds()
	result.Diagnostics.DetectorWidth, result.Diagnostics.DetectorHeight = tr.width, tr.height
	if err != nil {
		return result, fmt.Errorf("ocr detection preprocessing: %w", err)
	}
	var boxes []detection
	var postErr error
	inference, err := run(ctx, r.det, input, func(out Tensor) error {
		stage := time.Now()
		var stats Diagnostics
		boxes, stats, postErr = detect(ctx, out, tr, r.config)
		result.Timings.DetectionPostprocessUS = time.Since(stage).Microseconds()
		result.Diagnostics = stats
		if postErr != nil {
			postErr = fmt.Errorf("ocr detection postprocessing: %w", postErr)
		}
		return postErr
	})
	result.Timings.DetectionInferenceUS = inference.Microseconds()
	if postErr != nil {
		return result, postErr
	}
	if err != nil {
		return result, fmt.Errorf("ocr detection inference: %w", err)
	}
	lines := make([]Line, 0, len(boxes))
	for i, box := range boxes {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		stage = time.Now()
		cropped, err := cropQuad(ctx, src, box.quad, r.config)
		result.Timings.CropUS += time.Since(stage).Microseconds()
		if err != nil {
			return result, fmt.Errorf("ocr crop %d: %w", i, err)
		}
		d, err := r.recognizeLine(ctx, cropped, &result)
		if err != nil {
			return result, fmt.Errorf("ocr recognition %d: %w", i, err)
		}
		if d.text == "" {
			result.Diagnostics.EmptyLines++
		}
		lines = append(lines, Line{Text: d.text, Quad: box.quad, Score: d.score, HasScore: true, DetectionScore: box.score, Tokens: d.tokens})
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	result.Lines = lines
	return result, nil
}

// Keep one line and its original quad for layout and image translation.
// Each inference releases its native output before the next part starts.
func (r *Recognizer) recognizeLine(ctx context.Context, img crop, result *Result) (decoded, error) {
	count, margin := recognitionParts(img.w, img.h, r.config.MaxRecWidth)
	if count > r.config.MaxCandidates-result.Diagnostics.RecognitionCalls {
		return decoded{}, fmt.Errorf("%w: recognition calls", ErrLimit)
	}
	var tokens []Token
	seam := 0
	for i := range count {
		start := i * img.w / count
		left, right := max(0, start-margin), min(img.w, (i+1)*img.w/count+margin)
		line, steps, err := r.recognizePart(ctx, img, left, right, result)
		if err != nil {
			return decoded{}, fmt.Errorf("part %d: %w", i, err)
		}
		if count == 1 {
			return line, nil
		}
		// Align each part to the previous seam so rounding in the model's
		// output width cannot accumulate across a long line.
		width := right - left
		padding := (margin*steps + width/2) / width
		part := line.tokens
		if i == 0 {
			tokens, seam = part, steps-padding
			continue
		}
		offset := seam - padding
		for j := range part {
			part[j].Step += offset
		}
		tokens = joinTokens(tokens, part, seam)
		seam = offset + steps - padding
	}
	return decodedTokens(tokens), nil
}

// Only decoded tokens and the CTC step count outlive the borrowed model output.
func (r *Recognizer) recognizePart(ctx context.Context, img crop, left, right int, result *Result) (decoded, int, error) {
	stage := time.Now()
	input, err := recognitionInput(ctx, img, left, right, r.config)
	result.Timings.RecognitionPreprocessUS += time.Since(stage).Microseconds()
	if err != nil {
		return decoded{}, 0, fmt.Errorf("preprocessing: %w", err)
	}

	result.Diagnostics.RecognitionCalls++
	var line decoded
	var steps int
	inference, err := run(ctx, r.rec, input, func(out Tensor) error {
		if len(out.Shape) != 3 || out.Shape[0] != 1 {
			return fmt.Errorf("expected [1,T,C], got %v", out.Shape)
		}
		stage := time.Now()
		lines, err := decode(ctx, out, r.labels, r.config.MaxTensorElements)
		result.Timings.DecodeUS += time.Since(stage).Microseconds()
		if err != nil {
			return fmt.Errorf("CTC: %w", err)
		}
		line, steps = lines[0], int(out.Shape[1])
		return nil
	})
	result.Timings.RecognitionInferenceUS += inference.Microseconds()
	if err != nil {
		return decoded{}, 0, fmt.Errorf("inference: %w", err)
	}
	return line, steps, nil
}

func run(ctx context.Context, r Runner, input Tensor, consume func(Tensor) error) (time.Duration, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	start := time.Now()
	var consuming time.Duration
	err := r.Run(ctx, input, func(out Tensor) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		start := time.Now()
		defer func() { consuming += time.Since(start) }()
		return consume(out)
	})
	inference := time.Since(start) - consuming
	if cancel := ctx.Err(); cancel != nil {
		return inference, cancel
	}
	return inference, err
}
