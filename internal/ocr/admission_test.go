package ocr

import (
	"context"
	"errors"
	"image"
	"image/color"
	"testing"

	"sotto/internal/ocr/pipeline"
)

func TestFallbackKeepsAdmissionUntilReturn(t *testing.T) {
	// A canceled fallback still owns its child until process cleanup returns.
	gate := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.White)
	started, resume := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	local := func(context.Context, image.Image, string) (Text, error) {
		return Text{}, errors.New("local unavailable")
	}
	system := func(context.Context, image.Image, string) (Text, error) {
		close(started)
		<-resume
		return Text{Lines: []pipeline.Line{testLine("late", 0, 0, 8, 8, -1)}}, nil
	}
	go func() {
		_, err := recognizeRequest(ctx, img, "", gate, func(ctx context.Context, img image.Image, lang string) (Text, error) {
			return recognizeEngines(ctx, img, lang, local, system)
		})
		done <- err
	}()
	<-started
	cancel()
	if len(gate) != 1 {
		t.Error("fallback lost admission before cleanup")
	}
	_, err := recognizeRequest(ctx, img, "", gate, func(context.Context, image.Image, string) (Text, error) {
		t.Error("canceled queued request reached the engine")
		return Text{}, nil
	})
	if !errors.Is(err, context.Canceled) || len(gate) != 1 {
		t.Errorf("queue cancellation released another request: %v", err)
	}
	close(resume)
	if err := <-done; !errors.Is(err, context.Canceled) || len(gate) != 0 {
		t.Fatalf("late result escaped cancellation or leaked admission: %v", err)
	}
}

func TestInvalidImageReleasesAdmission(t *testing.T) {
	gate := make(chan struct{}, 1)
	_, err := recognizeRequest(t.Context(), nil, "", gate, func(context.Context, image.Image, string) (Text, error) {
		t.Fatal("empty image reached OCR")
		return Text{}, nil
	})
	if err == nil || len(gate) != 0 {
		t.Fatalf("invalid image leaked admission: %v", err)
	}
}
