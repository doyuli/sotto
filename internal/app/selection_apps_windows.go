package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"sotto/internal/config"
	"sotto/internal/selection"
)

func runningSelectionApps() ([]config.SelectionApp, error) {
	ids, err := selection.RunningExecutables()
	if err != nil {
		return nil, fmt.Errorf("list applications: %w", err)
	}
	var apps []config.SelectionApp
	for _, id := range ids {
		apps = append(apps, selectionAppFromPath(id))
	}
	return apps, nil
}

func selectionAppName(id string) string { return strings.TrimSuffix(id, filepath.Ext(id)) }
func selectionAppFromPath(path string) config.SelectionApp {
	id := filepath.Base(path)
	return config.SelectionApp{ID: id, Name: selectionAppName(id)}
}
