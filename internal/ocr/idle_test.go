package ocr

import (
	"context"
	"errors"
	"image"
	"sync"
	"testing"
	"time"

	"sotto/internal/ocr/pipeline"
)

type fakeIdleClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeIdleTimer
}

type fakeIdleTimer struct {
	clock  *fakeIdleClock
	at     time.Time
	f      func()
	active bool
}

func (t *fakeIdleTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	was := t.active
	t.active = false
	return was
}

func (c *fakeIdleClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *fakeIdleClock) AfterFunc(d time.Duration, f func()) idleTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeIdleTimer{clock: c, at: c.now.Add(d), f: f, active: true}
	c.timers = append(c.timers, t)
	return t
}
func (c *fakeIdleClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var due []func()
	for _, t := range c.timers {
		if t.active && !c.now.Before(t.at) {
			t.active = false
			due = append(due, t.f)
		}
	}
	c.mu.Unlock()
	for _, f := range due {
		f()
	}
}
func (c *fakeIdleClock) active() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if t.active {
			n++
		}
	}
	return n
}
func (c *fakeIdleClock) latest() *fakeIdleTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.timers[len(c.timers)-1]
}

type gateCheckingIdleClock struct {
	*fakeIdleClock
	gate chan struct{}
	t    *testing.T
}

func (c gateCheckingIdleClock) AfterFunc(d time.Duration, f func()) idleTimer {
	if d == 0 && len(c.gate) != 0 {
		c.t.Error("immediate timer would race the completing request's admission token")
	}
	return c.fakeIdleClock.AfterFunc(d, f)
}

type idleFixture struct {
	coordinator *idleCoordinator
	clock       *fakeIdleClock
	loaded      bool
	closed      int
}

func newIdleFixture() *idleFixture {
	f := &idleFixture{clock: &fakeIdleClock{now: time.Unix(100, 0)}}
	f.coordinator = newIdleCoordinator(make(chan struct{}, 1), f.clock, defaultSystemIdleTimeout, func() bool { f.closed++; f.loaded = false; return true })
	return f
}
func (f *idleFixture) complete(usedWinRT bool) {
	r := f.coordinator.begin()
	f.coordinator.admission <- struct{}{}
	r.usedWinRT = usedWinRT
	if usedWinRT {
		f.loaded = true
	}
	r.done(&f.loaded)
}

func TestIdleNoResourcesAndDeadline(t *testing.T) {
	f := newIdleFixture()
	if f.clock.active() != 0 || len(f.clock.timers) != 0 {
		t.Fatal("unused OCR created a timer")
	}
	f.complete(true)
	f.clock.advance(defaultSystemIdleTimeout - time.Nanosecond)
	if f.closed != 0 {
		t.Fatal("released before the deadline")
	}
	callback := f.clock.latest().f
	f.clock.advance(time.Nanosecond)
	callback() // Even a duplicate delivery must not release twice.
	if f.closed != 1 || f.clock.active() != 0 {
		t.Fatalf("release count %v, timers %d", f.closed, f.clock.active())
	}
}

func TestIdleStaleCallbackCannotReplaceNewTimer(t *testing.T) {
	f := newIdleFixture()
	f.complete(true)
	old := f.clock.latest()
	f.clock.advance(defaultSystemIdleTimeout - time.Second)
	f.complete(true)
	current := f.clock.latest()
	old.f() // Stop does not guarantee that a real callback is not running.
	if !current.active || f.clock.active() != 1 || f.closed != 0 {
		t.Fatal("stale callback changed the current timer or resource")
	}
	f.clock.advance(defaultSystemIdleTimeout - time.Nanosecond)
	if f.closed != 0 {
		t.Fatal("released before the renewed deadline")
	}
	f.clock.advance(time.Nanosecond)
	if f.closed != 1 {
		t.Fatal("new deadline was lost")
	}
}

func TestLocalRequestDoesNotPostponeFallbackRelease(t *testing.T) {
	f := newIdleFixture()
	f.coordinator.clock = gateCheckingIdleClock{f.clock, f.coordinator.admission, t}
	f.complete(true)
	f.clock.advance(defaultSystemIdleTimeout - time.Second)
	r := f.coordinator.begin()
	f.coordinator.admission <- struct{}{}
	f.clock.advance(2 * time.Second)
	r.done(&f.loaded)
	if f.clock.latest().at != f.clock.Now() {
		t.Fatal("local request postponed the expired fallback deadline")
	}
	f.clock.advance(0)
	if f.closed != 1 {
		t.Fatal("overdue fallback survived local OCR")
	}
}

