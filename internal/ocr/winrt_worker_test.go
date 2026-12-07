package ocr

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"image"

	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A real pipe and child process exercise recovery without depending on OCR
// language packs or launching the desktop application on CI.
func TestWinRTProtocolWorker(t *testing.T) {
	mode := os.Getenv("SOTTO_TEST_OCR_WORKER")
	if mode == "" {
		return
	}
	if mode == "fail-start" {
		fmt.Println(`{"ready":false,"error":"language pack not available"}`)
		os.Exit(0)
	}
	if mode == "closed-input" {
		_ = os.Stdin.Close()
		fmt.Println(`{"ready":true,"maxDimension":4096}`)
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	fmt.Println(`{"ready":true,"maxDimension":4096}`)
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		if mode == "invalid-response" {
			fmt.Println("{")
			continue
		}
		if mode == "error-response" {
			fmt.Println(`{"ok":false,"error":"language pack not available"}`)
			continue
		}
		if mode == "no-response" {
			continue
		}
		fmt.Println(`{"ok":true,"lines":[{"text":"recovered","box":[0,0,1,1]}]}`)
	}
	os.Exit(0)
}

func TestWinRTRequestReapsWorker(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for _, mode := range []string{"ready", "fail-start", "invalid-response", "error-response", "ready"} {
		var cmd *exec.Cmd
		w := winrt{command: func() *exec.Cmd { cmd = workerCommand(t, mode); return cmd }}
		got, err := w.recognize(t.Context(), img, "en")
		if cmd == nil || cmd.ProcessState == nil || w.cmd != nil {
			t.Fatalf("%s worker was not reaped", mode)
		}
		if mode == "ready" {
			if err != nil || len(got.Lines) != 1 {
				t.Fatalf("success: %+v %v", got, err)
			}
		} else if err == nil {
			t.Fatalf("expected %s failure", mode)
		}
	}
}

type notifyingWorkerPipe struct {
	io.WriteCloser
	written chan struct{}
}

func (p notifyingWorkerPipe) Write(data []byte) (int, error) {
	n, err := p.WriteCloser.Write(data)
	close(p.written)
	return n, err
}

func TestWinRTInterruptedResponseReapsWorker(t *testing.T) {
	for _, mode := range []string{"cancel", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			w := winrt{command: func() *exec.Cmd { return workerCommand(t, "no-response") }}
			if err := w.ensure(ctx); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(w.stop)
			cmd := w.cmd
			written := make(chan struct{})
			w.stdin = notifyingWorkerPipe{w.stdin, written}
			want := context.Canceled
			if mode == "deadline" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, time.Second)
				defer stop()
				want = context.DeadlineExceeded
			}
			done := make(chan error, 1)
			go func() { _, err := w.recognize(ctx, image.NewRGBA(image.Rect(0, 0, 2, 2)), ""); done <- err }()
			select {
			case <-written:
			case <-ctx.Done():
				<-done
				t.Fatal("worker never received image")
			}
			if mode == "cancel" {
				cancel()
			}
			if err := <-done; !errors.Is(err, want) || cmd.ProcessState == nil || w.cmd != nil {
				t.Fatalf("interrupted fallback: %v", err)
			}
		})
	}
}

func TestWinRTCanceledBeforeStartup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	w := winrt{command: func() *exec.Cmd { t.Fatal("started worker after cancellation"); return nil }}
	if _, err := w.recognize(ctx, nil, ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func workerCommand(t *testing.T, mode string) *exec.Cmd {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestWinRTProtocolWorker$")
	cmd.Env = append(os.Environ(), "SOTTO_TEST_OCR_WORKER="+mode)
	return cmd
}

func TestWinRTStartupCanRecoverOnLaterRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	starts := 0
	w := &winrt{command: func() *exec.Cmd {
		starts++
		mode := "fail-start"
		if starts > 4 {
			mode = "ready"
		}
		return workerCommand(t, mode)
	}}
	t.Cleanup(w.stop)
	for i := 1; i <= 4; i++ {
		if err := w.ensure(ctx); err == nil || !strings.Contains(err.Error(), "language pack") || starts != i {
			t.Fatalf("startup %d: err=%v starts=%d", i, err, starts)
		}
	}
	if err := w.ensure(ctx); err != nil || starts != 5 {
		t.Fatalf("recovery: err=%v starts=%d", err, starts)
	}
}

func TestWinRTWriteRetryIsBounded(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	starts := 0
	w := &winrt{command: func() *exec.Cmd {
		starts++
		return workerCommand(t, "closed-input")
	}}
	t.Cleanup(w.stop)
	_, err := w.ask(ctx, image.NewNRGBA(image.Rect(0, 0, 2, 2)), "en")
	if err == nil || !strings.Contains(err.Error(), "send image") || starts != 2 || w.cmd != nil {
		t.Fatalf("transfer retry budget: err=%v starts=%d worker=%v", err, starts, w.cmd)
	}
}

type brokenWorkerPipe struct{ io.WriteCloser }

func (brokenWorkerPipe) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestWinRTWriteRecoveryAndCancellation(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		t.Run(fmt.Sprint(canceled), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			starts := 0
			w := &winrt{command: func() *exec.Cmd {
				starts++
				return workerCommand(t, "ready")
			}}
			t.Cleanup(w.stop)
			if err := w.ensure(ctx); err != nil {
				t.Fatal(err)
			}
			w.stdin = brokenWorkerPipe{w.stdin}
			if canceled {
				cancel()
			}
			lines, err := w.ask(ctx, image.NewNRGBA(image.Rect(0, 0, 2, 2)), "en")
			if canceled {
				if !errors.Is(err, context.Canceled) || starts != 1 {
					t.Fatalf("canceled request restarted: %v starts=%d", err, starts)
				}
			} else if err != nil || starts != 2 || len(lines) != 1 || lines[0].Text != "recovered" {
				t.Fatalf("recovery: lines=%+v err=%v starts=%d", lines, err, starts)
			}
		})
	}
}
