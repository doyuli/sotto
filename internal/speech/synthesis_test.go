package speech

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type clipPlayer struct {
	fakeEngine
	clips chan *request
}

func (p *clipPlayer) speak(r *request) { p.clips <- r }

func TestSpeechPrefetchAndFallback(t *testing.T) {
	// Failure in a later segment must read only the unplayed suffix locally.
	synctest.Test(t, func(t *testing.T) {
		p := &clipPlayer{fakeEngine: fakeEngine{closed: make(chan struct{})}, clips: make(chan *request, 3)}
		s := newSpeaker(func() (engine, error) { return p, nil })
		defer s.Close()
		first := strings.Repeat("甲", 300) + "。"
		second := strings.Repeat("乙", 330) + "！"
		third := strings.Repeat("丙", 200)
		calls := make(chan string, 3)
		done := make(chan error, 1)
		s.SpeakWith(first+second+third, "zh", Options{Fallback: true, Voice: "local", Rate: 1.2, Synthesize: func(ctx context.Context, text string) ([]byte, error) {
			calls <- text
			if text == third {
				return nil, errors.New("offline")
			}
			return []byte(text), nil
		}}, func(err error) { done <- err })
		synctest.Wait()
		if len(calls) != 2 || <-calls != first || <-calls != second || string((<-p.clips).audio) != first {
			t.Fatal("expected one prefetched clip")
		}
		time.Sleep(playbackCheckInterval)
		synctest.Wait()
		if string((<-p.clips).audio) != second || <-calls != third {
			t.Fatal("out of order")
		}
		time.Sleep(playbackCheckInterval)
		synctest.Wait()
		if last := <-p.clips; last.text != third || last.options.Voice != "local" || last.options.Rate != 1.2 {
			t.Fatal("incorrect fallback")
		}
		if <-done != fallbackNotice {
			t.Fatal("missing fallback notice")
		}
	})
}

func TestSpeechCancelDuringSynthesis(t *testing.T) {
	// A late response cannot play after a different button takes ownership.
	p := &clipPlayer{fakeEngine: fakeEngine{closed: make(chan struct{})}, clips: make(chan *request, 2)}
	s := newSpeaker(func() (engine, error) { return p, nil })
	defer s.Close()
	started := make(chan struct{})
	canceled := make(chan struct{})
	s.SpeakWith("old", "en", Options{Fallback: true, Synthesize: func(ctx context.Context, text string) ([]byte, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return []byte("old audio"), nil
	}}, nil)
	receive(t, started)
	s.Speak("new", "en", nil)
	receive(t, canceled)
	if got := receive(t, p.clips); got.text != "new" || len(got.audio) != 0 {
		t.Fatal("played stale audio")
	}
}

func TestSpeechPreviewReportsFailure(t *testing.T) {
	// A failed online preview must never pass by playing the local voice.
	p := &clipPlayer{fakeEngine: fakeEngine{closed: make(chan struct{})}, clips: make(chan *request, 1)}
	s := newSpeaker(func() (engine, error) { return p, nil })
	defer s.Close()
	done := make(chan error, 1)
	failure := errors.New("rejected voice")
	s.SpeakWith("sample", "en", Options{Synthesize: func(context.Context, string) ([]byte, error) {
		return nil, failure
	}}, func(err error) { done <- err })
	if got := receive(t, done); !errors.Is(got, failure) || len(p.clips) != 0 {
		t.Fatalf("preview failure: %v, clips=%d", got, len(p.clips))
	}
}

func TestSpeechDecodeFailure(t *testing.T) {
	// A native player can reject a successful HTTP response after prefetch starts.
	synctest.Test(t, func(t *testing.T) {
		p := &clipPlayer{fakeEngine: fakeEngine{closed: make(chan struct{})}, clips: make(chan *request, 2)}
		s := newSpeaker(func() (engine, error) { return p, nil })
		defer s.Close()
		text := strings.Repeat("test ", 100)
		done := make(chan error, 1)
		s.SpeakWith(text, "en", Options{Fallback: true, Synthesize: func(context.Context, string) ([]byte, error) {
			return []byte("invalid MP3"), nil
		}}, func(err error) { done <- err })
		clip := <-p.clips
		clip.reportError(ErrUnavailable)
		local := <-p.clips
		if local.text != text || len(local.audio) != 0 {
			t.Fatal("failed clip was skipped or replayed as audio")
		}
		if <-done != fallbackNotice {
			t.Fatal("missing fallback notice")
		}
	})
}

func TestSpeechProviderLimit(t *testing.T) {
	// Service limits apply to code points, never bytes, and still prefer sentence boundaries.
	first, rest := splitSpeech("一。二三四", 3)
	if first != "一。" || rest != "二三四" {
		t.Fatal(first, rest)
	}
	first, rest = splitSpeech("二三四", 2)
	if first != "二三" || rest != "四" {
		t.Fatal(first, rest)
	}
}

