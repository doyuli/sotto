//go:build darwin

package speech

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestMacSpeechCanceledBeforeMainQueueDispatch(t *testing.T) {
	// The window can disappear after the worker posts a start to AppKit.
	var queued func()
	e := &macSpeaker{
		post: func(fn func()) { queued = fn },
		play: func(string, string) error {
			t.Error("a canceled request reached the native voice")
			return nil
		},
	}
	ctx, cancel := context.WithCancel(t.Context())
	e.speak(&request{text: "queued", ctx: ctx})
	cancel()
	queued()
}

func TestMacSpeechQueuedReplacementAndClose(t *testing.T) {
	var queue []func()
	var spoken []string
	released := 0
	e := &macSpeaker{post: func(fn func()) { queue = append(queue, fn) }, play: func(text, lang string) error { spoken = append(spoken, text); return nil }, dispose: func() { released++ }}
	e.speak(&request{text: "old", lang: "en"})
	e.speak(&request{text: "new", lang: "en"})
	queue[0]()
	queue[1]()
	if len(spoken) != 1 || spoken[0] != "new" {
		t.Fatal(spoken)
	}
	e.speak(&request{text: "late", lang: "en"})
	e.close()
	e.close()
	queue[2]()
	queue[3]()
	if len(spoken) != 1 || released != 1 {
		t.Fatalf("spoken=%v released=%d", spoken, released)
	}
}

func TestMacSpeechPendingPlaybackCheckDuringReplacementAndQuit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A busy main queue can deliver an old playback check after a new click.
		// It may also stop draining altogether while quit waits for the worker.
		queue := make(chan func(), 8)
		var spoken []string
		released := 0
		e := &macSpeaker{
			post:    func(fn func()) { queue <- fn },
			play:    func(text, lang string) error { spoken = append(spoken, text); return nil },
			dispose: func() { released++ },
		}
		s := newSpeaker(func() (engine, error) { return e, nil })
		s.Speak("old", "en", nil)
		(<-queue)()
		time.Sleep(time.Second)
		oldCheck := <-queue
		s.Speak("new", "en", nil)
		(<-queue)()
		oldCheck()
		time.Sleep(time.Second)
		pendingCheck := <-queue
		time.Sleep(6 * time.Minute)
		synctest.Wait()
		if s.wake == nil || len(spoken) != 2 || spoken[1] != "new" {
			t.Fatal("outdated completion retired the current voice")
		}
		s.Close()
		pendingCheck()
		(<-queue)()
		if released != 1 {
			t.Fatalf("released voice %d times", released)
		}
	})
}

func TestMacSpeechPlaybackCheckWaitsForQueuedUtterance(t *testing.T) {
	var queue []func()
	e := &macSpeaker{post: func(fn func()) { queue = append(queue, fn) }, play: func(string, string) error { return nil }}
	e.speak(&request{text: "queued", lang: "en"})
	reply := make(chan playbackStatus, 1)
	check := func() bool {
		e.checkPlayback(reply)
		queue[len(queue)-1]()
		return (<-reply).finished
	}
	// Even an empty native queue cannot confirm completion before dispatch.
	if check() {
		t.Fatal("pending utterance marked complete")
	}
	queue[0]()
	if !check() {
		t.Fatal("completed dispatch kept the empty engine active")
	}
}

func TestMacSpeechReportsQueuedPlaybackError(t *testing.T) {
	// Voice selection can fail after the worker already dispatched the request.
	var queued func()
	want := errors.New("native voice unavailable")
	e := &macSpeaker{post: func(fn func()) { queued = fn }, play: func(string, string) error { return want }}
	var got error
	e.speak(&request{text: "test", lang: "en", onError: func(err error) { got = err }})
	queued()
	if !errors.Is(got, want) {
		t.Fatalf("playback error = %v, want %v", got, want)
	}
}
