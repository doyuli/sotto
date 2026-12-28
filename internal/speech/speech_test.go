package speech

import (
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestPrimaryLanguage(t *testing.T) {
	for code, want := range map[string]uint16{
		"zh-HANS": 4, "zh": 4, "zh-CN": 4, "en": 9, "EN_us": 9,
		"ja": 17, "ko": 18, "fr": 12, "de": 7, "ru": 25,
		"es": 10, "pt": 22, "it": 16, "": 0, "auto": 0, "latin": 0, "unknown": 0,
	} {
		if got := primaryLanguage(code); got != want {
			t.Errorf("primaryLanguage(%q)=%d, want %d", code, got, want)
		}
	}
}

func TestSAPIVoiceLanguage(t *testing.T) {
	// Multiple regional variants can share a sample, but distinct languages cannot.
	for attributes, want := range map[string]string{
		"409": "en", "0409; 809;": "en", "804": "zh-HANS", "411": "ja",
		"409;804": "", "": "", "unknown": "", "421": "",
	} {
		if got := sapiVoiceLanguage(attributes); got != want {
			t.Errorf("sapiVoiceLanguage(%q) = %q, want %q", attributes, got, want)
		}
	}
}

func TestVoiceIndex(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		voices     []string
		want       int
	}{
		{"simplified after traditional", "zh-HANS", []string{"404", "c04", "804"}, 2},
		{"mainland tag", "zh-CN", []string{"404", "804"}, 1},
		{"normalized simplified tag", "ZH_hans", []string{"c04", "804"}, 1},
		{"multiple languages on token", "zh-HANS", []string{"404", "409; 0804"}, 1},
		{"first exact match", "zh-HANS", []string{"804", "804"}, 0},
		{"primary fallback", "zh-HANS", []string{"409", "c04", "404"}, 1},
		{"no Chinese voice", "zh-HANS", []string{"409", "411"}, -1},
		{"invalid attribute", "zh-HANS", []string{"invalid;10000", "404", "804"}, 2},
		{"other languages unchanged", "en", []string{"804", "809", "409"}, 1},
		{"script code unchanged", "zh", []string{"404", "804"}, 0},
		{"system default", "auto", []string{"804", "409"}, -1},
		{"no voices", "zh-HANS", nil, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := voiceIndex(tc.code, tc.voices); got != tc.want {
				t.Fatalf("voiceIndex(%q, %v)=%d, want %d", tc.code, tc.voices, got, tc.want)
			}
		})
	}
}

type utterance struct{ text, lang string }
type fakeEngine struct {
	spoken chan utterance
	closed chan struct{}
	err    error
}

func (e *fakeEngine) speak(r *request) {
	e.spoken <- utterance{r.text, r.lang}
	r.reportError(e.err)
}
func (e *fakeEngine) checkPlayback(reply chan<- playbackStatus) {
	reply <- playbackStatus{finished: true}
}
func (e *fakeEngine) stop()  {}
func (e *fakeEngine) close() { close(e.closed) }

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not respond")
		var zero T
		return zero
	}
}

func TestSpeakerLazyReplaceAndClose(t *testing.T) {
	e := &fakeEngine{spoken: make(chan utterance, 8), closed: make(chan struct{})}
	started, release := make(chan struct{}), make(chan struct{})
	s := newSpeaker(func() (engine, error) { close(started); <-release; return e, nil })
	s.Speak("  ", "en", nil)
	if s.wake != nil {
		t.Fatal("empty request initialized worker")
	}
	s.Speak("obsolete", "en", nil)
	receive(t, started)
	s.Speak("intermediate", "ja", nil)
	s.Speak("latest", "zh-HANS", nil)
	close(release)
	if got := receive(t, e.spoken); got != (utterance{"latest", "zh-HANS"}) {
		t.Fatalf("spoken=%+v", got)
	}
	s.Speak("latest", "zh-HANS", nil)
	if got := receive(t, e.spoken); got.text != "latest" {
		t.Fatalf("repeat=%+v", got)
	}
	s.Close()
	receive(t, e.closed)
	s.Close()
	s.Speak("after close", "en", nil)
	select {
	case got := <-e.spoken:
		t.Fatalf("unexpected playback=%+v", got)
	default:
	}
}

