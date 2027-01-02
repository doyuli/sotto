package ocr

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"

	"sotto/internal/ocr/pipeline"
)

func TestWorkerImageRoundTrip(t *testing.T) {
	// A subimage inherits stride and trailing pixels from the whole display.
	parent := image.NewRGBA(image.Rect(-4, 3, 8, 12))
	nrgba := image.NewNRGBA(parent.Rect)
	wide := image.NewRGBA64(parent.Rect)
	for y := parent.Rect.Min.Y; y < parent.Rect.Max.Y; y++ {
		for x := parent.Rect.Min.X; x < parent.Rect.Max.X; x++ {
			c := color.NRGBA64{R: uint16(x+8) * 1231, G: uint16(y) * 321, B: 12345, A: 34219}
			parent.Set(x, y, c)
			nrgba.Set(x, y, c)
			wide.Set(x, y, c)
		}
	}
	b := image.Rect(-2, 5, 4, 8)
	for _, src := range []image.Image{parent.SubImage(b), nrgba.SubImage(b), wide.SubImage(b), struct{ image.Image }{wide.SubImage(b)}} {
		stream, err := workerImageReader(context.Background(), src)
		if err != nil {
			t.Fatal(err)
		}
		got, err := readWorkerImage(stream)
		if err != nil {
			t.Fatal(err)
		}
		if got.Bounds().Size() != b.Size() {
			t.Fatal(got.Bounds())
		}
		for y := range b.Dy() {
			for x := range b.Dx() {
				want := src.At(b.Min.X+x, b.Min.Y+y)
				if got.At(x, y) != want {
					t.Fatalf("%T pixel (%d,%d): got %v, want %v", src, x, y, got.At(x, y), want)
				}
			}
		}
		if rest, err := io.ReadAll(stream); err != nil || len(rest) != 0 {
			t.Fatal("crop included unrelated display pixels")
		}
	}
}

func TestWorkerRejectsInvalidFrameBeforeInference(t *testing.T) {
	for _, tc := range []struct {
		format byte
		w, h   uint32
	}{{workerRGBA, 0, 2}, {workerRGBA, 8192, 8192}, {255, 1, 1}, {workerRGBA, 8, 4}} {
		var wire bytes.Buffer
		wire.WriteByte(tc.format)
		if err := binary.Write(&wire, binary.LittleEndian, [2]uint32{tc.w, tc.h}); err != nil {
			t.Fatal(err)
		}
		_, err := readWorkerImage(&wire)
		if err == nil {
			t.Fatal("accepted invalid frame")
		}
	}
}

func TestWorkerPreservesLimitReason(t *testing.T) {
	// The worker previously reduced all resource failures to a boolean.
	for _, cause := range []error{pipeline.ErrImageLimit, pipeline.ErrTextLimit, pipeline.ErrLimit} {
		var wire bytes.Buffer
		if err := writeWorkerReply(&wire, ppReply{}, fmt.Errorf("worker: %w", cause)); err != nil {
			t.Fatal(err)
		}
		_, err := decodeWorkerReply(Text{}, wire.Bytes())
		want, _ := FailureFeedback(cause)
		if msg, retry := FailureFeedback(err); !errors.Is(err, cause) || !retry || msg != want {
			t.Fatalf("lost %v across worker boundary: %v, feedback=%q", cause, err, msg)
		}
	}
}

