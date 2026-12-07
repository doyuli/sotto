//go:build windows

package ocr

func winRTLoaded() bool {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	return engine.cmd != nil
}

func releaseIdleWinRT() bool { return engine.releaseIdle() }

func (w *winrt) releaseIdle() bool {
	if !w.mu.TryLock() {
		return false
	}
	defer w.mu.Unlock()
	// admission kept the deadline valid while taking mu. Holding mu now
	// keeps the worker identity stable until killLocked has waited for exit.
	w.killLocked()
	return true
}