func TestSpeakerRetriesInitializationAndReportsFailure(t *testing.T) {
	want := errors.New("no voice")
	errs := make(chan error, 2)
	e := &fakeEngine{spoken: make(chan utterance, 2), closed: make(chan struct{}), err: want}
	var calls int
	s := newSpeaker(func() (engine, error) {
		calls++
		if calls == 1 {
			return nil, want
		}
		return e, nil
	})
	defer s.Close()
	s.Speak("first", "en", func(err error) { errs <- err })
	if got := receive(t, errs); !errors.Is(got, want) {
		t.Fatal(got)
	}
	s.Speak("retry", "en", func(err error) { errs <- err })
	if got := receive(t, errs); !errors.Is(got, want) {
		t.Fatal(got)
	}
	if got := receive(t, e.spoken); got.text != "retry" {
		t.Fatal(got)
	}
}

func TestCancelDuringInitializationDoesNotSpeak(t *testing.T) {
	// Stop and quit can both arrive before the first voice is available.
	for _, action := range []string{"stop", "close"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := &fakeEngine{spoken: make(chan utterance, 1), closed: make(chan struct{})}
				started, release := make(chan struct{}), make(chan struct{})
				s := newSpeaker(func() (engine, error) { close(started); <-release; return e, nil })
				stop := s.Speak("obsolete", "en", nil)
				<-started
				if action == "close" {
					go s.Close()
					synctest.Wait()
				} else {
					stop()
				}
				close(release)
				synctest.Wait()
				s.Close()
				select {
				case got := <-e.spoken:
					t.Fatalf("spoke after cancellation: %+v", got)
				default:
				}
			})
		})
	}
}

func TestStopOnlyAffectsItsOwnPlayback(t *testing.T) {
	// A closing window must not stop the utterance that replaced its speech.
	synctest.Test(t, func(t *testing.T) {
		dispatched := make(chan string, 1)
		stopped := make(chan struct{}, 1)
		e := &recordingEngine{fakeEngine: fakeEngine{closed: make(chan struct{})}, dispatched: dispatched, stopped: stopped}
		s := newSpeaker(func() (engine, error) { return e, nil })
		defer s.Close()
		oldDone, newDone := make(chan error, 1), make(chan error, 1)
		oldStop := s.Speak("first window", "en", func(err error) { oldDone <- err })
		receive(t, dispatched)
		newStop := s.Speak("second window", "en", func(err error) { newDone <- err })
		receive(t, dispatched)
		if err := receive(t, oldDone); err != nil {
			t.Fatalf("replacement reported %v", err)
		}
		oldStop()
		synctest.Wait()
		select {
		case <-stopped:
			t.Fatal("stopping the old request interrupted its replacement")
		default:
		}
		newStop()
		receive(t, stopped)
		if err := receive(t, newDone); err != nil {
			t.Fatalf("stop reported %v", err)
		}
	})
}

func TestSpeakerConcurrentShutdown(t *testing.T) {
	s := newSpeaker(func() (engine, error) {
		return &fakeEngine{spoken: make(chan utterance, 100), closed: make(chan struct{})}, nil
	})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.Speak("hello", "en", nil); s.Close() }()
	}
	wg.Wait()
}

type monitoredVoice struct {
	fakeEngine
	finished bool
	checkErr error
	closing  chan struct{}
	release  chan struct{}
}

func (e *monitoredVoice) checkPlayback(reply chan<- playbackStatus) {
	reply <- playbackStatus{finished: e.finished, err: e.checkErr}
}
func (e *monitoredVoice) close() {
	if e.closing != nil {
		close(e.closing)
		<-e.release
	}
	e.fakeEngine.close()
}

