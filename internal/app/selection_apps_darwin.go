package app

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"

	"sotto/internal/config"
	"sotto/internal/macnative"
)

func runningSelectionApps() (apps []config.SelectionApp, err error) {
	mygo.RunOnMain(func() {
		macnative.Pool(func() {
			list := macnative.Class("NSWorkspace").Send(macnative.Sel("sharedWorkspace")).Send(macnative.Sel("runningApplications"))
			for i := range uintptr(list.Send(macnative.Sel("count"))) {
				app := list.Send(macnative.Sel("objectAtIndex:"), i)
				if app.Send(macnative.Sel("activationPolicy")) != 0 || int(objc.Send[int32](app, macnative.Sel("processIdentifier"))) == os.Getpid() {
					continue
				}
				apps = append(apps, config.SelectionApp{ID: macnative.GoString(app.Send(macnative.Sel("bundleIdentifier"))), Name: macnative.GoString(app.Send(macnative.Sel("localizedName")))})
			}
		})
	})
	return apps, nil
}

// The toolbar invokes this on the main thread with the original selection's bundle ID.
func selectionAppName(id string) string {
	var name string
	macnative.Pool(func() {
		app := macnative.Class("NSRunningApplication").Send(macnative.Sel("runningApplicationsWithBundleIdentifier:"), macnative.String(id)).Send(macnative.Sel("firstObject"))
		name = macnative.GoString(app.Send(macnative.Sel("localizedName")))
	})
	if name == "" {
		return id
	}
	return name
}

func selectionAppFromPath(path string) (app config.SelectionApp) {
	macnative.Pool(func() {
		bundle := macnative.Class("NSBundle").Send(macnative.Sel("bundleWithPath:"), macnative.String(path))
		app.ID = macnative.GoString(bundle.Send(macnative.Sel("bundleIdentifier")))
	})
	app.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return app
}
