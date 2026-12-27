package plugin

import (
	"context"
	"time"
)

const (
	translationTimeout = 20 * time.Second
	streamIdleTimeout  = 15 * time.Second
	StreamTimeout      = 300 * time.Second
	ocrTimeout         = 30 * time.Second
	maxOCRTimeout      = 2 * time.Minute
	permissionTimeout  = 2 * time.Minute

	// The screenshot controller also bounds work outside the JS runtime.
	OCRWallTimeout = maxOCRTimeout + permissionTimeout
)

type probeKey struct{}

// A plugin without a validation hook runs the ordinary sample with the same
// short budget. A user deciding whether to grant access gets separate time.
func WithProbeTimeout(ctx context.Context, capability string) (context.Context, context.CancelFunc) {
	limit := 12 * time.Second
	if capability == "ocr" || capability == "tts" {
		limit = 20 * time.Second
	}
	return context.WithTimeout(context.WithValue(ctx, probeKey{}, limit), limit+permissionTimeout)
}

// Only the JS event loop changes this timer. Its callback owns no mutable
// state, and an expired timer can never be revived by a late update.
type callTimer struct {
	timer           *time.Timer
	start, deadline time.Time
	wait            time.Duration
	stream, batch   bool
}

func newCallTimer(ctx context.Context, capability string) (context.Context, *callTimer, context.CancelFunc) {
	limit, probe := ctx.Value(probeKey{}).(time.Duration)
	if !probe {
		limit = translationTimeout
		if capability == "ocr" || capability == "tts" {
			limit = ocrTimeout
		}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	now := time.Now()
	t := &callTimer{
		start: now, deadline: now.Add(limit), wait: permissionTimeout,
		stream: !probe && capability == "translate", batch: !probe && (capability == "ocr" || capability == "tts"),
	}
	t.timer = time.AfterFunc(limit, func() { cancel(context.DeadlineExceeded) })
	return ctx, t, func() {
		t.timer.Stop()
		cancel(nil)
	}
}

func (t *callTimer) reset(deadline time.Time) {
	if t.timer.Stop() {
		t.deadline = deadline
		t.timer.Reset(time.Until(deadline))
	}
}

func (t *callTimer) progress() {
	if t.stream {
		t.reset(time.Now().Add(streamIdleTimeout))
	}
}

// A long HTTP request or Bob's pluginTimeoutInterval can extend the initial
// OCR or speech budget. Polling never starts a fresh budget.
func (t *callTimer) extendBatch(seconds float64) {
	if !t.batch || !(seconds > ocrTimeout.Seconds()) {
		return
	}
	limit := time.Duration(min(seconds, maxOCRTimeout.Seconds()) * float64(time.Second))
	if deadline := t.start.Add(limit); deadline.After(t.deadline) {
		t.reset(deadline)
	}
}

func (t *callTimer) pause() func() {
	now, deadline := time.Now(), t.deadline
	t.reset(now.Add(t.wait))
	return func() {
		elapsed := time.Since(now)
		t.wait -= elapsed
		t.start = t.start.Add(elapsed)
		t.reset(deadline.Add(elapsed))
	}
}
