package shared

import "log"

// Playback tracks the active speech button on its window’s UI thread.
type Playback struct {
	// Post delivers engine callbacks to the window. Synchronous UI callers may omit it.
	Post   func(func())
	active *playback
}

type playback struct {
	key    string
	cancel func()
}

func (p *Playback) Active(key string) bool {
	return p.active != nil && p.active.key == key
}

func (p *Playback) Toggle(key string, start func(func(error)) func(), onError func()) {
	wasActive := p.Active(key)
	p.Stop()
	if wasActive {
		return
	}
	request := &playback{key: key}
	p.active = request
	complete := func(err error) {
		if p.active != request {
			return
		}
		p.active = nil
		if err != nil {
			log.Printf("speech: %v", err)
			onError()
		}
	}
	if post := p.Post; post != nil {
		request.cancel = start(func(err error) { post(func() { complete(err) }) })
	} else {
		request.cancel = start(complete)
	}
	if request.cancel == nil && p.active == request {
		p.active = nil
	}
}

func (p *Playback) Stop() {
	request := p.active
	p.active = nil
	if request != nil && request.cancel != nil {
		request.cancel()
	}
}
