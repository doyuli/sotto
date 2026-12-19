package siliconflow

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sotto/internal/service"
)

func TestConfiguredChatModels(t *testing.T) {
	for _, tc := range []struct {
		model, want              string
		hunyuan, disableThinking bool
	}{
		{"", "tencent/Hunyuan-MT-7B", true, false},
		{" \t", "tencent/Hunyuan-MT-7B", true, false},
		{" Pro/tencent/Hunyuan-MT-7B ", "Pro/tencent/Hunyuan-MT-7B", true, false},
		{" Qwen/Qwen3-8B ", "Qwen/Qwen3-8B", false, true},
		{"Pro/Qwen/Qwen3-32B", "Pro/Qwen/Qwen3-32B", false, true},
		{"Qwen/Qwen3-30B-A3B-Thinking-2507", "Qwen/Qwen3-30B-A3B-Thinking-2507", false, false},
		{"Qwen/Qwen3-30B-A3B-Instruct-2507", "Qwen/Qwen3-30B-A3B-Instruct-2507", false, false},
		{"custom-model", "custom-model", false, false},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%q/stream=%t", tc.model, stream), func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var input struct {
						Model          string
						Stream         bool
						Messages       []struct{ Role, Content string }
						Thinking       *struct{ Type string }
						EnableThinking *bool `json:"enable_thinking"`
					}
					if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
						t.Error(err)
					}
					if input.Model != tc.want || input.Stream != stream {
						t.Errorf("model = %q, stream = %t", input.Model, input.Stream)
					}
					if tc.hunyuan {
						if len(input.Messages) != 1 || input.Messages[0].Role != "user" ||
							!strings.HasPrefix(input.Messages[0].Content, "把下面的文本翻译成中文（简体），不要额外解释。") ||
							!strings.HasSuffix(input.Messages[0].Content, "\n\nBonjour !") {
							t.Errorf("lost Hunyuan template: %+v", input.Messages)
						}
					} else if len(input.Messages) != 2 || input.Messages[0].Role != "system" ||
						!strings.Contains(input.Messages[0].Content, "from French into Simplified Chinese") ||
						input.Messages[1].Role != "user" || input.Messages[1].Content != "Bonjour !" {
						t.Errorf("unexpected general chat prompt: %+v", input.Messages)
					}
					if (input.EnableThinking != nil) != tc.disableThinking || (input.EnableThinking != nil && *input.EnableThinking) || input.Thinking != nil {
						t.Errorf("unexpected SiliconFlow thinking options: %+v", input)
					}
					if stream {
						w.Header().Set("Content-Type", "text/event-stream")
						fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"hidden\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"你好！\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
					} else {
						fmt.Fprint(w, `{"choices":[{"message":{"content":"你好！"},"finish_reason":"stop"}]}`)
					}
				}))
				defer server.Close()
				translator := Provider{Client: server.Client(), Endpoint: server.URL}
				d := translator.Definition()
				conn := service.Connection{InstanceID: d.ID, Name: d.Name, ServiceOptions: d.EffectiveOptions(service.ServiceOptions{Model: tc.model}), Credentials: service.Credentials{"key": "fixture"}}
				req := service.Request{Text: "Bonjour !", SourceLang: "fr", TargetLang: "zh-HANS"}
				var res service.Result
				var err error
				if stream {
					var updates []service.Result
					res, err = translator.Stream(context.Background(), req, conn, func(r service.Result) { updates = append(updates, r) })
					if len(updates) != 1 || updates[0].Text != "你好！" {
						t.Errorf("streamed updates = %+v", updates)
					}
				} else {
					res, err = translator.Translate(context.Background(), req, conn)
				}
				if err != nil || res != (service.Result{Service: "siliconflow", Text: "你好！"}) {
					t.Errorf("result = %+v, err = %v", res, err)
				}
			})
		}
	}
}
