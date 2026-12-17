package selection

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestUIABreakerRegistryScopesByPID(t *testing.T) {
	// A slow foreground app must not suppress UIA for a different source.
	var r uiaBreakerRegistry
	start := func(uint32) int64 { return 42 }
	for range uiaBreakerAfter {
		r.noteTimeout(101, 42)
	}
	if r.allow(101, start) || !r.allow(202, start) {
		t.Fatal("expected only the timed-out process to be skipped")
	}
}

func TestUIABreakerHealthySources(t *testing.T) {
	// Successful grabs used to leave one allocation per PID for the app's lifetime.
	var r uiaBreakerRegistry
	unexpected := func(uint32) int64 {
		t.Fatal("queried process creation time on a healthy grab")
		return 0
	}
	for pid := range uint32(10000) {
		if !r.allow(pid, unexpected) {
			t.Fatalf("new PID %d was skipped", pid)
		}
		r.noteAnswer(pid)
	}
	r.noteTimeout(101, 42)
	r.noteAnswer(101)
	if len(r.byPID) != 0 {
		t.Fatal("healthy sources retained timeout history")
	}
}

func TestUIABreakerExpires(t *testing.T) {
	// Stale failures must neither skip a retry nor count towards a new streak.
	synctest.Test(t, func(t *testing.T) {
		var r uiaBreakerRegistry
		start := func(uint32) int64 { return 42 }
		for range uiaBreakerAfter - 1 {
			r.noteTimeout(101, 42)
			r.noteTimeout(202, 42)
		}
		r.noteTimeout(101, 42)
		time.Sleep(uiaBreakerCooldown - time.Millisecond)
		if r.allow(101, start) {
			t.Fatal("cooldown ended early")
		}
		time.Sleep(time.Millisecond)
		if !r.allow(101, start) {
			t.Fatal("cooldown did not end")
		}
		if r.noteTimeout(202, 42) || !r.allow(202, start) {
			t.Fatal("expired failures reopened the breaker")
		}
		if len(r.byPID) != 1 {
			t.Fatal("expired PID was retained after the next timeout")
		}
	})
}

func TestUIABreakerMissingProcessStart(t *testing.T) {
	// A temporary query failure used to reset the streak or bypass cooldown.
	var r uiaBreakerRegistry
	r.noteTimeout(101, 42)
	r.noteTimeout(101, 0)
	r.noteTimeout(101, 42)
	if r.allow(101, func(uint32) int64 { return 0 }) {
		t.Fatal("missing creation time bypassed cooldown")
	}
	if !r.allow(101, func(uint32) int64 { return 99 }) {
		t.Fatal("a failed query erased the last known process identity")
	}
}

func TestUIABreakerPIDReuse(t *testing.T) {
	// A new process can reuse a PID while its predecessor is still cooling down.
	var r uiaBreakerRegistry
	for range uiaBreakerAfter {
		r.noteTimeout(101, 42)
	}
	start := func(uint32) int64 { return 99 }
	if !r.allow(101, start) {
		t.Fatal("new process inherited an open breaker")
	}
	r.noteTimeout(101, 99)
	if !r.allow(101, start) {
		t.Fatal("new process inherited previous failures")
	}
}

func TestUIABreakerLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var r uiaBreakerRegistry
		for pid := range uint32(uiaBreakerLimit + 1) {
			for range uiaBreakerAfter {
				r.noteTimeout(pid, 42)
			}
			time.Sleep(time.Millisecond)
		}
		start := func(uint32) int64 { return 42 }
		if len(r.byPID) > uiaBreakerLimit || !r.allow(0, start) || r.allow(uiaBreakerLimit, start) {
			t.Fatal("expected the earliest expiry to be evicted at capacity")
		}
	})
}
