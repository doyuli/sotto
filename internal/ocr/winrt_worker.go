package ocr

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"os/exec"
	"strings"
	"time"
)

const (
	startTimeout = 10 * time.Second
	askTimeout   = 15 * time.Second
)

// Each Windows OCR request owns its worker and reaps it before releasing OCR admission.
type winrt struct {
	cmd          *exec.Cmd
	stdin        io.WriteCloser
	stdout       *bufio.Reader
	maxDimension int
	command      func() *exec.Cmd
}

type readyMsg struct {
	Ready        bool   `json:"ready"`
	Error        string `json:"error"`
	MaxDimension int    `json:"maxDimension"`
}

type askMsg struct {
	OK    bool         `json:"ok"`
	Lines []systemLine `json:"lines"`
	Error string       `json:"error"`
}

func (w *winrt) recognize(ctx context.Context, img image.Image, lang string) (Text, error) {
	t := Text{Engine: "winrt"}
	defer w.stop()
	if err := ctx.Err(); err != nil {
		return Text{}, err
	}
	start := time.Now()
	err := w.ensure(ctx)
	t.timings.InitializationUS = time.Since(start).Microseconds()
	if err != nil {
		return t, err
	}
	original := img.Bounds()
	start = time.Now()
	img, err = fitSystemImage(ctx, img, w.maxDimension)
	t.timings.SystemPreprocessUS = time.Since(start).Microseconds()
	if err != nil {
		return t, err
	}
	start = time.Now()
	lines, err := w.ask(ctx, img, lang)
	t.timings.SystemRequestUS = time.Since(start).Microseconds()
	if err != nil {
		return t, err
	}
	mapped, err := systemLines(lines, original, img.Bounds())
	if err != nil {
		return t, err
	}
	t.Lines = mapped
	return t, nil
}

// Retry a broken transfer once, before a response has been received.
func (w *winrt) ask(ctx context.Context, img image.Image, lang string) ([]systemLine, error) {
	var pngBuf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&pngBuf, img); err != nil {
		return nil, fmt.Errorf("ocr: %w", err)
	}
	req, err := json.Marshal(map[string]string{
		"png":  base64.StdEncoding.EncodeToString(pngBuf.Bytes()),
		"lang": lang,
	})
	if err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := w.ensure(ctx); err != nil {
			return nil, err
		}
		if err := w.writeRequest(ctx, append(req, '\n')); err != nil {
			if attempt == 0 && ctx.Err() == nil {
				// writeRequest discarded the broken worker. Retry the transfer
				// once; never replay a request after receiving a response.
				continue
			}
			return nil, fmt.Errorf("ocr: send image: %w", err)
		}
		break
	}

	line, err := w.readLine(ctx, askTimeout)
	if err != nil {
		return nil, fmt.Errorf("ocr: %w", err)
	}
	var res askMsg
	if err := json.Unmarshal([]byte(line), &res); err != nil {
		return nil, fmt.Errorf("ocr: bad response: %w", err)
	}
	if !res.OK {
		return nil, fmt.Errorf("ocr: %s", res.Error)
	}
	return res.Lines, nil
}

// The ready message supplies the image limit before preprocessing.
func (w *winrt) ensure(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w.cmd != nil {
		return nil // already up
	}
	// One startup attempt per ensure, with no permanent failure cache. A later
	// request can recover after the environment or language packs are repaired.
	cmd := w.command()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("ocr: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("ocr: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return fmt.Errorf("ocr: %w", err)
	}
	w.cmd = cmd
	w.stdin = stdin
	w.stdout = bufio.NewReader(stdout)

	line, err := w.readLine(ctx, startTimeout)
	if err != nil {
		w.stop()
		return fmt.Errorf("ocr: engine did not start: %w", err)
	}
	var ready readyMsg
	if err := json.Unmarshal([]byte(line), &ready); err != nil {
		w.stop()
		return fmt.Errorf("ocr: bad ready line: %w", err)
	}
	if !ready.Ready {
		w.stop()
		return fmt.Errorf("ocr: %s", ready.Error)
	}
	w.maxDimension = min(maxOCRDimension, ready.MaxDimension)
	if w.maxDimension < 32 {
		w.stop()
		return fmt.Errorf("ocr: invalid system image limit")
	}
	return nil
}

// A timeout or cancellation returns to the owner, which terminates the worker.
func (w *winrt) readLine(ctx context.Context, timeout time.Duration) (string, error) {
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	stdout := w.stdout
	go func() {
		line, err := readProtocolLine(stdout)
		ch <- result{line, err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r := <-ch:
		if r.err != nil {
			return "", fmt.Errorf("engine exited: %w", r.err)
		}
		return strings.TrimRight(r.line, "\r\n"), nil
	case <-timer.C:
		return "", fmt.Errorf("timed out after %s", timeout)
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// A blocked pipe write must not hold the admission gate after cancellation.
func (w *winrt) writeRequest(ctx context.Context, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	stdin := w.stdin
	done := make(chan error, 1)
	go func() { _, err := stdin.Write(data); done <- err }()
	timer := time.NewTimer(askTimeout)
	defer timer.Stop()
	select {
	case err := <-done:
		if err != nil {
			w.stop()
		}
		return err
	case <-ctx.Done():
		w.stop()
		return ctx.Err()
	case <-timer.C:
		w.stop()
		return fmt.Errorf("image transfer timed out")
	}
}

func (w *winrt) stop() {
	if w.cmd == nil {
		return
	}
	// Killing first also unblocks a write to a worker that stopped reading.
	_ = w.cmd.Process.Kill()
	_ = w.cmd.Wait()
	w.cmd = nil
	w.stdin = nil
	w.stdout = nil
	w.maxDimension = 0
}
