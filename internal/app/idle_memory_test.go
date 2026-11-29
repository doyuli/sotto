package app

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestIdleMemoryReclaimsOnceAfterLastActivity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		m := &idleMemory{reclaim: func() { calls++ }}
		advance := func(d time.Duration) {
			time.Sleep(d)
			synctest.Wait()
		}
		// A window reopening just before the deadline must protect even a hidden job.
		m.begin(true)()
		advance(14 * time.Minute)
		hide := m.begin(false)
		finish := m.begin(true)
		advance(20 * time.Minute)
		hide()
		advance(20 * time.Minute)
		finish()
		advance(15*time.Minute - time.Second)
		if calls != 0 {
			t.Fatal("reclaimed during activity or before a full idle interval")
		}
		advance(time.Second)
		m.begin(false)()
		advance(time.Hour)
		if calls != 1 {
			t.Fatalf("reclaimed %d times during one idle period", calls)
		}
		m.begin(true)()
		advance(15 * time.Minute)
		if calls != 2 {
			t.Fatal("new work did not rearm cleanup")
		}
	})
}

type idleTestWindow struct {
	visible, minimized                   bool
	show, hide, minimize, restore, close func()
}

func (w *idleTestWindow) IsVisible() bool             { return w.visible }
func (w *idleTestWindow) IsMinimized() bool           { return w.minimized }
func (w *idleTestWindow) OnShow(fn func()) func()     { w.show = fn; return nil }
func (w *idleTestWindow) OnHide(fn func()) func()     { w.hide = fn; return nil }
func (w *idleTestWindow) OnMinimize(fn func()) func() { w.minimize = fn; return nil }
func (w *idleTestWindow) OnRestore(fn func()) func()  { w.restore = fn; return nil }
func (w *idleTestWindow) OnClosed(fn func()) func()   { w.close = fn; return nil }

func TestIdleMemoryReclaimsWithMinimizedWindows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		m := &idleMemory{reclaim: func() { calls++ }}
		w := &idleTestWindow{visible: true}
		other := &idleTestWindow{visible: true}
		m.watchWindow(w)
		m.watchWindow(other)
		m.begin(true)()
		advance := func(d time.Duration) {
			time.Sleep(d)
			synctest.Wait()
		}

		// A minimized window still reports visible in MyGo. Only the other
		// shown window should keep the app busy.
		w.minimized = true
		w.minimize()
		advance(15 * time.Minute)
		if calls != 0 {
			t.Fatal("reclaimed while another window was shown")
		}
		other.visible = false
		other.close()
		advance(14 * time.Minute)
		w.minimized = false
		w.restore()
		w.show() // A restore may also produce a show notification.
		advance(15 * time.Minute)
		if calls != 0 {
			t.Fatal("restoring the window did not cancel the idle deadline")
		}

		w.minimized = true
		w.minimize()
		advance(14 * time.Minute)
		if calls != 0 {
			t.Fatal("reclaimed before a full idle interval")
		}
		advance(time.Minute)
		if calls != 1 {
			t.Fatal("the minimized window kept the app busy")
		}

		w.visible = false
		w.hide()
		w.minimized = false
		w.restore()
		m.begin(true)()
		advance(15 * time.Minute)
		if calls != 2 {
			t.Fatal("restoring a hidden window kept the app busy")
		}
	})
}
