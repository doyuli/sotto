package ocr

import (
	"context"
	"fmt"
	"image"
	"time"

	"sotto/internal/config"
	"sotto/internal/plugin"
)

const preparedHold = 8 * time.Second

// The engine is fixed before selection. The UI may start one speculative
// worker, then hands the entire screenshot to the recognition goroutine.
type Screenshot struct {
	online   bool
	provider string
	onDemand recognizeFunc
	start    prepareWorker
	system   recognizeFunc

	// Allocated only when preparation acquires admission.
	cancel context.CancelFunc
	submit chan *preparedRequest
	done   chan struct{}
}

func windowsScreenshot(engine string, local, system recognizeFunc, start prepareWorker) *Screenshot {
	if engine == config.EngineWinRT {
		local, start = nil, nil
	}
	return &Screenshot{onDemand: screenshotEngines(local, system), start: start, system: system}
}

type preparedRequest struct {
	ctx    context.Context
	image  image.Image
	result Text
	err    error
}

type prepareWorker func(context.Context) (recognizeFunc, <-chan struct{}, error)

func (s *Screenshot) Timeout() time.Duration {
	return RecognitionTimeout(s.provider)
}

// The plugin runtime enforces shorter active deadlines inside this ceiling.
func RecognitionTimeout(provider string) time.Duration {
	if provider == plugin.Provider {
		return plugin.OCRWallTimeout
	}
	return 30 * time.Second
}

func (s *Screenshot) Prepare() {
	s.prepare(admission, preparedHold)
}

func (s *Screenshot) prepare(gate chan struct{}, hold time.Duration) {
	start := s.start
	if start == nil {
		return
	}
	// A busy engine skips preparation for this drag, even if the pointer moves again.
	s.start = nil
	select {
	case gate <- struct{}{}:
	default:
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.submit = make(chan *preparedRequest)
	s.done = make(chan struct{})
	go s.run(ctx, gate, hold, start)
}

func (s *Screenshot) run(ctx context.Context, gate chan struct{}, hold time.Duration, start prepareWorker) {
	defer close(s.done)
	defer func() { <-gate }()
	if ctx.Err() != nil {
		return
	}
	timer := time.NewTimer(hold)
	defer timer.Stop()
	local, exited, err := start(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.onDemand = screenshotEngines(func(context.Context, image.Image, string) (Text, error) {
				return Text{}, fmt.Errorf("%w: %w", errLocalUnavailable, err)
			}, s.system)
		}
		s.Cancel()
		return
	}
	defer func() {
		s.Cancel()
		<-exited
	}()
	select {
	case <-ctx.Done():
	case <-timer.C:
	case <-exited:
		if ctx.Err() == nil {
			s.onDemand = screenshotEngines(local, s.system)
		}
	case request := <-s.submit:
		timer.Stop()
		requestCtx, cancel := context.WithCancel(request.ctx)
		defer cancel()
		stopRequest := context.AfterFunc(ctx, cancel)
		defer stopRequest()
		// The speculative worker already owns admission, including any fallback.
		request.result, request.err = recognizeRequest(requestCtx, request.image, "", nil, screenshotEngines(local, s.system))
	}
}

func screenshotEngines(local, system recognizeFunc) recognizeFunc {
	return func(ctx context.Context, img image.Image, lang string) (Text, error) {
		return recognizeEngines(ctx, img, lang, local, system)
	}
}

func (s *Screenshot) Cancel() {
	if s != nil && s.cancel != nil {
		s.cancel()
	}
}

func (s *Screenshot) Recognize(ctx context.Context, img image.Image) (Text, error) {
	if s.online {
		return recognizeRequest(ctx, img, "", nil, s.onDemand)
	}
	if s.done == nil {
		return recognizeRequest(ctx, img, "", admission, s.onDemand)
	}
	stop := context.AfterFunc(ctx, s.Cancel)
	defer stop()
	request := &preparedRequest{ctx: ctx, image: img}
	select {
	case s.submit <- request:
		<-s.done
		if err := ctx.Err(); err != nil {
			return Text{Attempts: request.result.Attempts}, err
		}
		return request.result, request.err
	case <-s.done:
		// Closing done publishes any startup error as the local attempt. An
		// expired worker leaves the original on-demand route intact.
		return recognizeRequest(ctx, img, "", admission, s.onDemand)
	case <-ctx.Done():
		s.Cancel()
		<-s.done
		return Text{}, ctx.Err()
	}
}
