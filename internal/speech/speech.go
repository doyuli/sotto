// Package speech plays dictionary recordings and reads text with system voices.
package speech

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"sotto/internal/languages"
)

var ErrUnavailable = errors.New("speech: system speech unavailable")

type engine interface {
	speak(*request)
	stop()
	// Report exactly once, from the native engine's owning thread.
	checkPlayback(chan<- playbackStatus)
	close()
}

type request struct {
	options    Options
	remaining  string
	next       *pendingClip
	notice     error
	text, lang string
	audioURL   string
	audio      []byte
	onError    func(error)
	ctx        context.Context
	cancel     context.CancelFunc
	onDone     func(error)
}

func (r *request) reportError(err error) {
	if err != nil && r.onError != nil {
		r.onError(err)
	}
}

func (r *request) notify(err error) {
	if r != nil && r.onDone != nil {
		r.onDone(err)
	}
}

// Speaker serializes OS calls on one worker. Pending clicks replace each other
// rather than building a playback queue while the engine starts.
type Speaker struct {
	mu      sync.Mutex
	current *request
	wake    chan struct{}
	done    chan struct{}
	closed  bool
	open    func() (engine, error)
}

// New does not load system speech or voices until the first nonempty request.
func New() *Speaker { return newSpeaker(newEngine) }

func newSpeaker(open func() (engine, error)) *Speaker {
	return &Speaker{open: open}
}

// Speak queues playback and returns a cancellation function for this request,
// or nil if the request was rejected.
// onDone may run on any thread and must return promptly. It receives nil on
// completion, cancellation, or replacement.
func (s *Speaker) Speak(text, lang string, onDone func(error)) func() {
	return s.SpeakWith(text, lang, Options{}, onDone)
}

// PlayAudio shares the same replacement queue as system speech.
func (s *Speaker) PlayAudio(url string, onDone func(error)) func() {
	if url == "" {
		return nil
	}
	return s.submit(&request{audioURL: url, onDone: onDone})
}

func (s *Speaker) submit(r *request) func() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	if s.wake == nil {
		s.wake = make(chan struct{}, 1)
		s.done = make(chan struct{})
		go s.run(s.wake, s.done)
	}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	r.onError = func(err error) { s.finish(r, err) }
	previous := s.replaceLocked(r)
	s.mu.Unlock()
	previous.notify(nil)
	return func() { s.finish(r, nil) }
}

// The worker reconciles its native player with current on wake. Multiple
// replacements may share one wake. Notify callers after releasing mu.
func (s *Speaker) replaceLocked(r *request) *request {
	previous := s.current
	if previous != nil {
		previous.cancel()
	}
	s.current = r
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return previous
}

func (s *Speaker) finish(r *request, err error) {
	s.mu.Lock()
	if s.current != r {
		s.mu.Unlock()
		return
	}
	s.replaceLocked(nil)
	s.mu.Unlock()
	r.notify(err)
}

// Close rejects new requests and shuts down the worker. Native cleanup follows
// the platform's thread policy without a reverse wait on the UI thread.
func (s *Speaker) Close() {
	s.mu.Lock()
	s.closed = true
	previous := s.replaceLocked(nil)
	done := s.done
	s.mu.Unlock()
	previous.notify(nil)
	if done != nil {
		<-done
	}
}

