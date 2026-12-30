package translate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sotto/internal/config"
	"sotto/internal/keys"
)

func TestDictionaryServiceProbe(t *testing.T) {
	// The default translation probe is a phrase, which the dictionary rejects.
	if err := Test(t.Context(), "dictionary", config.Default(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestConnectionProbeDoesNotRequireStreaming(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"stream":false`) || r.Header.Get("Accept") != "application/json" {
			t.Error("connection probe requested streaming")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"你好世界"}}]}`)
	}))
	defer server.Close()
	cfg := config.Default()
	cfg.Services.Find("openai").BaseURL = server.URL
	if err := Test(context.Background(), "openai", cfg, fakeKeys{keys.OpenAIKey: "test"}); err != nil {
		t.Fatal(err)
	}
}

func TestOpenAIProbeAndStreamUseModelDefaults(t *testing.T) {
	// A fixed temperature caused HTTP 400 on models that reject sampling overrides.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for _, param := range []string{"temperature", "top_p", "reasoning_effort"} {
			if _, sent := body[param]; sent {
				t.Errorf("stream=%v: unexpected %s", body["stream"], param)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}
		if body["stream"] == true {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"你好"}}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"你好"}}]}`)
	}))
	defer server.Close()

	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("openai")
	s := cfg.Services.Find("openai")
	s.BaseURL, s.Model = server.URL+"/v1", "custom-model"
	creds := fakeKeys{keys.OpenAIKey: "test"}
	if err := Test(t.Context(), s.ID, cfg, creds); err != nil {
		t.Errorf("probe: %v", err)
	}
	var partial, final Result
	Run(t.Context(), cfg, creds, nil, Request{Text: "hello", TargetLang: "zh-HANS"}, func(res Result) {
		if res.Streaming {
			partial = res
		} else {
			final = res
		}
	})
	if partial.Text != "你好" || final.Text != "你好" || final.Err != "" {
		t.Errorf("partial = %+v, final = %+v", partial, final)
	}
}

func TestMultipleOpenAICompatibleServicesRunIndependently(t *testing.T) {
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"content":"译文一"}}]}`)
	}))
	defer srv1.Close()

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key-2" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"content":"译文二"}}]}`)
	}))
	defer srv2.Close()

	cfg := config.Default()
	cfg.Services = append(cfg.Services,
		config.Service{ID: "openai-one", Provider: "openai-compatible", Name: "服务一", ServiceOptions: config.ServiceOptions{BaseURL: srv1.URL, Model: "m1"}},
		config.Service{ID: "openai-two", Provider: "openai-compatible", Name: "服务二", ServiceOptions: config.ServiceOptions{BaseURL: srv2.URL, Model: "m2"}},
	)
	cfg.Services = cfg.Services.WithEnabled("openai-one", "openai-two")
	cfg.Services = cfg.Services.Reorder("openai-one", "openai-two")
	cfg = config.Normalize(cfg)

	creds := fakeKeys{
		keys.OpenAIKeyFor("openai-one"): "key-1",
		keys.OpenAIKeyFor("openai-two"): "key-2",
	}
	configured := Configured(cfg, creds)
	if !slices.Contains(configured, "openai-one") || !slices.Contains(configured, "openai-two") {
		t.Fatalf("Configured missing custom OpenAI services: %v", configured)
	}

	var mu sync.Mutex
	got := map[string]Result{}
	Run(context.Background(), cfg, creds, nil, Request{Text: "hello", SourceLang: "en", TargetLang: "zh-HANS"}, func(res Result) {
		if !res.Streaming {
			mu.Lock()
			got[res.Service] = res
			mu.Unlock()
		}
	})
	if got["openai-one"].Text != "译文一" || got["openai-two"].Text != "译文二" {
		t.Fatalf("unexpected multi-OpenAI results: %+v", got)
	}
	if err := Test(context.Background(), "openai-two", cfg, fakeKeys{keys.OpenAIKeyFor("openai-two"): "wrong"}); err == nil || !strings.Contains(UserMessage(err), "凭证无效") {
		t.Fatalf("Test(openai-two) = %v", err)
	}
}

