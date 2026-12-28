package settings

import (
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"
)

// A settings controller may outlive several windows. Only the mounted UI
// owns signals. Workers post a readback, never an old copy of the settings.
type settingsWindow struct {
	context *ui.Context
	readers []*func() func()
}

func (v *View) mount(c *ui.Context) {
	w := &settingsWindow{context: c}
	v.window.Store(w)
	ui.OnCleanup(func() {
		v.window.CompareAndSwap(w, nil)
	})
	// Toast creation writes UI state, so deliver pending notices after mount.
	v.mu.Lock()
	pending := v.pendingToast != ""
	v.mu.Unlock()
	if pending {
		v.postReadback()
	}
}

// postReadback is safe on the task queue and in native callbacks.
func (v *View) postReadback() {
	w := v.window.Load()
	if w != nil {
		w.context.Post(func() {
			v.mu.Lock()
			if v.window.Load() != w {
				v.mu.Unlock()
				return
			}
			v.unlockAndPublish()
		})
	}
}

func (v *View) notify() {
	v.postReadback()
	if fn := v.actions.StateChanged; fn != nil {
		fn()
	}
}

func (v *View) publish() {
	v.mu.Lock()
	v.unlockAndPublish()
}

// Snapshot optimistic edits before the writer can immediately roll them back.
// Apply them outside the lock, since signal effects can call the controller.
func (v *View) unlockAndPublish() {
	w := v.window.Load()
	if w == nil || v.disposed {
		v.mu.Unlock()
		return
	}
	msg := v.pendingToast
	v.pendingToast = ""
	updates := make([]func(), 0, len(w.readers))
	for _, read := range w.readers {
		if apply := (*read)(); apply != nil {
			updates = append(updates, apply)
		}
	}
	v.mu.Unlock()
	if msg != "" {
		w.context.Toast(msg)
	}
	for _, apply := range updates {
		apply()
	}
}

// Bind just the value a mounted control needs. Read snapshots under the
// controller lock, then release it before MyGo delivers any effects.
func setting[T comparable](v *View, read func() T) *ui.Signal[T] {
	return settingFunc(v, read, func(a, b T) bool { return a == b })
}

func settingFunc[T any](v *View, read func() T, equal func(T, T) bool) *ui.Signal[T] {
	v.mu.Lock()
	w := v.window.Load()
	value := ui.NewSignalFunc(read(), equal)
	v.mu.Unlock()
	if w == nil {
		return value
	}
	update := func() func() {
		next := read()
		if equal(value.Peek(), next) {
			return nil
		}
		return func() { value.Set(next) }
	}
	w.readers = append(w.readers, &update)
	ui.OnCleanup(func() {
		if i := slices.Index(w.readers, &update); i >= 0 {
			w.readers = slices.Delete(w.readers, i, i+1)
		}
	})
	return value
}

// snapshot compares immutable or cloned collections, for example the
// credential issues returned together by a background read.
func snapshot[T any](v *View, read func() T) *ui.Signal[T] {
	return settingFunc(v, read, func(a, b T) bool { return reflect.DeepEqual(a, b) })
}
