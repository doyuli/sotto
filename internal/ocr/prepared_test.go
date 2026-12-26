package ocr

import (
	"context"
	"errors"
	"image"
	"image/color"
	"testing"
	"testing/synctest"
	"time"

	"sotto/internal/config"
	"sotto/internal/ocr/pipeline"
)

func prepareScreenshot(gate chan struct{}, hold time.Duration, start prepareWorker, system recognizeFunc) *Screenshot {
	shot := windowsScreenshot(config.EnginePPOCR, nil, system, start)
	shot.prepare(gate, hold)
	return shot
}

func TestPreparedScreenshotKeepsAdmissionUntilReaped(t *testing.T) {
	// Canceling a drag must not let another OCR process overlap its cleanup.
	synctest.Test(t, func(t *testing.T) {
		for _, expire := range []bool{false, true} {
			gate := make(chan struct{}, 1)
			exited := make(chan struct{})
			canceled := make(chan struct{})
			start := func(ctx context.Context) (recognizeFunc, <-chan struct{}, error) {
				go func() { <-ctx.Done(); close(canceled) }()
				return nil, exited, nil
			}
			prepared := prepareScreenshot(gate, time.Second, start, nil)
			if retry := prepareScreenshot(gate, time.Second, start, nil); retry.done != nil {
				t.Fatal("overlapping drag started a second worker")
			}
			synctest.Wait()
			if !expire {
				prepared.Cancel()
			}
			<-canceled
			if len(gate) != 1 {
				t.Fatal("cleanup lost admission before process exit")
			}
			close(exited)
			<-prepared.done
			if len(gate) != 0 {
				t.Fatal("exited worker retained admission")
			}
		}
	})
}

func TestPreparedScreenshotQuickSubmitUsesSameWorker(t *testing.T) {
	// Mouse-up can race process creation; the crop must still use that worker.
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{}, 1)
		starting, resume, exited := make(chan struct{}), make(chan struct{}), make(chan struct{})
		img := image.NewRGBA(image.Rect(0, 0, 12, 8))
		img.Set(0, 0, color.White)
		started := 0
		prepared := prepareScreenshot(gate, time.Second, func(context.Context) (recognizeFunc, <-chan struct{}, error) {
			started++
			close(starting)
			<-resume
			return func(_ context.Context, got image.Image, _ string) (Text, error) {
				if got != img {
					t.Error("worker did not receive the submitted crop")
				}
				close(exited)
				return Text{Engine: "ppocr-v6-small", Lines: []pipeline.Line{testLine("ready", 0, 0, 12, 8, 1)}}, nil
			}, exited, nil
		}, nil)
		<-starting
		done := make(chan struct{})
		var result Text
		var err error
		go func() { result, err = prepared.Recognize(t.Context(), img); close(done) }()
		synctest.Wait()
		close(resume)
		<-done
		if started != 1 || result.Text != "ready" || err != nil || len(gate) != 0 {
			t.Fatalf("recognized %q with %d workers, admission=%d: %v", result.Text, started, len(gate), err)
		}
	})
}

func TestPreparedScreenshotCancelStopsFallback(t *testing.T) {
	// Once the crop is submitted, cancellation still reaches system fallback.
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{}, 1)
		systemStarted, exited := make(chan struct{}), make(chan struct{})
		prepared := prepareScreenshot(gate, time.Second, func(context.Context) (recognizeFunc, <-chan struct{}, error) {
			return func(context.Context, image.Image, string) (Text, error) {
				close(exited)
				return Text{}, errLocalUnavailable
			}, exited, nil
		}, func(ctx context.Context, _ image.Image, _ string) (Text, error) {
			close(systemStarted)
			<-ctx.Done()
			return Text{}, ctx.Err()
		})
		done := make(chan error, 1)
		img := image.NewRGBA(image.Rect(0, 0, 8, 8))
		img.Set(0, 0, color.White)
		go func() {
			_, err := prepared.Recognize(t.Context(), img)
			done <- err
		}()
		<-systemStarted
		prepared.Cancel()
		if err := <-done; !errors.Is(err, context.Canceled) || len(gate) != 0 {
			t.Fatalf("cancel left fallback or admission alive: %v", err)
		}
	})
}

func TestPreparedScreenshotEarlyFailureGoesToFallback(t *testing.T) {
	// A worker that already failed during the drag must not load the same broken models again.
	gate := make(chan struct{}, 1)
	exited := make(chan struct{})
	close(exited)
	prepared := prepareScreenshot(gate, time.Second, func(context.Context) (recognizeFunc, <-chan struct{}, error) {
		return func(context.Context, image.Image, string) (Text, error) {
			return Text{}, errLocalUnavailable
		}, exited, nil
	}, func(context.Context, image.Image, string) (Text, error) {
		return Text{Engine: "winrt", Lines: []pipeline.Line{testLine("fallback", 0, 0, 8, 8, -1)}}, nil
	})
	<-prepared.done
	if len(gate) != 0 {
		t.Fatal("early failure retained admission until mouse-up")
	}
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.White)
	result, err := prepared.Recognize(t.Context(), img)
	if err != nil || result.Text != "fallback" || result.Selection != "local-unavailable" {
		t.Fatalf("early failure did not route to fallback: %+v, %v", result, err)
	}
}

