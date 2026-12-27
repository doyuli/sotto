// Package synthesis describes one clip and the audio accepted by both native players.
package synthesis

import (
	"bytes"

	"sotto/internal/usermessage"
)

type Request struct {
	Text, Lang, Voice string
	Rate              float64
}

type Voice struct{ ID, Name, Lang string }

const (
	MaxAudio = 16 << 20
	MaxChars = 400
)

func MP3(audio []byte) ([]byte, error) {
	if len(audio) > MaxAudio {
		return nil, usermessage.New("语音文件过大")
	}
	if len(audio) < 4 || (!bytes.HasPrefix(audio, []byte("ID3")) && !(audio[0] == 0xff && audio[1]&0xe0 == 0xe0)) {
		return nil, usermessage.New("语音服务未返回 MP3 音频")
	}
	return audio, nil
}
