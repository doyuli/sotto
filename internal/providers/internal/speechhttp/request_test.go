package speechhttp

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSpeechResponseLimit(t *testing.T) {
	// A truncated binary response could still have a valid MP3 header.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ID3clip")) }))
	defer server.Close()
	for _, limit := range []int64{6, 7} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		data, err := Read(req, limit)
		if limit == 6 && (err == nil || len(data) != 0) || limit == 7 && (err != nil || string(data) != "ID3clip") {
			t.Fatalf("limit %d: %q %v", limit, data, err)
		}
	}
}