func TestIdleBusyAdmissionAndWorkerAreRetried(t *testing.T) {
	for _, busyGate := range []bool{false, true} {
		f := newIdleFixture()
		f.complete(true)
		if busyGate {
			f.coordinator.admission <- struct{}{}
		} else {
			release := f.coordinator.release
			f.coordinator.release = func() bool {
				f.coordinator.release = release
				return false // The worker's TryLock failed.
			}
		}
		f.clock.advance(defaultSystemIdleTimeout)
		if f.closed != 0 || f.clock.active() != 1 {
			t.Fatal("busy resource was released or lost its retry")
		}
		if busyGate {
			<-f.coordinator.admission
		}
		// A local screenshot must not restart the fallback contention backoff.
		f.clock.advance(idleRetryDelay / 2)
		f.complete(false)
		f.clock.advance(idleRetryDelay / 2)
		if f.closed != 1 || f.clock.active() != 0 {
			t.Fatal("resource was not released after becoming idle")
		}
	}
}

func TestIdleQueuedRequestsProtectResourcesAndRestoreTimer(t *testing.T) {
	f := newIdleFixture()
	f.complete(true)
	old := f.clock.latest()
	running := f.coordinator.begin()
	f.coordinator.admission <- struct{}{}
	queued := f.coordinator.begin()
	f.clock.advance(defaultSystemIdleTimeout)
	old.f()
	queued.done(nil)
	if f.closed != 0 || f.clock.active() != 0 {
		t.Fatal("queued cancellation released an active inference")
	}
	running.usedWinRT = true
	running.done(&f.loaded)
	f.clock.advance(defaultSystemIdleTimeout - time.Nanosecond)
	if f.closed != 0 {
		t.Fatal("idle time started before inference actually returned")
	}
	f.clock.advance(time.Nanosecond)
	if f.closed != 1 {
		t.Fatal("completion did not restore scheduling")
	}
}

func TestIdleCommittedReleaseSurvivesNewCanceledRequest(t *testing.T) {
	f := newIdleFixture()
	f.complete(true)
	started, resume, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	release := f.coordinator.release
	f.coordinator.release = func() bool {
		close(started)
		<-resume
		return release()
	}
	go func() { f.clock.advance(defaultSystemIdleTimeout); close(finished) }()
	<-started
	queued := f.coordinator.begin()
	queued.done(nil)
	close(resume)
	<-finished
	f.coordinator.release = release
	if f.coordinator.releasing || f.coordinator.requests != 0 || len(f.coordinator.admission) != 0 || f.closed != 1 || f.clock.active() != 0 {
		t.Fatal("committed release lost cleanup")
	}
}
func TestIdleInitializationFailureAndCanceledAttempt(t *testing.T) {
	f := newIdleFixture()
	r := f.coordinator.begin()
	f.coordinator.admission <- struct{}{}
	r.usedWinRT = true
	r.done(&f.loaded) // Initialization failed and produced no resource.
	if f.clock.active() != 0 || f.coordinator.requests != 0 {
		t.Fatal("failed initialization scheduled permanent retries")
	}
	f.complete(true)
	f.clock.advance(defaultSystemIdleTimeout / 2)
	r = f.coordinator.begin()
	f.coordinator.admission <- struct{}{}
	r.usedWinRT = true
	f.clock.advance(defaultSystemIdleTimeout) // Canceled native work has not returned.
	if f.closed != 0 {
		t.Fatal("cancellation released native work prematurely")
	}
	r.done(&f.loaded)
	f.clock.advance(defaultSystemIdleTimeout)
	if f.closed != 1 {
		t.Fatal("failed/canceled attempt did not renew its cached resource")
	}
}

func TestIdleTimeoutConfiguration(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  time.Duration
	}{{"", 30 * time.Second}, {"2m", 2 * time.Minute}, {"bad", 30 * time.Second}, {"-1s", 30 * time.Second}} {
		t.Setenv("SOTTO_OCR_WINRT_IDLE", tc.value)
		if got := configuredIdleTimeout("SOTTO_OCR_WINRT_IDLE", defaultSystemIdleTimeout); got != tc.want {
			t.Fatalf("got %v, want %v", got, tc.want)
		}
	}
}

