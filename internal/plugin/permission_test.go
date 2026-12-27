package plugin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

// One approval must cover an entire poll sequence without authorizing the
// next invocation. Never expose the signed path or parameters in a prompt.
func TestNetworkPromptOnce(t *testing.T) {
	var calls, questions atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); io.WriteString(w, "ok") }))
	defer server.Close()
	b := native(t, `export async function translate({url},ctx){await ctx.http.get(url);return (await ctx.http.get(url)).text}`, "")
	SetNetworkPrompt(func(_ context.Context, p *Package, origin string) (bool, error) {
		if origin != server.URL || p.Prefix() != b.Prefix() {
			t.Error("incorrect prompt", origin)
		}
		return questions.Add(1) == 1, nil
	})
	run := func() (Result, error) {
		return b.Run(t.Context(), "translate", map[string]any{"url": server.URL + "/private?key=secret"}, nil, nil)
	}
	if r, err := run(); err != nil || r.Text != "ok" || questions.Load() != 1 || calls.Load() != 2 {
		t.Fatal(r, err, questions.Load(), calls.Load())
	}
	for n := range 2 {
		if _, err := run(); err == nil || !strings.Contains(err.Error(), server.URL) || strings.Contains(err.Error(), "secret") {
			t.Fatal(err)
		}
		if n == 0 {
			// Revoking another destination must not reset a refusal.
			p := b.Package("translate")
			Publish(b.Prefix(), p, "unrelated.example")
			Publish(b.Prefix(), p, "")
		}
	}
	if questions.Load() != 2 || calls.Load() != 2 {
		t.Fatal("denied requests prompted or reached transport")
	}
	Publish(b.Prefix(), b.Package("translate"), server.URL)
	if _, err := run(); err != nil || questions.Load() != 2 || calls.Load() != 4 {
		t.Fatal("manual approval did not override refusal", err)
	}
}

// A permission update used to cancel the very request receiving approval.
func TestNetworkPromptRemember(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer server.Close()
	b := native(t, `export async function translate({url},ctx){return (await ctx.http.get(url)).text}`, "")
	var questions atomic.Int32
	SetNetworkPrompt(func(_ context.Context, p *Package, origin string) (bool, error) {
		questions.Add(1)
		Publish(p.Prefix(), p, origin)
		return true, nil
	})
	for range 2 {
		r, err := b.Run(t.Context(), "translate", map[string]any{"url": server.URL}, nil, nil)
		if err != nil || r.Text != "ok" {
			t.Fatal(r, err)
		}
	}
	if questions.Load() != 1 {
		t.Fatal("lost remembered permission")
	}
}

// A canceled caller must not dismiss another account's pending question.
// Conversely, an answer after revocation cannot release a pending request.
func TestNetworkPromptConcurrent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		defer Close()
		p := &Package{Manifest: Manifest{Source: SourceSotto, ID: "test"}}
		Publish(p.Prefix(), p, "old.example")
		i := lookup(p.Prefix())
		var questions int
		release := make(chan struct{})
		SetNetworkPrompt(func(ctx context.Context, _ *Package, _ string) (bool, error) {
			questions++
			select {
			case <-release:
				return true, nil
			case <-ctx.Done():
				return false, ctx.Err()
			}
		})
		run := func(ctx context.Context) <-chan error {
			done := make(chan error, 1)
			go func() { h := host{ctx: ctx, installation: i}; done <- h.authorize("https://new.example") }()
			return done
		}
		ctx, cancel := context.WithCancel(t.Context())
		first := run(ctx)
		second := run(t.Context())
		synctest.Wait()
		cancel()
		synctest.Wait()
		if !errors.Is(<-first, context.Canceled) || questions != 1 {
			t.Fatal("prompt was not shared")
		}
		close(release)
		if err := <-second; err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		release = make(chan struct{})
		third := run(t.Context())
		synctest.Wait()
		Publish(p.Prefix(), p, "")
		if !errors.Is(<-third, context.Canceled) {
			t.Fatal("revoked approval accepted")
		}
	})
}

