package translate

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/service"
)

// fakeTranslator reports a canned result, possibly after an error.
type fakeTranslator struct {
	name string
	res  Result
	err  error
}

func (f fakeTranslator) Definition() config.ServiceDefinition {
	return config.TranslationDefinition(f.name)
}

func (f fakeTranslator) Translate(context.Context, service.Request, service.Connection) (Result, error) {
	if f.err != nil {
		return Result{}, f.err
	}
	return f.res, nil
}

func TestRunFanOut(t *testing.T) {
	all := []service.Translator{
		fakeTranslator{name: "google", res: Result{Service: "google", Text: "甲"}},
		fakeTranslator{name: "index-translate", res: Result{Service: "index-translate", Text: "乙"}},
		fakeTranslator{name: "youdaoweb", res: Result{Service: "youdaoweb"}, err: service.ErrQuota},
		fakeTranslator{name: "magpie", res: Result{Service: "magpie", Text: "不应出现"}},
	}
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("index-translate", "google", "youdaoweb")
	var mu sync.Mutex
	var got []Result
	RunWith(context.Background(), all, cfg, nil, Request{Text: "x", TargetLang: "en"}, func(res Result) {
		mu.Lock()
		got = append(got, res)
		mu.Unlock()
	})
	if len(got) != 3 {
		t.Fatalf("results = %v, want 3", got)
	}
	// The quota error becomes a user-facing message on its card.
	var c Result
	for _, r := range got {
		if r.Service == "youdaoweb" {
			c = r
		}
	}
	if c.Err != "本月额度已用完" {
		t.Errorf("c = %+v, want quota message", c)
	}
}

func TestRunAllEnabled(t *testing.T) {
	all := []service.Translator{fakeTranslator{name: "google", res: Result{Service: "google", Text: "甲"}}}
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("google")
	var count int
	RunWith(context.Background(), all, cfg, nil, Request{TargetLang: "en"}, func(Result) { count++ })
	if count != 1 {
		t.Errorf("count = %d, want 1", count)
	}
}

func TestRunTranslatorsFollowSettingsOrder(t *testing.T) {
	all := []service.Translator{
		fakeTranslator{name: "google"},
		fakeTranslator{name: "index-translate"},
		fakeTranslator{name: "youdaoweb"},
	}
	got := buildPlan(all, config.Default().Services.WithEnabled("youdaoweb", "google").Reorder("youdaoweb", "google"), Request{TargetLang: "zh-HANS"}).Running
	var names []string
	for _, t := range got {
		names = append(names, t.ID)
	}
	if !reflect.DeepEqual(names, []string{"youdaoweb", "google"}) {
		t.Errorf("order = %v", names)
	}
}

func TestPlanNextClassifiesWrappedDirectionFailure(t *testing.T) {
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("google")
	plan := buildPlan([]service.Translator{fakeTranslator{name: "google"}}, cfg.Services, Request{TargetLang: "zh-HANS"})
	_, err := plan.NextMinimal(cfg.Services, map[string]error{"google": fmt.Errorf("remote: %w", service.ErrUnsupportedDirection)})
	if err == nil || err.Error() != NoSupportedDirection {
		t.Fatalf("error = %v, want %q", err, NoSupportedDirection)
	}
}

// recordingTranslator keeps every request text it was handed.
type recordingTranslator struct {
	name  string
	texts []string
}

func (r *recordingTranslator) Definition() config.ServiceDefinition {
	return config.TranslationDefinition(r.name)
}

func (r *recordingTranslator) Translate(_ context.Context, req service.Request, _ service.Connection) (Result, error) {
	r.texts = append(r.texts, req.Text)
	return Result{Service: r.name, Text: "[" + req.Text + "]"}, nil
}

func TestRunWithMergesChunks(t *testing.T) {
	text := strings.Repeat("这是一个很长的段落。", 300) // 3000 runes
	rec := &recordingTranslator{name: "google"}
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled(rec.name)
	var res Result
	RunWith(context.Background(), []service.Translator{rec}, cfg, fakeKeys{}, Request{Text: text, TargetLang: "en"}, func(r Result) { res = r })
	if res.Err != "" || res.Streaming {
		t.Fatalf("terminal result = %+v", res)
	}
	if len(rec.texts) < 2 {
		t.Fatalf("sent %d requests, want the text split", len(rec.texts))
	}
	if got := strings.Join(rec.texts, ""); got != text {
		t.Error("chunks lost or reordered text")
	}
	if res.Service != rec.name || !strings.Contains(res.Text, "这是一个很长的段落") {
		t.Errorf("merged result = %+v", res)
	}
}

