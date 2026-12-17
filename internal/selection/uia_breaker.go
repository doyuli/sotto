package selection

import (
	"sync"
	"time"
)

const (
	uiaBreakerAfter    = 3
	uiaBreakerCooldown = 60 * time.Second
	uiaBreakerLimit    = 128
)

type uiaBreaker struct {
	created  int64
	timeouts int
	expires  time.Time
}

// Keep only recent failures. A resident app can see many short-lived PIDs.
type uiaBreakerRegistry struct {
	mu    sync.Mutex
	byPID map[uint32]uiaBreaker
}

func (r *uiaBreakerRegistry) allow(pid uint32, processStart func(uint32) int64) bool {
	r.mu.Lock()
	b := r.byPID[pid]
	r.mu.Unlock()
	if b.timeouts < uiaBreakerAfter || !time.Now().Before(b.expires) {
		return true
	}
	// Keep system calls outside the lock and off the healthy path.
	// A failed query is not evidence that Windows reused this PID.
	if b.created == 0 {
		return false
	}
	created := processStart(pid)
	return created != 0 && created != b.created
}

func (r *uiaBreakerRegistry) noteAnswer(pid uint32) {
	r.mu.Lock()
	delete(r.byPID, pid)
	r.mu.Unlock()
}

// Prune on timeouts so healthy reads never scan the table or wake a timer.
// Return true when this timeout opens a new cooldown.
func (r *uiaBreakerRegistry) noteTimeout(pid uint32, created int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if r.byPID == nil {
		r.byPID = make(map[uint32]uiaBreaker)
	}
	var oldest uint32
	var earliest time.Time
	for id, entry := range r.byPID {
		if !now.Before(entry.expires) {
			delete(r.byPID, id)
		} else if earliest.IsZero() || entry.expires.Before(earliest) {
			oldest, earliest = id, entry.expires
		}
	}
	b, ok := r.byPID[pid]
	if !ok && len(r.byPID) >= uiaBreakerLimit {
		delete(r.byPID, oldest)
	}
	if created != 0 {
		if b.created != 0 && b.created != created {
			b.timeouts = 0
		}
		b.created = created
	}
	b.timeouts++
	b.expires = now.Add(uiaBreakerCooldown)
	r.byPID[pid] = b
	return b.timeouts == uiaBreakerAfter
}
