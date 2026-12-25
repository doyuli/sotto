package settings

import (
	"errors"
	"image/color"
	"runtime"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"sotto/internal/config"
)

func TestPlatformShortcutDisplayAndCapture(t *testing.T) {
	for _, tc := range []struct{ value, mac, win string }{
		{"Alt+A", "⌥A", "Alt+A"}, {"Option+Shift+S", "⌥⇧S", "Alt+Shift+S"},
		{"Cmd+K", "⌘K", "Win+K"}, {"Ctrl+Alt+Shift+Cmd+K", "⌃⌥⇧⌘K", "Ctrl+Alt+Shift+Win+K"},
		{"CmdOrCtrl++", "⇧⌘=", "Ctrl+Shift+="},
	} {
		if got := hotkeyDisplayForPlatform(tc.value, "darwin"); got != tc.mac {
			t.Errorf("mac: %s != %s", got, tc.mac)
		}
		if got := hotkeyDisplayForPlatform(tc.value, "windows"); got != tc.win {
			t.Errorf("win: %s != %s", got, tc.win)
		}
	}
	if got := capturedHotkey(ui.Alt|ui.Super, "K", "darwin"); got != "Option+Cmd+K" {
		t.Fatal(got)
	}
	if got := capturedHotkey(ui.Alt|ui.Super, "K", "windows"); got != "Alt+Win+K" {
		t.Fatal(got)
	}
}

func TestRecorderCommitsKeyDownWithoutNextFrame(t *testing.T) {
	func() {
		v := NewView(TabHotkeys, testSettingsConfig(), Actions{})
		defer v.Dispose()
		tt := ui.NewTester(v.Render, 780, 600)
		if err := tt.Click("翻译面板快捷键"); err != nil {
			t.Fatal(err)
		}
		if !tt.Focused("翻译面板快捷键") {
			t.Fatal("recorder has no focus")
		}
		for _, kind := range []ui.InputKind{ui.InputKeyDown, ui.InputKeyUp} {
			v.captureHotkey("panel", ui.InputEvent{Kind: kind, Mods: ui.Ctrl | ui.Shift, Key: ui.KeyK})
		}
		drainSettingsTasks(v)
		if v.settings.Hotkeys.Panel != "Ctrl+Shift+K" || v.hotkeyListening != "" {
			t.Fatalf("saved=%s recording=%s", v.settings.Hotkeys.Panel, v.hotkeyListening)
		}
	}()
}

func TestMinimalTranslationShortcutRecordsAndRejectsDuplicates(t *testing.T) {
	// The mode shortcut must use the same recorder and ownership checks as translation entry shortcuts.
	cfg := testSettingsConfig()
	var savedAction, savedKey string
	v := NewView(TabHotkeys, cfg, Actions{SaveHotkey: func(action, key string) error {
		savedAction, savedKey = action, key
		return nil
	}})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 780, 600)
	if err := tt.Click("简约翻译模式快捷键"); err != nil {
		t.Fatal(err)
	}
	if !v.CaptureGlobalHotkey(cfg.Hotkeys.Selection) {
		t.Fatal("recording did not consume the registered selection shortcut")
	}
	tt.Frame()
	if !tt.HasText("该组合键已用于划词翻译，请换一个组合键") {
		t.Fatalf("missing conflict: %v", tt.Texts())
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyF)
	drainSettingsTasks(v)
	if savedAction != "minimalTranslation" || savedKey != "Ctrl+Shift+F" {
		t.Fatalf("saved %s=%s", savedAction, savedKey)
	}
	tt.Frame()
	if !tt.HasText(displayHotkey(savedKey)) {
		t.Fatal("the new binding did not appear after saving")
	}
}

