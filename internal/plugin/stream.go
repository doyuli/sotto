package plugin

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/eventloop"
)

type streamMode int

const (
	noStream streamMode = iota
	sseEvents
	rawChunks
)

func readStream(reader io.Reader, mode streamMode, deliver func(string) error) error {
	if mode == rawChunks {
		return readChunks(reader, deliver)
	}
	// A read can split a UTF-8 rune or contain multiple events. Join data
	// lines only inside a single event and flush the last event at EOF.
	var data strings.Builder
	flush := func() error {
		text := strings.TrimSuffix(data.String(), "\n")
		data.Reset()
		if text == "" || text == "[DONE]" {
			return nil
		}
		return deliver(text)
	}
	r := bufio.NewReader(reader)
	total := 0
	for {
		line, err := r.ReadString('\n')
		total += len(line)
		if total > maxResponseBytes {
			return tooLarge
		}
		if err != nil && err != io.EOF {
			return failed
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if line == "" {
			if err := flush(); err != nil {
				return err
			}
		} else if value, ok := strings.CutPrefix(line, "data:"); ok {
			data.WriteString(strings.TrimPrefix(value, " "))
			data.WriteByte('\n')
		}
		if err == io.EOF {
			return flush()
		}
	}
}

// Bob stream handlers receive raw text and bytes, including SSE framing.
func readChunks(reader io.Reader, deliver func(string) error) error {
	buf := make([]byte, 16384)
	total, remain := 0, 0
	for {
		n, err := reader.Read(buf[remain:])
		total += n
		if total > maxResponseBytes {
			return tooLarge
		}
		end := remain + n
		cut := end
		if err == nil && end > 0 {
			i := end - 1
			for i > 0 && !utf8.RuneStart(buf[i]) && end-i < utf8.UTFMax {
				i--
			}
			if !utf8.FullRune(buf[i:end]) {
				cut = i
			}
		}
		if cut > 0 {
			if err := deliver(string(buf[:cut])); err != nil {
				return err
			}
		}
		remain = copy(buf, buf[cut:end])
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return failed
		}
	}
}

// Apply backpressure and return callback failures to the request promise.
// All JS conversion and execution stays on the owning event loop.
func (h *host) deliver(ctx context.Context, cb moejs.Value, mode streamMode, data string) error {
	done := make(chan error, 1)
	if !eventloop.Post(h.loop, func(rt *moejs.Runtime) error {
		var err error
		if mode == sseEvents {
			var v moejs.Value
			v, err = responseValue(rt, data)
			if err == nil {
				_, err = rt.CallFunction(cb, moejs.Undefined(), v)
			}
		} else {
			raw := base64.StdEncoding.EncodeToString([]byte(data))
			_, err = rt.CallFunction(cb, moejs.Undefined(), moejs.String(data), moejs.String(raw))
		}
		if err != nil {
			done <- executionError
		} else {
			done <- nil
		}
		return nil
	}) {
		return failed
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return failed
	}
}
