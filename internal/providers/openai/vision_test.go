package openai

import (
	"encoding/json"
	"net/http"
	"testing"

	"sotto/internal/providers/internal/testhttp"
	"sotto/internal/service"
	"sotto/internal/service/recognition"
)

func TestVisionRequest(t *testing.T) {
	for _, tc := range []struct{ name, prompt, want string }{
		{"default", "", DefaultPrompt},
		{"override", "保留表格格式", "保留表格格式"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: testhttp.Transport(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != "https://example.com/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test" {
					t.Fatal("invalid endpoint or key")
				}
				var req struct {
					Model    string
					Messages []struct {
						Content []struct {
							Text  string
							Image struct{ URL string } `json:"image_url"`
						}
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != "vl" || len(req.Messages) != 1 || len(req.Messages[0].Content) != 2 {
					t.Fatal("bad vision request")
				}
				parts := req.Messages[0].Content
				if parts[0].Text != tc.want || parts[1].Image.URL != "data:image/png;base64,image" {
					t.Fatal("missing OCR prompt or PNG")
				}
				return testhttp.Response(200, `{"choices":[{"message":{"content":"ok"}}]}`), nil
			})}
			conn := recognition.Connection{BaseURL: "https://example.com/v1/", Model: "vl", Credentials: service.Credentials{"secret": "test"}, Client: client}
			if _, err := Vision().Recognize(t.Context(), recognition.Request{PNG: "image", Prompt: tc.prompt}, conn); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A model error must stay actionable without exposing the response or the key.
func TestVisionModelErrors(t *testing.T) {
	for _, status := range []int{400, 404} {
		client := &http.Client{Transport: testhttp.Transport(func(*http.Request) (*http.Response, error) {
			return testhttp.Response(status, "sensitive upstream details"), nil
		})}
		conn := recognition.Connection{BaseURL: "https://example.invalid/v1", Client: client}
		_, err := Vision().Recognize(t.Context(), recognition.Request{PNG: "image"}, conn)
		if err != recognition.ErrModel {
			t.Fatalf("status=%d, got %v", status, err)
		}
	}
}
