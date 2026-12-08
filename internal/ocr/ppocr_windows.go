//go:build windows

package ocr

import (
	"context"
	"fmt"
	"image"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"sotto/internal/ocr/pipeline"
)

const (
	workerFlag   = "--ocr-worker"
	preparedHold = 8 * time.Second
)

// HandleWorkerCommand handles one screenshot before desktop initialization.
func HandleWorkerCommand() (bool, error) {
	if len(os.Args) != 2 || os.Args[1] != workerFlag {
		return false, nil
	}
	reply, err := runLocalPPOCR(os.Stdin)
	return true, writeWorkerReply(os.Stdout, reply, err)
}

func PrepareScreenshot() *PreparedScreenshot {
	system := winrt{command: newWinRTCommand}
	return prepareScreenshot(admission, preparedHold, startLocalPPOCR, system.recognize)
}

func WaitForScreenshotWorkers() {
	admission <- struct{}{}
	<-admission
}

func startLocalPPOCR(ctx context.Context) (recognizeFunc, <-chan struct{}, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, fmt.Errorf("ocr: find worker executable: %w", err)
	}
	cmd := exec.CommandContext(ctx, exe, workerFlag)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return startPPOCRWorker(cmd)
}

func recognizePPOCR(ctx context.Context, img image.Image, _ string) (Text, error) {
	local, _, err := startLocalPPOCR(ctx)
	if err != nil {
		return Text{}, fmt.Errorf("%w: %w", errLocalUnavailable, err)
	}
	return local(ctx, img, "")
}

func runLocalPPOCR(input io.Reader) (reply ppReply, err error) {
	start := time.Now()
	rt, err := loadORT()
	if err != nil {
		reply.InitFailed = true
		reply.InitializationUS = time.Since(start).Microseconds()
		return reply, err
	}
	defer rt.close()
	ctx := context.Background()
	r, err := newPPOCR(ctx, rt)
	reply.InitializationUS = time.Since(start).Microseconds()
	if err != nil {
		reply.InitFailed = true
		return reply, err
	}
	defer r.Close()
	img, err := readWorkerImage(input)
	if err != nil {
		return reply, fmt.Errorf("ocr: read worker image: %w", err)
	}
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
	log.Printf("ocr: local configuration shortSide=%d longSide=%d maxPixels=%d detectorThreads=%d", c.DetectorSide, c.DetectorLongSide, c.MaxDetectorPixels, threads)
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