func TestOneShotWorkerProcess(t *testing.T) {
	mode := os.Getenv("SOTTO_TEST_ONE_SHOT_OCR")
	if mode == "" {
		return
	}
	// Keep the helper alive until the parent cancels, with a failsafe for a broken test.
	waitForKill := func() { fmt.Fprint(os.Stderr, "!"); <-time.After(time.Minute); os.Exit(4) }
	if mode == "blocked-input" {
		waitForKill()
	}
	if mode == "crash" {
		os.Exit(2)
	}
	if mode == "malformed" {
		fmt.Fprint(os.Stdout, "{")
		os.Exit(0)
	}
	if mode == "missing-model" {
		if err := writeWorkerReply(os.Stdout, ppReply{InitializationUS: 42, InitFailed: true}, errors.New("missing model")); err != nil {
			os.Exit(3)
		}
		os.Exit(0)
	}
	img, err := readWorkerImage(os.Stdin)
	if err != nil {
		os.Exit(3)
	}
	reply := ppReply{InitializationUS: 42, Result: pipeline.Result{Timings: pipeline.Timings{CropUS: 17}}}
	switch mode {
	case "limit":
		err = fmt.Errorf("fixture: %w", pipeline.ErrLimit)
	case "wait":
		waitForKill()
	default:
		reply.Result.Lines = []pipeline.Line{{Text: img.Bounds().String()}}
	}
	if err := writeWorkerReply(os.Stdout, reply, err); err != nil {
		os.Exit(3)
	}
	os.Exit(0)
}

func TestOneShotWorkerFailureAndRecovery(t *testing.T) {
	// Each completed attempt must be reaped before fallback or the next screenshot.
	for _, mode := range []string{"crash", "malformed", "limit", "ok", "ok"} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOneShotWorkerProcess$")
		cmd.Env = append(os.Environ(), "SOTTO_TEST_ONE_SHOT_OCR="+mode)
		local, _, err := startPPOCRWorker(cmd)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		got, err := local(ctx, image.NewRGBA(image.Rect(0, 0, 4, 3)), "")
		cancel()
		if cmd.ProcessState == nil {
			t.Fatal("worker was not reaped")
		}
		if mode == "ok" {
			if err != nil || len(got.Lines) != 1 || got.Lines[0].Text != "(0,0)-(4,3)" || got.timings.Pipeline.CropUS != 17 || got.timings.InitializationUS != 42 {
				t.Fatalf("response lost data: %+v, %v", got, err)
			}
		} else if err == nil || errors.Is(err, errLocalUnavailable) || errors.Is(err, pipeline.ErrLimit) != (mode == "limit") {
			t.Fatalf("%s: %v", mode, err)
		}
	}
}

func TestCancelOneShotWorkerReapsProcess(t *testing.T) {
	// Killing a blocked writer and killing a worker in inference must both
	// return the admission gate only after the child has exited.
	for _, mode := range []string{"blocked-input", "wait"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOneShotWorkerProcess$")
			cmd.Env = append(os.Environ(), "SOTTO_TEST_ONE_SHOT_OCR="+mode)
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			cmd.Stderr = writer
			local, _, err := startPPOCRWorker(cmd)
			if err != nil {
				writer.Close()
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := local(ctx, image.NewRGBA(image.Rect(0, 0, 1024, 1024)), "")
				writer.Close()
				done <- err
			}()
			var ready [1]byte
			if _, err := io.ReadFull(reader, ready[:]); err != nil || ready[0] != '!' {
				t.Fatalf("worker failed to start inference: %v", err)
			}
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) || cmd.ProcessState == nil {
				t.Fatalf("worker survived cancellation: %v", err)
			}
		})
	}
}

func TestWorkerExitBeforeCrop(t *testing.T) {
	// Preparation can fail or be canceled before the caller even has pixels.
	for _, mode := range []string{"blocked-input", "missing-model"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOneShotWorkerProcess$")
			cmd.Env = append(os.Environ(), "SOTTO_TEST_ONE_SHOT_OCR="+mode)
			local, exited, err := startPPOCRWorker(cmd)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "blocked-input" {
				cancel()
			}
			<-exited
			if mode == "missing-model" {
				got, err := local(ctx, nil, "")
				if !errors.Is(err, errLocalUnavailable) || got.timings.InitializationUS != 42 {
					t.Fatalf("lost initialization failure before image transfer: %+v, %v", got, err)
				}
			}
			if cmd.ProcessState == nil {
				t.Fatal("prepared worker was not reaped")
			}
		})
	}
}