func TestRequestEarlyReturnsRestoreExistingDeadlines(t *testing.T) {
	for _, mode := range []string{"queued cancel", "admitted cancel", "invalid image"} {
		t.Run(mode, func(t *testing.T) {
			f := newIdleFixture()
			f.complete(true)
			last := f.coordinator.deadline
			// The timer is due but its callback has not been dispatched yet.
			f.clock.mu.Lock()
			f.clock.now = f.clock.now.Add(defaultSystemIdleTimeout)
			f.clock.mu.Unlock()
			base, cancel := context.WithCancel(context.Background())
			var ctx context.Context = base
			defer cancel()
			if mode == "queued cancel" {
				cancel()
			} else if mode == "admitted cancel" {
				ctx = cancelOnErrorCheck{Context: base, cancel: cancel}
			}
			if mode == "queued cancel" {
				f.coordinator.admission <- struct{}{}
			}
			_, err := recognizeRequest(ctx, nil, "", f.coordinator,
				func(context.Context, image.Image, string, *idleRequest) (Text, error) {
					t.Fatal("early return reached an OCR engine")
					return Text{}, nil
				}, func() bool { return f.loaded })
			if err == nil {
				t.Fatal("invalid request succeeded")
			}
			if mode == "queued cancel" {
				<-f.coordinator.admission
			}
			if f.coordinator.requests != 0 || f.coordinator.deadline != last || f.clock.active() != 1 {
				t.Fatal("early return renewed the cache or lost its timer")
			}
			f.clock.advance(idleRetryDelay)
			if f.loaded || f.closed != 1 || f.clock.active() != 0 {
				t.Fatal("expired resource survived early-return recovery")
			}
		})
	}
}

type cancelOnErrorCheck struct {
	context.Context
	cancel context.CancelFunc
}

func (c cancelOnErrorCheck) Err() error { c.cancel(); return c.Context.Err() }

func TestRequestFallbackSharesAdmissionAndRenewal(t *testing.T) {
	f := newIdleFixture()
	f.complete(true)
	old := f.clock.latest()
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	_, err := recognizeRequest(context.Background(), img, "en", f.coordinator,
		func(ctx context.Context, img image.Image, lang string, request *idleRequest) (Text, error) {
			local := func(context.Context, image.Image, string) (Text, error) {

				f.clock.advance(defaultSystemIdleTimeout)
				return Text{}, errors.New("local unavailable")
			}
			system := func(context.Context, image.Image, string) (Text, error) {
				old.f()
				select {
				case f.coordinator.admission <- struct{}{}:
					<-f.coordinator.admission
					t.Fatal("fallback released admission between attempts")
				default:
				}
				if f.closed != 0 {
					t.Fatal("system worker closed during fallback")
				}
				request.usedWinRT, f.loaded = true, true
				return Text{Lines: []pipeline.Line{testLine("fallback", 0, 0, 100, 20, -1)}}, nil
			}
			return recognizeEngines(ctx, img, lang, local, system)
		}, func() bool { return f.loaded })
	if err != nil || f.clock.active() != 1 || f.coordinator.requests != 0 {
		t.Fatalf("fallback completion: %v, timers=%d", err, f.clock.active())
	}
	f.clock.advance(defaultSystemIdleTimeout)
	if f.closed != 1 {
		t.Fatal("fallback worker did not expire")
	}
}

func TestCanceledNativeRequestKeepsAdmissionUntilActualReturn(t *testing.T) {
	f := newIdleFixture()
	f.complete(true)
	old := f.clock.latest()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started, resume := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := recognizeRequest(ctx, image.NewNRGBA(image.Rect(0, 0, 8, 8)), "", f.coordinator,
			func(_ context.Context, _ image.Image, _ string, request *idleRequest) (Text, error) {
				request.usedWinRT = true
				close(started)
				<-resume // Simulate an ORT Run that cannot observe cancellation.
				return Text{Text: "late"}, nil
			}, func() bool { return f.loaded })
		done <- err
	}()
	<-started
	cancel()
	f.clock.advance(defaultSystemIdleTimeout)
	old.f()
	select {
	case <-done:
		t.Fatal("cancellation claimed native work had already returned")
	default:
	}
	select {
	case f.coordinator.admission <- struct{}{}:
		<-f.coordinator.admission
		t.Fatal("canceled native request released admission early")
	default:
	}
	close(resume)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	f.clock.advance(defaultSystemIdleTimeout - time.Nanosecond)
	if f.closed != 0 {
		t.Fatal("idle deadline started before native completion")
	}
	f.clock.advance(time.Nanosecond)
	if f.closed != 1 || len(f.coordinator.admission) != 0 {
		t.Fatal("native completion lost resource scheduling or admission")
	}
}
