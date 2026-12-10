// Package app assembles Sotto's lifecycle, hotkeys, services and entry tasks.
package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"

	"sotto/internal/ocr"
	"sotto/internal/platform"
	"sotto/resources"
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
	a := newApplication()
	defer a.closeHistory()
	// Apply Sotto's saved preference before the updater's ready callback schedules checks.
	mygo.App.WhenReady(a.ready)
	mygo.Use(native.New(updater.Options{
		Language:               "zh-Hans",
		Icon:                   resources.UpdaterIcon,
		DisableAutomaticChecks: true,
	}))
	err := mygo.App.Run()
	ocr.WaitForScreenshotWorkers()
	return err
}