func TestSpeechDecodeFailureStopsPrefetch(t *testing.T) {
	// A rejected clip used to leave the following network request running throughout local playback.
	synctest.Test(t, func(t *testing.T) {
		p := &clipPlayer{fakeEngine: fakeEngine{closed: make(chan struct{})}, clips: make(chan *request, 2)}
		s := newSpeaker(func() (engine, error) { return p, nil })
		defer s.Close()
		next := make(chan context.Context, 1)
		s.SpeakWith("甲乙", "zh", Options{MaxChars: 1, Fallback: true, Synthesize: func(ctx context.Context, text string) ([]byte, error) {
			if text == "甲" {
				return []byte("broken audio"), nil
			}
			next <- ctx
			<-ctx.Done()
			return nil, ctx.Err()
		}}, nil)
		first := <-p.clips
		ctx := <-next
		first.reportError(ErrUnavailable)
		local := <-p.clips
		if local.text != "甲乙" || ctx.Err() == nil || local.ctx.Err() != nil {
			t.Fatal("prefetch outlived the online part of the request")
		}
	})
}

func TestSpeechChunkBoundaries(t *testing.T) {
	// Whitespace at the limit must not truncate a complete word or create a blank request.
	for _, tc := range []struct {
		text        string
		limit       int
		first, rest string
	}{
		{"hello world again", 11, "hello world", "again"},
		{"  \n  早上好。  晚安", 4, "早上好。", "晚安"},
		{"a    b", 3, "a", "b"},
		{"hello.\nworld", 7, "hello.", "world"},
	} {
		first, rest := splitSpeech(tc.text, tc.limit)
		if first != tc.first || rest != tc.rest {
			t.Errorf("%q => %q, %q", tc.text, first, rest)
		}
	}
}

func TestSpeechCancelSkipsNativeOpen(t *testing.T) {
	// Canceling a pending download used to initialize the local fallback engine.
	synctest.Test(t, func(t *testing.T) {
		opened := false
		s := newSpeaker(func() (engine, error) {
			opened = true
			return nil, ErrUnavailable
		})
		started := make(chan struct{})
		stop := s.SpeakWith("cancel", "en", Options{Fallback: true, Synthesize: func(ctx context.Context, _ string) ([]byte, error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}}, nil)
		<-started
		stop()
		s.Close()
		if opened {
			t.Fatal("canceled request opened the native engine")
		}
	})
}

type failedClipPlayer struct {
	clipPlayer
	checks     int
	lateDecode bool
	current    *request
}

func (p *failedClipPlayer) speak(r *request) {
	p.current = r
	p.clipPlayer.speak(r)
}

func (p *failedClipPlayer) checkPlayback(reply chan<- playbackStatus) {
	p.checks++
	if p.checks == 2 {
		if !p.lateDecode {
			// A failed MCI status query has already closed the clip.
			reply <- playbackStatus{err: ErrUnavailable, clipFailed: true}
			return
		}
		// AppKit can report a decoder error and an idle player in one turn.
		p.current.reportError(ErrUnavailable)
	}
	reply <- playbackStatus{finished: true}
}

func TestSpeechClipStatusFailure(t *testing.T) {
	// Retrying a closed clip a minute later incorrectly counted it as played.
	for _, tc := range []struct{ fallback, lateDecode bool }{
		{fallback: true}, {}, {fallback: true, lateDecode: true},
	} {
		synctest.Test(t, func(t *testing.T) {
			p := &failedClipPlayer{lateDecode: tc.lateDecode, clipPlayer: clipPlayer{
				fakeEngine: fakeEngine{closed: make(chan struct{})}, clips: make(chan *request, 3),
			}}
			s := newSpeaker(func() (engine, error) { return p, nil })
			defer s.Close()
			done := make(chan error, 1)
			s.SpeakWith("甲乙丙", "zh", Options{MaxChars: 1, Fallback: tc.fallback, Synthesize: func(_ context.Context, text string) ([]byte, error) {
				return []byte(text), nil
			}}, func(err error) { done <- err })
			for _, want := range []string{"甲", "乙"} {
				clip := <-p.clips
				if got := string(clip.audio); got != want {
					t.Fatalf("played %q, want %q", got, want)
				}
			}
			time.Sleep(playbackCheckInterval)
			synctest.Wait()
			if tc.fallback {
				if len(p.clips) != 1 || (<-p.clips).text != "乙丙" {
					t.Fatal("failed clip did not resume promptly with the unplayed suffix")
				}
				if got := <-done; got != fallbackNotice {
					t.Fatalf("unexpected fallback result: %v", got)
				}
			} else if len(done) != 1 || <-done != ErrUnavailable || len(p.clips) != 0 {
				t.Fatal("preview did not report the failed clip immediately")
			}
		})
	}
}
