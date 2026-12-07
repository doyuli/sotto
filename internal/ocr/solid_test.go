package ocr

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"testing/synctest"
	"time"

	"sotto/internal/ocr/pipeline"
)

func TestSolidColorSkipsEngines(t *testing.T) {
	// An empty result from a uniform crop is conclusive, unlike a model miss.
	bounds := image.Rect(-4, 3, 32, 24)
	for name, img := range map[string]draw.Image{
		"white":       image.NewRGBA(bounds),
		"black":       image.NewNRGBA(bounds),
		"tinted crop": image.NewRGBA(image.Rect(-5, 2, 36, 28)).SubImage(bounds).(*image.RGBA),
		"wide color":  image.NewNRGBA64(bounds),
		"gray":        image.NewGray(bounds),
	} {
		t.Run(name, func(t *testing.T) {
			fill := color.Color(color.NRGBA{R: 32, G: 64, B: 96, A: 255})
			switch name {
			case "white":
				fill = color.White
			case "black":
				fill = color.Black
			}
			draw.Draw(img, bounds, image.NewUniform(fill), image.Point{}, draw.Src)
			got, err := recognizeRequest(t.Context(), img, "", make(chan struct{}, 1), func(context.Context, image.Image, string) (Text, error) {
				t.Fatal("solid crop reached OCR")
				return Text{}, nil
			})
			if err != nil || got.Text != "" || got.Selection != "solid-color" || len(got.Attempts) != 0 {
				t.Fatalf("solid crop returned %+v, %v", got, err)
			}
		})
	}
}

func TestFaintPixelStillAllowsFallback(t *testing.T) {
	// A single near-white pixel is enough to preserve fallback after a local miss.
	img := image.NewRGBA(image.Rect(0, 0, 16, 8))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	img.SetRGBA(15, 7, color.RGBA{R: 254, G: 255, B: 255, A: 255})
	got, err := recognizeRequest(t.Context(), img, "", make(chan struct{}, 1), screenshotEngines(
		func(context.Context, image.Image, string) (Text, error) { return Text{}, nil },
		func(context.Context, image.Image, string) (Text, error) {
			return Text{Engine: "winrt", Lines: []pipeline.Line{testLine("faint", 0, 0, 16, 8, -1)}}, nil
		},
	))
	if err != nil || got.Text != "faint" || got.Selection != "local-empty" || len(got.Attempts) != 2 {
		t.Fatalf("faint crop returned %+v, %v", got, err)
	}
}

func TestSolidColorDoesNotQueueBehindAnotherDrag(t *testing.T) {
	// Another drag may reserve OCR while selecting; a blank crop needs no engine.
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{}, 1)
		gate <- struct{}{}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		got, err := recognizeRequest(ctx, image.NewGray(image.Rect(0, 0, 10, 10)), "", gate, nil)
		if err != nil || got.Selection != "solid-color" || len(gate) != 1 {
			t.Fatalf("blank crop waited for or released another request: %+v, %v", got, err)
		}
	})
}
