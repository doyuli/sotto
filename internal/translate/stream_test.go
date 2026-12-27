package translate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/plugin"
	"sotto/internal/service"
)

type streamChunks struct {
	calls int
	fail  bool
}

func (*streamChunks) Definition() config.ServiceDefinition {
	return config.TranslationDefinition("google")
}
func (*streamChunks) Translate(context.Context, service.Request, service.Connection) (Result, error) {
	panic("stream expected")
}
func (s *streamChunks) Stream(_ context.Context, _ service.Request, _ service.Connection, emit func(Result)) (Result, error) {
	s.calls++
	text := fmt.Sprintf("译文%d", s.calls)
	emit(Result{Text: text})
	res := Result{Text: text}
	if s.fail && s.calls == 2 {
		return res, fmt.Errorf("offline")
	}
	return res, nil
}

func TestStreamingLongTextMergesProgressAndErrors(t *testing.T) {
	for _, fail := range []bool{false, true} {
		s := &streamChunks{fail: fail}
		var got []string
		cfg := config.Default()
		cfg.Services = config.ServiceSettings{{ID: "google", Provider: "google", Enabled: true}}
		var res Result
		RunWith(context.Background(), []service.Translator{s}, cfg, nil, Request{TargetLang: "zh-HANS", Text: strings.Repeat("字", maxChunkRunes+1)}, func(r Result) {
			if r.Streaming {
				got = append(got, r.Text)
			}
			res = r
		})
		if len(got) == 0 || got[0] != "译文1" || res.Streaming || res.Text != "译文1\n译文2" || (res.Err != "") != fail {
			t.Errorf("progress=%v result=%+v", got, res)
		}
		if fail && !strings.Contains(res.Err, "offline") {
			t.Errorf("lost provider error: %s", res.Err)
		}
	}
}

func TestProgressCoalescesPrefixesAndStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var got []string
		progress, stop := streamProgressWithPrefix(context.Background(), func(r Result) { got = append(got, r.Text) })
		progress("first\n", Result{Text: "a"})
		progress("first\n", Result{Text: "ab"})
		progress("first\nsecond\n", Result{Text: "c"})
		time.Sleep(40 * time.Millisecond)
		synctest.Wait()
		if len(got) != 2 || got[1] != "first\nsecond\nc" {
			t.Fatal(got)
		}
		progress("obsolete\n", Result{Text: "d"})
		stop()
		time.Sleep(time.Second)
		synctest.Wait()
		if len(got) != 2 {
			t.Fatal("partial emitted after terminal result")
		}
	})
}

type customStream struct {
	fakeTranslator
	input string
}

func (s *customStream) Stream(_ context.Context, req service.Request, conn service.Connection, emit func(Result)) (Result, error) {
	s.input = req.Text
	res := Result{Text: "  'x'\n"}
	emit(res)
	return res, nil
}

func TestCustomModeStream(t *testing.T) {
	// Whole-document tasks keep the original input and formatting through the final update.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("openai")
	cfg.Services.Find("openai").Prompt = config.PromptSettings{Mode: config.Custom, Custom: "codes: {{text}}"}
	req := Request{Original: "getUserInfo", Text: "get User Info", TargetLang: "en"}
	provider := &customStream{fakeTranslator: fakeTranslator{name: "openai"}}
	var got []Result
	RunWith(t.Context(), []service.Translator{provider}, cfg, fakeKeys{keys.OpenAIKey: "fixture"}, req, func(res Result) { got = append(got, res) })
	if provider.input != req.Original || len(got) != 2 || !got[0].Streaming || got[1].Streaming {
		t.Fatalf("input=%q results=%v", provider.input, got)
	}
	for _, res := range got {
		if res.Service != "openai" || res.Mode != config.Custom || res.Text != "  'x'\n" || res.Err != "" {
			t.Fatalf("custom: %+v, text=%q", res, res.Text)
		}
	}
}

type rejectedStream struct{ fakeTranslator }

func (rejectedStream) Stream(_ context.Context, _ service.Request, _ service.Connection, emit func(Result)) (Result, error) {
	emit(Result{Text: "已有译文"})
	return Result{}, service.ErrUnsupportedDirection
}

func TestDirectionPreservesStream(t *testing.T) {
	// A terminal rejection must not hide text already accepted from the stream.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("google")
	var final Result
	RunWith(t.Context(), []service.Translator{rejectedStream{fakeTranslator{name: "google"}}}, cfg, nil, Request{Text: "hello", TargetLang: "zh-HANS"}, func(r Result) { final = r })
	if final.Text != "已有译文" || final.Err == "" || final.UnsupportedDirection || final.Streaming {
		t.Fatalf("final=%+v", final)
	}
}

type slowPluginStream struct{ fakeTranslator }

func (slowPluginStream) Stream(ctx context.Context, r service.Request, _ service.Connection, emit func(Result)) (Result, error) {
	emit(Result{Text: r.Text})
	select {
	case <-time.After(3 * time.Minute):
		return Result{Text: r.Text}, nil
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
}

func TestPluginDocumentTimeout(t *testing.T) {
	// Splitting a document must not give every chunk a new five-minute budget.
	synctest.Test(t, func(t *testing.T) {
		p := plugin.Package{Manifest: plugin.Manifest{Source: plugin.SourceSotto, ID: "slow"}}
		conn := service.Connection{Plugin: p.Bind("")}
		start := time.Now()
		r, err := translateParts(t.Context(), slowPluginStream{}, Request{}, conn, []string{"one", "two", "three"}, nil)
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 300*time.Second || r.Text != "one\ntwo" {
			t.Fatal(time.Since(start), r.Text, err)
		}
	})
}
