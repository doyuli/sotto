//go:build !windows && !darwin

package app

import "sotto/internal/config"

func runningSelectionApps() ([]config.SelectionApp, error) { return nil, nil }
func selectionAppName(id string) string                    { return id }
func selectionAppFromPath(string) config.SelectionApp      { return config.SelectionApp{} }
