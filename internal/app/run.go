// Package app assembles Sotto's lifecycle, hotkeys, services and entry tasks.
package app

import (
	"os"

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
	args, err := launchArgs(os.Args[1:], os.Stdin)
	if err != nil {
		return err
	}
	// Queue initialization before the lock starts accepting other launches.
	// MyGo delivers those through WhenReady too.
	a := newApplication()
	mygo.App.WhenReady(func() {
		a.ready()
		a.handleLaunch(args, false)
	})
	mygo.App.OnSecondInstance(func(args []string, _ string) { a.handleLaunch(args, true) })
	if !claimInstance(args, mygo.App.RequestSingleInstanceLock) {
		return nil
	}
	defer a.closeHistory()
	// Apply Sotto's saved preference before the updater's ready callback schedules checks.
	mygo.Use(native.New(updater.Options{
		Language:               "zh-Hans",
		Icon:                   resources.UpdaterIcon,
		DisableAutomaticChecks: true,
	}))
	err = mygo.App.Run()
	ocr.WaitForScreenshotWorkers()
	return err
}
