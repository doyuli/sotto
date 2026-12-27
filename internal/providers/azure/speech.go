package azure

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"

	"sotto/internal/providers/internal/speechhttp"
	"sotto/internal/service/synthesis"
	"sotto/internal/usermessage"
)

func speechURL(region string) string {
	return "https://" + region + ".tts.speech.microsoft.com/cognitiveservices/"
}

func Speech(ctx context.Context, region, key string, r synthesis.Request) ([]byte, error) {
	// Voice IDs start with the locale, including when a multilingual voice overrides the input language.
	parts := strings.Split(r.Voice, "-")
	if len(parts) < 3 {
		return nil, usermessage.New("请检查 Azure 音色 ID")
	}
	var body strings.Builder
	body.WriteString(`<speak version="1.0" xmlns="http://www.w3.org/2001/10/synthesis" xml:lang="`)
	xml.EscapeText(&body, []byte(strings.Join(parts[:2], "-")))
	body.WriteString(`"><voice name="`)
	xml.EscapeText(&body, []byte(r.Voice))
	fmt.Fprintf(&body, `"><prosody rate="%+.0f%%">`, (r.Rate-1)*100)
	xml.EscapeText(&body, []byte(r.Text))
	body.WriteString("</prosody></voice></speak>")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, speechURL(region)+"v1", strings.NewReader(body.String()))
	if err != nil {
		return nil, fmt.Errorf("create Azure speech request: %w", err)
	}
	req.Header.Set("Ocp-Apim-Subscription-Key", key)
	req.Header.Set("User-Agent", "Sotto")
	req.Header.Set("Content-Type", "application/ssml+xml")
	req.Header.Set("X-Microsoft-OutputFormat", "audio-24khz-48kbitrate-mono-mp3")
	return speechhttp.MP3(req)
}

func Voices(ctx context.Context, region, key string) ([]synthesis.Voice, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, speechURL(region)+"voices/list", nil)
	if err != nil {
		return nil, fmt.Errorf("create Azure voice request: %w", err)
	}
	req.Header.Set("Ocp-Apim-Subscription-Key", key)
	data, err := speechhttp.Read(req, 4<<20)
	if err != nil {
		return nil, err
	}
	var list []struct{ ShortName, LocalName, Locale string }
	if json.Unmarshal(data, &list) != nil {
		return nil, usermessage.New("无法读取 Azure 音色列表")
	}
	var out []synthesis.Voice
	for _, v := range list {
		if v.ShortName != "" && v.LocalName != "" {
			out = append(out, synthesis.Voice{ID: v.ShortName, Name: v.LocalName + " · " + v.Locale, Lang: v.Locale})
		}
	}
	return out, nil
}