func TestSpeakerExpiresAfterPlaybackAndRestarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		opened := 0
		var e *monitoredVoice
		s := newSpeaker(func() (engine, error) {
			opened++
			e = &monitoredVoice{fakeEngine: fakeEngine{spoken: make(chan utterance, 1), closed: make(chan struct{})}}
			return e, nil
		})
		defer s.Close()
		completed := make(chan error, 1)
		speak := func(text string) {
			s.Speak(text, "en", func(err error) { completed <- err })
			synctest.Wait()
			if got := <-e.spoken; got.text != text {
				t.Fatalf("spoke %q, want %q", got.text, text)
			}
		}
		advance := func(d time.Duration) {
			time.Sleep(d)
			synctest.Wait()
		}
		speak("long passage")
		workerDone := s.done
		advance(2 * time.Minute)
		select {
		case <-e.closed:
			t.Fatal("active playback was cut off")
		default:
		}
		e.finished = true
		advance(playbackCheckInterval)
		if err := receive(t, completed); err != nil {
			t.Fatalf("completion reported %v", err)
		}
		advance(75 * time.Second)
		speak("another passage")
		advance(playbackCheckInterval)
		if err := receive(t, completed); err != nil {
			t.Fatalf("completion reported %v", err)
		}
		advance(90*time.Second - time.Second)
		select {
		case <-workerDone:
			t.Fatal("new utterance did not renew the idle deadline")
		default:
		}
		advance(time.Second)
		select {
		case <-workerDone:
		default:
			t.Fatal("idle worker did not retire")
		}
		<-e.closed
		speak("after idle")
		if opened != 2 {
			t.Fatalf("opened %d engines", opened)
		}
	})
}

func TestSpeakerAcceptsReplacementDuringIdleCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Native cleanup must finish before the next voice can open.
		first := &monitoredVoice{
			fakeEngine: fakeEngine{spoken: make(chan utterance, 1), closed: make(chan struct{})},
			finished:   true, closing: make(chan struct{}), release: make(chan struct{}),
		}
		second := &fakeEngine{spoken: make(chan utterance, 1), closed: make(chan struct{})}
		opened := 0
		s := newSpeaker(func() (engine, error) {
			opened++
			if opened == 1 {
				return first, nil
			}
			select {
			case <-first.closed:
			default:
				t.Error("opened a second voice during cleanup")
			}
			return second, nil
		})
		defer s.Close()
		s.Speak("first", "en", nil)
		<-first.spoken
		<-first.closing
		s.Speak("obsolete", "en", nil)
		s.Speak("newest", "en", nil)
		close(first.release)
		if got := <-second.spoken; got.text != "newest" {
			t.Fatalf("played %q after cleanup", got.text)
		}
	})
}

func TestSpeakerRecoversFromTransientPlaybackCheckError(t *testing.T) {
	// A single failed check used to delay completion for a full minute.
	synctest.Test(t, func(t *testing.T) {
		e := &monitoredVoice{fakeEngine: fakeEngine{spoken: make(chan utterance, 1), closed: make(chan struct{})}, checkErr: errors.New("temporary failure")}
		s := newSpeaker(func() (engine, error) { return e, nil })
		defer s.Close()
		done := make(chan error, 1)
		s.Speak("hello", "en", func(err error) { done <- err })
		receive(t, e.spoken)
		time.Sleep(playbackCheckInterval)
		synctest.Wait()
		e.checkErr, e.finished = nil, true
		time.Sleep(time.Second)
		synctest.Wait()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("temporary status error stalled playback")
		}
	})
}

func TestSpeakerRetiresAfterPersistentPlaybackCheckErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A broken completion check used to keep the native voice alive indefinitely.
		broken := errors.New("playback status unavailable")
		first := &monitoredVoice{fakeEngine: fakeEngine{spoken: make(chan utterance, 1), closed: make(chan struct{})}, checkErr: broken}
		second := &fakeEngine{spoken: make(chan utterance, 1), closed: make(chan struct{})}
		engines := []engine{first, second}
		s := newSpeaker(func() (engine, error) {
			e := engines[0]
			engines = engines[1:]
			return e, nil
		})
		defer s.Close()
		advance := func(d time.Duration) {
			time.Sleep(d)
			synctest.Wait()
		}
		s.Speak("first", "en", nil)
		receive(t, first.spoken)
		advance(playbackCheckInterval + time.Second) // Two failed checks.
		first.checkErr = nil
		advance(time.Minute) // A successful check while still speaking.
		first.checkErr = broken
		advance(playbackCheckInterval + time.Second)
		s.Speak("replacement", "en", nil)
		receive(t, first.spoken)
		advance(playbackCheckInterval + time.Second)
		select {
		case <-first.closed:
			t.Fatal("replacement inherited failures from the first utterance")
		default:
		}
		advance(time.Minute)
		receive(t, first.closed)
		s.Speak("after failure", "en", nil)
		if got := receive(t, second.spoken); got.text != "after failure" {
			t.Fatalf("new engine spoke %q", got.text)
		}
	})
}
