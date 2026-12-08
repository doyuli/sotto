package ocr

import (
	"context"
	"fmt"
	"image"
	"time"
)

type PreparedScreenshot struct {
	cancel     context.CancelFunc
	submit     chan *preparedRequest
	done       chan struct{}
	earlyLocal recognizeFunc
	system     recognizeFunc
}

type preparedRequest struct {
	ctx    context.Context
	image  image.Image
	result Text
	err    error
}

type prepareWorker func(context.Context) (recognizeFunc, <-chan struct{}, error)

func prepareScreenshot(gate chan struct{}, hold time.Duration, start prepareWorker, system recognizeFunc) *PreparedScreenshot {
	select {
	case gate <- struct{}{}:
	default:
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	prepared := &PreparedScreenshot{cancel: cancel, submit: make(chan *preparedRequest), done: make(chan struct{}), system: system}
	go prepared.run(ctx, gate, hold, start)
	return prepared
}

func (p *PreparedScreenshot) run(ctx context.Context, gate chan struct{}, hold time.Duration, start prepareWorker) {
	defer close(p.done)
	defer func() { <-gate }()
	defer p.Cancel()
	if ctx.Err() != nil {
		return
	}
	timer := time.NewTimer(hold)
	defer timer.Stop()
	local, exited, err := start(ctx)
	if err != nil {
		if ctx.Err() == nil {
			p.earlyLocal = func(context.Context, image.Image, string) (Text, error) {
				return Text{}, fmt.Errorf("%w: %w", errLocalUnavailable, err)
			}
		}
		return
	}
	defer func() {
		p.Cancel()
		<-exited
	}()
	select {
	case <-ctx.Done():
	case <-timer.C:
	case <-exited:
		if ctx.Err() == nil {
			p.earlyLocal = local
		}
	case request := <-p.submit:
		timer.Stop()
		requestCtx, cancel := context.WithCancel(request.ctx)
		defer cancel()
		stopRequest := context.AfterFunc(ctx, cancel)
		defer stopRequest()
		// The speculative worker already owns admission, including any fallback.
		request.result, request.err = recognizeRequest(requestCtx, request.image, "", nil, screenshotEngines(local, p.system))
	}
}

func screenshotEngines(local, system recognizeFunc) recognizeFunc {
	return func(ctx context.Context, img image.Image, lang string) (Text, error) {
		return recognizeEngines(ctx, img, lang, local, system)
	}
}

func (p *PreparedScreenshot) Cancel() {
	if p != nil {
		p.cancel()
	}
}

func (p *PreparedScreenshot) Recognize(ctx context.Context, img image.Image) (Text, error) {
	if p == nil {
		return Recognize(ctx, img)
	}
	stop := context.AfterFunc(ctx, p.Cancel)
	defer stop()
	request := &preparedRequest{ctx: ctx, image: img}
	select {
	case p.submit <- request:
		<-p.done
		if err := ctx.Err(); err != nil {
			return Text{Attempts: request.result.Attempts}, err
		}
		return request.result, request.err
	case <-p.done:
		if p.earlyLocal != nil {
			return recognizeRequest(ctx, img, "", admission, screenshotEngines(p.earlyLocal, p.system))
		}
		return Recognize(ctx, img)
	case <-ctx.Done():
		p.Cancel()
		<-p.done
		return Text{}, ctx.Err()
	}
}
