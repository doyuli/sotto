//go:build darwin

package app

import (
	"log"
	"slices"

	"github.com/egoist/mygo"

	"sotto/internal/macnative"
	"sotto/internal/platform"
	"sotto/internal/ui/bubble"
)

func (a *application) platformMenuItems() []*mygo.MenuItem {
	openPermission := func(anchor string) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) {
			go func() {
				if err := mygo.Shell.OpenExternal("x-apple.systempreferences:com.apple.preference.security?" + anchor); err != nil {
					log.Printf("open permission settings: %v", err)
				}
			}()
		}
	}
	items := []*mygo.MenuItem{{Label: "系统权限", Submenu: []*mygo.MenuItem{
		{Label: "辅助功能", Click: openPermission("Privacy_Accessibility")},
		{Label: "屏幕录制", Click: openPermission("Privacy_ScreenCapture")},
	}}}
	if item := a.bubbles.PinnedRestoreMenuItem(a.refreshTrayMenu); item != nil {
		items = append(items, item)
	}
	return items
}

func (a *application) readyPlatform() {
	stop, err := macnative.WatchWorkspace(func() {
		a.selectionButton.dismiss()
		a.entry.cancelStaleWorkspace()
		a.cancelStaleMinimalJobs()
		a.snip.HideStale()
		a.bubbles.HideStale()
		a.refreshTrayMenu()
	})
	if err != nil {
		log.Printf("watch workspace: %v", err)
		return
	}
	mygo.App.OnQuit(stop)
}

func (a *application) platformLaunch(args []string, second bool) {
	if slices.Contains(args, "--settings") {
		a.showSettings(nil)
	} else if second || slices.Contains(args, "--panel") {
		a.startEntry("panel")
	}
}

func (a *application) startScreenshot(task *entryTask) {
	go func() {
		if err := macnative.RequireScreenRecording(true); err != nil {
			a.showScreenshotFailure(task, bubble.TaskStatus{Phase: "error", Message: screenRecordingFailureMessage(err)})
			return
		}
		mygo.RunOnMain(func() {
			if task.Valid() {
				a.snip.Show(task, a.screenshotEngine(task.ocr))
			}
		})
	}()
}

func screenRecordingFailureMessage(err error) string {
	if message := platform.PermissionMessage(err); message != "" {
		return message
	}
	log.Printf("initialize screen recording permissions: %v", err)
	return "无法初始化截图功能，请重启 Sotto 后重试"
}