// An idle worker releases its engine on its original OS thread. Requests
// arriving during native cleanup remain queued until that cleanup finishes.
func (s *Speaker) run(wake <-chan struct{}, done chan struct{}) {
	for {
		runThread(func() { s.serve(wake) })
		s.mu.Lock()
		if s.closed || s.current == nil {
			s.wake, s.done = nil, nil
			close(done)
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
	}
}

type playbackStatus struct {
	finished   bool
	err        error
	clipFailed bool // The clip cannot resume. Cleanup errors alone remain retryable.
}

const (
	playbackCheckInterval    = 200 * time.Millisecond
	engineIdleTimeout        = 90 * time.Second
	maxPlaybackCheckFailures = 3
)

func (s *Speaker) serve(wake <-chan struct{}) {
	var e engine
	var poll, idle <-chan time.Time
	var status chan playbackStatus
	var playing *request
	var checkFailures int
	defer func() {
		if e != nil {
			e.close()
		}
	}()
	for {
		var r *request
		var err error
		select {
		case <-idle:
			return
		case <-poll:
			poll = nil
			e.checkPlayback(status)
			continue
		case result := <-status:
			if result.clipFailed {
				if playing.options.Synthesize == nil {
					s.finish(playing, result.err)
					return
				}
				r, err = playing, result.err
				break
			}
			if result.err != nil {
				log.Printf("speech: %v", result.err)
				checkFailures++
				if checkFailures >= maxPlaybackCheckFailures {
					s.finish(playing, result.err)
					return
				}
				// A transient completion or file cleanup error must not stall
				// the next clip for a minute. Keep a longer grace period before
				// retiring an engine that may still be speaking.
				if checkFailures == 1 {
					poll = time.After(time.Second)
				} else {
					poll = time.After(time.Minute)
				}
				continue
			}
			checkFailures = 0
			if result.finished && playing.next != nil {
				r = playing
				r.remaining = r.next.text
			} else if result.finished {
				s.finish(playing, playing.notice)
				playing, status = nil, nil
				idle = time.After(engineIdleTimeout)
				continue
			} else {
				poll = time.After(playbackCheckInterval)
				continue
			}
		case <-wake:
			s.mu.Lock()
			var closed bool
			r, closed = s.current, s.closed
			s.mu.Unlock()
			if closed || (r == nil && e == nil) {
				return
			}
			if r == nil {
				if playing != nil {
					e.stop()
					playing, poll, status = nil, nil, nil
				}
				if idle == nil {
					idle = time.After(engineIdleTimeout)
				}
				continue
			}
			if r == playing {
				continue
			}
			if r.options.Synthesize != nil {
				r.remaining = r.text
				r.prefetch(r.text)
			}
		}
		if r.ctx.Err() != nil {
			continue
		}
		if r.audioURL != "" || r.options.Synthesize != nil {
			// Stop the previous utterance before waiting on the network.
			playing, poll, idle, status = nil, nil, nil, nil
			if e != nil {
				e.stop()
			}
		}
		clip := r
		if r.audioURL != "" {
			download, cancel := context.WithTimeout(r.ctx, 10*time.Second)
			r.audio, err = fetchAudio(download, r.audioURL)
			cancel()
		} else if r.options.Synthesize != nil {
			clip, err = r.nextClip(err)
		}
		if r.ctx.Err() != nil {
			continue
		}
		if e == nil && err == nil {
			e, err = s.open()
			// A click or shutdown during initialization supersedes this request.
			if r.ctx.Err() != nil {
				continue
			}
		}
		if err != nil {
			r.reportError(err)
			return
		}
		// A delayed AppKit start can fail just before a queued check sees
		// an idle player. Keep both reports in order without blocking the UI.
		status = make(chan playbackStatus, 2)
		if r.options.Synthesize != nil && len(clip.audio) != 0 {
			reply := status
			clip.onError = func(err error) { reply <- playbackStatus{err: err, clipFailed: true} }
		}
		e.speak(clip)
		playing = r
		checkFailures = 0
		idle = nil
		poll = time.After(playbackCheckInterval)
	}
}

// voiceIndex prefers mainland Chinese for the former UI's zh-HANS -> zh-CN
// mapping before falling back to the first voice with the same primary language.
// SAPI Language attributes contain semicolon-separated hexadecimal LANGIDs.
func voiceIndex(code string, attributes []string) int {
	primary := primaryLanguage(code)
	if primary == 0 {
		return -1
	}
	var preferred uint16
	switch strings.ToLower(strings.ReplaceAll(code, "_", "-")) {
	case "zh-hans", "zh-cn":
		preferred = 0x0804
	}
	fallback := -1
	for i, attribute := range attributes {
		for _, id := range strings.Split(attribute, ";") {
			value, err := strconv.ParseUint(strings.TrimSpace(id), 16, 16)
			if err != nil {
				continue
			}
			lang := uint16(value)
			if preferred != 0 && lang == preferred {
				return i
			}
			if fallback == -1 && lang&0x3ff == primary {
				fallback = i
			}
		}
	}
	return fallback
}

// A multilingual token has no single sample language. Let the user's
// preview language decide instead of taking the first advertised locale.
func sapiVoiceLanguage(attributes string) string {
	var primary uint16
	for id := range strings.SplitSeq(attributes, ";") {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		value, err := strconv.ParseUint(id, 16, 16)
		lang := uint16(value) & 0x3ff
		if err != nil || lang == 0 || primary != 0 && primary != lang {
			return ""
		}
		primary = lang
	}
	for _, lang := range languages.List {
		if primaryLanguage(lang) == primary {
			return lang
		}
	}
	return ""
}

// primaryLanguage maps app/script codes to Windows primary language IDs.
// Auto/unknown use the system default, as the former browser implementation did.
func primaryLanguage(code string) uint16 {
	switch strings.ToLower(strings.Split(strings.ReplaceAll(code, "_", "-"), "-")[0]) {
	case "zh":
		return 0x04
	case "en":
		return 0x09
	case "ja":
		return 0x11
	case "ko":
		return 0x12
	case "fr":
		return 0x0c
	case "de":
		return 0x07
	case "ru":
		return 0x19
	case "es":
		return 0x0a
	case "pt":
		return 0x16
	case "it":
		return 0x10
	default:
		return 0
	}
}
