package app

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"

	"sotto/internal/config"
	"sotto/internal/ui/settings"
)

func (a *application) selectionApps(source settings.SelectionAppSource) ([]config.SelectionApp, error) {
	if source == settings.RunningApps {
		return runningSelectionApps()
	}
	a.mu.Lock()
	parent := a.settingsWin
	a.mu.Unlock()
	if parent == nil {
		return nil, nil
	}
	ext := "exe"
	if runtime.GOOS == "darwin" {
		ext = "app"
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: parent, Title: "选择应用", Multiple: true,
		Filters: []mygo.FileFilter{{Name: "应用程序", Extensions: []string{ext}}},
	})
	if err != nil {
		return nil, fmt.Errorf("choose applications: %w", err)
	}
	var apps []config.SelectionApp
	for _, path := range paths {
		if !strings.EqualFold(filepath.Ext(path), "."+ext) {
			return nil, fmt.Errorf("unexpected application extension")
		}
		app := selectionAppFromPath(path)
		if app.ID == "" {
			return nil, fmt.Errorf("missing application identifier")
		}
		apps = append(apps, app)
	}
	return apps, nil
}