func TestPreparedSolidColorReapsWithoutInference(t *testing.T) {
	// A uniform crop must retire a prepared worker without sending it pixels or starting WinRT.
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{}, 1)
		started, canceled, exited := make(chan struct{}), make(chan struct{}), make(chan struct{})
		unexpected := func(context.Context, image.Image, string) (Text, error) {
			t.Error("solid color reached an OCR engine")
			return Text{}, nil
		}
		prepared := prepareScreenshot(gate, time.Second, func(ctx context.Context) (recognizeFunc, <-chan struct{}, error) {
			go func() { <-ctx.Done(); close(canceled) }()
			close(started)
			return unexpected, exited, nil
		}, unexpected)
		<-started
		result := make(chan Text, 1)
		go func() {
			text, err := prepared.Recognize(t.Context(), image.NewGray(image.Rect(0, 0, 16, 8)))
			if err != nil {
				t.Error(err)
			}
			result <- text
		}()
		<-canceled
		if len(gate) != 1 || len(result) != 0 {
			t.Error("solid-color result returned before cleanup")
		}
		close(exited)
		if text := <-result; text.Selection != "solid-color" || text.Text != "" || len(text.Attempts) != 0 || len(gate) != 0 {
			t.Fatalf("solid-color result = %+v; admission = %d", text, len(gate))
		}
	})
}

func TestPreparedStartFailureWaitsForNonblankCrop(t *testing.T) {
	// Failure to spawn used to launch PP-OCR again at mouse-up.
	for _, blank := range []bool{true, false} {
		calls := 0
		prepared := prepareScreenshot(admission, time.Second, func(context.Context) (recognizeFunc, <-chan struct{}, error) {
			return nil, nil, errors.New("worker executable missing")
		}, func(context.Context, image.Image, string) (Text, error) {
			calls++
			return Text{Engine: "winrt", Lines: []pipeline.Line{testLine("system", 0, 0, 8, 8, -1)}}, nil
		})
		<-prepared.done
		img := image.NewRGBA(image.Rect(0, 0, 8, 8))
		if !blank {
			img.Set(0, 0, color.Black)
		}
		result, err := prepared.Recognize(t.Context(), img)
		if err != nil || blank && (calls != 0 || len(result.Attempts) != 0) || !blank && (calls != 1 || result.Text != "system" || len(result.Attempts) != 2) {
			t.Fatalf("blank=%t, system calls=%d, result=%+v, err=%v", blank, calls, result, err)
		}
	}
}

func TestWindowsScreenshotEngineSelection(t *testing.T) {
	// A manual WinRT choice must skip both speculative startup and on-demand PP-OCR.
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.White)
	for _, tt := range []struct {
		engine                string
		drag                  bool
		wantStarts, wantRetry int
	}{
		{config.EngineWinRT, false, 0, 0},
		{config.EngineWinRT, true, 0, 0},
		{config.EnginePPOCR, false, 0, 1},
		{config.EnginePPOCR, true, 1, 1},
	} {
		local := func(context.Context, image.Image, string) (Text, error) {
			return Text{}, errLocalUnavailable
		}
		system := func(context.Context, image.Image, string) (Text, error) {
			return Text{Engine: "winrt", Text: "recognized"}, nil
		}
		started := 0
		shot := windowsScreenshot(tt.engine, local, system, func(context.Context) (recognizeFunc, <-chan struct{}, error) {
			started++
			return nil, nil, errors.New("missing worker")
		})
		if tt.drag {
			shot.Prepare()
			shot.Prepare()
		}
		got, err := shot.Recognize(t.Context(), img)
		shot.Cancel()
		if err != nil || got.Text != "recognized" || started != tt.wantStarts || got.RetryCount != tt.wantRetry {
			t.Fatalf("%s drag=%t: started=%d result=%+v err=%v", tt.engine, tt.drag, started, got, err)
		}
	}
}

func TestScreenshotAfterPreparationExpires(t *testing.T) {
	// Expiry must release the worker and leave the selected on-demand route usable.
	synctest.Test(t, func(t *testing.T) {
		img := image.NewRGBA(image.Rect(0, 0, 8, 8))
		img.Set(0, 0, color.White)
		local := func(context.Context, image.Image, string) (Text, error) {
			return Text{Text: "on demand"}, nil
		}
		shot := windowsScreenshot(config.EnginePPOCR, local, nil, func(ctx context.Context) (recognizeFunc, <-chan struct{}, error) {
			return nil, ctx.Done(), nil
		})
		shot.Prepare()
		<-shot.done
		got, err := shot.Recognize(t.Context(), img)
		if err != nil || got.Text != "on demand" {
			t.Fatalf("after expiry: %+v, %v", got, err)
		}
	})
}

// A 30 second outer deadline used to override even long-running OCR plugins.
func TestPluginScreenshotDeadline(t *testing.T) {
	regular := NewOnlineScreenshot(config.OCRService{Provider: config.OCRBaidu}, nil)
	custom := NewOnlineScreenshot(config.OCRService{Provider: "plugin"}, nil)
	if regular.Timeout() != 30*time.Second || custom.Timeout() != 4*time.Minute {
		t.Fatal(regular.Timeout(), custom.Timeout())
	}
}
