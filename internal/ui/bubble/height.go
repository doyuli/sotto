package bubble

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	bubbleGrowDuration   = 100 * time.Millisecond
	bubbleShrinkDuration = 150 * time.Millisecond

	bubbleGrowTail = 24
)

type bubbleHeightAnimation struct {
	from, target int
	started      time.Time
	duration     time.Duration
}

func (a *bubbleHeightAnimation) retarget(current, target int, now time.Time) {
	a.from, a.target = current, target
	a.started = now
	a.duration = bubbleShrinkDuration
	if target > current {
		// Make room for a large batch immediately so the resize only
		// trails the content by at most about one line of translation.
		a.from = max(current, target-bubbleGrowTail)
		a.duration = bubbleGrowDuration
	}
}

func (a *bubbleHeightAnimation) heightAt(now time.Time) int {
	progress := min(1, max(0, float64(now.Sub(a.started))/float64(a.duration)))
	remaining := 1 - progress
	return a.target + int(math.Round(float64(a.from-a.target)*remaining*remaining*remaining))
}

func (b *bubble) stopHeightAnimation() {
	if animation := b.heightAnimation; animation != nil {
		if b.view != nil && b.view.heightLoop != nil {
			b.view.heightLoop.Stop()
		}
		b.heightAnimation = nil
	}
}

func (measurement bubbleHeightMeasurement) targetHeight(current int, limit float64) int {
	height := measurement.height
	if measurement.holdHeight && !measurement.animate {
		// Loading cards and the first stream chunks can be much shorter than
		// the previous results. Keep the viewport until the new layout settles.
		height = max(height, float64(current))
	}
	return bubbleLayoutHeight(height, limit)
}

func (m *Manager) resizeToContent(b *bubble, measurement bubbleHeightMeasurement) {
	m.mu.Lock()
	limit := b.maxHeight
	m.mu.Unlock()
	_, current := b.win.ContentSize()
	target := measurement.targetHeight(current, limit)
	if b.view.heightLoop == nil || measurement.firstResult || !measurement.animate || b.view.reduceMotion || !b.win.IsVisible() || current > max(bubbleMinHeight, int(limit)) {
		b.stopHeightAnimation()
		m.reflow(b, true, target)
		// Place the first result beside the anchor before fixing the top edge.
		b.keepTop = b.keepTop || measurement.firstResult
		return
	}
	animation := b.heightAnimation
	if animation != nil && animation.target == target {
		return
	}
	if target == current {
		b.stopHeightAnimation()
		return
	}
	if animation == nil {
		animation = &bubbleHeightAnimation{}
		b.heightAnimation = animation
	}
	animation.retarget(current, target, time.Now())
	// A previous final tick may already have stopped the loop before its update runs.
	b.view.heightLoop.Start()
	if animation.from != current {
		m.reflow(b, true, animation.from)
	}
}

// Resize after the frame unwinds. AppKit may synchronously paint while
// applying a new window size, and the window may have been reused meanwhile.
func (m *Manager) heightFrame(b *bubble, f ui.Frame) bool {
	animation := b.heightAnimation
	if animation == nil {
		return false
	}
	height := animation.heightAt(f.Now)
	if b.view.reduceMotion {
		height = animation.target
	}
	target := animation.target
	b.win.Update(func() {
		if b.heightAnimation != animation || animation.target != target {
			return
		}
		if height == target {
			b.heightAnimation = nil
		}
		m.reflow(b, true, height)
	})
	return height != target
}
