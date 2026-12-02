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
	text, lang string
	audioURL   string
	audio      []byte
	onError    func(error)
}

func (r *request) reportError(err error) {
	if err != nil && r.onError != nil {
		r.onError(err)
	}
}

// Speaker serializes OS calls on one worker. Pending clicks replace each other
// rather than building a playback queue while the engine starts.
type Speaker struct {
	mu          sync.Mutex
	cancelAudio context.CancelFunc
	pending     *request
	wake        chan struct{}
	done        chan struct{}
	closed      bool
	open        func() (engine, error)
}

// New does not load system speech or voices until the first nonempty request.
func New() *Speaker { return newSpeaker(newEngine) }

func newSpeaker(open func() (engine, error)) *Speaker {
	return &Speaker{open: open}
}

// Speak returns immediately. The engine reports playback errors on its owning
// thread. Each processed request replaces the currently playing utterance.
func (s *Speaker) Speak(text, lang string, onError func(error)) {
	if strings.TrimSpace(text) == "" {
		return
	}
	s.submit(&request{text: text, lang: lang, onError: onError})
}

// PlayAudio shares the same replacement queue as system speech.
func (s *Speaker) PlayAudio(url string, onError func(error)) {
	if url == "" {
		return
	}
	s.submit(&request{audioURL: url, onError: onError})
}

func (s *Speaker) submit(r *request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if s.wake == nil {
		s.wake = make(chan struct{}, 1)
		s.done = make(chan struct{})
		go s.run(s.wake, s.done)
	}
	if s.cancelAudio != nil {
		s.cancelAudio()
	}
	s.pending = r
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Close rejects new requests and shuts down the worker. Native cleanup follows
// the platform's thread policy without a reverse wait on the UI thread.
func (s *Speaker) Close() {
	s.mu.Lock()
	s.closed = true
	if s.cancelAudio != nil {
		s.cancelAudio()
	}
	s.pending = nil
	done := s.done
	if s.wake != nil {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	s.mu.Unlock()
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
		if s.closed || s.pending == nil {
			s.wake, s.done = nil, nil
			close(done)
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
	}
}

type playbackStatus struct {
	finished bool
	err      error
}

const maxPlaybackCheckFailures = 3

func (s *Speaker) serve(wake <-chan struct{}) {
	var e engine
	var poll, idle <-chan time.Time
	var status chan playbackStatus
	var checkFailures int
	defer func() {
		if e != nil {
			e.close()
		}
	}()
	for {
		select {
		case <-idle:
			return
		case <-poll:
			poll = nil
			e.checkPlayback(status)
			continue
		case result := <-status:
			if result.err != nil {
				log.Printf("speech: %v", result.err)
				checkFailures++
				if checkFailures >= maxPlaybackCheckFailures {
					return
				}
				poll = time.After(time.Minute)
				continue
			}
			checkFailures = 0
			if result.finished {
				idle = time.After(90 * time.Second)
			} else {
				poll = time.After(time.Second)
			}
			continue
		case <-wake:
		}

		var download context.Context
		s.mu.Lock()
		r, closed := s.pending, s.closed
		s.pending = nil
		if r != nil && r.audioURL != "" {
			download, s.cancelAudio = context.WithTimeout(context.Background(), 10*time.Second)
		}
		s.mu.Unlock()
		if closed {
			return
		}
		if r == nil {
			continue
		}
		var err error
		if r.audioURL != "" {
			// Stop the previous utterance before waiting on the network.
			poll, idle, status = nil, nil, nil
			if e != nil {
				e.stop()
			}
			r.audio, err = fetchAudio(download, r.audioURL)
			s.mu.Lock()
			s.cancelAudio()
			s.cancelAudio = nil
			s.mu.Unlock()
		}
		if e == nil && err == nil {
			e, err = s.open()
		}
		// A click or shutdown during initialization supersedes this request.
		s.mu.Lock()
		stale := s.closed || s.pending != nil
		s.mu.Unlock()
		if stale {
			continue
		}
		if err != nil {
			r.reportError(err)
			return
		}
		e.speak(r)
		checkFailures = 0
		// One buffered slot per utterance lets a superseded AppKit check
		// finish without blocking the UI or retiring the replacement voice.
		status = make(chan playbackStatus, 1)
		idle = nil
		poll = time.After(time.Second)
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