// A stale draft retaining a previously listed origin cannot undo a revocation.
func TestNetworkEditRevoked(t *testing.T) {
	edit := NetworkEdit{Original: "https://old.example", Value: "old.example:443, new.example"}
	got, err := edit.Merge("https://download.example")
	if err != nil || got != "https://download.example, https://new.example" {
		t.Fatal(got, err)
	}
}

func TestNetworkEditor(t *testing.T) {
	got, err := NetworkInput("https://API.example:443/v1?token=x,private, api.example, http://[::1]:1188/translate, http://localhost:80/test,part")
	if err != nil || !slices.Equal(got, []string{"https://api.example", "http://[::1]:1188", "http://localhost"}) {
		t.Fatal(got, err)
	}
	for _, bad := range []string{
		"http://public.example/v1", "https://name:password@example.com", "http://localhost:65536",
		"*.example", "*.127.0.0.1", "*.0.0.1", "*..example.com", "*.example..com", "*.*.example.com",
		"api.*.example.com", "http://*.example.com", "*.example.com:65536",
	} {
		if _, err := NetworkInput(bad); err == nil {
			t.Error("invalid destination accepted", bad)
		}
	}
}

// A manual wildcard covers all valid origins without changing the transport
// rules. Expanding the grant keeps active jobs, narrowing it retires them.
func TestNetworkWildcard(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer server.Close()
	b := native(t, `export async function translate({url},ctx){return (await ctx.http.get(url)).text}`, "other.example")
	p := b.Package("translate")
	var questions atomic.Int32
	SetNetworkPrompt(func(_ context.Context, _ *Package, origin string) (bool, error) {
		if origin != server.URL {
			t.Error("unexpected origin", origin)
		}
		questions.Add(1)
		return false, nil
	})
	run := func(url string) (Result, error) {
		return b.Run(t.Context(), "translate", map[string]any{"url": url}, nil, nil)
	}
	if _, err := run(server.URL); err == nil || questions.Load() != 1 {
		t.Fatal("unknown origin was not denied")
	}
	ctx, stop := Watch(t.Context(), p.Prefix()+"active")
	defer stop()
	Publish(p.Prefix(), p, "other.example, *")
	if r, err := run(server.URL); err != nil || r.Text != "ok" || questions.Load() != 1 || ctx.Err() != nil {
		t.Fatal("wildcard did not override a prior denial without interrupting work", r, err)
	}
	if _, err := run("http://public.example"); err == nil || questions.Load() != 1 {
		t.Fatal("wildcard bypassed URL checks")
	}
	Publish(p.Prefix(), p, "other.example")
	if _, err := run(server.URL); err == nil || questions.Load() != 2 || ctx.Err() != context.Canceled {
		t.Fatal("revocation did not stop work and restore prompts", err, questions.Load(), ctx.Err())
	}
}

// A broad grant must not discard specific rules that still apply after
// revocation. A stale edit must not restore a removed wildcard.
func TestWildcardEdit(t *testing.T) {
	for _, tc := range []struct{ original, edit, current, want string }{
		{"", " * ", "", "*"},
		{"", "*", "https://other.example", "*, https://other.example"},
		{"", "https://other.example", "*", "*, https://other.example"},
		{"*", "*", "https://other.example", "https://other.example"},
		{"*", "https://other.example", "*", "https://other.example"},
		{"*", "", "*", ""},
	} {
		got, err := (NetworkEdit{Original: tc.original, Value: tc.edit}).Merge(tc.current)
		if err != nil || got != tc.want {
			t.Errorf("%+v: got %q, %v", tc, got, err)
		}
	}
}

