// Package app assembles Sotto's lifecycle, hotkeys, services and entry tasks.
package app

import (
	"github.com/egoist/mygo"

	"sotto/internal/ocr"
	"sotto/internal/platform"
)

// Run handles diagnostic commands or runs the app until it quits. Call it
// from the main goroutine.
func Run() error {
	if handled, err := ocr.HandleWorkerCommand(); handled {
		return err
	}
	platform.Init()
	if platform.HandleNativeCommand() {
		return nil
	}
	if platform.HandleGrabCommand() {
		return nil
	}
	if platform.HandleOCRCommand() {
		return nil
	}
	// The first instance keeps the lock; a second one hands its command
	// line over and quits.
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	platform.InitUpdates()
	a := newApplication()
	defer a.closeHistory()
	mygo.App.WhenReady(a.ready)
	err := mygo.App.Run()
	ocr.WaitForScreenshotWorkers()
	return err
}