func TestRecorderSupportsNavigationPunctuationAndSpace(t *testing.T) {
	for _, tc := range []struct {
		key  ui.Key
		name string
	}{{ui.KeySpace, "Space"}, {ui.KeyLeft, "Left"}, {ui.KeyTab, "Tab"}, {ui.KeyEnter, "Enter"}, {ui.KeySemicolon, ";"}, {ui.KeyEqual, "="}, {ui.KeyBackslash, "\\"}} {
		t.Run(tc.name, func(t *testing.T) {
			func() {
				v := NewView(TabHotkeys, testSettingsConfig(), Actions{})
				defer v.Dispose()
				tt := ui.NewTester(v.Render, 780, 600)
				if err := tt.Click("截图翻译快捷键"); err != nil {
					t.Fatal(err)
				}
				tt.Key(0, ui.KeyK)
				if !tt.HasText("请同时按住至少一个修饰键，再按下主键") {
					t.Fatal("plain key was silently ignored")
				}
				tt.Key(ui.Alt, tc.key)
				drainSettingsTasks(v)
				if got := v.settings.Hotkeys.Ocr; got != capturedHotkey(ui.Alt, tc.name, runtime.GOOS) {
					t.Fatal(got)
				}
			}()
		})
	}
}

func TestRecorderReportsGlobalConflictAndAcceptsNextAttempt(t *testing.T) {
	func() {
		cfg := testSettingsConfig()
		v := NewView(TabHotkeys, cfg, Actions{})
		defer v.Dispose()
		tt := ui.NewTester(v.Render, 780, 600)
		if err := tt.Click("翻译面板快捷键"); err != nil {
			t.Fatal(err)
		}
		// The OS delivers our registered shortcut through its global callback.
		if !v.CaptureGlobalHotkey(cfg.Hotkeys.Selection) {
			t.Fatal("global event escaped the recorder")
		}
		tt.Frame()
		if !tt.HasText("该组合键已用于划词翻译，请换一个组合键") || v.hotkeyListening != "panel" {
			t.Fatal(tt.Texts())
		}
		tt.Key(ui.Ctrl|ui.Shift, ui.KeyK)
		drainSettingsTasks(v)
		if v.settings.Hotkeys.Panel != "Ctrl+Shift+K" {
			t.Fatal(v.settings.Hotkeys)
		}
		if v.CaptureGlobalHotkey(cfg.Hotkeys.Selection) {
			t.Fatal("global shortcut remained intercepted after recording")
		}
	}()
}

func TestRecorderFailureKeepsOldValueAndAllowsRetry(t *testing.T) {
	func() {
		current := testSettingsConfig()
		old := current.Hotkeys.Panel
		release := make(chan struct{})
		finish := sync.OnceFunc(func() { close(release) })
		started := make(chan struct{})
		calls := 0
		v := NewView(TabHotkeys, current, Actions{
			GetSettings: func() config.Settings { return current },
			SaveHotkey: func(id, value string) error {
				calls++
				if calls == 1 {
					close(started)
					<-release
					return errors.New("该组合键已被其他应用占用，请更换组合键")
				}
				current.Hotkeys.Set(id, value)
				return nil
			},
		})
		defer v.Dispose()
		defer finish()
		tt := ui.NewTester(v.Render, 780, 600)
		// Sample the button fills away from text and rounded corners. The error
		// and recording hints can move the next row without changing its colors.
		buttonFill := func(label string, disabled bool) color.RGBA {
			t.Helper()
			button, ok := tt.Access(label)
			if !ok || button.Disabled != disabled {
				t.Fatalf("%q: found=%v, disabled=%v, want %v", label, ok, button.Disabled, disabled)
			}
			r := button.Bounds
			return tt.Image().RGBAAt(int(r.X+5), int(r.Y+r.H/2))
		}
		idle := map[string]color.RGBA{}
		for _, label := range []string{"截图翻译快捷键", "截图翻译手动设置", "清除截图翻译快捷键"} {
			idle[label] = buttonFill(label, false)
		}
		if err := tt.Click("翻译面板快捷键"); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Ctrl|ui.Shift, ui.KeyK)
		<-started
		tt.Frame()
		if !tt.HasText("正在保存…") || v.settings.Hotkeys.Panel != old {
			t.Fatal("advertised pending shortcut as active")
		}
		// Waiting for a different shortcut must block input without flashing.
		for label, want := range idle {
			if got := buttonFill(label, true); got != want {
				t.Fatalf("%q changed color while saving: got %v, want %v", label, got, want)
			}
		}
		if err := tt.Click("清除截图翻译快捷键"); err != nil {
			t.Fatal(err)
		}
		finish()
		drainSettingsTasks(v)
		tt.Frame()
		if !tt.HasText("该组合键已被其他应用占用，请更换组合键") || v.settings.Hotkeys.Panel != old || v.settings.Hotkeys.Ocr == "" || calls != 1 {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click("翻译面板快捷键"); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Ctrl|ui.Shift, ui.KeyL)
		drainSettingsTasks(v)
		tt.Frame()
		if v.settings.Hotkeys.Panel != "Ctrl+Shift+L" {
			t.Fatal(v.settings.Hotkeys)
		}
	}()
}

