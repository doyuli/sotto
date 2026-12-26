package plugin

import (
	"context"
	"slices"

	"sotto/internal/usermessage"
)

// The application persists an "always" decision before returning success.
// A one-time approval lives only in the current invocation, including polls.
type NetworkPrompt func(context.Context, *Package, string) (bool, error)

func SetNetworkPrompt(prompt NetworkPrompt) {
	catalog.Lock()
	defer catalog.Unlock()
	catalog.prompt = prompt
}

type question struct {
	done    chan struct{}
	waiters int
	cancel  context.CancelFunc
	allowed bool
	err     error
}

func (h *host) authorize(origin string) error {
	if h.ctx.Err() != nil {
		return h.ctx.Err()
	}
	if slices.Contains(h.once, origin) {
		return nil
	}
	i := h.installation
	catalog.Lock()
	if i.ctx.Err() != nil {
		catalog.Unlock()
		return context.Canceled
	}
	if slices.Contains(i.origins, origin) {
		catalog.Unlock()
		return nil
	}
	prompt := catalog.prompt
	retry, _ := h.ctx.Value(retryKey{}).(*networkRetry)
	explicit := retry != nil && retry.origin == origin
	blocked := i.blocked[origin] || len(i.blocked) >= maxOrigins
	if prompt == nil || (blocked && !explicit) {
		catalog.Unlock()
		return &NetworkDenied{Origin: origin}
	}
	q := i.pending[origin]
	if q == nil {
		ctx, cancel := context.WithCancel(i.ctx)
		q = &question{done: make(chan struct{}), cancel: cancel}
		if i.pending == nil {
			i.pending = make(map[string]*question)
		}
		i.pending[origin] = q
		// Never wait for a native dialog under the catalog lock. Cancellation
		// must also release the runtime even if the dialog is still on screen.
		go i.ask(ctx, prompt, origin, q)
	}
	q.waiters++
	catalog.Unlock()
	if h.timeout != nil {
		resume := h.timeout.pause()
		defer resume()
	}
	select {
	case <-h.ctx.Done():
		catalog.Lock()
		q.waiters--
		if q.waiters == 0 && i.pending[origin] == q {
			delete(i.pending, origin)
			q.cancel()
		}
		catalog.Unlock()
		return h.ctx.Err()
	case <-i.ctx.Done():
		return context.Canceled
	case <-q.done:
		if i.ctx.Err() != nil {
			return context.Canceled
		}
		// A script may catch the rejection and try again in the same run.
		if explicit && (!q.allowed || q.err != nil) {
			catalog.Lock()
			retry.origin = ""
			catalog.Unlock()
		}
		if q.err != nil {
			return q.err
		}
		if !q.allowed {
			return &NetworkDenied{Origin: origin}
		}
		h.once = append(h.once, origin)
		return nil
	}
}

func (i *installation) ask(ctx context.Context, prompt NetworkPrompt, origin string, q *question) {
	defer q.cancel()
	allowed, err := prompt(ctx, i.pkg, origin)
	catalog.Lock()
	defer catalog.Unlock()
	q.allowed, q.err = allowed, err
	if i.pending[origin] == q {
		delete(i.pending, origin)
		if !allowed && err == nil && ctx.Err() == nil && len(i.blocked) < maxOrigins {
			if i.blocked == nil {
				i.blocked = make(map[string]bool)
			}
			i.blocked[origin] = true
		}
	}
	close(q.done)
}

type retryKey struct{}
type networkRetry struct{ origin string } // guarded by catalog

// WithNetworkRetry lets this translation ask again without removing the
// refusal for other requests. Each chunk must still obtain its own approval.
func WithNetworkRetry(ctx context.Context, origin string) context.Context {
	return context.WithValue(ctx, retryKey{}, &networkRetry{origin})
}

// NetworkDenied carries only the normalized origin, never the request path or query.
type NetworkDenied struct{ Origin string }

func (e *NetworkDenied) Error() string {
	return "未允许访问 " + e.Origin + "，可在插件的「详情与权限」中添加"
}

func (e *NetworkDenied) Unwrap() error { return usermessage.New(e.Error()) }

type draftKey struct{}
type draftPermission struct {
	pkg     *Package
	origins []string
}

// An explicit OCR test can use the edited URL without saving the draft or
// authorizing another service that happens to share this package.
func (p *Package) WithDraftEndpoints(ctx context.Context, before, after Values) context.Context {
	return context.WithValue(ctx, draftKey{}, draftPermission{p, p.EditedEndpoints(before, after)})
}
