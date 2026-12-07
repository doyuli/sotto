//go:build windows

package ocr

import (
	"context"
	"fmt"
	"image"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"sotto/internal/ocr/pipeline"
)

const workerFlag = "--ocr-worker"

// HandleWorkerCommand handles one screenshot before desktop initialization.
func HandleWorkerCommand() (bool, error) {
	if len(os.Args) != 2 || os.Args[1] != workerFlag {
		return false, nil
	}
	return true, servePPOCR(os.Stdin, os.Stdout, runLocalPPOCR)
}

func recognizePPOCR(ctx context.Context, img image.Image, _ string) (Text, error) {
	if err := ctx.Err(); err != nil {
		return Text{}, err
	}
	exe, err := os.Executable()
	if err != nil {
		return Text{}, fmt.Errorf("ocr: find worker executable: %w", err)
	}
	cmd := exec.CommandContext(ctx, exe, workerFlag)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return callPPOCRWorker(ctx, cmd, img)
}

func runLocalPPOCR(img image.Image) (reply ppReply, err error) {
	start := time.Now()
	rt, err := loadORT()
	if err != nil {
		reply.InitializationUS = time.Since(start).Microseconds()
		return reply, err
	}
	defer rt.close()
	ctx := context.Background()
	r, err := newPPOCR(ctx, rt)
	reply.InitializationUS = time.Since(start).Microseconds()
	if err != nil {
		return reply, err
	}
	defer r.Close()
	reply.Result, err = r.Recognize(ctx, img)
	return reply, err
}

func newPPOCR(ctx context.Context, rt *ortRuntime) (*pipeline.Recognizer, error) {
	c, err := detectorConfig(os.Getenv("SOTTO_OCR_PROFILE"))
	if err != nil {
		return nil, err
	}
	threads, err := detectorThreads(os.Getenv("SOTTO_OCR_DETECTOR_THREADS"), runtime.NumCPU())
	if err != nil {
		return nil, err
	}
	log.Printf("ocr: local configuration shortSide=%d longSide=%d roundUp=%t maxPixels=%d detectorThreads=%d", c.DetectorSide, c.DetectorLongSide, c.DetectorRoundUp, c.MaxDetectorPixels, threads)
	m, err := readManifest()
	if err != nil {
		return nil, err
	}
	dir, _ := ocrResourcePaths()
	for _, asset := range m.Assets {
		if err := verifyAsset(ctx, dir, asset); err != nil {
			return nil, err
		}
	}
	dictionary, err := os.ReadFile(filepath.Join(dir, m.Dictionary.File))
	if err != nil {
		return nil, fmt.Errorf("ocr: read dictionary: %w", err)
	}
	det, err := rt.newSession(dir, m.Models[0], ortSessionConfig{threads: threads, shrinkArena: true})
	if err != nil {
		return nil, err
	}
	rec, err := rt.newSession(dir, m.Models[1], ortSessionConfig{threads: 2})
	if err != nil {
		_ = det.Close()
		return nil, err
	}
	r, err := pipeline.New(det, rec, dictionary, c)
	if err != nil {
		_ = det.Close()
		_ = rec.Close()
		return nil, err
	}
	return r, nil
}
