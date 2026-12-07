package ocr

import (
	"log"
	"os"
	"sync"
	"time"
)

const (
	defaultSystemIdleTimeout = 30 * time.Second
	idleRetryDelay           = time.Second
)

type idleTimer interface{ Stop() bool }
type idleClock interface {
	Now() time.Time
	AfterFunc(time.Duration, func()) idleTimer
}

type wallIdleClock struct{}

func (wallIdleClock) Now() time.Time { return time.Now() }
func (wallIdleClock) AfterFunc(d time.Duration, f func()) idleTimer {
	return time.AfterFunc(d, f)
}

// admission is the only resource lock. mu protects scheduling metadata and is
// never held while waiting for admission, a worker, or a native call.
type idleCoordinator struct {
	mu         sync.Mutex
	admission  chan struct{}
	clock      idleClock
	timeout    time.Duration
	release    func() bool
	deadline   time.Time
	requests   int
	releasing  bool
	generation uint64
	timer      idleTimer
}

func newIdleCoordinator(gate chan struct{}, clock idleClock, timeout time.Duration, release func() bool) *idleCoordinator {
	return &idleCoordinator{admission: gate, clock: clock, timeout: timeout, release: release}
}

type idleRequest struct {
	owner     *idleCoordinator
	usedWinRT bool
}

func (c *idleCoordinator) begin() *idleRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.requests++
	c.invalidateLocked()
	return &idleRequest{owner: c}
}

// A non-nil snapshot is captured under admission. Publish it before releasing
// the gate, then schedule from current metadata so an overdue timer can run
// without competing with this request's own admission token. A nil snapshot
// means cancellation before admission and leaves existing deadlines unchanged.
func (r *idleRequest) done(loaded *bool) {
	c := r.owner
	c.mu.Lock()
	c.requests--
	if loaded != nil {
		if !*loaded {
			c.deadline = time.Time{}
		} else if r.usedWinRT {
			c.deadline = c.clock.Now().Add(c.timeout)
		}
	}
	c.invalidateLocked()
	c.mu.Unlock()
	if loaded != nil {
		<-c.admission
	}
	c.mu.Lock()
	c.scheduleLocked()
	c.mu.Unlock()
}

func (c *idleCoordinator) invalidateLocked() {
	c.generation++
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}

func (c *idleCoordinator) scheduleLocked() {
	c.invalidateLocked()
	if c.requests != 0 || c.releasing || c.deadline.IsZero() {
		return
	}
	delay := max(time.Duration(0), c.deadline.Sub(c.clock.Now()))
	generation := c.generation
	c.timer = c.clock.AfterFunc(delay, func() { c.expire(generation) })
}

func (c *idleCoordinator) expire(generation uint64) {
	c.mu.Lock()
	if c.generation != generation {
		c.mu.Unlock()
		return
	}
	// Consuming the timer also rejects a duplicate invocation of this callback.
	c.invalidateLocked()
	claim := c.generation
	c.mu.Unlock()
	select {
	case c.admission <- struct{}{}:
		defer func() { <-c.admission }()
	default:
		c.mu.Lock()
		if c.generation == claim {
			c.deadline = c.clock.Now().Add(idleRetryDelay)
			c.scheduleLocked()
		}
		c.mu.Unlock()
		return
	}
	c.mu.Lock()
	if c.generation != claim || c.requests != 0 || c.releasing {
		c.mu.Unlock()
		return
	}
	c.releasing = true
	c.mu.Unlock()

	released := c.release()
	c.mu.Lock()
	if released {
		c.deadline = time.Time{}
	} else {
		c.deadline = c.clock.Now().Add(idleRetryDelay)
	}
	c.releasing = false
	c.scheduleLocked()
	c.mu.Unlock()
}

func configuredIdleTimeout(name string, fallback time.Duration) time.Duration {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		log.Printf("ocr: %s: %v; using %s", name, err, fallback)
		return fallback
	}
	if d <= 0 {
		log.Printf("ocr: %s must be positive; using %s", name, fallback)
		return fallback
	}
	return d
}
