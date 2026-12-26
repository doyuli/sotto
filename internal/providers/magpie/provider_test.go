package magpie

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"sotto/internal/providers/internal/testhttp"
	"sotto/internal/service"
)

func TestMagpieVerifiesGatewayBeforeSendingText(t *testing.T) {
	// A different HTTP service can be listening on the configured port.
	var called atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Add(1)
		io.WriteString(w, `{"name":"other-service"}`)
	}))
	t.Cleanup(server.Close)
	port := server.Listener.Addr().(*net.TCPAddr).Port
	_, err := (Provider{}).Stream(t.Context(), service.Request{Text: "hello", TargetLang: "zh-HANS"}, service.Connection{ServiceOptions: service.ServiceOptions{Port: port}}, nil)
	if err == nil || called.Load() != 1 || !strings.Contains(service.UserMessage(err), "未发现 Magpie") {
		t.Fatalf("discovery err=%v calls=%d", err, called.Load())
	}
}

func TestMagpieDoesNotSilentlyChangeSelectedModel(t *testing.T) {
	gateway := Gateway{Models: []string{"group/translation", "workbuddy/auto"}}
	if selected, err := gateway.SelectModel(""); selected != "" || err == nil {
		t.Fatalf("ambiguous catalog selected %q, err=%v", selected, err)
	}
	if selected, err := gateway.SelectModel("group/translation"); selected != "group/translation" || err != nil {
		t.Fatalf("explicit selection = %q, err=%v", selected, err)
	}
	gateway.Models = []string{"workbuddy/auto"}
	if selected, err := gateway.SelectModel("group/translation"); selected != "" || err == nil {
		t.Fatalf("removed model replaced with %q, err=%v", selected, err)
	}
}

func TestMagpieDoesNotFollowRedirects(t *testing.T) {
	var redirected atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected.Add(1)
	}))
	t.Cleanup(destination.Close)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/hello":
			io.WriteString(w, `{"name":"magpie"}`)
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"group/translation"}]}`)
		default:
			http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
		}
	}))
	t.Cleanup(server.Close)

	port := server.Listener.Addr().(*net.TCPAddr).Port
	_, err := (Provider{}).Stream(t.Context(), service.Request{Text: "hello", TargetLang: "zh-HANS"}, service.Connection{ServiceOptions: service.ServiceOptions{Port: port}}, nil)
	if err == nil || redirected.Load() != 0 {
		t.Fatalf("redirect err=%v redirected=%d", err, redirected.Load())
	}
}

func TestMagpieDiscoversConfiguredPortAndStreams(t *testing.T) {
	// A custom gateway port must be discovered and reused for the selected model.
	var hello, catalogs, requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer magpie-sotto" {
			t.Error("missing Magpie client identity")
		}
		switch r.URL.Path {
		case "/api/hello":
			hello.Add(1)
			io.WriteString(w, `{"name":"magpie","version":"1.0.0"}`)
		case "/v1/models":
			if catalogs.Add(1) == 1 {
				io.WriteString(w, `{"data":[{"id":"group/translation","reasoning_levels":["none","high"]}]}`)
			} else {
				io.WriteString(w, `{"data":[{"id":"group/translation","reasoning_levels":["none","high"]},{"id":"other/chat","reasoning_levels":["low","high"]}]}`)
			}
		case "/v1/chat/completions":
			request := requests.Add(1)
			var payload struct {
				Model           string
				Stream          bool
				Messages        []struct{ Role, Content string }
				ReasoningEffort json.RawMessage `json:"reasoning_effort"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode request: %v", err)
			}
			// Sending "none" to a model that only offers low/high can reject the entire request.
			wantModel, wantEffort := "group/translation", `"none"`
			if request == 3 {
				wantModel, wantEffort = "other/chat", ""
			}
			if !payload.Stream || payload.Model != wantModel || string(payload.ReasoningEffort) != wantEffort ||
				!slices.ContainsFunc(payload.Messages, func(m struct{ Role, Content string }) bool {
					return m.Role == "user" && strings.HasPrefix(strings.ToLower(m.Content), "hello")
				}) {
				t.Errorf("unexpected translation request: %+v", payload)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\ndata: [DONE]\n\n")
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.Mkdir(filepath.Join(dir, "magpie"), 0700); err != nil {
		t.Fatal(err)
	}
	port := server.Listener.Addr().(*net.TCPAddr).Port
	if err := os.WriteFile(filepath.Join(dir, "magpie", "settings.json"), fmt.Appendf(nil, `{"port":%d}`, port), 0600); err != nil {
		t.Fatal(err)
	}

	req := service.Request{Text: "hello", TargetLang: "zh-HANS"}
	gateway, err := (Provider{}).Connect(t.Context(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := gateway.Stream(t.Context(), req, service.Connection{}, nil)
		if err != nil || got.Text != "你好" {
			t.Fatalf("translation = %+v, err = %v", got, err)
		}
	}
	if hello.Load() != 1 || catalogs.Load() != 1 || requests.Load() != 2 {
		t.Fatalf("hello=%d catalogs=%d translations=%d", hello.Load(), catalogs.Load(), requests.Load())
	}

	conn := service.Connection{ServiceOptions: service.ServiceOptions{Model: "other/chat", Port: port}}
	if _, err := (Provider{}).Stream(t.Context(), req, conn, nil); err != nil {
		t.Fatal(err)
	}
}

func TestMagpieQuotaFeedback(t *testing.T) {
	// Magpie used to report exhausted upstream credits as temporary throttling.
	const quota = "Magpie：额度不足，请检查服务商账户或切换模型"
	prev := magpieHTTPClient
	t.Cleanup(func() { magpieHTTPClient = prev })
	build := func(client *http.Client) testhttp.ChatProvider {
		magpieHTTPClient = client
		return Provider{endpoint: testhttp.Endpoint, model: "group/translation"}
	}
	testhttp.CheckErrors(t, build, []testhttp.ChatError{
		{Name: "quota type", Status: 429, Body: `{"error":{"type":"insufficient_quota","message":"private"}}`, Want: quota},
		{Name: "balance code", Status: 429, Body: `{"error":{"code":"credit_balance_exhausted"}}`, Want: quota},
		{Name: "rate limit", Status: 429, Body: `{"error":{"code":"rate_limit_exceeded","message":"private"}}`, Want: "Magpie：请求过于频繁，请稍后重试"},
	})
	testhttp.CheckStreamError(t, build, `{"error":{"code":"insufficient_quota","message":"private"}}`, quota)
}

func TestChatPrompts(t *testing.T) {
	const model = "group/translation"
	testhttp.CheckChatPrompts(t, model, func(endpoint string) testhttp.ChatProvider { return Provider{endpoint: endpoint, model: model} }, testhttp.CheckStandardMessages)
}
