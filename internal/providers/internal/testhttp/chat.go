package testhttp

import (
	"net/http"
	"testing"

	"sotto/internal/service"
)

// ChatError is an HTTP fixture and the only message that may reach the user.
type ChatError struct {
	Name, Body, Want string
	Status           int
}

type ChatProvider interface {
	service.Translator
	service.StreamingTranslator
}

func CheckErrors(t *testing.T, build func(*http.Client) ChatProvider, cases []ChatError) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			client := &http.Client{Transport: Transport(func(*http.Request) (*http.Response, error) { return Response(tc.Status, tc.Body), nil })}
			impl := build(client)
			_, err := impl.Translate(t.Context(), service.Request{Text: "hello", TargetLang: "zh-HANS"}, chatConnection(impl.Definition()))
			if got := service.UserMessage(err); got != tc.Want {
				t.Errorf("message = %q, want %q", got, tc.Want)
			}
		})
	}
}

func CheckStreamError(t *testing.T, build func(*http.Client) ChatProvider, body, want string) {
	t.Helper()
	client := &http.Client{Transport: Transport(func(*http.Request) (*http.Response, error) {
		return Response(200, `data: {"choices":[{"delta":{"content":"已有译文"}}]}

data: `+body+"\n\n"), nil
	})}
	var progress []string
	impl := build(client)
	res, err := impl.Stream(t.Context(), service.Request{Text: "hello", TargetLang: "en"}, chatConnection(impl.Definition()), func(r service.Result) { progress = append(progress, r.Text) })
	if res.Text != "已有译文" || len(progress) != 1 || progress[0] != "已有译文" || service.UserMessage(err) != want {
		t.Fatalf("result = %+v, progress = %v, err = %v", res, progress, err)
	}
}

func chatConnection(d service.ServiceDefinition) service.Connection {
	return service.Connection{InstanceID: d.ID, Name: d.Name, ServiceOptions: d.EffectiveOptions(service.ServiceOptions{BaseURL: Endpoint}), Credentials: d.Credentials.Scope(func(string) string { return "test-key" })}
}

const Endpoint = "https://example.invalid"
