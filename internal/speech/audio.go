package speech

import (
	"context"
	"fmt"
	"io"
	"net/http"
)

const maxAudioBytes = 2 << 20

func fetchAudio(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create pronunciation request: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get pronunciation: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get pronunciation: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAudioBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read pronunciation: %w", err)
	}
	if len(data) == 0 || len(data) > maxAudioBytes {
		return nil, fmt.Errorf("invalid pronunciation size: %d", len(data))
	}
	return data, nil
}
