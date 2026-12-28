package shared

import "log"

// Playback tracks the active speech button on its window’s UI thread.
type Playback struct {
	// Post delivers engine callbacks to the window. Synchronous UI callers may omit it.
	Post    func(func())
	Changed func(key string, waiting bool)
	active  *playback
}

type playback struct {
	key     string
	cancel  func()
	waiting bool
}

func (p *Playback) Active(key string) bool {
	return p.active != nil && p.active.key == key
}

func (p *Playback) Waiting(key string) bool { return p.Active(key) && p.active.waiting }

func (p *Playback) notify() {
	if p.Changed == nil {
		return
	}
	if p.active == nil {
		p.Changed("", false)
		return
	}
	p.Changed(p.active.key, p.active.waiting)
}

func (p *Playback) Toggle(key string, start func(func(bool), func(error)) func(), onError func(error)) {
	wasActive := p.Active(key)
	p.Stop()
	if wasActive {
		return
	}
	request := &playback{key: key}
	p.active = request
	p.notify()
	complete := func(err error) {
		if p.active != request {
			return
		}
		p.active = nil
		p.notify()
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
			if p.active == request {
				request.waiting = waiting
				p.notify()
			}
		})
	}, func(err error) { post(func() { complete(err) }) })
	if request.cancel == nil && p.active == request {
		p.active = nil
		p.notify()
	}
}

func (p *Playback) Stop() {
	request := p.active
	p.active = nil
	p.notify()
	if request != nil && request.cancel != nil {
		request.cancel()
	}
}