func TestClearShortcutKeepsBindingOnFailureAndCanBeRecordedAgain(t *testing.T) {
	// An unsuccessful clear must leave the original binding in place. After
	// clearing successfully, the same control must still accept a recording.
	cfg := testSettingsConfig()
	failNextClear := true
	v := NewView(TabHotkeys, cfg, Actions{SaveHotkey: func(id, value string) error {
		if id == "selection" && value == "" && failNextClear {
			failNextClear = false
			return errors.New("保存快捷键失败，请重试")
		}
		return nil
	}})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 660, 600)
	const clearButton = "清除划词翻译快捷键"
	if err := tt.Click(clearButton); err != nil {
		t.Fatal(err)
	}
	drainSettingsTasks(v)
	tt.Frame()
	if !tt.HasText(displayHotkey(cfg.Hotkeys.Selection)) || !tt.HasText("保存快捷键失败，请重试") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click(clearButton); err != nil {
		t.Fatal(err)
	}
	drainSettingsTasks(v)
	tt.Frame()
	if clear, ok := tt.Access(clearButton); !ok || !clear.Disabled {
		t.Fatal("clear should be disabled for an unbound shortcut")
	}
	const hint = "可在「划词辅助」中开启「划词后显示工具栏」"
	if !tt.HasText("未绑定") || !tt.HasText(hint) || v.settings.Hotkeys.Selection != "" {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("划词翻译快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if !tt.HasText("未绑定") {
		t.Fatal("canceling a recording changed the unbound shortcut")
	}
	if err := tt.Click("划词翻译快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyK)
	drainSettingsTasks(v)
	tt.Frame()
	if v.settings.Hotkeys.Selection != "Ctrl+Shift+K" || tt.HasText(hint) {
		t.Fatal(tt.Texts())
	}
}

func TestClearingConflictingShortcutDismissesManualDraftError(t *testing.T) {
	// Closing a conflicting draft used to leave its error under the saved shortcut.
	cfg := testSettingsConfig()
	cfg.Hotkeys.Panel, cfg.Hotkeys.Ocr = "Ctrl+Shift+A", "Ctrl+A"
	v := NewView(TabHotkeys, cfg, Actions{})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 780, 600)
	for _, label := range []string{"翻译面板手动设置", "翻译面板修饰键Shift", "翻译面板保存快捷键"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	const conflict = "该组合键已用于截图翻译，请换一个组合键"
	if !tt.HasText(conflict) {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("清除截图翻译快捷键"); err != nil {
		t.Fatal(err)
	}
	drainSettingsTasks(v)
	tt.Frame()
	if tt.HasText(conflict) || v.settings.Hotkeys.Ocr != "" || v.settings.Hotkeys.Panel != cfg.Hotkeys.Panel {
		t.Fatalf("after clearing: bindings=%+v, texts=%v", v.settings.Hotkeys, tt.Texts())
	}
}

func TestManualPickerRequiresACompleteShortcut(t *testing.T) {
	// A missing or unreadable binding must not preselect an unrelated key.
	for _, tc := range []struct{ name, stored string }{{"unbound", ""}, {"invalid", "Ctrl+Unknown"}} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testSettingsConfig()
			cfg.Hotkeys.Panel = tc.stored
			v := NewView(TabHotkeys, cfg, Actions{})
			defer v.Dispose()
			tt := ui.NewTester(v.Render, 660, 600)
			for _, button := range []string{"翻译面板手动设置", "翻译面板修饰键Shift", "翻译面板主键"} {
				if err := tt.Click(button); err != nil {
					t.Fatal(err)
				}
			}
			if save, ok := tt.Access("翻译面板保存快捷键"); !ok || !save.Disabled {
				t.Fatal("manual picker allowed saving without a main key")
			}
			tt.Key(0, ui.KeyDown)
			tt.Key(0, ui.KeyEnter)
			if err := tt.Click("翻译面板保存快捷键"); err != nil {
				t.Fatal(err)
			}
			drainSettingsTasks(v)
			tt.Frame()
			if got := v.settings.Hotkeys.Panel; got == "" || !tt.HasText(displayHotkey(got)) {
				t.Fatalf("manual shortcut = %q, texts = %v", got, tt.Texts())
			}
		})
	}
}

