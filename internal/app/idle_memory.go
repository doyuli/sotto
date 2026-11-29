package app

import (
	"sync"
	"time"
)

// Shown, non-minimized windows and running jobs share one deadline.
// Each idle period needs at most one reclamation.
type idleMemory struct {
	mu      sync.Mutex
	active  int
	dirty   bool
	timer   *time.Timer
	reclaim func()
}

func (m *idleMemory) begin(job bool) func() {
	if m == nil {
		return func() {}
	}
	m.mu.Lock()
	m.active++
	m.dirty = m.dirty || job
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	m.mu.Unlock()
	return m.end
}

func (m *idleMemory) end() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.active--
	if m.active != 0 || !m.dirty {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(15*time.Minute, func() {
		m.mu.Lock()
		if m.timer != timer {
			m.mu.Unlock()
			return
		}
		m.timer = nil
		m.dirty = false
		m.mu.Unlock()
		m.reclaim()
	})
	m.timer = timer
}

type idleWindow interface {
	IsVisible() bool
	IsMinimized() bool
	OnShow(func()) func()
	OnHide(func()) func()
	OnMinimize(func()) func()
	OnRestore(func()) func()
	OnClosed(func()) func()
}

func (m *idleMemory) watchWindow(w idleWindow) {
	var endActivity func()
	deactivate := func() {
		if endActivity != nil {
			endActivity()
			endActivity = nil
		}
	}
	update := func() {
		// MyGo counts a minimized window as visible. It can also be restored
		// while hidden, so require both states before taking an activity lease.
		if !w.IsVisible() || w.IsMinimized() {
			deactivate()
		} else if endActivity == nil {
			endActivity = m.begin(false)
		}
	}
	w.OnShow(update)
	w.OnRestore(update)
	w.OnHide(deactivate)
	w.OnMinimize(deactivate)
	w.OnClosed(deactivate)
	update()
}