func TestKeylessLoopbackTranslation(t *testing.T) {
	// Local probes and translations used to reject endpoints without a token.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, sent := r.Header["Authorization"]; sent {
			t.Error("sent an authorization header without a key")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"你好"}}]}`)
	}))
	defer server.Close()
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("openai")
	s := cfg.Services.Find("openai")
	s.BaseURL = server.URL + "/v1"
	if err := Test(t.Context(), s.ID, cfg, nil); err != nil {
		t.Fatal(err)
	}
	var got Result
	Run(t.Context(), cfg, nil, nil, Request{Text: "hello", SourceLang: "en", TargetLang: "zh-HANS"}, func(res Result) { got = res })
	if got.Text != "你好" || got.Err != "" {
		t.Fatalf("keyless translation failed: %+v", got)
	}
	for _, base := range []string{"https://localhost.example/v1", "http://192.168.1.2/v1", "https://localhost@remote.example/v1", config.DefaultOpenAIBaseURL} {
		s.BaseURL = base
		if Available(s.ID, nil, cfg) || Test(t.Context(), s.ID, cfg, nil) != ErrNotConfigured {
			t.Fatalf("accepted a remote endpoint without a key: %s", base)
		}
	}
}

func TestKeylessTranslationStaysOnLoopbackEndpoint(t *testing.T) {
	// A 307 would otherwise replay the source text at a different destination.
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("forwarded the translation to a second endpoint")
	}))
	defer other.Close()
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer local.Close()
	cfg := config.Default()
	cfg.Services.Find("openai").BaseURL = local.URL
	if err := Test(t.Context(), "openai", cfg, nil); err == nil {
		t.Fatal("accepted redirected local translation")
	}
}

func TestChatStreamCancellation(t *testing.T) {
	closed := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(closed)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("openai")
	cfg.Services.Find("openai").BaseURL = server.URL
	var got []Result
	Run(ctx, cfg, fakeKeys{keys.OpenAIKey: "fixture"}, nil, Request{Text: "hi", TargetLang: "en"}, func(res Result) { got = append(got, res); cancel() })
	if len(got) != 1 || !got[0].Streaming {
		t.Errorf("cancellation emitted stale completion: %+v", got)
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Error("HTTP request was not canceled")
	}
}

func TestMagpieReusesDiscoveryAcrossChunks(t *testing.T) {
	var hello, catalogs, requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/hello":
			hello.Add(1)
			fmt.Fprint(w, `{"name":"magpie"}`)
		case "/v1/models":
			catalogs.Add(1)
			fmt.Fprint(w, `{"data":[{"id":"chat"},{"id":"other/chat"}]}`)
		case "/v1/chat/completions":
			requests.Add(1)
			if r.Header.Get("Accept") != "text/event-stream" {
				t.Error("gateway requires a streaming request")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cfg := config.Default()
	cfg.Services.Find("magpie").Port = server.Listener.Addr().(*net.TCPAddr).Port
	cfg.Services.Find("magpie").Model = "chat"
	cfg.Services = cfg.Services.WithEnabled("magpie")
	var final Result
	parts := strings.Repeat("hello\n", maxChunkRunes/6+1)
	Run(t.Context(), cfg, nil, nil, Request{Text: parts, TargetLang: "zh-HANS"}, func(result Result) {
		if !result.Streaming {
			final = result
		}
	})
	if final.Service != "magpie" || final.Text != "你好\n你好" || final.Err != "" {
		t.Fatalf("translation = %+v", final)
	}
	if hello.Load() != 1 || catalogs.Load() != 1 || requests.Load() != 2 {
		t.Fatalf("hello=%d catalogs=%d translations=%d", hello.Load(), catalogs.Load(), requests.Load())
	}
	cfg.Services.Find("magpie").Model = "other/chat"
	if err := Test(t.Context(), "magpie", cfg, nil); err != nil {
		t.Fatalf("connection test failed: %v", err)
	}
}

func TestMagpieInvalidPromptSkipsDiscovery(t *testing.T) {
	// An unavailable gateway used to mask a local prompt error.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected gateway discovery: %s", r.URL.Path)
	}))
	defer server.Close()
	cfg := config.Default()
	service := cfg.Services.Find("magpie")
	service.Port = server.Listener.Addr().(*net.TCPAddr).Port
	service.Prompt.Mode = config.Custom
	if err := Test(t.Context(), "magpie", cfg, nil); err == nil || UserMessage(err) != UserMessage(service.ValidatePrompt()) {
		t.Fatalf("probe error = %v", err)
	}
}
