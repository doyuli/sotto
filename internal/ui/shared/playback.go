package shared

import (
	"log"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Playback tracks the active speech button on its window’s UI thread.
type Playback struct {
	// Post delivers engine callbacks to the window. Synchronous UI callers may omit it.
	Post   func(func())
	active *ui.Signal[*playback]
}

type playback struct {
	key     string
	cancel  func()
	waiting *ui.Signal[bool]
}

func NewPlayback(post func(func())) Playback {
	return Playback{Post: post, active: ui.NewSignal[*playback](nil)}
}

func (p *Playback) Active(key string) bool {
	request := p.active.Peek()
	return request != nil && request.key == key
}

// A press belongs to Play or to one specific Stop action. Retire that
// target when the request ends, but keep it through synthesis and playback.
func (p *Playback) Button(key, label, tip string, ready bool, iconStyle s.Attr, click func()) {
	ui.DynamicOn(func() *playback {
		request := p.active.Get()
		if request != nil && request.key == key {
			return request
		}
		return nil
	}, func(request *playback) {
		button := ui.ButtonBase().Group().Style(ActionButtonStyle).OnClick(click)
		if request == nil {
			button.Label(label).Tooltip(tip).Disabled(!ready).Children(func() {
				ui.Icon(SpeakIcon).Style(iconStyle)
			})
			return
		}
		// A result that can no longer start speech must still be stoppable.
		button.Label("停止" + label).Tooltip(func() string {
			if request.waiting.Get() {
				return "正在合成，点击取消"
			}
			return "停止播放"
		}).Children(func() {
			ui.Icon(func() *ui.SVG {
				if request.waiting.Get() {
					return WaitingIcon
				}
				return StopIcon
			}).Style(iconStyle)
		})
	})
}

func (p *Playback) Toggle(key string, start func(func(bool), func(error)) func(), onError func(error)) {
	wasActive := p.Active(key)
	p.Stop()
	if wasActive {
		return
	}
	request := &playback{key: key, waiting: ui.NewSignal(false)}
	p.active.Set(request)
	complete := func(err error) {
		if p.active.Peek() != request {
			return
		}
		p.active.Set(nil)
		if err != nil {
			log.Printf("speech: %v", err)
			onError(err)
		}
	}
	post := p.Post
	if post == nil {
		post = func(fn func()) { fn() }
	}
	request.cancel = start(func(waiting bool) {
		post(func() {
			if p.active.Peek() == request {
				request.waiting.Set(waiting)
			}
		})
	}, func(err error) { post(func() { complete(err) }) })
	if request.cancel == nil && p.active.Peek() == request {
		p.active.Set(nil)
	}
}

func (p *Playback) Stop() {
	request := p.active.Peek()
	p.active.Set(nil)
	if request != nil && request.cancel != nil {
		request.cancel()
	}
}