func TestRecorderCancelsOnBlurAndWindowDetach(t *testing.T) {
	for _, detach := range []bool{false, true} {
		t.Run(map[bool]string{false: "blur", true: "detach"}[detach], func(t *testing.T) {
			v := NewView(TabHotkeys, testSettingsConfig(), Actions{})
			defer v.Dispose()
			tt := ui.NewTester(v.Render, 780, 600)
			if err := tt.Click("翻译面板快捷键"); err != nil {
				t.Fatal(err)
			}
			if detach {
				v.DetachWindow()
			} else {
				v.CancelHotkeyRecording()
			}
			if v.CaptureGlobalHotkey("Ctrl+K") {
				t.Fatal("hidden recorder consumed a global shortcut")
			}
		})
	}
}

func TestManualHotkeyPickerSavesWithoutKeyCapture(t *testing.T) {
	func() {
		cfg := testSettingsConfig()
		cfg.Hotkeys.Panel = "Ctrl+K"
		v := NewView(TabHotkeys, cfg, Actions{})
		defer v.Dispose()
		tt := ui.NewTester(v.Render, 660, 600)
		if err := tt.Click("翻译面板手动设置"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("翻译面板修饰键Shift"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("翻译面板主键"); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyEnter)
		if err := tt.Click("翻译面板保存快捷键"); err != nil {
			t.Fatal(err)
		}
		drainSettingsTasks(v)
		tt.Frame()
		if v.settings.Hotkeys.Panel != "Ctrl+Shift+L" || v.hotkeyEditor != "" {
			t.Fatalf("settings=%v editor=%s", v.settings.Hotkeys, v.hotkeyEditor)
		}
	}()
}

// A FIFO barrier observes completed writes without relying on frame timing.
func drainSettingsTasks(v *View) {
	done := make(chan struct{})
	v.enqueueTask(func() { close(done) })
	<-done
}

func TestHotkeySaveAndFollowingSettingsEditPreserveBothChanges(t *testing.T) {
	var mu sync.Mutex
	current := testSettingsConfig()
	started, release := make(chan struct{}), make(chan struct{})
	v := NewView(TabHotkeys, current, Actions{
		GetSettings: func() config.Settings { mu.Lock(); defer mu.Unlock(); return current },
		SaveHotkey: func(id, value string) error {
			close(started)
			<-release
			mu.Lock()
			current.Hotkeys.Set(id, value)
			mu.Unlock()
			return nil
		},
		SaveSettings: func(next config.Settings) error { mu.Lock(); current = next; mu.Unlock(); return nil },
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 780, 600)
	if err := tt.Click("翻译面板快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyK)
	<-started
	v.mu.Lock()
	next := v.settings
	next.Translation.TargetLanguage = "en"
	v.enqueueSaveLocked(next)
	v.mu.Unlock()
	close(release)
	drainSettingsTasks(v)
	mu.Lock()
	defer mu.Unlock()
	if current.Hotkeys.Panel != "Ctrl+Shift+K" || current.Translation.TargetLanguage != "en" {
		t.Fatalf("lost queued changes: %+v", current)
	}
}

func TestHotkeySavePreservesConcurrentMinimalTranslationUpdate(t *testing.T) {
	// A mode change during shortcut readback used to be dropped by the settings view.
	cfg := testSettingsConfig()
	beforeToggle := cfg
	beforeToggle.Hotkeys.Panel = "Ctrl+Shift+K"
	readStarted, releaseRead := make(chan struct{}), make(chan struct{})
	v := NewView(TabHotkeys, cfg, Actions{
		SaveHotkey: func(string, string) error { return nil },
		GetSettings: func() config.Settings {
			close(readStarted)
			<-releaseRead
			return beforeToggle
		},
	})
	defer v.Dispose()

	tt := ui.NewTester(v.Render, 780, 600)
	if err := tt.Click("翻译面板快捷键"); err != nil {
		t.Fatal(err)
	}
	if !v.CaptureGlobalHotkey(beforeToggle.Hotkeys.Panel) {
		t.Fatal("shortcut was not recorded")
	}
	<-readStarted

	afterToggle := beforeToggle
	afterToggle.Translation.SetMinimal(true)
	// Publish during readback if possible. If readback already holds the lock,
	// let it complete so the external update can acquire the lock.
	if v.mu.TryLock() {
		v.mu.Unlock()
		v.ApplyExternalSettings(afterToggle)
		close(releaseRead)
	} else {
		close(releaseRead)
		v.ApplyExternalSettings(afterToggle)
	}
	drainSettingsTasks(v)
	if !v.settings.Translation.IsMinimal() || v.settings.Hotkeys.Panel != beforeToggle.Hotkeys.Panel {
		t.Fatalf("view lost a saved change: mode=%v panel=%s", v.settings.Translation.IsMinimal(), v.settings.Hotkeys.Panel)
	}
}

func TestHotkeyFailureAfterReopenDoesNotReopenEditor(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	v := NewView(TabHotkeys, testSettingsConfig(), Actions{SaveHotkey: func(string, string) error { close(started); <-release; return errors.New("旧窗口保存失败") }})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 780, 600)
	if err := tt.Click("翻译面板快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyK)
	<-started
	v.DetachWindow()
	v.SetActiveTab(TabHotkeys)
	close(release)
	drainSettingsTasks(v)
	tt = ui.NewTester(v.Render, 780, 600)
	if tt.HasText("旧窗口保存失败") || v.hotkeyEditor != "" || v.hotkeyListening != "" {
		t.Fatal("stale result changed a reopened editor")
	}
}

func TestStartupHotkeyFailureRemainsVisibleAfterCancelAndReopen(t *testing.T) {
	v := NewView(TabHotkeys, testSettingsConfig(), Actions{HotkeyErrors: func() map[string]string { return map[string]string{"panel": "该组合键已被占用"} }})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 780, 600)
	if err := tt.Click("翻译面板快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if !tt.HasText("未生效：该组合键已被占用") {
		t.Fatal("cancel hid inactive binding status")
	}
	v.DetachWindow()
	v.SetActiveTab(TabHotkeys)
	tt = ui.NewTester(v.Render, 780, 600)
	if !tt.HasText("未生效：该组合键已被占用") {
		t.Fatal("reopen hid inactive binding status")
	}
}

func TestRecorderPreservesKeypadAndExtendedFunctionKeys(t *testing.T) {
	for _, tc := range []struct {
		code ui.KeyCode
		key  ui.Key
		want string
	}{
		{ui.CodeNumpad1, ui.Key1, "Num1"}, {ui.CodeNumpadAdd, ui.KeyEqual, "NumAdd"}, {ui.CodeF13, ui.KeyUnknown, "F13"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			v := NewView(TabHotkeys, testSettingsConfig(), Actions{})
			defer v.Dispose()
			tt := ui.NewTester(v.Render, 780, 600)
			if err := tt.Click("翻译面板快捷键"); err != nil {
				t.Fatal(err)
			}
			v.captureHotkey("panel", ui.InputEvent{Kind: ui.InputKeyDown, Key: tc.key, Code: tc.code, Mods: ui.Ctrl})
			drainSettingsTasks(v)
			if v.settings.Hotkeys.Panel != "Ctrl+"+tc.want {
				t.Fatal(v.settings.Hotkeys.Panel)
			}
		})
	}
}

func TestRecorderRejectsUnsupportedKeypadPositions(t *testing.T) {
	cases := []struct {
		code ui.KeyCode
		key  ui.Key
	}{
		{ui.CodeNumpadEqual, ui.KeyEqual},
		{ui.CodeNumpadComma, ui.KeyComma},
	}
	if runtime.GOOS == "darwin" {
		cases = append(cases, struct {
			code ui.KeyCode
			key  ui.Key
		}{ui.CodeNumpadEnter, ui.KeyEnter})
	}
	for _, tc := range cases {
		v := NewView(TabHotkeys, testSettingsConfig(), Actions{})
		t.Cleanup(v.Dispose)
		old := v.settings.Hotkeys.Panel
		tt := ui.NewTester(v.Render, 780, 600)
		if err := tt.Click("翻译面板快捷键"); err != nil {
			t.Fatal(err)
		}
		// A keypad Enter used to silently register the main Return key on Mac.
		v.captureHotkey("panel", ui.InputEvent{Kind: ui.InputKeyDown, Key: tc.key, Code: tc.code, Mods: ui.Ctrl})
		drainSettingsTasks(v)
		tt.Frame()
		if !tt.HasText("暂不支持这个小键盘按键，请使用主键盘上的对应按键") || v.settings.Hotkeys.Panel != old || v.hotkeyListening != "panel" {
			t.Fatalf("keypad code %v: binding=%s recording=%s texts=%v", tc.code, v.settings.Hotkeys.Panel, v.hotkeyListening, tt.Texts())
		}
		tt.Key(ui.Ctrl, ui.KeyEnter)
		drainSettingsTasks(v)
		if v.settings.Hotkeys.Panel != "Ctrl+Enter" {
			t.Fatal("recorder did not recover with a supported main key")
		}
	}
}

func TestHotkeySaveReconcilesEarlierFailedSettingsWrite(t *testing.T) {
	var mu sync.Mutex
	current := testSettingsConfig()
	started, release := make(chan struct{}), make(chan struct{})
	v := NewView(TabHotkeys, current, Actions{
		GetSettings:  func() config.Settings { mu.Lock(); defer mu.Unlock(); return current },
		SaveSettings: func(config.Settings) error { close(started); <-release; return errors.New("disk full") },
		SaveHotkey: func(id, value string) error {
			mu.Lock()
			current.Hotkeys.Set(id, value)
			mu.Unlock()
			return nil
		},
	})
	defer v.Dispose()
	v.mu.Lock()
	next := v.settings
	next.Translation.TargetLanguage = "en"
	v.enqueueSaveLocked(next)
	v.mu.Unlock()
	<-started
	tt := ui.NewTester(v.Render, 780, 600)
	if err := tt.Click("翻译面板快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyK)
	close(release)
	drainSettingsTasks(v)
	if v.settings.Translation.TargetLanguage != "zh-HANS" || v.settings.Hotkeys.Panel != "Ctrl+Shift+K" {
		t.Fatalf("stale optimistic settings: %+v", v.settings)
	}
}

func TestUnboundHotkeyWithCopyOnlyToolbar(t *testing.T) {
	// A visible toolbar may no longer offer translation.
	cfg := config.Default()
	cfg.Hotkeys.Selection = ""
	cfg.Selection.ShowButton = true
	cfg.Selection.Actions = []config.SelectionAction{{ID: config.SelectCopy, Enabled: true}}
	v := NewView(TabHotkeys, cfg, Actions{})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 780, 600)
	tt.Frame()
	const hint = "可在「划词辅助」的划词工具栏中启用「翻译」"
	if !tt.HasText(hint) {
		t.Fatal(tt.Texts())
	}
	cfg.Selection.ShowButton = false
	v.ApplyExternalSettings(cfg)
	tt.Frame()
	if !tt.HasText("可在「划词辅助」中开启「划词后显示工具栏」") || tt.HasText(hint) {
		t.Fatal("prompted for a hidden action before enabling the toolbar")
	}
	cfg.Selection.ShowButton = true
	cfg.Selection.Actions = append(cfg.Selection.Actions, config.SelectionAction{ID: config.SelectTranslate, Enabled: true})
	v.ApplyExternalSettings(cfg)
	tt.Frame()
	if tt.HasText(hint) {
		t.Fatal("stale translation hint")
	}
}

func TestScreenshotFunctionKeys(t *testing.T) {
	v := NewView(TabHotkeys, testSettingsConfig(), Actions{})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 1000)
	for _, tc := range []struct {
		label    string
		key      ui.Key
		id, want string
	}{
		{"截图", ui.KeyF1, "screenshot", "F1"},
		{"贴图", ui.KeyF3, "pin", "F3"},
		{"截图识字", ui.KeyF4, "ocrText", "F4"},
	} {
		if err := tt.Click(tc.label + "快捷键"); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, tc.key)
		drainSettingsTasks(v)
		if got := v.settings.Hotkeys.Get(tc.id); got != tc.want {
			t.Fatalf("got %s", got)
		}
	}
}
