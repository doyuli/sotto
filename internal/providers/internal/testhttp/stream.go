package testhttp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"sotto/internal/service"
)

// Pause the response until the client publishes both cumulative snapshots.
// A provider that buffers the whole response would never show live progress.
func checkStreaming(t *testing.T, model string, build func(string) ChatProvider) {
	t.Helper()
	release := make(chan struct{})
	d := build(Endpoint).Definition()
	custom := d.Modes && (d.ModeFilter == nil || d.ModeFilter(model))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Stream   bool
			Messages []Message
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || !payload.Stream {
			t.Errorf("stream request: %+v, %v", payload, err)
		}
		if custom && (len(payload.Messages) != 1 || payload.Messages[0] != (Message{Role: "user", Content: "codes: getUserInfo"})) {
			t.Errorf("custom messages = %+v", payload.Messages)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": heartbeat\r\n\r\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"role":"assistant"}}]}`+"\r\n\r\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"  'x"}}]}`+"\r\n\r\n")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"'\n"}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}

data: {"choices":[],"usage":{}}

data: [DONE]

`)
	}))
	defer server.Close()
	p := build(server.URL + "/v1/chat/completions")

	conn := chatConnection(d)
	conn.ServiceOptions = d.EffectiveOptions(service.ServiceOptions{BaseURL: server.URL + "/v1", Model: model})

	want := []string{"'x", "'x'"}
	if custom {
		conn.Mode, conn.Instructions = service.Custom, "codes: {{text}}"
		want = []string{"  'x", "  'x'\n"}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var updates []string
	res, err := p.Stream(ctx, service.Request{Text: "getUserInfo", TargetLang: "en"}, conn, func(r service.Result) {
		if !r.Streaming || r.Mode != conn.Mode {
			t.Errorf("wrong progress mode: %+v", r)
		}
		updates = append(updates, r.Text)
		if len(updates) == 2 {
			close(release)
		}
	})
	if err != nil || res.Streaming || res.Mode != conn.Mode || res.Text != want[1] || !slices.Equal(updates, want) {
		t.Fatalf("updates=%q result=%+v err=%v", updates, res, err)
	}
}
