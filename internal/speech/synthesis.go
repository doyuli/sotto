package speech

import (
	"context"
	"strings"
	"unicode"

	"sotto/internal/service/synthesis"
	"sotto/internal/usermessage"
)

type Voice = synthesis.Voice

type Options struct {
	Voice    string
	MaxChars int
	Rate     float64
	// Waiting reports foreground synthesis only, never background prefetch.
	Waiting    func(bool)
	Synthesize func(context.Context, string) ([]byte, error)
	Fallback   bool
}

func (s *Speaker) SpeakWith(text, lang string, opts Options, done func(error)) func() {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if opts.Rate < 0.5 || opts.Rate > 2 {
		opts.Rate = 1
	}
	return s.submit(&request{text: text, lang: lang, options: opts, onDone: done})
}

// Bound latency on long passages and prefer sentence breaks over cutting words.
func splitSpeech(text string, limit int) (string, string) {
	if limit <= 0 || limit > synthesis.MaxChars {
		limit = synthesis.MaxChars
	}
	text = strings.TrimLeftFunc(text, unicode.IsSpace)
	sentence, space := 0, 0
	count := 0
	for i, r := range text {
		if count == limit {
			end := i
			if sentence > 0 {
				end = sentence
			} else if space > 0 && !unicode.IsSpace(r) {
				end = space
			}
			return strings.TrimRightFunc(text[:end], unicode.IsSpace), strings.TrimLeftFunc(text[end:], unicode.IsSpace)
		}
		count++
		if unicode.IsSpace(r) {
			space = i
		}
		if strings.ContainsRune("。！？!?\n", r) || r == '.' && strings.HasPrefix(text[i+1:], " ") {
			sentence = i + len(string(r))
		}
	}
	return strings.TrimRightFunc(text, unicode.IsSpace), ""
}

type pendingClip struct {
	text, rest string
	ready      <-chan synthesized
	cancel     context.CancelFunc
}

type synthesized struct {
	audio []byte
	err   error
}

// Only one clip may be in flight ahead of the native player. Its lifetime
// belongs to the original request, including when the next click replaces it.
func (r *request) prefetch(text string) {
	piece, rest := splitSpeech(text, r.options.MaxChars)
	ctx, cancel := context.WithCancel(r.ctx)
	ch := make(chan synthesized, 1)
	r.next = &pendingClip{text: text, rest: rest, ready: ch, cancel: cancel}
	go func() {
		defer cancel()
		audio, err := r.options.Synthesize(ctx, piece)
		if err == nil && len(audio) == 0 {
			err = ErrUnavailable
		}
		ch <- synthesized{audio, err}
	}()
}

var fallbackNotice = usermessage.New("在线合成失败，已使用系统语音")

func (p *pendingClip) wait(ctx context.Context, waiting func(bool)) ([]byte, error) {
	select {
	case result := <-p.ready:
		return result.audio, result.err
	default:
	}
	if waiting != nil {
		waiting(true)
		defer waiting(false)
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-p.ready:
		return result.audio, result.err
	}
}

// Keep each native callback tied to its own clip, even after the player has
// moved on. On a decoder failure, include the failed clip in the local retry.
func (r *request) nextClip(playErr error) (*request, <-chan error, error) {
	clip := &request{ctx: r.ctx, options: r.options, lang: r.lang, onError: r.onError}
	pending := r.next
	r.next = nil
	if playErr == nil {
		clip.audio, playErr = pending.wait(r.ctx, r.options.Waiting)
	} else if pending != nil {
		// The decoder failed while we were fetching the next clip. The local
		// fallback still needs the parent context for the remaining text.
		pending.cancel()
	}
	if playErr != nil {
		if !r.options.Fallback {
			return nil, nil, playErr
		}
		clip.audio = nil
		clip.text = r.remaining
		r.notice = fallbackNotice
		return clip, nil, nil
	}
	failed := make(chan error, 1)
	clip.onError = func(err error) { failed <- err }
	if pending.rest != "" && r.ctx.Err() == nil {
		r.prefetch(pending.rest)
	}
	return clip, failed, nil
}
