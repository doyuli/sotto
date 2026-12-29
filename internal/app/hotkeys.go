package app

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"runtime"

	"github.com/egoist/mygo"

	"sotto/internal/config"
	"sotto/internal/hotkey"
	"sotto/internal/usermessage"
)

var hotkeyActions = []string{"panel", "selection", "translateReplace", "ocr", "imageTranslate", "ocrText", "minimalTranslation", "history", "screenshot", "pin"}
var hotkeyLabels = map[string]string{
	"screenshot":         "截图",
	"pin":                "贴图",
	"panel":              "翻译面板",
	"selection":          "划词翻译",
	"translateReplace":   "翻译并替换",
	"ocr":                "截图翻译",
	"imageTranslate":     "图片翻译",
	"ocrText":            "截图识字",
	"minimalTranslation": "简约翻译模式",
	"history":            "翻译历史",
}

func canonicalHotkeys(h config.HotkeySettings) config.HotkeySettings {
	for _, action := range hotkeyActions {
		h.Set(action, hotkey.Canonical(h.Get(action), runtime.GOOS))
	}
	return h
}

// Dispatch by committed accelerator, not by the callback's original action.
// This permits swapping bindings without releasing the working set first.
func (a *application) onShortcut(accel string) func() {
	return func() {
		a.mu.Lock()
		view := a.settingsView
		action := ""
		for id, value := range a.hotkeys {
			if value == accel {
				action = id
				break
			}
		}
		a.mu.Unlock()
		if action == "" {
			return
		}
		if view != nil && view.CaptureGlobalHotkey(accel) {
			return
		}
		switch action {
		case "minimalTranslation":
			go a.toggleMinimalTranslation()
		case "history":
			a.toggleHistory()
		case "panel":
			a.togglePanel()
		case "pin":
			// Never read an unrelated clipboard image while selecting a crop.
			if a.entry.capturing() {
				a.snip.PinSelection()
				return
			}
			a.pinClipboard()
		case "selection", "translateReplace", "ocr", "imageTranslate", "ocrText", "screenshot":
			a.startEntry(action)
		}
	}
}

func (a *application) togglePanel() {
	if a.isQuitting() {
		return
	}
	if a.bubbles.HideVisibleInput() {
		return
	}
	a.startEntry("panel")
}

func (a *application) toggleMinimalTranslation() {
	if a.isQuitting() {
		return
	}
	enabled, err := a.updateMinimalTranslation(func(current bool) bool { return !current })
	if err == nil {
		return
	}
	a.refreshTrayMenu()
	message := usermessage.Format("切换简约翻译失败", err)
	mygo.RunOnMain(func() {
		if !a.isQuitting() && a.settings().Translation.IsMinimal() == enabled {
			a.overlays.ShowStatus(message)
		}
	})
}

// Startup failures remain visible in settings; never replace the user's choice
// with an unrelated fallback or overwrite it just because another app is open.
func (a *application) applyHotkeys(cfg config.HotkeySettings) error {
	active := map[string]string{}
	failures := map[string]string{}
	var errs []error
	cfg = canonicalHotkeys(cfg)
	owners := map[string]string{}
	for _, action := range hotkeyActions {
		accel := cfg.Get(action)
		if accel == "" {
			continue
		}
		var err error
		if owner := owners[accel]; owner != "" {
			err = fmt.Errorf("该组合键已用于%s，请更换组合键", hotkeyLabels[owner])
		} else {
			owners[accel] = action
			err = a.shortcutBackend.Register(accel, a.onShortcut(accel))
		}
		if err != nil {
			log.Printf("register hotkey %s (%s): %v", action, accel, err)
			message := usermessage.Text(hotkey.UserError(err))
			if message == "" {
				message = "无法注册该组合键，请重试"
			}
			failures[action] = message
			label := hotkeyLabels[action] + "快捷键"
			if _, parseErr := hotkey.Parse(accel, runtime.GOOS); parseErr == nil {
				label += " " + accel
			}
			errs = append(errs, fmt.Errorf("%s：%s", label, message))
		} else {
			active[action] = accel
		}
	}
	a.mu.Lock()
	a.hotkeys, a.hotkeyErrors = active, failures
	a.mu.Unlock()
	return errors.Join(errs...)
}

func (a *application) shortcutErrors() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return maps.Clone(a.hotkeyErrors)
}

func (a *application) updateHotkey(action, value string) error {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	s := a.settings()
	if value != "" {
		parsed, err := hotkey.Parse(value, runtime.GOOS)
		if err != nil {
			return err
		}
		value = parsed.String()
		if err := checkHotkeyConflict(s.Hotkeys, action, value); err != nil {
			return err
		}
	}
	if !s.Hotkeys.Set(action, value) {
		return fmt.Errorf("未知快捷键操作")
	}
	a.mu.Lock()
	old := a.hotkeys // Published maps are replaced as a whole.
	a.mu.Unlock()
	desired := make(map[string]string, len(old))
	maps.Copy(desired, old)
	if value == "" {
		delete(desired, action)
	} else {
		desired[action] = value
	}

	// Build from active registrations so unrelated startup failures stay inactive.
	register := func(key string) error { return a.shortcutBackend.Register(key, a.onShortcut(key)) }
	publish := func(active map[string]string) {
		a.mu.Lock()
		a.hotkeys = active
		delete(a.hotkeyErrors, action)
		a.mu.Unlock()
	}
	if err := commitHotkeys(old, desired, register, a.shortcutBackend.Unregister, func() error { return a.persistSettings(s) }, publish); err != nil {
		log.Printf("save hotkey: %v", err)
		return hotkey.UserError(err)
	}
	a.applySettings(s)
	a.refreshTrayMenu()
	return nil
}

func checkHotkeyConflict(settings config.HotkeySettings, action, value string) error {
	for _, other := range hotkeyActions {
		if other != action && settings.Get(other) == value {
			return fmt.Errorf("该组合键已用于%s，请更换组合键", hotkeyLabels[other])
		}
	}
	return nil
}

// commitHotkeys leaves old registrations intact until persistence succeeds.
// Callers serialize mutations; publish must update the callback routing before
// obsolete registrations are released. Unchanged inactive actions stay inactive.
func commitHotkeys(old, desired map[string]string, register func(string) error, unregister func(string), persist func() error, publish func(map[string]string)) error {
	held := map[string]bool{}
	for _, value := range old {
		held[value] = true
	}
	var added []string
	rollback := func() {
		for _, value := range added {
			unregister(value)
		}
	}
	seen := map[string]string{}
	for _, action := range hotkeyActions {
		value := desired[action]
		if value == "" {
			continue
		}
		if owner, exists := seen[value]; exists {
			rollback()
			return fmt.Errorf("%s与%s使用了相同的组合键", hotkeyLabels[action], hotkeyLabels[owner])
		}
		seen[value] = action
		if held[value] {
			continue
		}
		if err := register(value); err != nil {
			rollback()
			return fmt.Errorf("%s：%w", hotkeyLabels[action], err)
		}
		added = append(added, value)
	}
	if err := persist(); err != nil {
		rollback()
		return err
	}
	publish(maps.Clone(desired))
	for value := range held {
		if _, keep := seen[value]; !keep {
			unregister(value)
		}
	}
	return nil
}