func TestUserMessage(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{service.ErrQuota, "本月额度已用完"},
		{service.ErrAuth, "凭证无效，请检查设置"},
		{ErrNotConfigured, "未配置"},
		{fmt.Errorf("boom"), "boom"},
	}
	for _, tt := range tests {
		if got := UserMessage(tt.err); got != tt.want {
			t.Errorf("UserMessage(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}

func TestFanOutPreservesWholeDocument(t *testing.T) {
	// A summary must see the complete original, even alongside a chunked translation.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("google", "openai", "zhipu")
	cfg.Services.Find("openai").Prompt.Mode = config.Summarize
	cfg.Services.Find("zhipu").Prompt.Mode = config.Polish
	google, summary, polish := &recordingTranslator{name: "google"}, &recordingTranslator{name: "openai"}, &recordingTranslator{name: "zhipu"}
	original := strings.Repeat("## Paragraph\n", 500)
	cleaned := strings.Repeat("Paragraph ", 500)
	RunWith(t.Context(), []service.Translator{google, summary, polish}, cfg, fakeKeys{keys.OpenAIKey: "test", keys.ZhipuKey: "test"}, Request{TargetLang: "zh-HANS", Text: cleaned, Original: original}, func(Result) {})
	if len(google.texts) < 2 || strings.Join(google.texts, "") != cleaned || !reflect.DeepEqual(summary.texts, []string{original}) || !reflect.DeepEqual(polish.texts, summary.texts) {
		t.Fatalf("requests: %d %d %d", len(google.texts), len(summary.texts), len(polish.texts))
	}
}

func TestFanOutIsolatesInputErrors(t *testing.T) {
	// A cleanup failure must not block a summary or send empty text to the translator.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("google", "openai")
	cfg.Services.Find("openai").Prompt.Mode = config.Summarize
	google, summary := &recordingTranslator{name: "google"}, &recordingTranslator{name: "openai"}
	req := Request{Original: "  ---\n", TranslationErr: ErrEmptySource}
	var mu sync.Mutex
	got := make(map[string]Result)
	RunWith(t.Context(), []service.Translator{google, summary}, cfg, fakeKeys{keys.OpenAIKey: "test", keys.ZhipuKey: "test"}, req, func(r Result) {
		mu.Lock()
		got[r.Service] = r
		mu.Unlock()
	})
	if len(google.texts) != 0 || got["google"].Err != UserMessage(ErrEmptySource) {
		t.Fatalf("translation: %+v, requests: %q", got["google"], google.texts)
	}
	if result := got["openai"]; result.Mode != config.Summarize || result.Err != "" || result.Text != "["+req.Original+"]" {
		t.Fatalf("summary: %+v", result)
	}

	// An oversized original must not bypass the limit through a short cleaned input.
	summary.texts = nil
	req = Request{Text: "short", Original: strings.Repeat("x", MaxInputRunes+1)}
	var result Result
	RunWith(t.Context(), []service.Translator{summary}, cfg, fakeKeys{keys.OpenAIKey: "test", keys.ZhipuKey: "test"}, req, func(r Result) { result = r })
	if len(summary.texts) != 0 || result.Mode != config.Summarize || result.Err != UserMessage(ErrInputLimit) {
		t.Fatalf("summary: %v, requests: %d", result.Err, len(summary.texts))
	}
}

func TestManualServiceDispatch(t *testing.T) {
	// A configured task must not receive text until its own card is invoked.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("openai", "google")
	cfg.Services.Find("openai").Prompt.Mode = config.Summarize
	cfg.Services.Find("openai").Manual = true
	summary, google := &recordingTranslator{name: "openai"}, &recordingTranslator{name: "google"}
	run := func(only string) {
		RunWith(t.Context(), []service.Translator{summary, google}, cfg, fakeKeys{keys.OpenAIKey: "test", keys.ZhipuKey: "test"}, Request{TargetLang: "zh-HANS", OnlyService: only, Text: "clean", Original: "  original"}, func(Result) {})
	}
	run("")
	if len(summary.texts) != 0 || !reflect.DeepEqual(google.texts, []string{"clean"}) {
		t.Fatalf("automatic dispatch: %v, %v", summary.texts, google.texts)
	}
	run("openai")
	run("")
	if !reflect.DeepEqual(summary.texts, []string{"  original"}) || len(google.texts) != 2 {
		t.Fatalf("manual dispatch leaked across requests: %v, %v", summary.texts, google.texts)
	}
}

func TestRunWithOmitsDictionaryMissAlongsideTranslation(t *testing.T) {
	// A missing dictionary word should emit no card while other providers complete.
	all := []service.Translator{
		fakeTranslator{name: "google", res: Result{Service: "google", Text: "甲"}},
		fakeTranslator{name: "dictionary", err: service.ErrSkip},
	}
	cfg := config.Default()
	cfg.Services = config.ServiceSettings{{ID: "google", Provider: "google", Enabled: true}, {ID: "dictionary", Provider: "dictionary", Enabled: true}}
	results := make(chan Result, len(all))
	RunWith(t.Context(), all, cfg, fakeKeys{"google": "1"}, Request{TargetLang: "zh-HANS", Text: "zzznodictionaryentry"}, func(r Result) {
		results <- r
	})
	close(results)
	got := make(map[string]Result)
	for res := range results {
		got[res.Service] = res
	}
	if len(got) != 1 || got["google"].Text != "甲" {
		t.Fatalf("expected only the translation, got %+v", got)
	}
}

type sessionTranslator struct {
	fakeTranslator
	runs []*chunkSession
}

type chunkSession struct {
	fakeTranslator
	requests []service.Request
}

func (p *sessionTranslator) ForRun() service.Translator {
	session := &chunkSession{fakeTranslator: p.fakeTranslator}
	p.runs = append(p.runs, session)
	return session
}

func (s *chunkSession) Translate(_ context.Context, req service.Request, _ service.Connection) (Result, error) {
	s.requests = append(s.requests, req)
	return Result{Text: req.Text}, nil
}

func TestChunkSessionScope(t *testing.T) {
	// A final one-word chunk must stay in the same translation session, never start a dictionary lookup.
	provider := &sessionTranslator{fakeTranslator: fakeTranslator{name: "google"}}
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("google")
	first := strings.Repeat("x", maxChunkRunes-1) + "\n"
	const last = "classical"
	for run := 1; run <= 2; run++ {
		var got Result
		RunWith(t.Context(), []service.Translator{provider}, cfg, nil, Request{TargetLang: "zh-HANS", Text: first + last}, func(r Result) { got = r })
		if got.Err != "" || len(provider.runs) != run {
			t.Fatalf("sessions=%d, err=%q", len(provider.runs), got.Err)
		}
		calls := provider.runs[run-1].requests
		if len(calls) != 2 || calls[0].Text != first || calls[1].Text != last || !calls[0].TranslationOnly || !calls[1].TranslationOnly {
			t.Fatalf("session %d got unexpected requests: %+v", run, calls)
		}
	}
}

type unavailableKeys struct{}

func (unavailableKeys) Get(string) string   { return "present" }
func (unavailableKeys) Err(...string) error { return keys.ErrUnavailable }

func TestKeyringFailureDoesNotBlockKeylessTranslation(t *testing.T) {
	// Failed credential reads must settle the affected card without suppressing keyless work.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("openai", "google")
	all := []service.Translator{fakeTranslator{name: "openai", res: Result{Service: "openai", Text: "should not run"}}, fakeTranslator{name: "google", res: Result{Service: "google", Text: "translated"}}}
	var mu sync.Mutex
	got := map[string]Result{}
	RunWith(context.Background(), all, cfg, unavailableKeys{}, Request{TargetLang: "zh-HANS", Text: "hello"}, func(r Result) { mu.Lock(); defer mu.Unlock(); got[r.Service] = r })
	if got["google"].Text != "translated" || got["openai"].Text != "" || !strings.Contains(got["openai"].Err, "凭据") {
		t.Fatal(got)
	}
	if err := Test(context.Background(), "openai", cfg, unavailableKeys{}); !errors.Is(err, keys.ErrUnavailable) {
		t.Fatal(err)
	}
}