// The dot, scheme and port are part of the boundary. Subdomains can
// be nested, but a wildcard must not authorize the parent or a lookalike.
func TestSubdomainPermissions(t *testing.T) {
	rules, err := NetworkInput("api.other.example,*.EXAMPLE.com:443，https://*.images.test:8443")
	if err != nil || !slices.Equal(rules, []string{"https://api.other.example", "https://*.example.com", "https://*.images.test:8443"}) {
		t.Fatal(rules, err)
	}
	for origin, want := range map[string]bool{
		"https://api.other.example":  true,
		"https://example.com":        false,
		"https://a.example.com":      true,
		"https://a.b.example.com":    true,
		"https://badexample.com":     false,
		"https://example.com.other":  false,
		"https://a.example.com:8443": false,
		"http://a.example.com":       false,
		"https://a.images.test:8443": true,
		"https://a.images.test":      false,
		"https://images.test:8443":   false,
	} {
		if AllowsOrigin(rules, origin) != want {
			t.Errorf("permission for %q should be %v", origin, want)
		}
	}
	// A wildcard in a pasted URL's path or query must not become a grant.
	for _, value := range []string{"https://api.example/v1,*", "https://api.example/?next=*,*.example.com"} {
		if got, err := NetworkInput(value); err != nil || !slices.Equal(got, []string{"https://api.example"}) {
			t.Fatal(got, err)
		}
	}
}

func TestSubdomainRevocation(t *testing.T) {
	defer Close()
	p := &Package{Manifest: Manifest{Source: SourceSotto, ID: "subdomains"}}
	Publish(p.Prefix(), p, "api.example.com")
	ctx, stop := Watch(t.Context(), p.Prefix()+"active")
	defer stop()
	Publish(p.Prefix(), p, "*.example.com")
	if ctx.Err() != nil {
		t.Fatal("expanding to subdomains interrupted work")
	}
	check := func(origin string, allowed bool) {
		t.Helper()
		h := host{ctx: t.Context(), installation: lookup(p.Prefix())}
		if err := h.authorize(origin); (err == nil) != allowed {
			t.Fatalf("access to %s: %v", origin, err)
		}
	}
	check("https://cdn.example.com", true)
	check("https://example.com", false)
	Publish(p.Prefix(), p, "*.assets.example.com, api.example.com")
	if ctx.Err() != context.Canceled {
		t.Fatal("narrowing a wildcard did not retire previous jobs")
	}
	check("https://cdn.example.com", false)
	check("https://cdn.assets.example.com", true)
	check("https://api.example.com", true)
}

// Retrying a blocked origin used to fail without offering a second decision.
func TestNetworkRetry(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer server.Close()
	b := native(t, `export async function translate({url},ctx){return (await ctx.http.get(url)).text}`, "")
	var questions atomic.Int32
	SetNetworkPrompt(func(_ context.Context, p *Package, origin string) (bool, error) {
		switch questions.Add(1) {
		case 2:
			return true, nil
		case 4:
			Publish(p.Prefix(), p, origin)
			return true, nil
		default:
			return false, nil
		}
	})
	run := func(ctx context.Context) error {
		_, err := b.Run(ctx, "translate", map[string]any{"url": server.URL + "/private?key=secret"}, nil, nil)
		return err
	}
	denied := func(ctx context.Context) {
		var d *NetworkDenied
		if err := run(ctx); !errors.As(err, &d) || d.Origin != server.URL {
			t.Fatalf("unexpected denial: %v", err)
		}
	}
	denied(t.Context())
	denied(WithNetworkRetry(t.Context(), "https://other.example"))
	retry := WithNetworkRetry(t.Context(), server.URL)
	if err := run(retry); err != nil {
		t.Fatal(err)
	}
	denied(t.Context())
	if questions.Load() != 2 {
		t.Fatal("one-time approval changed future prompts")
	}
	denied(retry)
	denied(retry)
	if questions.Load() != 3 {
		t.Fatal("a second refusal must stop prompts in the same run")
	}
	if err := run(WithNetworkRetry(t.Context(), server.URL)); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context()); err != nil || questions.Load() != 4 {
		t.Fatalf("remembered approval did not survive retry: %v", err)
	}
}
