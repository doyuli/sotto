package openai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSpeechProtocol(t *testing.T) {
	// A redirect must not forward private speech input to an unselected destination.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/speech" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer sample" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			return
		}
		var body struct {
			Model, Voice, Input string
			Speed               float64
			Format              string `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "custom" || body.Voice != "narrator" || body.Speed != 1.2 || body.Format != "mp3" {
			t.Errorf("unexpected speech parameters %+v %v", body, err)
		}
		switch body.Input {
		case "你好":
			w.Write([]byte("ID3sample"))
		case "redirect":
			http.Redirect(w, r, "/other", 307)
		case "invalid":
			w.Write([]byte("not audio"))
		default:
			t.Error(body.Input)
		}
	}))
	defer server.Close()
	for _, input := range []string{"你好", "redirect", "invalid"} {
		data, err := Speech(t.Context(), server.URL+"/v1/", "sample", "custom", "narrator", input, 1.2)
		if input == "你好" {
			if err != nil || string(data) != "ID3sample" {
				t.Fatal(err)
			}
		} else if err == nil {
			t.Fatal("accepted", input)
		}
	}
}
