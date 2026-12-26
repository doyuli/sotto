package plugin

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestTranslationTimeouts(t *testing.T) {
	// A fixed timeout cut off healthy streams, but a stalled one could keep
	// the bubble waiting long after the last useful translation.
	for _, tc := range []struct {
		name, body string
		probe      bool
		elapsed    time.Duration
		want       string
		ok         bool
	}{
		{"no output", `await wait(25); return "late"`, false, 20 * time.Second, "", false},
		{"stalled", `await wait(18); ctx.emit("A"); await wait(10); ctx.emit(" "); await wait(10); return "late"`, false, 33 * time.Second, "A", false},
		{"long text", `for(let i=0;i<14;i++){await wait(10); ctx.emit("A"); ctx.emit(" ")} ctx.emit("B"); return "done"`, false, 140 * time.Second, "done", true},
		{"endless", `for(;;){ctx.emit("A"); await wait(11)}`, false, 300 * time.Second, strings.Repeat("A", 28), false},
		{"sample", `ctx.emit("A"); await wait(10); ctx.emit("B"); await wait(10); return "done"`, true, 12 * time.Second, "AB", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := native(t, `export async function translate(_,ctx){
				const wait = s => new Promise(resolve=>setTimeout(resolve,s*1000))
				`+tc.body+`}`, "")
				ctx := t.Context()
				if tc.probe {
					var cancel context.CancelFunc
					ctx, cancel = WithProbeTimeout(ctx, "translate")
					defer cancel()
				}
				start := time.Now()
				var partial string
				res, err := b.Run(ctx, "translate", nil, nil, func(s string) { partial = s })
				if tc.ok {
					if err != nil || partial != strings.Repeat("A ", 14)+"B" {
						t.Fatal(partial, err)
					}
				} else if !errors.Is(err, context.DeadlineExceeded) || partial != tc.want {
					t.Fatal(partial, err)
				}
				if res.Text != tc.want || time.Since(start) != tc.elapsed {
					t.Fatal(res.Text, time.Since(start))
				}
			})
		})
	}
}

type stalledTransport struct{}

func (stalledTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func TestPluginPermissionTimeout(t *testing.T) {
	// Reading a permission prompt must not consume the connection test.
	old := pluginHTTP
	pluginHTTP = &http.Client{Transport: stalledTransport{}}
	t.Cleanup(func() { pluginHTTP = old; SetNetworkPrompt(nil) })
	for _, approve := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			b := native(t, `export async function translate(_,ctx){
		await new Promise(resolve=>setTimeout(resolve,5000))
		await ctx.http.get("https://example.com")
		return "late"
	}`, "")
			SetNetworkPrompt(func(ctx context.Context, _ *Package, _ string) (bool, error) {
				if !approve {
					<-ctx.Done()
					return false, ctx.Err()
				}
				time.Sleep(35 * time.Second)
				return true, nil
			})
			ctx, cancel := WithProbeTimeout(t.Context(), "translate")
			defer cancel()
			start := time.Now()
			_, err := b.Run(ctx, "translate", nil, nil, nil)
			want := 125 * time.Second
			if approve {
				want = 47 * time.Second
			}
			if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != want {
				t.Fatal(time.Since(start), err)
			}
		})
	}
}

func TestPluginOCRRequestTimeout(t *testing.T) {
	// HTTP deadlines apply to one request. A longer OCR allowance still
	// starts at invocation, even when the request starts later.
	old := pluginHTTP
	pluginHTTP = &http.Client{Transport: stalledTransport{}}
	t.Cleanup(func() { pluginHTTP = old })
	for _, tc := range []struct {
		seconds int
		want    time.Duration
	}{
		{3, 8 * time.Second},
		{65, 65 * time.Second},
		{300, 120 * time.Second},
	} {
		synctest.Test(t, func(t *testing.T) {
			b := install(t, map[string]string{
				"manifest.json": strings.Replace(manifest, "translate", "ocr", 1),
				"index.js": `export async function ocr({timeout},ctx){
					await new Promise(resolve=>setTimeout(resolve,5000))
					await ctx.http.get("https://example.com",{timeout})
					return "late"
				}`,
			}, "https://example.com")
			start := time.Now()
			_, err := b.Run(t.Context(), "ocr", map[string]any{"timeout": tc.seconds}, nil, nil)
			if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != tc.want {
				t.Fatal(tc.seconds, time.Since(start), err)
			}
		})
	}
}
