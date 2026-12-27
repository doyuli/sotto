package plugin

import (
	"context"
	"slices"
	"strings"
	"sync"
)

// Published packages are immutable. Replacing an entry retires every request
// using its code or permissions, including outstanding HTTP reads.
type catalogEntry struct {
	pkg     *Package
	origins []string
	pending map[string]*question
	blocked map[string]bool
	ctx     context.Context
	cancel  context.CancelFunc
}

var catalog = struct {
	sync.RWMutex
	entries map[string]*catalogEntry
	active  map[*call]struct{}
	prompt  NetworkPrompt
}{entries: map[string]*catalogEntry{}, active: map[*call]struct{}{}}

func Publish(prefix string, p *Package, network string) {
	var origins []string
	var blocked map[string]bool
	if p != nil {
		var err error
		origins, err = Origins(network)
		if err != nil || prefix != p.Prefix() {
			return
		}
	}
	catalog.Lock()
	defer catalog.Unlock()
	if old := catalog.entries[prefix]; old != nil {
		// Expanding a grant must not cancel the request that asked for it.
		if old.pkg == p {
			// An unrelated permission edit must not revive denied prompts.
			for o := range old.blocked {
				if AllowsOrigin(origins, o) {
					delete(old.blocked, o)
				}
			}
			if !slices.ContainsFunc(old.origins, func(o string) bool { return !AllowsOrigin(origins, o) }) {
				old.origins = origins
				return
			}
			blocked = old.blocked
		}
		old.cancel()
		delete(catalog.entries, prefix)
		// A permissions-only change keeps the same digest. Stop callers
		// between chunks as well as the JS invocations currently executing.
		for c := range catalog.active {
			if strings.HasPrefix(c.id, prefix) || strings.HasPrefix(c.id, "ocr-"+prefix) || strings.HasPrefix(c.id, "tts-"+prefix) {
				c.cancel()
			}
		}
	}
	if p != nil {
		ctx, cancel := context.WithCancel(context.Background())
		catalog.entries[prefix] = &catalogEntry{
			pkg: p, origins: origins, blocked: blocked,
			ctx: ctx, cancel: cancel,
		}
	}
}

func Close() {
	catalog.Lock()
	defer catalog.Unlock()
	for _, entry := range catalog.entries {
		entry.cancel()
	}
	clear(catalog.entries)
	catalog.prompt = nil
	for c := range catalog.active {
		c.cancel()
	}
	clear(catalog.active)
}

func lookup(id string) *catalogEntry {
	if !strings.HasPrefix(id, "plugin-") || len(id) < prefixLength {
		return nil
	}
	catalog.RLock()
	defer catalog.RUnlock()
	return catalog.entries[id[:prefixLength]]
}

func Lookup(id string) *Package {
	if i := lookup(id); i != nil {
		return i.pkg
	}
	return nil
}

func (p *Package) NetworkAllowed() bool {
	catalog.RLock()
	defer catalog.RUnlock()
	i := catalog.entries[p.Prefix()]
	return i != nil && i.pkg == p && len(i.origins) > 0
}

func Installed(capability string) []*Package {
	catalog.RLock()
	defer catalog.RUnlock()
	var out []*Package
	for _, entry := range catalog.entries {
		if entry.pkg.Has(capability) {
			out = append(out, entry.pkg)
		}
	}
	slices.SortFunc(out, func(a, b *Package) int { return strings.Compare(a.Prefix(), b.Prefix()) })
	return out
}

// An edit invalidates the whole request, including gaps between chunks.
type call struct {
	id     string
	cancel context.CancelFunc
}

func Watch(ctx context.Context, id string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	c := &call{id, cancel}
	catalog.Lock()
	catalog.active[c] = struct{}{}
	catalog.Unlock()
	return ctx, func() {
		cancel()
		catalog.Lock()
		delete(catalog.active, c)
		catalog.Unlock()
	}
}

func CancelCredentials(names []string) {
	if len(names) == 0 {
		return
	}
	catalog.Lock()
	defer catalog.Unlock()
	for c := range catalog.active {
		// Each credential name starts with its fixed-length instance ID.
		if slices.ContainsFunc(names, func(name string) bool { return strings.HasPrefix(name, c.id+"-") }) {
			c.cancel()
		}
	}
}

func CancelInstance(id string) {
	catalog.Lock()
	defer catalog.Unlock()
	for c := range catalog.active {
		if c.id == id {
			c.cancel()
		}
	}
}
