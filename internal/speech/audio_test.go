package speech

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

type recordingEngine struct {
	fakeEngine
	dispatched chan<- string
	stopped    chan<- struct{}
}

func (e *recordingEngine) stop() { e.stopped <- struct{}{} }

func (e *recordingEngine) speak(r *request) {
	if r.audio != nil {
		e.dispatched <- string(r.audio)
		return
	}
	e.dispatched <- r.text
}

func TestPronunciationReplacement(t *testing.T) {
	// A slow accent download must not play after another accent or a system voice.
	started := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			started <- struct{}{}
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, "latest recording")
	}))
	defer srv.Close()
	dispatched := make(chan string, 4)
	stopped := make(chan struct{}, 1)
	s := newSpeaker(func() (engine, error) {
		return &recordingEngine{fakeEngine: fakeEngine{closed: make(chan struct{})}, dispatched: dispatched, stopped: stopped}, nil
	})
	defer s.Close()
	fail := func(err error) { t.Errorf("playback: %v", err) }
	s.PlayAudio(srv.URL+"/slow", fail)
	receive(t, started)
	s.PlayAudio(srv.URL+"/fast", fail)
	if got := receive(t, dispatched); got != "latest recording" {
		t.Fatalf("played %q", got)
	}
	s.PlayAudio(srv.URL+"/slow", fail)
	receive(t, started)
	// The previous recording must already be stopped while its replacement downloads.
	receive(t, stopped)
	s.Speak("word", "en", fail)
	if got := receive(t, dispatched); got != "word" {
		t.Fatalf("played %q", got)
	}
}

func TestCloseCancelsPronunciationDownload(t *testing.T) {
	// Quitting during a download should release the worker and HTTP request.
	started, canceled := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(canceled)
	}))
	defer srv.Close()
	s := newSpeaker(func() (engine, error) {
		t.Error("opened a player while quitting")
		return nil, ErrUnavailable
	})
	defer s.Close()
	s.PlayAudio(srv.URL, func(err error) { t.Errorf("reported a canceled download: %v", err) })
	receive(t, started)
	s.Close()
	receive(t, canceled)
}
