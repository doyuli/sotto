package volcengine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"

	"sotto/internal/providers/internal/speechhttp"
	"sotto/internal/service/synthesis"
	"sotto/internal/usermessage"
)

func Speech(ctx context.Context, key, resource string, r synthesis.Request) ([]byte, error) {
	body, err := json.Marshal(map[string]any{
		"user": map[string]string{"uid": "sotto"},
		"req_params": map[string]any{
			"text": r.Text, "speaker": r.Voice,
			"audio_params": map[string]any{
				"format": "mp3", "sample_rate": 24000,
				"speech_rate": int(math.Round((r.Rate - 1) * 100)),
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("encode Doubao speech: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://openspeech.bytedance.com/api/v3/tts/unidirectional", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create Doubao speech request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("X-Api-Resource-Id", resource)
	return speechhttp.Decode(req, 24<<20, decodeSpeech)
}

// HTTP chunk boundaries need not align with JSON objects. Only a terminal
// success event permits playback, even if earlier frames contain valid MP3.
func decodeSpeech(body io.Reader) ([]byte, error) {
	dec := json.NewDecoder(body)
	var clip []byte
	for {
		var event struct {
			Code *int
			Data []byte
		}
		if dec.Decode(&event) != nil || event.Code == nil {
			return nil, usermessage.New("豆包语音响应不完整，请重试")
		}
		switch *event.Code {
		case 0:
			if len(clip)+len(event.Data) > synthesis.MaxAudio {
				return nil, usermessage.New("语音文件过大")
			}
			clip = append(clip, event.Data...)
		case 20000000:
			return synthesis.MP3(clip)
		default:
			return nil, usermessage.New("豆包语音合成失败，请检查资源 ID、音色和服务权限")
		}
	}
}
