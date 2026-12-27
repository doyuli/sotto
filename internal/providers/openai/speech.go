package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"sotto/internal/providers/internal/speechhttp"
)

// Speech returns a single bounded MP3 clip. Never follow redirects with the
// user's text or credentials, or surface an endpoint's response body.
func Speech(ctx context.Context, base, key, model, voice, text string, speed float64) ([]byte, error) {
	body, err := json.Marshal(map[string]any{"model": model, "voice": voice, "input": text, "speed": speed, "response_format": "mp3"})
	if err != nil {
		return nil, fmt.Errorf("encode speech: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/audio/speech", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create speech request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return speechhttp.MP3(req)
}
