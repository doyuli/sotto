package settings

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/service"
	"sotto/internal/ui/shared"
)

func waitForCondition(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(msg)
}

func testSettingsConfig() config.Settings {
	cfg := config.Default()
	cfg.Translation.TargetLanguage = "zh-HANS"
	cfg.Services = cfg.Services.WithEnabled("google", "openai")
	cfg.Services = cfg.Services.Reorder("google", "openai", "deepl", "baidu", "index-translate")
	return cfg
}

func TestSettingsBodyFontSizeSlider(t *testing.T) {
	// A pending settings write must preserve later shortcut and slider input.
	cfg := testSettingsConfig()
	var saved []int
	started, release := make(chan struct{}), make(chan struct{})
	v := NewView(TabBehavior, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		SaveBodyFontSize: func(size int) error {
			saved = append(saved, size)
			if size == config.MaxBodyFontSize {
				close(started)
				<-release
			}
			cfg.Appearance.BodyFontSize = size
			return nil
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 660, 600)
	slider, ok := tt.Find("调整正文字号")
	if !ok {
		t.Fatal("font size slider missing")
	}
	initialPreview, ok := tt.Find("译文示例")
	if !ok {
		t.Fatal("font size preview missing")
	}
	y := slider.Y + slider.H/2
	tt.ClickAt(ui.Point{X: slider.X + slider.W - 2, Y: y})
	if !tt.HasText("24 DIP") || !tt.Focused("调整正文字号") {
		close(release)
		t.Fatal("click did not immediately select and focus 24 DIP")
	}
	<-started
	preview, ok := tt.Find("译文示例")
	if !ok || preview.H <= initialPreview.H {
		close(release)
		t.Fatal("the sample did not grow at 24 DIP")
	}
	v.AdjustBodyFontSize(-1)
	v.AdjustBodyFontSize(-1)
	tt.Frame()
	if !tt.HasText("22 DIP") {
		close(release)
		t.Fatal("shortcuts lost the slider edit while its save was pending")
	}
	tt.Press(ui.Point{X: slider.X + slider.W/2, Y: y}, 0)
	tt.MoveTo(ui.Point{X: slider.X + 2, Y: y})
	draggedToMin := tt.HasText("12 DIP")
	tt.Release(ui.Point{X: slider.X + 2, Y: y})
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyLeft)
	close(release)
	drainSettingsTasks(v)
	tt.Frame()
	if !draggedToMin {
		t.Fatal("dragging the slider did not update the value before release")
	}
	if cfg.Appearance.BodyFontSize != 13 || !tt.HasText("13 DIP") {
		t.Fatalf("font size after interleaved edits = %d, texts = %v", cfg.Appearance.BodyFontSize, tt.Texts())
	}
	if !slices.Equal(saved, []int{24, 13}) {
		t.Fatalf("saved sizes = %v, want only the in-flight and final edits", saved)
	}
}

func TestFontShortcutDefersCredentialReadUntilServicesOpen(t *testing.T) {
	// A shortcut can create the settings controller before it has a window.
	reads := 0
	v := NewView(TabGeneral, testSettingsConfig(), Actions{
		Credentials: func(string) (CredentialStatus, error) {
			reads++
			return CredentialStatus{}, nil
		},
	})
	defer v.Dispose()
	v.AdjustBodyFontSize(1)
	drainSettingsTasks(v)
	if reads != 0 {
		t.Fatal("adjusting the font accessed service credentials")
	}
	tt := ui.NewTester(v.Render, 780, 600)
	settingsClick(t, tt, "翻译服务")
	drainSettingsTasks(v)
	settingsClick(t, tt, "通用")
	settingsClick(t, tt, "翻译服务")
	drainSettingsTasks(v)
	if reads != 1 {
		t.Fatalf("opening the services tab twice read credentials %d times", reads)
	}
	v.DetachWindow()
	v.SetActiveTab(TabServices)
	drainSettingsTasks(v)
	if reads != 2 {
		t.Fatal("reopening settings did not refresh service credentials")
	}
}

const serviceInstructionsEditor = "编辑自定义翻译指令"

func serviceColumnPositions(t *testing.T, tt *ui.Tester) [2]float32 {
	t.Helper()
	var positions [2]float32
	for index, label := range []string{"拖动Bilibili", serviceInstructionsEditor} {
		bounds, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing service control %q", label)
		}
		positions[index] = bounds.Y
	}
	return positions
}

func assertServiceColumnsStayInPlace(t *testing.T, tt *ui.Tester, before [2]float32, transition string) {
	t.Helper()
	after := serviceColumnPositions(t, tt)
	// Text metrics and layout rounding can vary by a fraction of a DIP.
	const tolerance = 0.5
	for index, position := range after {
		if math.Abs(float64(position-before[index])) > tolerance {
			t.Fatalf("service columns moved %s: Y %v -> %v", transition, before, after)
		}
	}
}

func TestSettingsServicesStayInPlaceWhileCredentialsLoad(t *testing.T) {
	// Inserting the credential-backed rows used to shift controls already visible during loading.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("index-translate", "openai")
	release := make(chan struct{})
	finishRead := sync.OnceFunc(func() { close(release) })
	v := NewView(TabGeneral, cfg, Actions{
		Credentials: func(string) (CredentialStatus, error) {
			<-release
			return CredentialStatus{Configured: []string{"openai", "baidu"}}, nil
		},
	})
	defer v.Dispose()
	defer finishRead()

	tt := ui.NewTester(v.Render, 980, 700)
	settingsClick(t, tt, "翻译服务")
	before := serviceColumnPositions(t, tt)
	if _, ok := tt.Find("启用Google"); ok {
		t.Fatal("available services appeared before the enabled group was ready")
	}
	finishRead()
	drainSettingsTasks(v)
	tt.Frame()
	for _, label := range []string{"拖动OpenAI", "启用百度翻译", "启用Google"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("%q did not appear after the credential read", label)
		}
	}
	assertServiceColumnsStayInPlace(t, tt, before, "after loading")
}

func TestSettingsWithoutConfirmedServicesShowsLoading(t *testing.T) {
	// If all enabled services require credentials, the first frame has no service to select.
	cfg := testSettingsConfig()
	cfg.Services = cfg.Services.WithEnabled("openai")
	release := make(chan struct{})
	finishRead := sync.OnceFunc(func() { close(release) })
	v := NewView(TabServices, cfg, Actions{
		Credentials: func(string) (CredentialStatus, error) {
			<-release
			return CredentialStatus{Configured: []string{"openai"}}, nil
		},
	})
	defer v.Dispose()
	defer finishRead()

	tt := ui.NewTester(v.Render, 980, 700)
	if !tt.HasText("正在读取服务状态…") || tt.HasText("从左侧选择服务查看配置，或点击左下角「+」添加新服务") {
		t.Fatal("the empty service view did not explain that credentials were loading")
	}
	finishRead()
	drainSettingsTasks(v)
	tt.Frame()
	if _, ok := tt.Find("编辑连接"); !ok || tt.HasText("正在读取服务状态…") {
		t.Fatal("the loading message did not give way to the selected service")
	}
}

func TestSettingsDisablingServiceWhileCredentialsLoadKeepsEditor(t *testing.T) {
	// Disabling a service moves it into the group that waits for credentials.
	release := make(chan struct{})
	finishRead := sync.OnceFunc(func() { close(release) })
	var saved config.Settings
	v := NewView(TabServices, config.Default(), Actions{
		SaveSettings: func(next config.Settings) error {
			saved = next
			return nil
		},
		Credentials: func(string) (CredentialStatus, error) {
			<-release
			return CredentialStatus{}, nil
		},
	})
	defer v.Dispose()
	defer finishRead()

	tt := ui.NewTester(v.Render, 980, 700)
	const editor = "编辑自定义翻译指令"
	settingsClick(t, tt, editor)
	tt.Type("保留缩写")
	settingsClick(t, tt, "启用Bilibili")
	checkDraft := func() {
		t.Helper()
		if input, ok := tt.AccessByRole(ui.RoleTextField, editor); !ok || input.Value != "保留缩写" {
			t.Fatal("disabling Bilibili during credential loading lost its draft")
		}
	}
	checkDraft()
	finishRead()
	drainSettingsTasks(v)
	tt.Frame()
	checkDraft()
	if !saved.Services.KnowsService("index-translate") || saved.Services.IsEnabled("index-translate") {
		t.Fatal("Bilibili did not stay disabled after credential loading")
	}
}

func TestSettingsRemovedServiceDoesNotStaySelectedWhileCredentialsLoad(t *testing.T) {
	// Keeping the selection during a read must not retain a removed custom service.
	const service = "openai-custom"
	updated := config.Default()
	cfg := updated.Clone()
	cfg.Services = append(cfg.Services, config.Service{ID: service, Provider: "openai-compatible", Name: "自定义服务"})
	cfg.Services.Find(service).Enabled = true
	release := make(chan struct{})
	v := NewView(TabGeneral, cfg, Actions{
		Credentials: func(name string) (CredentialStatus, error) {
			if name == "" {
				<-release
				return CredentialStatus{}, nil
			}
			return CredentialStatus{Configured: []string{service}}, nil
		},
	})
	defer v.Dispose()
	defer close(release)
	v.refreshCredentialsAsync(service)
	drainSettingsTasks(v)
	v.SetActiveTab(TabServices)
	tt := ui.NewTester(v.Render, 980, 700)
	settingsClick(t, tt, "自定义服务")
	if _, ok := tt.Find("编辑连接"); !ok {
		t.Fatal("missing selected custom service editor")
	}
	v.ApplyExternalSettings(updated)
	tt.Frame()
	if _, ok := tt.Find("编辑连接"); ok {
		t.Fatal("the removed service still has an editor")
	}
	if _, ok := tt.Find("编辑自定义翻译指令"); !ok {
		t.Fatal("removing the selected service did not return to the built-in service editor")
	}
}

func TestSettingsPartialCredentialRead(t *testing.T) {
	// One locked credential used to hide unrelated active services.
	cfg := testSettingsConfig()
	cfg.Services.Find("deepl").Enabled = true
	v := NewView(TabServices, cfg, Actions{
		GetSettings:  func() config.Settings { return cfg },
		SaveSettings: func(next config.Settings) error { cfg = next; return nil },
		Credentials: func(id string) (CredentialStatus, error) {
			if id == "" {
				return CredentialStatus{Configured: []string{"openai"}, Issues: map[string]string{"deepl": "无法读取凭证"}}, nil
			}
			return CredentialStatus{Configured: []string{id}}, nil
		},
	})
	defer v.Dispose()
	drainSettingsTasks(v)
	tt := ui.NewTester(v.Render, 980, 700)
	tt.Frame()
	if _, ok := tt.Find("启用OpenAI"); !ok {
		t.Fatal("an unrelated read failure hid OpenAI")
	}
	settingsClick(t, tt, "启用DeepL")
	drainSettingsTasks(v)
	tt.Frame()
	if cfg.Services.IsEnabled("deepl") || !cfg.Services.IsEnabled("openai") {
		t.Fatal("could not disable the affected service independently")
	}
	if _, ok := tt.Find("启用DeepL"); ok {
		t.Fatal("unverified service can be enabled")
	}
	settingsClick(t, tt, "DeepL")
	tt.Frame()
	backupPreview(t, tt, "translation-credential-retry")
	settingsClick(t, tt, "重试读取DeepL状态")
	drainSettingsTasks(v)
	tt.Frame()
	for _, label := range []string{"启用OpenAI", "启用DeepL"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatal("missing switch after scoped retry", label)
		}
	}
}

func TestSettingsCredentialRefreshLosesAccess(t *testing.T) {
	// A failed batch refresh used to keep stale enable switches and connection probes.
	cfg := testSettingsConfig()
	locked := false
	v := NewView(TabServices, cfg, Actions{
		Credentials: func(string) (CredentialStatus, error) {
			if locked {
				return CredentialStatus{}, errors.New("keyring locked")
			}
			return CredentialStatus{Configured: []string{"openai", "deepl"}}, nil
		},
	})
	defer v.Dispose()
	drainSettingsTasks(v)
	tt := ui.NewTester(v.Render, 980, 700)
	tt.Frame()
	if _, ok := tt.Find("启用DeepL"); !ok {
		t.Fatal("missing initial switch")
	}
	locked = true
	v.RefreshCredentialsAsync()
	drainSettingsTasks(v)
	tt.Frame()
	if _, ok := tt.Find("启用DeepL"); ok {
		t.Fatal("unverified service could still be activated")
	}
	if _, ok := tt.Find("启用OpenAI"); !ok {
		t.Fatal("could not turn off a saved active service")
	}
	locked = false
	settingsClick(t, tt, "重试")
	drainSettingsTasks(v)
	tt.Frame()
	if _, ok := tt.Find("启用DeepL"); !ok {
		t.Fatal("retry did not restore the switch")
	}
}

func TestSettingsCredentialErrorKeepsServiceEditorFocus(t *testing.T) {
	// An error banner used to shift both columns and interrupt the focused editor.
	const failure = "keyring locked: the credential store is unavailable until the current user unlocks the system keychain and grants access to stored credentials"
	release := make(chan struct{})
	finishRead := sync.OnceFunc(func() { close(release) })
	first := true
	v := NewView(TabServices, config.Default(), Actions{
		Credentials: func(string) (CredentialStatus, error) {
			if first {
				first = false
				<-release
				return CredentialStatus{}, errors.New(failure)
			}
			return CredentialStatus{}, nil
		},
	})
	defer v.Dispose()
	defer finishRead()

	tt := ui.NewTester(v.Render, 820, 560)
	settingsClick(t, tt, serviceInstructionsEditor)
	before := serviceColumnPositions(t, tt)
	if !tt.Focused(serviceInstructionsEditor) {
		t.Fatal("service editor did not receive focus")
	}
	finishRead()
	drainSettingsTasks(v)
	tt.Frame()
	if !tt.HasText("读取服务状态失败：keyring locked") {
		t.Fatal("credential error did not appear")
	}
	if _, ok := tt.Find("启用Google"); !ok {
		t.Fatal("the credential error hid an available built-in service")
	}
	if !tt.Focused(serviceInstructionsEditor) {
		t.Fatal("credential error interrupted the focused service editor")
	}
	assertServiceColumnsStayInPlace(t, tt, before, "after the credential error")
	settingsClick(t, tt, "重试")
	drainSettingsTasks(v)
	tt.Frame()
	if _, retryVisible := tt.Find("重试"); retryVisible || tt.HasText("读取服务状态失败") {
		t.Fatal("successful retry did not clear the credential error")
	}
	assertServiceColumnsStayInPlace(t, tt, before, "after retry")
}

func TestSettingsViewGeneralTab(t *testing.T) {
	var mu sync.Mutex
	saved := []config.Settings{}
	current := testSettingsConfig()

	v := NewView(TabGeneral, current, Actions{
		GetSettings: func() config.Settings {
			mu.Lock()
			defer mu.Unlock()
			return current
		},
		SaveSettings: func(s config.Settings) error {
			mu.Lock()
			defer mu.Unlock()
			s.App.OpenAtLogin = current.App.OpenAtLogin
			s.Translation.DisplayMode = current.Translation.DisplayMode
			current = s
			saved = append(saved, s)
			return nil
		},
		SaveOpenAtLogin: func(enabled bool) error {
			mu.Lock()
			defer mu.Unlock()
			current.App.OpenAtLogin = enabled
			saved = append(saved, current)
			return nil
		},
		SaveMinimalTranslation: func(enabled bool) error {
			mu.Lock()
			defer mu.Unlock()
			current.Translation.SetMinimal(enabled)
			saved = append(saved, current)
			return nil
		},
		Credentials: func(string) (CredentialStatus, error) {
			return CredentialStatus{Stored: []string{keys.OpenAIKey}, Configured: []string{"openai"}}, nil
		},
	})
	defer v.Dispose()

	tt := ui.NewTester(v.Render, 780, 600)
	tt.Frame()

	if !tt.HasText("通用") {
		t.Fatalf("missing general tab content: %v", tt.Texts())
	}

	settingsClick(t, tt, "翻译偏好")
	settingsScrollClick(t, tt, "切换简约翻译模式", 780, 600)
	settingsScrollClick(t, tt, "切换气泡失焦自动隐藏", 780, 600)
	settingsClick(t, tt, "通用")
	settingsScrollClick(t, tt, "切换开机自启", 780, 600)
	settingsScrollClick(t, tt, "切换自动检查更新", 780, 600)

	waitForCondition(t, time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(saved) == 4
	}, "expected 4 saved snapshots for general switches")

	mu.Lock()
	last := saved[len(saved)-1]
	mu.Unlock()
	if !last.App.OpenAtLogin || last.Translation.Bubble.AutoHide || !last.App.AutoUpdate || !last.Translation.IsMinimal() {
		t.Fatalf("unexpected saved flags: OpenAtLogin=%v AutoHide=%v AutoUpdate=%v MinimalTranslation=%v",
			last.App.OpenAtLogin, last.Translation.Bubble.AutoHide, last.App.AutoUpdate, last.Translation.IsMinimal())
	}
}

func TestSettingsGlobalTranslationInstructions(t *testing.T) {
	// A failed save must keep the multiline draft available for retry.
	current := testSettingsConfig()
	var attempts int
	v := NewView(TabBehavior, current, Actions{
		GetSettings: func() config.Settings { return current },
		SaveGlobalInstructions: func(value string) error {
			attempts++
			if attempts == 1 {
				return errors.New("disk full")
			}
			current.Translation.Instructions = value
			return nil
		},
	})
	defer v.Dispose()
	const width, height = 660, 600
	tt := ui.NewTester(v.Render, float32(width), float32(height))
	click := func(label string) { settingsScrollClick(t, tt, label, width, height) }
	const field = "编辑全局翻译指令"
	const save = "保存全局翻译指令"
	const instructions = "保留品牌名\n使用简洁措辞"
	click("编辑指令")
	click(field)
	tt.Type("保留品牌名")
	tt.Key(0, ui.KeyEnter)
	tt.Type("使用简洁措辞")
	drainSettingsTasks(v)
	if attempts != 0 {
		t.Fatal("typing committed an unfinished instruction")
	}
	click(save)
	drainSettingsTasks(v)
	tt.Frame()
	if input, ok := tt.AccessByRole(ui.RoleTextField, field); !ok || input.Value != instructions ||
		current.Translation.Instructions != "" || attempts != 1 {
		t.Fatalf("the failed save affected the draft or persisted settings: %q", input.Value)
	}
	click(save)
	drainSettingsTasks(v)
	tt.Frame()
	if attempts != 2 || current.Translation.Instructions != instructions {
		t.Fatalf("retry saved %q after %d attempts", current.Translation.Instructions, attempts)
	}
	click("编辑指令")
	click(field)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	click(save)
	drainSettingsTasks(v)
	if attempts != 3 || current.Translation.Instructions != "" {
		t.Fatal("clearing the global instruction did not save the blank value")
	}
}

func TestSettingsBubblePosition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	cfg := testSettingsConfig()
	v := NewView(TabBehavior, cfg, Actions{
		SaveSettings: func(next config.Settings) error { return config.Save(path, next) },
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 660, 600)
	for _, tc := range []struct{ label, want string }{
		{"跟随鼠标", config.BubblePositionMouse},
		{"记住上次位置", config.BubblePositionLast},
		{"屏幕居中", config.BubblePositionCenter},
		{"自动", config.BubblePositionAuto},
	} {
		settingsScrollClick(t, tt, "选择气泡位置", 660, 600)
		settingsClick(t, tt, tc.label)
		waitSettingsIdle(t, v)
		saved, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if saved.Translation.Bubble.Position != tc.want || saved.Translation.Minimal != cfg.Translation.Minimal {
			t.Fatalf("after %s: bubble=%+v minimal=%+v", tc.label, saved.Translation.Bubble, saved.Translation.Minimal)
		}
	}
}

func TestSettingsMinimalOverlayAutoHide(t *testing.T) {
	// The overlay preference must save independently of the bubble and mode.
	path := filepath.Join(t.TempDir(), "settings.json")
	persisted := make(chan error, 2)
	cfg := testSettingsConfig()
	v := NewView(TabBehavior, cfg, Actions{
		SaveSettings: func(next config.Settings) error {
			err := config.Save(path, next)
			persisted <- err
			return err
		},
	})
	defer v.Dispose()

	tt := ui.NewTester(v.Render, 660, 600)
	tt.Frame()
	for _, enabled := range []bool{true, false} {
		settingsScrollClick(t, tt, "切换简约浮层自动隐藏", 660, 600)
		select {
		case err := <-persisted:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("overlay preference did not save")
		}
		saved, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if saved.Translation.Minimal.AutoHide != enabled || saved.Translation.Bubble.AutoHide != cfg.Translation.Bubble.AutoHide ||
			saved.Translation.IsMinimal() != cfg.Translation.IsMinimal() {
			t.Fatalf("saved overlay auto-hide=%t, bubble auto-hide=%t, minimal mode=%t, want overlay auto-hide=%t only",
				saved.Translation.Minimal.AutoHide, saved.Translation.Bubble.AutoHide, saved.Translation.IsMinimal(), enabled)
		}
	}
}

func TestSettingsOpenAtLoginReflectsSystemState(t *testing.T) {
	// The saved preference may be on while the OS disables or rejects the login item.
	current := testSettingsConfig()
	current.App.OpenAtLogin = true
	var systemEnabled bool
	var attempts []bool
	reject := true
	refreshed := make(chan struct{}, 1)
	v := NewView(TabGeneral, current, Actions{
		StateChanged:    func() { refreshed <- struct{}{} },
		GetSettings:     func() config.Settings { return current },
		ReadOpenAtLogin: func() bool { return systemEnabled },
		SaveOpenAtLogin: func(enabled bool) error {
			attempts = append(attempts, enabled)
			current.App.OpenAtLogin = enabled
			if reject {
				return errors.New("login item rejected")
			}
			systemEnabled = enabled
			return nil
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 780, 600)
	check := func(want bool) {
		t.Helper()
		select {
		case <-refreshed:
		case <-time.After(time.Second):
			t.Fatal("settings did not publish the login state")
		}
		tt.Frame()
		sw, found := tt.AccessByRole(ui.RoleSwitch, "切换开机自启")
		if !found || sw.Checked != want {
			t.Fatalf("login switch found=%v checked=%v, want %v", found, sw.Checked, want)
		}
	}
	v.RefreshOpenAtLogin()
	check(false)
	if len(attempts) != 0 || !current.App.OpenAtLogin {
		t.Fatal("reading system status changed the saved preference or requested a system write")
	}
	settingsScrollClick(t, tt, "切换开机自启", 780, 600)
	check(false)
	if !slices.Equal(attempts, []bool{true}) {
		t.Fatalf("one click should retry enabling the login item: %v", attempts)
	}
	reject = false
	settingsScrollClick(t, tt, "切换开机自启", 780, 600)
	check(true)
	systemEnabled = false
	v.RefreshOpenAtLogin()
	check(false)
	v.ApplyExternalSettings(current)
	check(false)
}

func TestSettingsViewServicesTab(t *testing.T) {
	var mu sync.Mutex
	current := testSettingsConfig()
	stored := []string{keys.OpenAIKey, keys.DeeplKey}
	configured := []string{"openai", "deepl"}
	credFails := true
	var openedPage string
	var testedSvc string
	usageCalls := 0

	v := NewView(TabServices, current, Actions{
		GetSettings: func() config.Settings {
			mu.Lock()
			defer mu.Unlock()
			return current
		},
		SaveSettings: func(s config.Settings) error {
			mu.Lock()
			defer mu.Unlock()
			current = s
			return nil
		},
		Credentials: func(string) (CredentialStatus, error) {
			mu.Lock()
			defer mu.Unlock()
			if credFails {
				return CredentialStatus{}, errors.New("keyring locked")
			}
			return CredentialStatus{
				Stored:     slices.Clone(stored),
				Configured: slices.Clone(configured),
			}, nil
		},
		SaveService: func(_ string, changes ServiceChanges) (ServiceSaveResult, error) {
			mu.Lock()
			defer mu.Unlock()
			for name, value := range changes.Credentials {
				if value == "" {
					stored = slices.DeleteFunc(stored, func(s string) bool { return s == name })
					if name == keys.OpenAIKey {
						configured = slices.DeleteFunc(configured, func(s string) bool { return s == "openai" })
					}
				} else {
					if !slices.Contains(stored, name) {
						stored = append(stored, name)
					}
					if name == keys.BaiduAppID || name == keys.BaiduKey {
						if slices.Contains(stored, keys.BaiduAppID) && slices.Contains(stored, keys.BaiduKey) && !slices.Contains(configured, "baidu") {
							configured = append(configured, "baidu")
						}
					}
				}
			}
			return ServiceSaveResult{}, nil
		},
		TestService: func(_ context.Context, name string) string {
			mu.Lock()
			testedSvc = name
			mu.Unlock()
			return ""
		},
		OpenKeyPage: func(svc string) error {
			mu.Lock()
			openedPage = svc
			mu.Unlock()
			return nil
		},
		DeeplUsage: func(context.Context) (DeeplUsage, error) {
			mu.Lock()
			usageCalls++
			mu.Unlock()
			return DeeplUsage{Used: 1200, Limit: 500000}, nil
		},
	})
	defer v.Dispose()

	tt := ui.NewTester(v.Render, 780, 600)
	waitForCondition(t, time.Second, func() bool {
		tt.Frame()
		return tt.HasText("重试")
	}, "expected initial credential error retry button")

	mu.Lock()
	credFails = false
	mu.Unlock()
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("Click 重试: %v", err)
	}
	waitForCondition(t, time.Second, func() bool {
		tt.Frame()
		// OpenAI is already enabled while credentials are unavailable.
		return tt.HasText("DeepL") && !tt.HasText("重试")
	}, "expected DeepL after credential retry")

	// Drag OpenAI up over Google to reorder in real time.
	openaiGrip, ok := tt.Find("拖动OpenAI")
	if !ok {
		t.Fatal("missing 拖动OpenAI handle")
	}
	googleGrip, ok := tt.Find("拖动Google")
	if !ok {
		t.Fatal("missing 拖动Google handle")
	}
	sx, sy := openaiGrip.X+openaiGrip.W/2, openaiGrip.Y+openaiGrip.H/2
	tx, ty := googleGrip.X+googleGrip.W/2, googleGrip.Y+googleGrip.H/2
	tt.Press(ui.Point{X: sx, Y: sy}, 0)
	tt.MoveTo(ui.Point{X: sx, Y: sy - 8})
	tt.MoveTo(ui.Point{X: tx, Y: ty})
	tt.Release(ui.Point{X: tx, Y: ty})
	waitForCondition(t, time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(current.Services.IDs()) >= 2 && current.Services.IDs()[0] == "openai"
	}, "expected OpenAI dragged to first position")

	// Clicking DeepL selects it in the right pane and loads quota.
	settingsClick(t, tt, "DeepL")
	waitForCondition(t, time.Second, func() bool {
		tt.Frame()
		return tt.HasText("本月已用 1200 / 500000 字符")
	}, "expected DeepL usage text")

	// Switching away and back must retain the completed quota query.
	settingsClick(t, tt, "Google")
	if tt.HasText("本月已用 1200 / 500000 字符") {
		t.Fatal("switching away from DeepL kept its detail pane visible")
	}
	settingsClick(t, tt, "DeepL")
	if !tt.HasText("本月已用 1200 / 500000 字符") {
		t.Fatal("re-selecting DeepL discarded cached usage")
	}
	mu.Lock()
	gotUsageCalls := usageCalls
	mu.Unlock()
	if gotUsageCalls != 1 {
		t.Fatalf("re-selecting DeepL queried usage %d times", gotUsageCalls)
	}

	if err := tt.Click("前往控制台获取凭证"); err != nil {
		t.Fatalf("Click console link: %v", err)
	}
	waitForCondition(t, time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return openedPage == "deepl"
	}, "expected DeepL console page to open")

	if err := tt.Click("测试连接"); err != nil {
		t.Fatalf("Click 测试连接: %v", err)
	}
	waitForCondition(t, time.Second, func() bool {
		tt.Frame()
		return tt.HasText("连接成功")
	}, "expected connection test success")
	mu.Lock()
	gotTested := testedSvc
	mu.Unlock()
	if gotTested != "deepl" {
		t.Fatalf("testedSvc = %q, want deepl", gotTested)
	}

	// Open 添加服务, pick Baidu, enter both credentials, save, and verify it moves to the left list.
	if err := tt.Click("添加服务"); err != nil {
		t.Fatalf("Click 添加服务: %v", err)
	}
	if err := tt.Click("配置百度翻译"); err != nil {
		t.Fatalf("Click 配置百度翻译: %v", err)
	}
	tt.Frame()
	if err := tt.Click("编辑APP ID"); err != nil {
		t.Fatalf("focus APP ID: %v", err)
	}
	tt.Type("app-123")
	if err := tt.Click("编辑密钥"); err != nil {
		t.Fatalf("focus 密钥: %v", err)
	}
	tt.Type("sec-456")
	tt.Frame()
	settingsScrollClick(t, tt, "保存配置", 780, 600)
	waitForCondition(t, time.Second, func() bool {
		tt.Frame()
		mu.Lock()
		defer mu.Unlock()
		return slices.Contains(configured, "baidu") && slices.Contains(stored, keys.BaiduAppID) && slices.Contains(stored, keys.BaiduKey)
	}, "expected credential saved status")
	// Saving is followed by a credential read and a UI notification.
	drainSettingsTasks(v)
	tt.Frame()
	if _, ok := tt.Find("启用百度翻译"); !ok {
		t.Fatal("expected configured Baidu to appear in the left service list")
	}
}

func TestSettingsConsolePageDoesNotBlockUIOrSettingsWrites(t *testing.T) {
	// A wall-clock failsafe used to unblock the shell during slow CI rendering,
	// falsely blaming UI dispatch. Only the test releases the blocked operation.
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	opened := make(chan string, 1)
	written := make(chan config.Settings, 1)
	invalidated := make(chan struct{}, 1)
	current := testSettingsConfig()
	v := NewView(TabServices, current, Actions{
		Credentials:  func(string) (CredentialStatus, error) { return CredentialStatus{}, nil },
		GetSettings:  func() config.Settings { return current },
		SaveSettings: func(s config.Settings) error { current = s; written <- s; return nil },
		StateChanged: func() {
			select {
			case invalidated <- struct{}{}:
			default:
			}
		},
		OpenKeyPage: func(service string) error {
			opened <- service
			<-release
			return errors.New("打开控制台失败")
		},
	})
	defer v.Dispose()
	for {
		v.mu.Lock()
		loaded := v.credentialsLoaded
		v.mu.Unlock()
		if loaded {
			break
		}
		<-invalidated
	}
	tt := ui.NewTester(v.Render, 780, 900)
	settingsClick(t, tt, "添加服务")
	settingsClick(t, tt, "添加 OpenAI 兼容")
	settingsClick(t, tt, "前往控制台获取凭证")
	if service := <-opened; service != "openai" {
		t.Fatalf("opened service = %q, want openai", service)
	}

	// Both closing the modal, switching tabs, and the persistent write must finish before shell release.
	settingsClick(t, tt, "关闭添加服务")
	settingsClick(t, tt, "文本与复制")
	settingsClick(t, tt, "切换自动拆分标识符")
	if settings := <-written; settings.Translation.Input.SplitIdentifiers {
		t.Fatal("settings write did not apply")
	}
	unblock()
	for {
		v.mu.Lock()
		toast := v.pendingToast
		v.mu.Unlock()
		if toast == "打开控制台失败" {
			break
		}
		<-invalidated
	}
	tt.Frame()
	if !tt.HasText("打开控制台失败") {
		t.Fatal("browser failure toast was not rendered")
	}
}

func TestSettingsConsolePageResultsRespectWindowLifetime(t *testing.T) {
	for _, outcome := range []string{"success", "error", "detach", "Dispose"} {
		t.Run(outcome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				invalidations := 0
				v := NewView(TabServices, testSettingsConfig(), Actions{
					OpenKeyPage: func(string) error {
						<-release
						if outcome == "success" {
							return nil
						}
						return errors.New("打开控制台失败")
					},
					StateChanged: func() { invalidations++ },
				})
				defer v.Dispose()
				v.openKeyPageAsync(v.actions.OpenKeyPage, "openai")
				synctest.Wait()
				switch outcome {
				case "detach":
					v.DetachWindow()
					v.SetActiveTab(TabServices)
				case "Dispose":
					v.Dispose()
				}
				before := invalidations
				close(release)
				synctest.Wait()
				v.mu.Lock()
				toast := v.pendingToast
				v.mu.Unlock()
				if outcome == "error" {
					if toast != "打开控制台失败" || invalidations != before+1 {
						t.Fatalf("error not published: toast=%q invalidations=%d", toast, invalidations-before)
					}
				} else if toast != "" || invalidations != before {
					t.Fatalf("unexpected UI update: toast=%q invalidations=%d", toast, invalidations-before)
				}
			})
		})
	}
}

func TestSettingsViewHotkeysTab(t *testing.T) {
	var mu sync.Mutex
	current := testSettingsConfig()
	current.Hotkeys.Selection = capturedHotkey(ui.Ctrl|ui.Alt, "B", runtime.GOOS)

	v := NewView(TabHotkeys, current, Actions{
		GetSettings: func() config.Settings {
			mu.Lock()
			defer mu.Unlock()
			return current
		},
		SaveSettings: func(s config.Settings) error {
			mu.Lock()
			defer mu.Unlock()
			current = s
			return nil
		},
	})
	defer v.Dispose()

	tt := ui.NewTester(v.Render, 780, 600)
	tt.Frame()

	if err := tt.Click("翻译面板快捷键"); err != nil {
		t.Fatalf("Click 翻译面板快捷键: %v", err)
	}
	tt.Frame()
	if !tt.HasText("按下组合键…") {
		t.Fatal("expected listening label 按下组合键…")
	}

	// Escape cancels listening.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("按下组合键…") {
		t.Fatal("Escape did not cancel listening")
	}

	// Immediate Escape right after clicking (no extra tt.Frame() in between) cancels listening.
	if err := tt.Click("划词翻译快捷键"); err != nil {
		t.Fatalf("Click 划词翻译快捷键: %v", err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("按下组合键…") {
		t.Fatal("immediate Escape did not cancel listening")
	}

	// Switching tabs cancels listening.
	if err := tt.Click("划词翻译快捷键"); err != nil {
		t.Fatalf("Click 划词翻译快捷键: %v", err)
	}
	if err := tt.Click("通用"); err != nil {
		t.Fatalf("Click 通用 tab: %v", err)
	}
	if err := tt.Click("快捷键"); err != nil {
		t.Fatalf("Click 快捷键 tab: %v", err)
	}
	if tt.HasText("按下组合键…") {
		t.Fatal("tab switch did not cancel listening")
	}

	// Busy key reports conflict.
	if err := tt.Click("翻译面板快捷键"); err != nil {
		t.Fatalf("Click 翻译面板快捷键: %v", err)
	}
	tt.Frame()
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyB)
	tt.Frame()
	if !tt.HasText("该组合键已用于划词翻译，请换一个组合键") {
		t.Fatalf("expected hotkey conflict text, texts=%v", tt.Texts())
	}

	// Valid key updates and saves.
	if err := tt.Click("翻译面板快捷键"); err != nil {
		t.Fatalf("Click 翻译面板快捷键: %v", err)
	}
	tt.Frame()
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyK)
	waitForCondition(t, time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return current.Hotkeys.Panel == "Ctrl+Shift+K"
	}, "expected panel hotkey saved as Ctrl+Shift+K")
}

func TestSettingsViewTextTabAndThemeFollow(t *testing.T) {
	current := testSettingsConfig()
	current.Translation.CopyFormats = []string{"lowerCamel", "snake"}

	v := NewView(TabText, current, Actions{
		GetSettings: func() config.Settings { return current },
		SaveSettings: func(s config.Settings) error {
			current = config.Normalize(s)
			return nil
		},
	})
	defer v.Dispose()

	tt := ui.NewTester(v.Render, 780, 600)
	tt.Frame()

	// The last enabled switch used to be locked on.
	for _, step := range []struct {
		label string
		want  []string
	}{
		{"切换下划线", []string{"lowerCamel"}},
		{"切换小驼峰", []string{}},
		{"切换下划线", []string{"snake"}},
	} {
		settingsClick(t, tt, step.label)
		waitSettingsIdle(t, v)
		if !slices.Equal(current.Translation.CopyFormats, step.want) {
			t.Fatalf("after %s: copy formats = %v, want %v", step.label, current.Translation.CopyFormats, step.want)
		}
	}

	// Verify light/dark theme switching updates root panel color dynamically.
	lightPx := tt.Image().RGBAAt(220, 5)
	if lightPx.R != lightSettingsTheme.Background.R || lightPx.G != lightSettingsTheme.Background.G || lightPx.B != lightSettingsTheme.Background.B {
		t.Fatalf("light panel pixel = %+v, want %+v", lightPx, lightSettingsTheme.Background)
	}
	tt.SetDark(true)
	tt.Frame()
	darkPx := tt.Image().RGBAAt(220, 5)
	if darkPx.R != darkSettingsTheme.Background.R || darkPx.G != darkSettingsTheme.Background.G || darkPx.B != darkSettingsTheme.Background.B {
		t.Fatalf("dark panel pixel = %+v, want %+v", darkPx, darkSettingsTheme.Background)
	}

	// External update reconciles when no write is pending.
	ext := current
	ext.Translation.Input.StripMarkdown = true
	v.ApplyExternalSettings(ext)
	tt.Frame()
	v.mu.Lock()
	gotStrip := v.settings.Translation.Input.StripMarkdown
	v.mu.Unlock()
	if !gotStrip {
		t.Fatal("expected external settings update to reconcile")
	}
}

func TestSettingsServiceDraftSavesOnlyOnExplicitAction(t *testing.T) {
	// Blurring and folding a card used to save text independently from credentials.
	current := testSettingsConfig()
	var writes []ServiceChanges
	v := NewView(TabServices, current, Actions{
		GetSettings: func() config.Settings { return current },
		SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
			writes = append(writes, changes)
			applyServiceTestOptions(&current, name, changes)
			return ServiceSaveResult{}, nil
		},
		Credentials: func(string) (CredentialStatus, error) {
			return CredentialStatus{Stored: []string{keys.OpenAIKey}, Configured: []string{"openai"}}, nil
		},
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 780, 660)
	settingsClick(t, tt, "OpenAI")
	settingsClick(t, tt, "编辑连接")
	settingsClick(t, tt, "编辑Base URL")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://proxy.example/v1")
	settingsClick(t, tt, "编辑API Key")
	tt.Type("replacement")
	tt.Key(0, ui.KeyEnter)
	// Switch away to Google in the left list; OpenAI's left row should show the unsaved hint without committing.
	settingsClick(t, tt, "Google")
	tt.Frame()
	waitSettingsIdle(t, v)
	if len(writes) != 0 || !tt.HasText("有未保存的更改") {
		t.Fatal("switching away committed or lost the draft")
	}
	settingsClick(t, tt, "OpenAI")
	settingsScrollClick(t, tt, "保存配置", 780, 660)
	waitSettingsIdle(t, v)
	tt.Frame()
	if len(writes) != 1 || writes[0].BaseURL == nil || *writes[0].BaseURL != "https://proxy.example/v1" ||
		writes[0].Credentials[keys.OpenAIKey] != "replacement" || !tt.HasText("配置已保存") {
		t.Fatal("the service's options and credentials were not saved together")
	}
}

func TestProviderSelectValues(t *testing.T) {
	// Different controls can share labels but must save their own provider values.
	fields := service.SelectFields{
		{Name: "thinking", Label: "思考", Choices: []service.Choice{{Value: "off", Label: "关闭"}, {Value: "on", Label: "开启"}}},
		{Name: "detail", Label: "详细输出", Choices: []service.Choice{{Value: "0", Label: "关闭"}, {Value: "1", Label: "开启"}}},
	}
	values := map[string]string{"thinking": "off", "detail": "0"}
	tt := ui.NewTester(func() {
		p := settingsColors
		ui.Column().Style(style.Width(style.Fill)).Children(func() {
			for _, field := range fields {
				renderOptionSelect(p, "测试", field, values[field.Name], false, func(value string) {
					values[field.Name] = value
				})
			}
		})
	}, 400, 400)
	tt.Frame()
	settingsClick(t, tt, "选择 测试 思考")
	settingsClick(t, tt, "开启")
	if values["thinking"] != "on" || values["detail"] != "0" {
		t.Fatalf("unexpected provider selections: %v", values)
	}
}

func TestSettingsBilibiliModel(t *testing.T) {
	// Bilibili used to send a fixed model regardless of service settings.
	current := testSettingsConfig()
	current.Services = current.Services.Reorder("index-translate")
	current.Services.Find("index-translate").Model = "removed-model"
	v := NewView(TabServices, current, Actions{
		GetSettings: func() config.Settings { return current },
		SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
			current = current.Clone()
			err := config.TranslationDefinition(name).ApplyOptionEdits(&current.Services.Find(name).ServiceOptions, changes.Model, changes.Selections)
			return ServiceSaveResult{}, err
		},
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 780, 660)
	tt.Frame()
	settingsClick(t, tt, "Bilibili")
	// A stale model must display the same fallback that requests will use.
	if _, ok := tt.Find("Index-Translate-9B"); !ok {
		t.Fatal("the editor did not show the effective model")
	}
	choose := func(model string) {
		t.Helper()
		settingsClick(t, tt, "选择 Bilibili 模型")
		settingsClick(t, tt, model)
	}
	choose("Index-Translate-2B")
	choose("Index-Translate-9B")
	if save, ok := tt.AccessByRole(ui.RoleButton, "保存配置"); !ok || !save.Disabled {
		t.Fatal("returning to the effective model left a pending edit")
	}
	choose("Index-Translate-2B")
	settingsClick(t, tt, "保存配置")
	drainSettingsTasks(v)
	if got := current.Services.ModelName("index-translate"); got != "Index-Translate-2B" {
		t.Fatalf("saved Bilibili model = %q", got)
	}
}

func TestSettingsServiceTranslationInstructions(t *testing.T) {
	// The shared editor must load and save only the expanded service's instructions.
	current := testSettingsConfig()
	current.Services = current.Services.WithEnabled("openai", "index-translate")
	current.Services = current.Services.Reorder("openai", "index-translate")
	var writes int
	v := NewView(TabServices, current, Actions{
		GetSettings: func() config.Settings { return current },
		SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
			writes++
			if changes.Prompt == nil {
				t.Error("service save did not include the instruction edit")
				return ServiceSaveResult{}, nil
			}
			current = current.Clone()
			current.Services.Find(name).Prompt = *changes.Prompt
			current = config.Normalize(current)
			return ServiceSaveResult{}, nil
		},
		Credentials: func(string) (CredentialStatus, error) {
			return CredentialStatus{Stored: []string{keys.OpenAIKey}, Configured: []string{"openai"}}, nil
		},
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	const width, height = 780, 660
	tt := ui.NewTester(v.Render, float32(width), float32(height))
	click := func(label string) { settingsScrollClick(t, tt, label, width, height) }
	click("OpenAI")
	const field = "编辑自定义翻译指令"
	click(field)
	tt.Type("放弃这条指令")
	click("放弃更改")
	if element, ok := tt.AccessByRole(ui.RoleTextField, field); !ok || element.Value != "" {
		t.Fatalf("discard did not restore the saved value: %q", element.Value)
	}
	click(field)
	tt.Type("将 workspace 译为工作区")
	tt.Key(0, ui.KeyEnter)
	tt.Type("保留标识符")
	drainSettingsTasks(v)
	if writes != 0 {
		t.Fatal("editing the instruction saved it before confirmation")
	}
	click("保存配置")
	drainSettingsTasks(v)
	tt.Frame()
	const openAIInstructions = "将 workspace 译为工作区\n保留标识符"
	if writes != 1 || current.Services.Find("openai").Prompt.Translate != openAIInstructions {
		t.Fatalf("saved instructions = %v after %d saves", current.Services, writes)
	}
	indexName := shared.ServiceName("index-translate")
	click(indexName)
	click(field)
	const indexInstructions = "保留 workspace 原文"
	tt.Type(indexInstructions)
	click("保存配置")
	drainSettingsTasks(v)
	tt.Frame()
	if writes != 2 || current.Services.Find("index-translate").Prompt.Translate != indexInstructions ||
		current.Services.Find("openai").Prompt.Translate != openAIInstructions {
		t.Fatalf("editing the second service changed another service's instructions: %v", current.Services)
	}
	click("OpenAI")
	click(field)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	click("保存配置")
	drainSettingsTasks(v)
	if writes != 3 || current.Services.PromptFor("index-translate").Translate != indexInstructions || current.Services.PromptFor("openai").Translate != "" {
		t.Fatalf("clearing OpenAI changed the wrong instructions: %v", current.Services)
	}
}

func TestSettingsServiceDraftNavigationAndClose(t *testing.T) {
	// A tab change used to silently drop edits, including staged credential removal.
	for _, closeWindow := range []bool{false, true} {
		t.Run(fmt.Sprintf("closeWindow=%t", closeWindow), func(t *testing.T) {
			cfg := testSettingsConfig()
			v := NewView(TabServices, cfg, Actions{
				SaveService: func(string, ServiceChanges) (ServiceSaveResult, error) {
					t.Error("leaving the editor must not save a draft")
					return ServiceSaveResult{}, nil
				},
				Credentials: func(string) (CredentialStatus, error) {
					return CredentialStatus{Stored: []string{keys.OpenAIKey}, Configured: []string{"openai"}}, nil
				},
			})
			defer v.Dispose()
			waitSettingsIdle(t, v)
			tt := ui.NewTester(v.Render, 780, 660)
			settingsClick(t, tt, "OpenAI")
			settingsClick(t, tt, "编辑连接")
			settingsClick(t, tt, "编辑Base URL")
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("https://draft.example/v1")
			settingsClick(t, tt, "清除API Key")
			if _, ok := tt.Find("撤销清除API Key"); !ok {
				t.Fatal("credential removal was not staged")
			}

			if closeWindow {
				v.DetachWindow()
				v.SetActiveTab(TabServices)
				// Reopening reloads credentials before the OpenAI row appears.
				drainSettingsTasks(v)
				tt = ui.NewTester(v.Render, 780, 660)
				settingsClick(t, tt, "OpenAI")
			} else {
				settingsClick(t, tt, "通用")
				if _, ok := tt.Find("切换开机自启"); !ok {
					t.Fatal("credential draft blocked navigation")
				}
				settingsClick(t, tt, "翻译服务")
				endpoint, found := tt.AccessByRole(ui.RoleTextField, "编辑Base URL")
				if !found || endpoint.Value != "https://draft.example/v1" {
					t.Fatal("lost the selected service or its pending endpoint")
				}
				if _, ok := tt.Find("撤销清除API Key"); !ok {
					t.Fatal("lost staged credential removal")
				}
				settingsClick(t, tt, "放弃更改")
			}
			tt.Frame()
			waitSettingsIdle(t, v)
			if _, collapsed := tt.Find("编辑连接"); collapsed {
				settingsClick(t, tt, "编辑连接")
			}
			endpoint, found := tt.AccessByRole(ui.RoleTextField, "编辑Base URL")
			if !found || endpoint.Value != cfg.Services.Find("openai").BaseURL {
				t.Fatalf("editor did not restore the saved endpoint: %+v", endpoint)
			}
			save, found := tt.AccessByRole(ui.RoleButton, "保存配置")
			if !found || !save.Disabled {
				t.Fatal("save is still available after leaving the editor")
			}
			if _, ok := tt.Find("清除API Key"); !ok {
				t.Fatal("editor retained a pending credential removal")
			}
		})
	}
}

func applyServiceTestOptions(current *config.Settings, name string, changes ServiceChanges) {
	if changes.BaseURL != nil {
		current.Services.Find("openai").BaseURL = *changes.BaseURL
	}
	if changes.Model != nil {
		*current.Services.Model(name) = *changes.Model
	}
	if changes.Manual != nil {
		current.Services.Find(name).Manual = *changes.Manual
	}
	if changes.Prompt != nil {
		current.Services.Find(name).Prompt = *changes.Prompt
	}
	*current = config.Normalize(*current)
}

func TestSettingsViewSaveFIFOAndDisposeDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		started := make(chan struct{})
		var saved []string
		v := NewView(TabServices, testSettingsConfig(), Actions{
			SaveSettings: func(s config.Settings) error {
				if len(saved) == 0 {
					close(started)
					<-release
				}
				saved = append(saved, s.Services.Find("openai").BaseURL)
				return nil
			},
		})
		defer v.Dispose()
		var want []string
		for i := 0; i < 25; i++ {
			next := testSettingsConfig()
			next.Services.Find("openai").BaseURL = fmt.Sprintf("https://seq.example/%d", i)
			want = append(want, next.Services.Find("openai").BaseURL)
			v.mu.Lock()
			v.enqueueSaveLocked(next)
			v.mu.Unlock()
		}
		<-started
		// Closing drains the explicit writes already in flight.
		v.Dispose()
		synctest.Wait()
		if len(saved) != 0 {
			t.Fatal("save escaped the barrier")
		}
		close(release)
		synctest.Wait()
		if !slices.Equal(saved, want) {
			t.Fatalf("saved snapshots = %v, want FIFO %v", saved, want)
		}
		v.mu.Lock()
		pending := v.pendingWrites
		v.mu.Unlock()
		if pending != 0 {
			t.Fatalf("pending writes after drain = %d", pending)
		}
	})
}

func settingsClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}

func assertSettingsTooltip(t *testing.T, tt *ui.Tester, label, want string) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing hover target %q", label)
	}
	tt.MoveTo(ui.Point{X: r.X + 8, Y: r.Y + r.H/2})
	tt.Advance(time.Second)
	tt.Frame()
	var got string
	for _, item := range tt.AccessAll() {
		if item.Role == ui.RoleTooltip {
			got = item.Name
			break
		}
	}
	if got != want {
		t.Errorf("hovering %q showed %q, want %q", label, got, want)
	}
}

func settingsScrollClick(t *testing.T, tt *ui.Tester, label string, width, height int) {
	t.Helper()
	// Font metrics differ across platforms; scroll the real viewport instead of
	// assuming every expanded drawer fits inside the test window.
	for range 8 {
		bounds, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing control %q", label)
		}
		if bounds.Y >= 8 && bounds.Y+bounds.H <= float32(height)-8 {
			settingsClick(t, tt, label)
			return
		}
		dy := bounds.Y + bounds.H/2 - float32(height)/2
		tt.Scroll(ui.Point{X: float32(width) - 24, Y: float32(height) / 2}, 0, dy)
	}
	t.Fatalf("control %q is still outside the viewport after scrolling", label)
}

func TestSettingsViewModelsIndependentAndNormalized(t *testing.T) {
	for _, svc := range []string{"openai", "siliconflow", "zhipu"} {
		t.Run(svc, func(t *testing.T) {
			current := config.Default()
			var writes int
			v := NewView(TabServices, current, Actions{
				GetSettings: func() config.Settings { return current },
				SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
					writes++
					applyServiceTestOptions(&current, name, changes)
					if len(changes.Credentials) != 0 {
						t.Error("model-only edit modified credentials")
					}
					return ServiceSaveResult{}, nil
				},
				Credentials: func(string) (CredentialStatus, error) { return CredentialStatus{Configured: []string{svc}}, nil },
			})
			defer v.Dispose()
			waitSettingsIdle(t, v)
			tt := ui.NewTester(v.Render, 780, 500)
			click := func(label string) { settingsScrollClick(t, tt, label, 780, 500) }
			click(shared.ServiceName(svc))
			click("编辑连接")
			click("编辑模型")
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type(" custom-model ")
			click("保存配置")
			waitSettingsIdle(t, v)
			tt.Frame()
			want := config.Default()
			*want.Services.Model(svc) = "custom-model"
			if current.Services.Find("openai").ServiceOptions != want.Services.Find("openai").ServiceOptions || current.Services.Find("siliconflow").ServiceOptions != want.Services.Find("siliconflow").ServiceOptions || current.Services.Find("zhipu").ServiceOptions != want.Services.Find("zhipu").ServiceOptions {
				t.Fatalf("model edit leaked to other services: %+v", current.Services)
			}
			click("编辑模型")
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Key(0, ui.KeyBackspace)
			click("保存配置")
			waitSettingsIdle(t, v)
			defaults := config.Default()
			if current.Services.Find("openai").ServiceOptions != defaults.Services.Find("openai").ServiceOptions || current.Services.Find("siliconflow").ServiceOptions != defaults.Services.Find("siliconflow").ServiceOptions || current.Services.Find("zhipu").ServiceOptions != defaults.Services.Find("zhipu").ServiceOptions || writes != 2 {
				t.Fatalf("blank model did not restore defaults: %+v", current.Services)
			}
		})
	}
}

func TestSettingsViewCredentialClearAndReorderPreserveDraft(t *testing.T) {
	current := testSettingsConfig()
	current.Services = current.Services.Reorder("google", "deepl", "openai", "baidu", "index-translate")
	stored := []string{keys.OpenAIKey}
	var cleared string
	v := NewView(TabServices, current, Actions{
		GetSettings:  func() config.Settings { return current },
		SaveSettings: func(s config.Settings) error { current = s; return nil },
		Credentials: func(string) (CredentialStatus, error) {
			status := CredentialStatus{Stored: slices.Clone(stored)}
			if len(stored) > 0 {
				status.Configured = []string{"openai"}
			}
			return status, nil
		},
		SaveService: func(_ string, changes ServiceChanges) (ServiceSaveResult, error) {
			value, ok := changes.Credentials[keys.OpenAIKey]
			if !ok || value != "" {
				t.Error("expected credential deletion")
			}
			cleared = keys.OpenAIKey
			stored = nil
			current.Services = current.Services.WithEnabled("google")
			return ServiceSaveResult{}, nil
		},
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 780, 900)
	settingsClick(t, tt, "OpenAI")
	settingsClick(t, tt, "编辑连接")
	settingsClick(t, tt, "编辑API Key")
	tt.Type("unfinished-secret")
	v.mu.Lock()
	v.drag.preview = []string{"openai", "google"}
	v.finishDragLocked()
	v.mu.Unlock()
	waitSettingsIdle(t, v)
	tt.Frame()
	v.mu.Lock()
	draft := v.serviceDrafts["openai"].credentials[keys.OpenAIKey].value
	selected := v.selectedService
	v.mu.Unlock()
	if !tt.Focused("编辑API Key") {
		t.Fatal("reordering lost editor focus")
	}
	wantOrder := testSettingsConfig().Services.Reorder("openai", "deepl", "google", "baidu", "index-translate").IDs()
	if !slices.Equal(current.Services.IDs(), wantOrder) || draft != "unfinished-secret" || selected != "openai" || tt.HasText("unfinished-secret") {
		t.Fatalf("reorder: order=%v draft=%q selected=%q hasText=%v", current.Services.IDs(), draft, selected, tt.HasText("unfinished-secret"))
	}
	settingsClick(t, tt, "启用OpenAI")
	waitSettingsIdle(t, v)
	tt.Frame()
	settingsClick(t, tt, "OpenAI")
	v.mu.Lock()
	draft = v.serviceDrafts["openai"].credentials[keys.OpenAIKey].value
	v.mu.Unlock()
	if draft != "unfinished-secret" {
		t.Fatal("group change lost credential draft")
	}
	settingsClick(t, tt, "清除API Key")
	settingsClick(t, tt, "撤销清除API Key")
	if cleared != "" {
		t.Fatal("staging and undoing removal modified the stored credential")
	}
	settingsClick(t, tt, "清除API Key")
	settingsClick(t, tt, "放弃更改")
	if cleared != "" {
		t.Fatal("discarding removal modified the stored credential")
	}
	settingsClick(t, tt, "清除API Key")
	settingsClick(t, tt, "保存配置")
	waitSettingsIdle(t, v)
	tt.Frame()
	v.mu.Lock()
	draft = v.serviceDrafts["openai"].credentials[keys.OpenAIKey].value
	configured := slices.Contains(v.credentials.Configured, "openai")
	v.mu.Unlock()
	if cleared != keys.OpenAIKey || configured || draft != "" || current.Services.IsEnabled("openai") {
		t.Fatal("credential clear did not refresh presence, draft and enablement")
	}
}

func TestSettingsUndoCredentialRemovalRestoresReplacement(t *testing.T) {
	// Staging removal used to overwrite the replacement before undo could restore it.
	var saved string
	v := NewView(TabServices, testSettingsConfig(), Actions{
		Credentials: func(string) (CredentialStatus, error) {
			return CredentialStatus{Stored: []string{keys.OpenAIKey}, Configured: []string{"openai"}}, nil
		},
		SaveService: func(_ string, changes ServiceChanges) (ServiceSaveResult, error) {
			saved = changes.Credentials[keys.OpenAIKey]
			return ServiceSaveResult{}, nil
		},
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 780, 660)
	settingsClick(t, tt, "OpenAI")
	settingsClick(t, tt, "编辑连接")
	settingsClick(t, tt, "编辑API Key")
	tt.Type("replacement")
	settingsClick(t, tt, "清除API Key")
	settingsClick(t, tt, "撤销清除API Key")
	settingsClick(t, tt, "保存配置")
	waitSettingsIdle(t, v)
	if saved != "replacement" {
		t.Fatal("undo did not restore the replacement credential for saving")
	}
}

func TestSettingsServiceReadbackPreservesNewerPublishedSettings(t *testing.T) {
	// A service save could overwrite preferences published during its readback.
	synctest.Test(t, func(t *testing.T) {
		committed := testSettingsConfig()
		committed.Services.Find("openai").Model = "custom-model"
		newer := committed
		newer.App.OpenAtLogin = !committed.App.OpenAtLogin
		read := make(chan struct{})
		release := make(chan struct{})
		v := NewView(TabServices, testSettingsConfig(), Actions{
			GetSettings: func() config.Settings {
				close(read)
				<-release
				return committed
			},
			SaveService: func(string, ServiceChanges) (ServiceSaveResult, error) {
				return ServiceSaveResult{}, nil
			},
		})
		defer v.Dispose()
		v.editServiceModel("openai", "custom-model")
		v.saveService("openai")
		<-read
		// Attempt the external publication before the readback completes.
		// If readback owns the view lock, publication must run after it.
		if v.mu.TryLock() {
			v.mu.Unlock()
			v.ApplyExternalSettings(newer)
			close(release)
		} else {
			close(release)
			v.ApplyExternalSettings(newer)
		}
		synctest.Wait()
		if v.settings.App.OpenAtLogin != newer.App.OpenAtLogin || v.settings.Services.Find("openai").Model != "custom-model" {
			t.Fatal("service save did not retain the newer settings")
		}
	})
}

func TestSettingsCredentialRemovalSurvivesReadbackFailure(t *testing.T) {
	// A failed readback used to hide the successful disablement and show the deleted key.
	current := testSettingsConfig()
	var reads []string
	var v *View
	v = NewView(TabServices, current, Actions{
		GetSettings: func() config.Settings { return current },
		Credentials: func(name string) (CredentialStatus, error) {
			reads = append(reads, name)
			switch len(reads) {
			case 1:
				return CredentialStatus{
					Stored: []string{keys.OpenAIKey, keys.DeeplKey}, Configured: []string{"openai", "deepl"},
				}, nil
			case 2:
				return CredentialStatus{}, errors.New("keyring locked")
			default:
				return CredentialStatus{}, nil
			}
		},
		SaveService: func(string, ServiceChanges) (ServiceSaveResult, error) {
			current.Services = current.Services.WithEnabled("google")
			v.ApplyExternalSettings(current)
			return ServiceSaveResult{Disabled: true}, nil
		},
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	v.toggleCredentialRemoval("openai", keys.OpenAIKey)
	v.saveService("openai")
	waitSettingsIdle(t, v)
	v.mu.Lock()
	toast := v.pendingToast
	enabled := v.settings.Services.IsEnabled("openai")
	v.mu.Unlock()
	if toast != "OpenAI 已停用" || enabled {
		t.Fatal("the status refresh hid the disablement acknowledgement")
	}

	tt := ui.NewTester(v.Render, 780, 900)
	settingsClick(t, tt, "OpenAI")
	if _, found := tt.Find("清除API Key"); found {
		t.Fatal("the deleted API key still appears saved")
	}
	settingsClick(t, tt, "重试读取OpenAI状态")
	waitForCondition(t, time.Second, func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		return len(reads) == 3 && !v.credentialReads["openai"]
	}, "service credential retry did not finish")
	tt.Frame()
	if _, found := tt.Find("重试读取OpenAI状态"); found {
		t.Fatal("successful retry did not clear the readback error")
	}
	if !slices.Equal(reads, []string{"", "openai", "openai"}) ||
		!slices.Equal(v.credentials.Stored, []string{keys.DeeplKey}) ||
		!slices.Equal(v.credentials.Configured, []string{"deepl"}) {
		t.Fatalf("scoped read affected other services: reads=%v status=%+v", reads, v.credentials)
	}
}

func TestSettingsViewProbeWaitsForSavedModelAndIgnoresDisposedResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		current := testSettingsConfig()
		saveRelease := make(chan struct{})
		probeRelease := make(chan struct{})
		var tested []string
		v := NewView(TabServices, current, Actions{
			GetSettings: func() config.Settings { return current },
			SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
				<-saveRelease
				applyServiceTestOptions(&current, name, changes)
				return ServiceSaveResult{}, nil
			},
			TestService: func(_ context.Context, svc string) string {
				tested = append(tested, current.Services.Find("openai").Model)
				<-probeRelease
				return ""
			},
		})
		defer v.Dispose()
		v.editServiceModel("openai", "saved-model")
		v.saveService("openai")
		v.testConnection("openai")
		synctest.Wait()
		if len(tested) != 0 {
			t.Fatal("probe started before the model was saved")
		}
		close(saveRelease)
		synctest.Wait()
		v.testConnection("openai")
		synctest.Wait()
		if !slices.Equal(tested, []string{"saved-model"}) {
			t.Fatalf("probe used models %v", tested)
		}
		v.Dispose()
		close(probeRelease)
		synctest.Wait()
		v.mu.Lock()
		result := v.testStatuses["openai"].result
		v.mu.Unlock()
		if result != "正在测试…" {
			t.Fatalf("disposed view accepted probe result %q", result)
		}
	})
}

// Waiting under the view mutex also observes completed backend writes before
// assertions inspect the fake backend. Tester itself stays on the test goroutine.
func waitSettingsIdle(t *testing.T, v *View) {
	t.Helper()
	waitForCondition(t, time.Second, func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.pendingWrites != 0 || len(v.credentialReads) != 0 {
			return false
		}
		for _, busy := range v.serviceSaving {
			if busy {
				return false
			}
		}
		return true
	}, "settings work did not settle")
}

func TestSettingsQueuedPreferencePreservesServiceSave(t *testing.T) {
	// A preference queued during a service save used to carry a whole stale
	// service snapshot, which could restore the old endpoint and enablement.
	synctest.Test(t, func(t *testing.T) {
		current := testSettingsConfig()
		release := make(chan struct{})
		releaseSwitch := make(chan struct{})
		v := NewView(TabServices, current, Actions{
			GetSettings: func() config.Settings { return current },
			SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
				if name == "google" {
					<-releaseSwitch
				} else {
					<-release
					current.Services = current.Services.WithEnabled("google")
				}
				applyServiceTestOptions(&current, name, changes)
				return ServiceSaveResult{}, nil
			},
			SaveSettings: func(next config.Settings) error { current = next; return nil },
		})
		defer v.Dispose()
		v.editServiceBaseURL("openai", "https://proxy.example/v1")
		v.toggleCredentialRemoval("openai", keys.OpenAIKey)
		v.saveService("openai")
		synctest.Wait()

		v.editServiceExecution("google", true)
		v.mu.Lock()
		next := v.settings.Clone()
		next.Translation.TargetLanguage = "ja"
		v.enqueueSaveLocked(next)
		v.mu.Unlock()
		close(release)
		synctest.Wait()
		// The earlier save's readback must not flip the pending switch back on.
		if !v.settings.Services.IsManual("google") {
			t.Error("service readback lost the queued execution choice")
		}
		close(releaseSwitch)
		synctest.Wait()
		if !current.Services.IsManual("google") || current.Translation.TargetLanguage != "ja" || current.Services.Find("openai").BaseURL != "https://proxy.example/v1" ||
			current.Services.IsEnabled("openai") {
			t.Fatal("the unrelated preference overwrote part of the service save")
		}
	})
}

func TestSettingsViewFailedSaveDoesNotDropNextSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		current := testSettingsConfig()
		var attempts []string
		v := NewView(TabGeneral, current, Actions{
			GetSettings: func() config.Settings { return current },
			SaveSettings: func(s config.Settings) error {
				attempts = append(attempts, s.Translation.TargetLanguage)
				if len(attempts) == 1 {
					// A failed save used to include the underlying file path in the toast.
					return &fs.PathError{Op: "write", Path: "/Users/private/settings.json", Err: syscall.ENOSPC}
				}
				current = s
				return nil
			},
		})
		defer v.Dispose()
		v.mu.Lock()
		next := v.settings.Clone()
		next.Translation.TargetLanguage = "ja"
		v.enqueueSaveLocked(next)
		next.Translation.TargetLanguage = "fr"
		next.App.OpenAtLogin = true
		v.enqueueSaveLocked(next)
		v.mu.Unlock()
		synctest.Wait()
		if !slices.Equal(attempts, []string{"ja", "fr"}) || current.Translation.TargetLanguage != "fr" || !current.App.OpenAtLogin {
			t.Fatalf("queued save after failure was lost: attempts=%v settings=%+v", attempts, current)
		}
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.pendingWrites != 0 || v.settings.Translation.TargetLanguage != "fr" || v.pendingToast != "保存失败：磁盘空间不足，请清理空间后重试" {
			t.Fatal("save failure did not reconcile the final state and report the error")
		}
	})
}

func TestSettingsViewDisposedCredentialsCannotUpdateView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		invalidations := 0
		v := NewView(TabServices, testSettingsConfig(), Actions{
			Credentials: func(string) (CredentialStatus, error) {
				<-release
				return CredentialStatus{Stored: []string{keys.OpenAIKey}}, nil
			},
			StateChanged: func() { invalidations++ },
		})
		synctest.Wait()
		v.Dispose()
		close(release)
		synctest.Wait()
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.credentialsLoaded || len(v.credentials.Stored) != 0 || invalidations != 0 {
			t.Fatal("late credential result updated a disposed view")
		}
	})
}

func TestSettingsCredentialReadBelongsToCurrentWindow(t *testing.T) {
	// An in-flight read from the closed window could block or overwrite the next read.
	synctest.Test(t, func(t *testing.T) {
		previous, current := make(chan struct{}), make(chan struct{})
		reads := 0
		v := NewView(TabServices, testSettingsConfig(), Actions{
			Credentials: func(string) (CredentialStatus, error) {
				reads++
				if reads == 1 {
					<-previous
					return CredentialStatus{}, errors.New("previous keyring read failed")
				}
				<-current
				return CredentialStatus{Configured: []string{"baidu"}}, nil
			},
		})
		defer v.Dispose()
		synctest.Wait()
		v.refreshCredentialsAsync("deepl")
		v.DetachWindow()
		v.SetActiveTab(TabServices)
		close(previous)
		synctest.Wait()
		if reads != 2 || !v.credentialReads[""] || v.credentialErrors[""] != "" {
			t.Error("the previous result interfered with the reopened window's pending read")
		}
		close(current)
		synctest.Wait()
		if reads != 2 || !v.credentialsLoaded || !slices.Contains(v.credentials.Configured, "baidu") {
			t.Fatal("the reopened window did not publish its own credential status")
		}
	})
}

func TestSettingsDropRejectsOrderAfterCredentialsAddEnabledService(t *testing.T) {
	// If credentials finish before a drop is handled, a preview can omit a newly enabled row.
	synctest.Test(t, func(t *testing.T) {
		cfg := testSettingsConfig()
		cfg.Services = cfg.Services.WithEnabled("google", "openai", "index-translate")
		release := make(chan struct{})
		writes := 0
		v := NewView(TabServices, cfg, Actions{
			Credentials: func(string) (CredentialStatus, error) {
				<-release
				return CredentialStatus{Configured: []string{"openai"}}, nil
			},
			SaveSettings: func(config.Settings) error { writes++; return nil },
		})
		defer v.Dispose()
		close(release)
		synctest.Wait()
		v.mu.Lock()
		v.drag.preview = []string{"index-translate", "google"}
		v.finishDragLocked()
		v.mu.Unlock()
		synctest.Wait()
		if writes != 0 || !slices.Equal(v.settings.Services.IDs(), cfg.Services.IDs()) {
			t.Fatal("a drop with an outdated preview changed the service order")
		}
	})
}

func TestSettingsViewFailedModelSaveStopsProbeUntilNextSave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		current := testSettingsConfig()
		failed := true
		probes := 0
		v := NewView(TabServices, current, Actions{
			GetSettings: func() config.Settings { return current },
			SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
				if failed {
					return ServiceSaveResult{}, errors.New("disk full")
				}
				applyServiceTestOptions(&current, name, changes)
				return ServiceSaveResult{}, nil
			},
			TestService: func(_ context.Context, _ string) string { probes++; return "" },
		})
		defer v.Dispose()
		v.editServiceModel("openai", "new-model")
		v.saveService("openai")
		synctest.Wait()
		v.testConnection("openai")
		synctest.Wait()
		status := v.testStatuses["openai"]
		if probes != 0 || status.testing || !status.isError || current.Services.Find("openai").Model == "new-model" {
			t.Fatalf("failed save changed settings or probed: calls=%d status=%+v", probes, status)
		}
		failed = false
		v.saveService("openai")
		synctest.Wait()
		v.testConnection("openai")
		synctest.Wait()
		if probes != 1 || current.Services.Find("openai").Model != "new-model" {
			t.Fatal("retry lost the draft or did not unblock the probe")
		}
	})
}

func TestSettingsViewDragOnlySavesCompletedDrop(t *testing.T) {
	for _, cancel := range []bool{true, false} {
		t.Run(fmt.Sprintf("cancel=%t", cancel), func(t *testing.T) {
			current := testSettingsConfig()
			var saved []config.Settings
			v := NewView(TabServices, current, Actions{
				GetSettings:  func() config.Settings { return current },
				SaveSettings: func(s config.Settings) error { current = s; saved = append(saved, s.Clone()); return nil },
				Credentials:  func(string) (CredentialStatus, error) { return CredentialStatus{Configured: []string{"openai"}}, nil },
			})
			defer v.Dispose()
			waitSettingsIdle(t, v)
			tt := ui.NewTester(v.Render, 780, 900)
			// The enabled row must accept a click to select as well as a reorder drag.
			settingsClick(t, tt, "OpenAI")
			settingsClick(t, tt, "编辑连接")
			settingsClick(t, tt, "编辑API Key")
			tt.Type("draft-secret")
			from, ok := tt.Find("拖动OpenAI")
			if !ok {
				t.Fatal("missing drag handle")
			}
			to, ok := tt.Find("Google")
			if !ok {
				t.Fatal("missing Google target")
			}
			x, y := from.X+from.W/2, from.Y+from.H/2
			tx, ty := to.X+to.W/2, to.Y+to.H/2
			tt.Press(ui.Point{X: x, Y: y}, 0)
			tt.MoveTo(ui.Point{X: x + 10, Y: y})
			tt.MoveTo(ui.Point{X: tx, Y: ty})
			v.mu.Lock()
			pending := v.pendingWrites
			v.mu.Unlock()
			if pending != 0 || len(saved) != 0 {
				t.Fatal("drag preview saved before drop")
			}
			if cancel {
				tt.Key(0, ui.KeyEscape)
			}
			tt.Release(ui.Point{X: tx, Y: ty})
			waitSettingsIdle(t, v)
			tt.Frame()
			if cancel && len(saved) != 0 {
				t.Fatal("cancelled drag was saved")
			}
			if !cancel && (len(saved) != 1 || current.Services.IDs()[0] != "openai") {
				t.Fatalf("drop did not reorder: saved=%d order=%v", len(saved), current.Services.IDs())
			}
			v.mu.Lock()
			draft := v.serviceDrafts["openai"].credentials[keys.OpenAIKey].value
			selected := v.selectedService
			v.mu.Unlock()
			if draft != "draft-secret" || selected != "openai" || !current.Services.IsEnabled("openai") {
				t.Fatal("drag lost the selection, draft or enablement")
			}
		})
	}
}

func TestSettingsViewDragBackToOriginalPosition(t *testing.T) {
	for _, reduceMotion := range []bool{false, true} {
		for _, down := range []bool{false, true} {
			t.Run(fmt.Sprintf("reduceMotion=%t/down=%t", reduceMotion, down), func(t *testing.T) {
				current := testSettingsConfig()
				saves := 0
				v := NewView(TabServices, current, Actions{
					GetSettings:  func() config.Settings { return current },
					SaveSettings: func(s config.Settings) error { current = s; saves++; return nil },
					Credentials:  func(string) (CredentialStatus, error) { return CredentialStatus{Configured: []string{"openai"}}, nil },
				})
				defer v.Dispose()
				waitSettingsIdle(t, v)
				tt := ui.NewTesterWith(v.Render, 780, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduceMotion}})
				source, target := "OpenAI", "Google"
				if down {
					source, target = target, source
				}
				from, ok := tt.Find("拖动" + source)
				if !ok {
					t.Fatal("missing source")
				}
				to, ok := tt.Find("拖动" + target)
				if !ok {
					t.Fatal("missing target")
				}
				x, y := from.X+from.W/2, from.Y+from.H/2
				tx, ty := to.X+to.W/2, to.Y+to.H/2
				tt.Press(ui.Point{X: x, Y: y}, 0)
				tt.MoveTo(ui.Point{X: x + 8, Y: y})
				tt.MoveTo(ui.Point{X: tx, Y: ty})
				for cycle := 0; cycle < 3; cycle++ {
					tt.Advance(200 * time.Millisecond)
					tt.Frame()
					v.mu.Lock()
					preview := slices.Clone(v.drag.preview)
					v.mu.Unlock()
					if !slices.Equal(preview, []string{"openai", "google"}) {
						t.Fatalf("preview before return = %v", preview)
					}
					tt.MoveTo(ui.Point{X: x, Y: y})
					tt.Advance(200 * time.Millisecond)
					tt.Frame()
					v.mu.Lock()
					preview = slices.Clone(v.drag.preview)
					pending := v.pendingWrites
					v.mu.Unlock()
					if !slices.Equal(preview, []string{"google", "openai"}) {
						t.Fatalf("preview after returning = %v", preview)
					}
					if pending != 0 || saves != 0 {
						t.Fatal("preview was saved before release")
					}
					if cycle < 2 {
						tt.MoveTo(ui.Point{X: tx, Y: ty})
					}
				}
				tt.Release(ui.Point{X: x, Y: y})
				waitSettingsIdle(t, v)
				tt.Frame()
				if saves != 0 || !slices.Equal(current.Services.IDs(), testSettingsConfig().Services.IDs()) {
					t.Fatal("returning to the original position saved a different order")
				}
			})
		}
	}
}

func TestSettingsControllerSurvivesWindowReopen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		current := testSettingsConfig()
		release := make(chan struct{})
		v := NewView(TabGeneral, current, Actions{GetSettings: func() config.Settings { return current }, SaveSettings: func(s config.Settings) error { <-release; current = s; return nil }})
		defer v.Dispose()
		v.mu.Lock()
		next := v.settings.Clone()
		next.App.OpenAtLogin = true
		v.enqueueSaveLocked(next)
		v.mu.Unlock()
		synctest.Wait()
		v.DetachWindow()
		v.SetActiveTab(TabGeneral)
		v.mu.Lock()
		next = v.settings.Clone()
		next.App.AutoUpdate = true
		v.enqueueSaveLocked(next)
		v.mu.Unlock()
		close(release)
		synctest.Wait()
		if !current.App.OpenAtLogin || !current.App.AutoUpdate {
			t.Fatal("reopening lost an old or new edit")
		}
	})
}

func TestSettingsCredentialJobsPublishInOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stored := map[string]bool{}
		release := make(chan struct{})
		calls := 0
		v := NewView(TabServices, testSettingsConfig(), Actions{
			SaveService: func(_ string, changes ServiceChanges) (ServiceSaveResult, error) {
				for key := range changes.Credentials {
					stored[key] = true
				}
				return ServiceSaveResult{}, nil
			},
			Credentials: func(string) (CredentialStatus, error) {
				calls++
				status := CredentialStatus{}
				for k := range stored {
					status.Stored = append(status.Stored, k)
				}
				if stored[keys.OpenAIKey] {
					status.Configured = append(status.Configured, "openai")
				}
				if stored[keys.DeeplKey] {
					status.Configured = append(status.Configured, "deepl")
				}
				if calls == 2 {
					<-release
				}
				return status, nil
			},
		})
		defer v.Dispose()
		synctest.Wait()
		v.editServiceCredential("openai", keys.OpenAIKey, "a")
		v.editServiceCredential("deepl", keys.DeeplKey, "b")
		v.saveService("openai")
		synctest.Wait()
		v.saveService("deepl")
		synctest.Wait()
		if stored[keys.DeeplKey] {
			t.Fatal("second credential job overtook the first refresh")
		}
		close(release)
		synctest.Wait()
		v.mu.Lock()
		configured := slices.Clone(v.credentials.Configured)
		v.mu.Unlock()
		if !slices.Contains(configured, "deepl") || !slices.Contains(configured, "openai") {
			t.Fatalf("lost credential state: %v", configured)
		}
	})
}

func TestSettingsKeylessServiceSwitchSavesEnablement(t *testing.T) {
	// Registering a provider with the runner must also make it available in settings.
	for _, service := range []string{"dictionary", "youdaoweb"} {
		t.Run(service, func(t *testing.T) {
			testSettingsKeylessServiceSwitch(t, service)
		})
	}
}

func testSettingsKeylessServiceSwitch(t *testing.T, service string) {
	t.Helper()
	defaults := config.Default()
	initiallyEnabled := defaults.Services.IsEnabled(service)
	saved := make(chan config.Settings, 2)
	v := NewView(TabServices, defaults, Actions{
		SaveSettings: func(next config.Settings) error {
			saved <- next
			return nil
		},
		Credentials: func(string) (CredentialStatus, error) { return CredentialStatus{}, nil },
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 780, 1200)
	for _, wantEnabled := range []bool{!initiallyEnabled, initiallyEnabled} {
		settingsClick(t, tt, "启用"+shared.ServiceName(service))
		select {
		case cfg := <-saved:
			if cfg.Services.IsEnabled(service) != wantEnabled {
				t.Fatalf("saved services = %v, want %s enabled = %t", cfg.Services.EnabledIDs(), service, wantEnabled)
			}
		case <-time.After(time.Second):
			t.Fatalf("no settings saved for %s enabled = %t", service, wantEnabled)
		}
	}
}

func TestSettingsConfiguredServiceMovesAheadOfKeylessAfterSave(t *testing.T) {
	// Saved services used to be buried among unused providers in catalogue order.
	cfg := config.Default()
	original := cfg.Clone()
	status := CredentialStatus{
		Stored:     []string{keys.BaiduAppID, keys.DeeplKey},
		Configured: []string{"deepl", "google", "dictionary", "index-translate", "youdaoweb"},
	}
	release := make(chan struct{})
	var releaseOnce sync.Once
	finishSave := func() { releaseOnce.Do(func() { close(release) }) }
	defer finishSave()
	v := NewView(TabServices, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		Credentials: func(string) (CredentialStatus, error) { return status, nil },
		SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
			<-release
			if name != "baidu" || changes.Credentials[keys.BaiduKey] != "example-key" {
				return ServiceSaveResult{}, errors.New("unexpected service edit")
			}
			status.Configured = append(slices.Clone(status.Configured), name)
			status.Stored = append(slices.Clone(status.Stored), keys.BaiduKey)
			return ServiceSaveResult{}, nil
		},
		SaveSettings: func(next config.Settings) error { cfg = next; return nil },
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 660, 500)
	assertAbove := func(first, second string) {
		t.Helper()
		a, okA := tt.Find(first)
		b, okB := tt.Find(second)
		if !okA || !okB || a.Y >= b.Y {
			t.Fatalf("expected %q above %q", first, second)
		}
	}
	assertAbove("启用DeepL", "启用Google")
	if _, available := tt.Find("启用百度翻译"); available {
		t.Fatal("a partial credential set offered enablement")
	}
	if _, inLeft := tt.Find("百度翻译"); inLeft {
		t.Fatal("unconfigured service appeared in the left service list")
	}
	click := func(label string) { settingsScrollClick(t, tt, label, 660, 500) }
	click("添加服务")
	if !tt.HasText("凭证待补全") {
		t.Fatal("expected partial credential hint in Add Service catalog")
	}
	click("配置百度翻译")
	click("编辑密钥")
	tt.Type("example-key")
	click("保存配置")
	tt.Frame()
	finishSave()
	waitSettingsIdle(t, v)
	tt.Frame()
	assertAbove("启用百度翻译", "启用DeepL")
	if !slices.Equal(cfg.Services.EnabledIDs(), original.Services.EnabledIDs()) || !slices.Equal(cfg.Services.IDs(), original.Services.IDs()) {
		t.Fatal("promoting the configured service changed translation settings")
	}
	if !tt.Focused("启用百度翻译") {
		t.Fatal("saving the pending service did not bring its switch into keyboard focus")
	}
	tt.Key(0, ui.KeySpace)
	waitSettingsIdle(t, v)
	if !cfg.Services.IsEnabled("baidu") || !slices.Equal(cfg.Services.IDs(), original.Services.IDs()) {
		t.Fatal("enabling the promoted service did not preserve translation order")
	}
}

func TestAzureRegionOptionalInCatalogAndForm(t *testing.T) {
	// The catalog asked for a region even though a global subscription only needs its key.
	cfg := config.Default()
	v := NewView(TabServices, cfg, Actions{
		Credentials: func(string) (CredentialStatus, error) { return CredentialStatus{}, nil },
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 980, 700)
	settingsClick(t, tt, "添加服务")
	if !slices.Contains(tt.Texts(), "订阅密钥") {
		t.Error("catalog should only require the Azure subscription key")
	}
	settingsClick(t, tt, "配置微软翻译")
	assertServiceFieldOptional(t, tt, "编辑区域", true)
	assertServiceFieldOptional(t, tt, "编辑订阅密钥", false)
}

func TestSettingsCredentialRemovalRemovesServiceFromLeftList(t *testing.T) {
	// Removing the last required key returns a built-in service to the Add Service catalog
	// while keeping the user's current or moved selection clean.
	for _, moveFocus := range []bool{false, true} {
		t.Run(fmt.Sprintf("moveFocus=%t", moveFocus), func(t *testing.T) {
			status := CredentialStatus{Stored: []string{keys.AzureKey, keys.DeeplKey}, Configured: []string{"azure", "deepl"}}
			release := make(chan struct{})
			finishSave := sync.OnceFunc(func() { close(release) })
			defer finishSave()
			v := NewView(TabServices, config.Default(), Actions{
				Credentials: func(string) (CredentialStatus, error) { return status, nil },
				SaveService: func(_ string, changes ServiceChanges) (ServiceSaveResult, error) {
					<-release
					if key, cleared := changes.Credentials[keys.AzureKey]; !cleared || key != "" {
						return ServiceSaveResult{}, errors.New("expected subscription key removal")
					}
					status = CredentialStatus{Stored: []string{keys.DeeplKey}, Configured: []string{"deepl"}}
					return ServiceSaveResult{}, nil
				},
			})
			defer v.Dispose()
			waitSettingsIdle(t, v)
			tt := ui.NewTester(v.Render, 660, 500)
			click := func(label string) { settingsScrollClick(t, tt, label, 660, 500) }
			click("微软翻译")
			click("清除订阅密钥")
			click("保存配置")
			if moveFocus {
				click("DeepL")
			}
			finishSave()
			waitSettingsIdle(t, v)
			tt.Frame()
			if _, ok := tt.Find("启用微软翻译"); ok {
				t.Fatal("service still offers enablement after removing its key")
			}
			if moveFocus {
				v.mu.Lock()
				selected := v.selectedService
				v.mu.Unlock()
				if selected != "deepl" {
					t.Fatalf("save completion took selection from DeepL: %q", selected)
				}
				return
			}
			v.mu.Lock()
			selected := v.selectedService
			v.mu.Unlock()
			if selected == "azure" {
				t.Fatal("unconfigured service remained selected in the left list")
			}
		})
	}
}

func TestSettingsServiceSwitchKeepsFocusAcrossGroups(t *testing.T) {
	v := NewView(TabServices, testSettingsConfig(), Actions{})
	defer v.Dispose()
	v.mu.Lock()
	v.credentialsLoaded = true
	v.credentials = CredentialStatus{Configured: []string{"openai"}}
	v.mu.Unlock()
	tt := ui.NewTester(v.Render, 780, 900)
	settingsClick(t, tt, "启用OpenAI")
	if !tt.Focused("启用OpenAI") {
		t.Fatal("switch lost focus after moving to disabled group")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	v.mu.Lock()
	enabled := v.settings.Services.IsEnabled("openai")
	v.mu.Unlock()
	if !enabled || !tt.Focused("启用OpenAI") {
		t.Fatal("focused switch could not move back to enabled group")
	}
}

func TestSettingsUsageRejectsOldRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first := make(chan struct{})
		second := make(chan struct{})
		calls := 0
		v := NewView(TabServices, testSettingsConfig(), Actions{DeeplUsage: func(context.Context) (DeeplUsage, error) {
			calls++
			id := calls
			if id == 1 {
				<-first
			} else {
				<-second
			}
			return DeeplUsage{Used: id, Limit: 10}, nil
		}})
		defer v.Dispose()
		v.selectedService = "deepl"
		v.loadDeeplUsageAsync()
		synctest.Wait()
		// A new window may start a query before the canceled old one returns.
		v.DetachWindow()
		v.selectedService = "deepl"
		v.loadDeeplUsageAsync()
		synctest.Wait()
		close(second)
		synctest.Wait()
		close(first)
		synctest.Wait()
		v.mu.Lock()
		text := v.deeplUsageText
		v.mu.Unlock()
		if text != "本月已用 2 / 10 字符" {
			t.Fatalf("old usage overwrote latest: %s", text)
		}
	})
}

func TestSettingsDetachRejectsProbeAndUsageResults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		cancelled := false
		v := NewView(TabServices, testSettingsConfig(), Actions{
			TestService: func(ctx context.Context, _ string) string {
				<-ctx.Done()
				cancelled = true
				<-release
				return "old result"
			},
			DeeplUsage: func(context.Context) (DeeplUsage, error) { <-release; return DeeplUsage{Used: 5, Limit: 10}, nil },
		})
		defer v.Dispose()
		v.testConnection("openai")
		v.selectedService = "deepl"
		v.loadDeeplUsageAsync()
		synctest.Wait()
		v.DetachWindow()
		synctest.Wait()
		if !cancelled {
			t.Fatal("closing window did not cancel the probe")
		}
		v.SetActiveTab(TabServices)
		close(release)
		synctest.Wait()
		v.mu.Lock()
		status := v.testStatuses["openai"]
		usage := v.deeplUsageText
		v.mu.Unlock()
		if status.result != "" || usage != "额度查询中…" {
			t.Fatal("old window result reached reopened UI")
		}
	})
}

func TestSettingsServiceSwitchKeepsFocusAfterRollback(t *testing.T) {
	release := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	cfg := testSettingsConfig()
	v := NewView(TabServices, cfg, Actions{
		GetSettings:  func() config.Settings { return cfg },
		SaveSettings: func(config.Settings) error { <-release; return errors.New("disk full") },
		Credentials:  func(string) (CredentialStatus, error) { return CredentialStatus{Configured: []string{"openai"}}, nil },
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 780, 900)
	settingsClick(t, tt, "启用OpenAI")
	if !tt.Focused("启用OpenAI") {
		t.Fatal("optimistic switch lost focus")
	}
	releaseOnce.Do(func() { close(release) })
	waitSettingsIdle(t, v)
	tt.Frame()
	if !tt.Focused("启用OpenAI") {
		t.Fatal("rollback lost switch focus")
	}
	// Moving focus to another control must still work normally.
	settingsClick(t, tt, "OpenAI")
	settingsClick(t, tt, "编辑连接")
	settingsClick(t, tt, "编辑API Key")
	tt.Frame()
	if !tt.Focused("编辑API Key") {
		t.Fatal("switch reclaimed focus from editor")
	}
}

func TestSettingsQuitWaitsForQueuedWrites(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		current := testSettingsConfig()
		retries := 0
		v := NewView(TabServices, current, Actions{SaveSettings: func(s config.Settings) error { <-release; current = s; return nil }})
		v.mu.Lock()
		next := v.settings.Clone()
		next.Translation.TargetLanguage = "ja"
		v.enqueueSaveLocked(next)
		v.mu.Unlock()
		v.editServiceBaseURL("openai", "https://unsaved.example/v1")
		retry := func() { retries++ }
		if v.PrepareQuit(retry) {
			t.Fatal("quit proceeded with a queued write")
		}
		if v.PrepareQuit(retry) {
			t.Fatal("repeated quit bypassed the pending write")
		}
		synctest.Wait()
		if retries != 0 {
			t.Fatal("quit retried before writes finished")
		}
		close(release)
		synctest.Wait()
		if retries != 1 || current.Translation.TargetLanguage != "ja" || current.Services.Find("openai").BaseURL != config.Default().Services.Find("openai").BaseURL || !v.PrepareQuit(retry) {
			t.Fatal("quit did not drain writes and retry exactly once")
		}
	})
}

func TestSettingsQuitWaitsForActiveRead(t *testing.T) {
	// A read can still need the native loop even when no writes are pending.
	synctest.Test(t, func(t *testing.T) {
		started, release := make(chan struct{}), make(chan struct{})
		v := NewView(TabGeneral, testSettingsConfig(), Actions{
			ReadOpenAtLogin: func() bool {
				close(started)
				<-release
				return true
			},
		})
		defer v.Dispose()
		v.RefreshOpenAtLogin()
		<-started

		retries := 0
		if v.PrepareQuit(func() { retries++ }) {
			t.Error("quit proceeded during the last active task")
		}
		synctest.Wait()
		if retries != 0 {
			t.Error("quit retried before the read completed")
		}
		close(release)
		synctest.Wait()
		if retries != 1 {
			t.Fatalf("got %d retries, want one", retries)
		}
	})
}

func TestSettingsIdleQuitPreservesRelaunch(t *testing.T) {
	// Opening Settings starts an idle worker, which used to cancel Relaunch.
	synctest.Test(t, func(t *testing.T) {
		v := NewView(TabGeneral, testSettingsConfig(), Actions{
			ReadOpenAtLogin: func() bool { return true },
		})
		defer v.Dispose()
		v.AttachWindow()
		v.RefreshOpenAtLogin()
		synctest.Wait()
		v.DetachWindow()
		synctest.Wait()

		retried := false
		if !v.PrepareQuit(func() { retried = true }) {
			t.Fatal("idle settings worker blocked quit")
		}
		synctest.Wait()
		if retried {
			t.Fatal("idle quit retried after being allowed")
		}
	})
}

func TestSettingsTargetLanguageSelectAlignmentAndToggle(t *testing.T) {
	for _, width := range []int{660, 780} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			v := NewView(TabBehavior, testSettingsConfig(), Actions{})
			defer v.Dispose()
			tt := ui.NewTester(v.Render, float32(width), 600)
			trigger, ok := tt.Find("选择默认翻译语言")
			if !ok {
				t.Fatal("missing language selector")
			}
			settingsClick(t, tt, "选择默认翻译语言")
			popup, ok := tt.Find("默认翻译语言选项")
			if !ok || popup.X != trigger.X || popup.W != trigger.W || popup.Y < trigger.Y+trigger.H {
				t.Fatalf("popup=%+v found=%v trigger=%+v", popup, ok, trigger)
			}
			// The open popup owns pointer input; click the trigger coordinates through its dismissal layer.
			tt.ClickAt(ui.Point{X: trigger.X + trigger.W/2, Y: trigger.Y + trigger.H/2})
			if _, ok := tt.Find("默认翻译语言选项"); ok {
				t.Fatal("second click did not close popup")
			}
			settingsClick(t, tt, "选择默认翻译语言")
			settingsClick(t, tt, "自动（中文↔英文）")
			waitSettingsIdle(t, v)
			v.mu.Lock()
			selected := v.settings.Translation.TargetLanguage
			v.mu.Unlock()
			if selected != "auto" {
				t.Fatalf("selected language=%q", selected)
			}
			if _, ok := tt.Find("默认翻译语言选项"); ok {
				t.Fatal("choosing a language left popup open")
			}
			settingsClick(t, tt, "选择默认翻译语言")
			tt.Key(0, ui.KeyEscape)
			if _, ok := tt.Find("默认翻译语言选项"); ok {
				t.Fatal("Escape did not close popup")
			}
		})
	}
}

func TestSettingsThemeSwitch(t *testing.T) {
	// Keep explicit light and dark selections and allow switching back to the OS default.
	path := filepath.Join(t.TempDir(), "settings.json")
	current, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	v := NewView(TabGeneral, current, Actions{
		SaveSettings: func(s config.Settings) error { return config.Save(path, s) },
	})
	defer v.Dispose()

	const width, height = 660, 500
	tt := ui.NewTester(v.Render, float32(width), float32(height))
	checkSaved := func(want string) {
		t.Helper()
		drainSettingsTasks(v)
		got, err := config.Load(path)
		if err != nil || got.Appearance.Theme != want {
			t.Fatalf("saved theme = %q, err = %v, want %q", got.Appearance.Theme, err, want)
		}
	}
	settingsScrollClick(t, tt, "深色", width, height)
	checkSaved(config.ThemeDark)
	tt.Key(0, ui.KeyLeft)
	checkSaved(config.ThemeLight)
	tt.Key(0, ui.KeyLeft)
	checkSaved(config.ThemeSystem)
}

func TestSettingsTrayClickActionSelect(t *testing.T) {
	var mu sync.Mutex
	current := testSettingsConfig()
	var saved []string

	v := NewView(TabGeneral, current, Actions{
		GetSettings: func() config.Settings {
			mu.Lock()
			defer mu.Unlock()
			return current
		},
		SaveSettings: func(s config.Settings) error {
			mu.Lock()
			defer mu.Unlock()
			current = s
			saved = append(saved, s.App.TrayClickAction)
			return nil
		},
	})
	defer v.Dispose()

	const width, height = 780, 500
	tt := ui.NewTester(v.Render, float32(width), float32(height))
	// The popup should dismiss after choosing a new action.
	settingsScrollClick(t, tt, "选择点击托盘图标动作", width, height)
	if _, ok := tt.Find("点击托盘图标选项"); !ok {
		t.Fatal("tray click action popup did not open")
	}
	for _, label := range []string{"翻译面板", "截图翻译", "翻译历史", "设置", "托盘菜单"} {
		if !tt.HasText(label) {
			t.Fatalf("missing tray click action option %q", label)
		}
	}
	settingsClick(t, tt, "截图翻译")
	waitSettingsIdle(t, v)

	settingsScrollClick(t, tt, "选择点击托盘图标动作", width, height)
	settingsClick(t, tt, "托盘菜单")
	waitSettingsIdle(t, v)

	mu.Lock()
	gotSaved := slices.Clone(saved)
	gotAction := current.App.TrayClickAction
	mu.Unlock()
	if !slices.Equal(gotSaved, []string{config.TrayActionOcr, config.TrayActionMenu}) || gotAction != config.TrayActionMenu {
		t.Fatalf("saved tray click actions = %v (current=%q), want [ocr menu]", gotSaved, gotAction)
	}
}

func TestSettingsCreateKeylessLocalTranslation(t *testing.T) {
	// The add form required a credential even for a loopback server.
	cfg := config.Default()
	v := NewView(TabServices, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		Credentials: func(id string) (CredentialStatus, error) {
			if item := cfg.Services.Find(id); item != nil && item.Complete(nil) {
				return CredentialStatus{Configured: []string{id}}, nil
			}
			return CredentialStatus{}, nil
		},
		SaveService: func(id string, changes ServiceChanges) (ServiceSaveResult, error) {
			if !changes.Create || changes.BaseURL == nil || len(changes.Credentials) != 0 {
				return ServiceSaveResult{}, errors.New("unexpected draft")
			}
			item := config.NewOpenAICompatibleService(id)
			item.BaseURL = *changes.BaseURL
			cfg.Services = append(cfg.Services, item)
			return ServiceSaveResult{}, nil
		},
	})
	defer v.Dispose()
	drainSettingsTasks(v)
	tt := ui.NewTester(v.Render, 980, 700)
	for _, label := range []string{"添加服务", "添加 OpenAI 兼容", "编辑Base URL"} {
		settingsClick(t, tt, label)
	}
	tt.Type("http://127.0.0.1:11434/v1")
	tt.Frame()
	backupPreview(t, tt, "translation-local")
	settingsClick(t, tt, "保存配置")
	drainSettingsTasks(v)
	tt.Frame()
	if ids := cfg.Services.OpenAICompatibleIDs(); len(ids) != 1 || !cfg.Services.Find(ids[0]).Complete(nil) {
		t.Fatal("could not save local endpoint without a key", tt.Texts())
	}
}

func TestSettingsServicesRepeatAddEditReorderAndDeleteOpenAICompatible(t *testing.T) {
	// Users can add multiple OpenAI-compatible services via 添加服务, edit/enable/reorder them
	// independently in the two-column layout, and delete an instance via confirmation.
	var mu sync.Mutex
	current := config.Default()
	storedKeys := map[string]string{}
	v := NewView(TabServices, current, Actions{
		GetSettings: func() config.Settings {
			mu.Lock()
			defer mu.Unlock()
			return current.Clone()
		},
		SaveSettings: func(s config.Settings) error {
			mu.Lock()
			defer mu.Unlock()
			current = config.Normalize(s)
			return nil
		},
		Credentials: func(name string) (CredentialStatus, error) {
			mu.Lock()
			defer mu.Unlock()
			var stored, configured []string
			for k, val := range storedKeys {
				if val != "" {
					stored = append(stored, k)
				}
			}
			for _, id := range current.Services.OpenAICompatibleIDs() {
				if storedKeys[keys.OpenAIKeyFor(id)] != "" {
					configured = append(configured, id)
				}
			}
			if name != "" {
				configured = slices.DeleteFunc(configured, func(s string) bool { return s != name })
			}
			return CredentialStatus{Stored: stored, Configured: configured}, nil
		},
		SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
			mu.Lock()
			defer mu.Unlock()
			if changes.Create {
				current.Services = append(current.Services, config.Service{ID: name, Provider: "openai-compatible"})
			}
			opts := current.Services.OpenAIOptionsFor(name)
			if changes.Name != nil {
				opts.Name = *changes.Name
			}
			if changes.BaseURL != nil {
				opts.BaseURL = *changes.BaseURL
			}
			if changes.Model != nil {
				*current.Services.Model(name) = *changes.Model
			}
			for k, val := range changes.Credentials {
				if val == "" {
					delete(storedKeys, k)
				} else {
					storedKeys[k] = val
				}
			}
			current = config.Normalize(current)
			return ServiceSaveResult{}, nil
		},
		DeleteService: func(name string) error {
			mu.Lock()
			defer mu.Unlock()
			delete(storedKeys, keys.OpenAIKeyFor(name))
			current.Services.RemoveOrReset(name)
			current = config.Normalize(current)
			return nil
		},
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)

	const width, height = 900, 660
	tt := ui.NewTester(v.Render, float32(width), float32(height))
	click := func(label string) { settingsScrollClick(t, tt, label, width, height) }

	// Unconfigured built-in services should not clutter the left list before adding.
	if _, found := tt.Find("DeepL"); found {
		t.Fatal("unconfigured DeepL appeared in the left service list")
	}

	// Add first OpenAI-compatible service ("DeepSeek").
	click("添加服务")
	click("添加 OpenAI 兼容")
	click("编辑服务名称")
	tt.Type("DeepSeek")
	// Saving without API Key reports validation error instead of creating an unconfigured entry.
	click("保存配置")
	tt.Frame()
	if !tt.HasText("请输入 API Key") {
		t.Fatalf("missing API Key validation feedback: %v", tt.Texts())
	}
	click("编辑Base URL")
	tt.Type("https://api.deepseek.com/v1")
	click("编辑模型")
	tt.Type("deepseek-chat")
	click("编辑API Key")
	tt.Type("sk-ds")
	click("保存配置")
	waitSettingsIdle(t, v)
	tt.Frame()

	// Add second OpenAI-compatible service ("Local Relay").
	click("添加服务")
	click("添加 OpenAI 兼容")
	click("编辑服务名称")
	tt.Type("Local Relay")
	click("编辑Base URL")
	tt.Type("http://127.0.0.1:8080/v1")
	click("编辑模型")
	tt.Type("qwen")
	click("编辑API Key")
	tt.Type("sk-local")
	click("保存配置")
	waitSettingsIdle(t, v)
	tt.Frame()

	mu.Lock()
	customCount := len(current.Services.OpenAICompatibleIDs())
	mu.Unlock()
	if customCount != 2 {
		t.Fatalf("expected 2 custom OpenAI services, got %d", customCount)
	}
	if _, ok := tt.Find("启用DeepSeek"); !ok {
		t.Fatal("DeepSeek missing from left list")
	}
	if _, ok := tt.Find("启用Local Relay"); !ok {
		t.Fatal("Local Relay missing from left list")
	}

	// Enable DeepSeek and verify it enters 已启用.
	click("启用DeepSeek")
	waitSettingsIdle(t, v)
	tt.Frame()
	if _, ok := tt.Find("拖动DeepSeek"); !ok {
		t.Fatal("enabled DeepSeek missing drag handle")
	}

	// Delete Local Relay via confirmation dialog.
	click("Local Relay")
	click("删除Local Relay")
	tt.Frame()
	if !tt.HasText("删除「Local Relay」？") {
		t.Fatalf("missing delete confirmation dialog: %v", tt.Texts())
	}
	click("删除")
	waitSettingsIdle(t, v)
	tt.Frame()

	mu.Lock()
	remaining := current.Services.OpenAICompatibleIDs()
	remainingName := ""
	if len(remaining) == 1 {
		remainingName = current.Services.Find(remaining[0]).DisplayName()
	}
	mu.Unlock()
	if len(remaining) != 1 || remainingName != "DeepSeek" {
		t.Fatalf("unexpected remaining custom services: %+v", remaining)
	}
	if _, ok := tt.Find("启用Local Relay"); ok {
		t.Fatal("deleted service still appears in left list")
	}
}

func TestSettingsRecoversOpenAIServiceWithMissingKey(t *testing.T) {
	// Losing a key used to hide the saved endpoint, leaving only the new-service form.
	for _, id := range []string{"openai", "openai-relay"} {
		t.Run(id, func(t *testing.T) {
			cfg := config.Default()
			if id != "openai" {
				cfg.Services = append(cfg.Services, config.NewOpenAICompatibleService(id))
			}
			opts := cfg.Services.Find(id)
			opts.Name, opts.BaseURL, opts.Model = "Relay", "https://relay.example/v1", "my-model"
			cfg = config.Normalize(cfg)
			var key string
			v := NewView(TabServices, cfg, Actions{
				Credentials: func(string) (CredentialStatus, error) {
					if key == "" {
						return CredentialStatus{}, nil
					}
					return CredentialStatus{Stored: []string{keys.OpenAIKeyFor(id)}, Configured: []string{id}}, nil
				},
				SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
					if name != id || changes.Create || changes.Model != nil || changes.BaseURL != nil {
						return ServiceSaveResult{}, errors.New("expected a credential repair on the existing service")
					}
					key = changes.Credentials[keys.OpenAIKeyFor(id)]
					return ServiceSaveResult{}, nil
				},
			})
			defer v.Dispose()
			waitSettingsIdle(t, v)
			tt := ui.NewTester(v.Render, 980, 700)
			settingsClick(t, tt, "Relay")
			if _, ok := tt.Find("前往控制台获取凭证"); ok {
				t.Fatal("custom endpoint offered credentials from the official OpenAI console")
			}
			settingsClick(t, tt, "编辑API Key")
			tt.Type("replacement")
			settingsClick(t, tt, "保存配置")
			waitSettingsIdle(t, v)
			tt.Frame()
			if _, ok := tt.Find("启用Relay"); !ok || key != "replacement" {
				t.Fatal("repair did not make the original service available")
			}
		})
	}
}

func TestSettingsAddedServiceSurvivesUnrelatedCredentialReadFailure(t *testing.T) {
	// A full keyring read can fail even when saving and checking this provider both succeed.
	cfg := config.Default()
	v := NewView(TabServices, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		Credentials: func(id string) (CredentialStatus, error) {
			if id == "" {
				return CredentialStatus{}, errors.New("unrelated key unavailable")
			}
			return CredentialStatus{Stored: []string{keys.OpenAIKeyFor(id)}, Configured: []string{id}}, nil
		},
		SaveService: func(id string, changes ServiceChanges) (ServiceSaveResult, error) {
			if !changes.Create || changes.Name == nil || changes.Credentials[keys.OpenAIKeyFor(id)] != "sample" {
				return ServiceSaveResult{}, errors.New("missing service fields")
			}
			cfg.Services = append(cfg.Services, config.Service{ID: id, Provider: "openai-compatible", Name: *changes.Name})
			cfg = config.Normalize(cfg)
			return ServiceSaveResult{}, nil
		},
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 980, 700)
	settingsClick(t, tt, "添加服务")
	settingsClick(t, tt, "添加 OpenAI 兼容")
	settingsClick(t, tt, "编辑服务名称")
	tt.Type("My Relay")
	settingsClick(t, tt, "编辑API Key")
	tt.Type("sample")
	settingsClick(t, tt, "保存配置")
	waitSettingsIdle(t, v)
	tt.Frame()
	if _, ok := tt.Find("启用My Relay"); !ok {
		t.Fatal("the individually verified service disappeared from the list after save")
	}
	if _, ok := tt.Find("启用DeepL"); ok {
		t.Fatal("an unverified service became available")
	}
}

func TestSettingsCreatedServiceRemainsSelectedDuringQueuedPreference(t *testing.T) {
	// A queued preference delayed the service readback, so rendering selected a different provider.
	cfg := config.Default()
	const id = "openai-relay"
	created, releaseCreate := make(chan struct{}), make(chan struct{})
	writing, releaseWrite := make(chan struct{}), make(chan struct{})
	v := NewView(TabServices, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		Credentials: func(name string) (CredentialStatus, error) {
			if name == id {
				return CredentialStatus{Configured: []string{id}, Stored: []string{keys.OpenAIKeyFor(id)}}, nil
			}
			return CredentialStatus{}, nil
		},
		SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
			close(created)
			<-releaseCreate
			cfg.Services = append(cfg.Services, config.Service{ID: name, Provider: "openai-compatible", Name: *changes.Name})
			cfg = config.Normalize(cfg)
			return ServiceSaveResult{}, nil
		},
		SaveSettings: func(next config.Settings) error {
			close(writing)
			<-releaseWrite
			cfg = config.Normalize(next)
			return nil
		},
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	v.startAddingService(id)
	v.editServiceName(id, "Relay")
	v.editServiceCredential(id, keys.OpenAIKeyFor(id), "sample")
	v.saveService(id)
	<-created
	v.mu.Lock()
	next := v.settings.Clone()
	next.Translation.TargetLanguage = "ja"
	v.enqueueSaveLocked(next)
	v.mu.Unlock()
	close(releaseCreate)
	<-writing
	tt := ui.NewTester(v.Render, 980, 700)
	tt.Frame()
	_, visible := tt.Find("启用Relay")
	selected := v.selectedService
	close(releaseWrite)
	waitSettingsIdle(t, v)
	if !visible || selected != id || v.settings.Translation.TargetLanguage != "ja" {
		t.Fatalf("created service visible=%t, selected=%q, target=%q", visible, selected, v.settings.Translation.TargetLanguage)
	}
}

func TestSettingsResizeKeepsListWidthAndContentInsets(t *testing.T) {
	// Crossing a size breakpoint used to shrink the editor as the window grew.
	v := NewView(TabServices, config.Default(), Actions{
		Credentials: func(string) (CredentialStatus, error) { return CredentialStatus{}, nil },
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)

	const minWidth, height = 820, 700
	tt := ui.NewTester(v.Render, minWidth, height)
	tt.Frame()
	bounds := func(label string) ui.Rect {
		t.Helper()
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing control %q", label)
		}
		return rect
	}
	// Both editors fill their forms, so their left edge and right inset
	// stay fixed while their widths grow with the window.
	checkEditorResize := func(label string, checkList func()) {
		t.Helper()
		before := bounds(label)
		for _, width := range []int{899, 900, 980, 1180, minWidth} {
			tt.Resize(float32(width), height)
			tt.Frame()
			after := bounds(label)
			if after.X != before.X || after.W != before.W+float32(width-minWidth) {
				t.Fatalf("%q at %d DIP: bounds=%+v, initial=%+v", label, width, after, before)
			}
			if checkList != nil {
				checkList()
			}
		}
	}

	serviceRow := bounds("Bilibili")
	checkEditorResize("编辑自定义翻译指令", func() {
		after := bounds("Bilibili")
		if after.X != serviceRow.X || after.W != serviceRow.W {
			t.Fatalf("service list resized: row=%+v, initial=%+v", after, serviceRow)
		}
	})

	settingsClick(t, tt, "翻译偏好")
	settingsClick(t, tt, "编辑指令")
	checkEditorResize("编辑全局翻译指令", nil)
}

func TestSettingsServiceSaveFitsSmallWorkArea(t *testing.T) {
	// Fitting the window to a small display used to clip the Save button.
	saved := make(chan string, 1)
	v := NewView(TabServices, config.Default(), Actions{
		Credentials: func(string) (CredentialStatus, error) { return CredentialStatus{}, nil },
		SaveService: func(_ string, changes ServiceChanges) (ServiceSaveResult, error) {
			saved <- changes.Prompt.Translate
			return ServiceSaveResult{}, nil
		},
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)

	tt := ui.NewTester(v.Render, 820, 560)
	tt.Frame()
	save, ok := tt.Find("保存配置")
	if !ok {
		t.Fatal("missing Save button at the normal minimum width")
	}

	tt.Resize(600, 560)
	tt.Frame()
	settingsClick(t, tt, "编辑自定义翻译指令")
	tt.Type("保留术语")
	narrowSave, ok := tt.Find("保存配置")
	if !ok || narrowSave.W < save.W {
		t.Fatalf("Save button clipped on a small display: %+v", narrowSave)
	}
	settingsClick(t, tt, "保存配置")
	waitSettingsIdle(t, v)
	select {
	case got := <-saved:
		if got != "保留术语" {
			t.Fatalf("saved instructions = %q", got)
		}
	default:
		t.Fatal("clicking Save did not save the draft")
	}
}

func TestSettingsAddCatalogShowsCredentialStatusAndRetry(t *testing.T) {
	// When the keyring fails, the Add Service catalog must still report the failure
	// and let the user retry loading built-in services.
	var mu sync.Mutex
	fail := true
	v := NewView(TabServices, config.Default(), Actions{
		Credentials: func(string) (CredentialStatus, error) {
			mu.Lock()
			defer mu.Unlock()
			if fail {
				return CredentialStatus{}, errors.New("keyring locked")
			}
			return CredentialStatus{}, nil
		},
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)

	tt := ui.NewTester(v.Render, 980, 700)
	settingsClick(t, tt, "添加服务")
	if !tt.HasText("读取服务状态失败：keyring locked") {
		t.Fatalf("expected keyring error inside Add Service dialog, texts=%v", tt.Texts())
	}
	if _, ok := tt.Find("配置DeepL"); ok {
		t.Fatal("DeepL should be hidden while keyring read fails")
	}

	mu.Lock()
	fail = false
	mu.Unlock()
	settingsClick(t, tt, "重试读取服务状态")
	waitSettingsIdle(t, v)
	tt.Frame()
	if _, ok := tt.Find("配置DeepL"); !ok {
		t.Fatal("retrying credentials inside Add Service dialog did not reveal DeepL")
	}
}

func assertServiceFieldOptional(t *testing.T, tt *ui.Tester, label string, want bool) {
	t.Helper()
	field, ok := tt.AccessByRole(ui.RoleTextField, label)
	if !ok || slices.Contains(field.DescribedBy, "选填") != want {
		t.Fatalf("%s found=%v, hints=%v, want optional=%v", label, ok, field.DescribedBy, want)
	}
}

func TestServiceSaveRequiresValidPrompt(t *testing.T) {
	// The form used to offer Save even when the active mode could not be persisted.
	for _, adding := range []bool{false, true} {
		t.Run(map[bool]string{false: "existing", true: "new"}[adding], func(t *testing.T) {
			cfg := testSettingsConfig()
			cfg.Services = cfg.Services.WithEnabled("openai").Reorder("openai")
			v := NewView(TabServices, cfg, Actions{
				Credentials: func(string) (CredentialStatus, error) {
					return CredentialStatus{Stored: []string{keys.OpenAIKey}, Configured: []string{"openai"}}, nil
				},
			})
			defer v.Dispose()
			drainSettingsTasks(v)
			tt := ui.NewTester(v.Render, 980, 900)
			if adding {
				settingsClick(t, tt, "添加服务")
				settingsClick(t, tt, "添加 OpenAI 兼容")
				settingsClick(t, tt, "编辑API Key")
				tt.Type("test-key")
			}
			checkSave := func(enabled bool) {
				t.Helper()
				// Entering or clearing Custom used to show an error before any save attempt.
				if tt.HasText(config.ErrEmptyCustomPrompt.Error()) {
					t.Fatal("an unfinished prompt showed a persistent validation error")
				}
				if save, ok := tt.AccessByRole(ui.RoleButton, "保存配置"); !ok || save.Disabled == enabled {
					t.Fatalf("save enabled = %v, want %v", ok && !save.Disabled, enabled)
				}
			}
			settingsClick(t, tt, "自定义模式")
			assertServiceFieldOptional(t, tt, "编辑自定义提示词", false)
			checkSave(false)
			settingsClick(t, tt, "编辑自定义提示词")
			tt.Type("   ")
			checkSave(false)
			tt.Type("解释代码")
			checkSave(true)
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Key(0, ui.KeyBackspace)
			checkSave(false)
			settingsClick(t, tt, "总结模式")
			assertServiceFieldOptional(t, tt, "编辑总结补充指令", true)
			checkSave(true)
		})
	}
}

func TestPromptModeEditorLayout(t *testing.T) {
	// Showing the template picker used to move the editor and its variable buttons.
	cfg := testSettingsConfig()
	cfg.Services = cfg.Services.WithEnabled("index-translate", "openai").Reorder("index-translate", "openai")
	v := NewView(TabServices, cfg, Actions{
		Credentials: func(string) (CredentialStatus, error) { return CredentialStatus{Stored: []string{keys.OpenAIKey}}, nil },
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 820, 800)
	tt.Frame()
	bounds := func(label string) ui.Rect {
		t.Helper()
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing control %q", label)
		}
		return rect
	}
	bilibili := bounds(serviceInstructionsEditor)
	settingsClick(t, tt, "OpenAI")
	editor := bounds(serviceInstructionsEditor)
	if editor.H != bilibili.H {
		t.Fatalf("OpenAI editor height %v differs from Bilibili %v", editor.H, bilibili.H)
	}
	variable := bounds("插入{{text}}")
	for _, step := range []struct{ click, editor string }{
		{"润色模式", "编辑润色补充指令"},
		{"总结模式", "编辑总结补充指令"},
		{"自定义模式", "编辑自定义提示词"},
		{"填入内置模板", "编辑自定义提示词"},
		{"翻译模板", "编辑自定义提示词"},
		{"翻译模式", serviceInstructionsEditor},
	} {
		settingsClick(t, tt, step.click)
		if got := bounds(step.editor); got != editor {
			t.Fatalf("editor after %s: %+v, want %+v", step.click, got, editor)
		}
		if got := bounds("插入{{text}}"); got.Y != variable.Y {
			t.Fatalf("variable button moved after %s: %v -> %v", step.click, variable.Y, got.Y)
		}
	}
}

func TestPromptModeDraftsAndVariables(t *testing.T) {
	// Switching modes used to share a single instruction field. Each draft must survive saving the other modes.
	cfg := testSettingsConfig()
	cfg.Services = cfg.Services.WithEnabled("openai").Reorder("openai")
	v := NewView(TabServices, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		Credentials: func(string) (CredentialStatus, error) {
			return CredentialStatus{Stored: []string{keys.OpenAIKey}, Configured: []string{"openai"}}, nil
		},
		SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
			cfg = cfg.Clone()
			cfg.Services.Find(name).Prompt = *changes.Prompt
			return ServiceSaveResult{}, nil
		},
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 980, 800)
	click := func(label string) { settingsScrollClick(t, tt, label, 980, 800) }
	click("OpenAI")
	click("编辑自定义翻译指令")
	tt.Type("术语")
	click("润色模式")
	click("编辑润色补充指令")
	tt.Type("商务语气")
	click("总结模式")
	click("编辑总结补充指令")
	tt.Type("使用")
	click("插入{{target}}")
	tt.Type("总结")
	click("自定义模式")
	click("编辑自定义提示词")
	tt.Type("解释")
	click("插入{{text}}")
	click("润色模式")
	click("保存配置")
	drainSettingsTasks(v)
	tt.Frame()
	want := config.PromptSettings{Mode: config.Polish, Translate: "术语", Polish: "商务语气", Summarize: "使用{{target}}总结", Custom: "解释{{text}}"}
	if got := cfg.Services.Find("openai").Prompt; got != want {
		t.Fatalf("saved %+v, want %+v", got, want)
	}
	click("自定义模式")
	click("填入内置模板")
	click("翻译模板")
	tt.Key(ui.Cmd, ui.KeyZ)
	if input, ok := tt.AccessByRole(ui.RoleTextField, "编辑自定义提示词"); !ok || input.Value != want.Custom {
		t.Fatalf("undo template replacement: got %q, want %q", input.Value, want.Custom)
	}
	click("填入内置模板")
	click("总结模板")
	click("保存配置")
	drainSettingsTasks(v)
	tt.Frame()
	want.Mode = config.Custom
	want.Custom = service.BuiltinTemplate(config.Summarize)
	if got := cfg.Services.Find("openai").Prompt; got != want {
		t.Fatalf("saved template %+v, want %+v", got, want)
	}
}

func TestPromptModeRechecksSelectedModel(t *testing.T) {
	// The prompt editor used to see only free-text model edits. Exercise a
	// fixed list with SiliconFlow's model filter without changing its real UI.
	const id = "siliconflow"
	cfg := config.Default()
	item := cfg.Services.Find(id)
	item.Model, item.Prompt.Mode = "chat", config.Summarize
	def := config.TranslationDefinition(id)
	def.Model = false
	def.Selects = service.SelectFields{
		service.ModelSelect(
			service.Choice{Value: "chat", Label: "通用对话"},
			service.Choice{Value: config.DefaultSiliconFlowModel, Label: "专用翻译"},
		),
	}
	v := NewView(TabServices, cfg, Actions{})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	var valid *ui.Memo[bool]
	tt := ui.NewTester(func() {
		c := ui.Current()
		v.mount(c)
		p := settingsColors
		v.mu.Lock()
		draft, _ := v.snapshotServiceDraftLocked(id)
		v.mu.Unlock()
		ui.Column().Style(style.Width(style.Fill)).Children(func() {
			v.renderConnectionFields(p, id, def, cfg.Services, draft, nil, magpieStatus{}, false)

			valid = v.renderPrompt(p, id, def, cfg.Services, false)
		})
	}, 500, 720)
	tt.Frame()
	choose := func(label string) {
		t.Helper()
		settingsClick(t, tt, "选择 "+def.Name+" 模型")
		settingsClick(t, tt, label)
		tt.Frame()
	}
	choose("专用翻译")
	// Display labels must never replace model IDs in the saved options.
	edited := item.ServiceOptions
	v.mu.Lock()
	err := def.ApplyOptionEdits(&edited, nil, v.serviceDrafts[id].selections)
	v.mu.Unlock()
	if err != nil || edited.Model != config.DefaultSiliconFlowModel {
		t.Fatalf("selected model = %q, err = %v", edited.Model, err)
	}
	if valid.Peek() || item.Model != "chat" {
		t.Fatal("a translation-only selection must block summary before saving")
	}
	choose("通用对话")
	if !valid.Peek() {
		t.Fatal("reverting the selection did not restore summary")
	}
}

func TestPromptModeRechecksDraftModel(t *testing.T) {
	// Reverting to a translation-only model invalidates a previously selected summary mode.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("siliconflow").Reorder("siliconflow")
	cfg.Services.Find("siliconflow").Model = "chat"
	v := NewView(TabServices, cfg, Actions{Credentials: func(string) (CredentialStatus, error) {
		return CredentialStatus{Configured: []string{"siliconflow"}}, nil
	}})
	defer v.Dispose()
	drainSettingsTasks(v)
	tt := ui.NewTester(v.Render, 980, 800)
	settingsClick(t, tt, "总结模式")
	settingsClick(t, tt, "编辑连接")
	settingsClick(t, tt, "编辑模型")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(config.DefaultSiliconFlowModel)
	if save, ok := tt.AccessByRole(ui.RoleButton, "保存配置"); !ok || !save.Disabled {
		t.Fatal("offered to save an incompatible model and mode")
	}
	settingsClick(t, tt, "翻译模式")
	if save, ok := tt.AccessByRole(ui.RoleButton, "保存配置"); !ok || save.Disabled {
		t.Fatal("switching back to translation did not restore saving")
	}
}

func TestServiceExecutionChoice(t *testing.T) {
	// The execution switch used to require Save and could be reverted with the form.
	cfg := testSettingsConfig()
	v := NewView(TabServices, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		Credentials: func(string) (CredentialStatus, error) {
			return CredentialStatus{Configured: []string{"openai"}, Stored: []string{keys.OpenAIKey}}, nil
		},
		SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
			cfg = cfg.Clone()
			applyServiceTestOptions(&cfg, name, changes)
			return ServiceSaveResult{}, nil
		},
	})
	defer v.Dispose()
	drainSettingsTasks(v)
	tt := ui.NewTester(v.Render, 820, 600)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label) }
	save := func() { t.Helper(); click("保存配置"); drainSettingsTasks(v); tt.Frame() }
	checkAuto := func(want bool) {
		t.Helper()
		if sw, ok := tt.AccessByRole(ui.RoleSwitch, "切换自动执行"); !ok || sw.Checked != want {
			t.Fatalf("automatic execution found=%v checked=%v, want %v", ok, sw.Checked, want)
		}
	}
	flush := func() { drainSettingsTasks(v); tt.Frame() }
	click("切换自动执行")
	flush()
	checkAuto(false)
	if !cfg.Services.IsManual("google") || !cfg.Services.IsEnabled("google") {
		t.Fatal("keyless service did not switch independently of enablement")
	}
	tt.Key(0, ui.KeySpace)
	flush()
	checkAuto(true)
	if cfg.Services.IsManual("google") {
		t.Fatal("keyboard toggle did not persist")
	}
	click("自动执行")
	flush()
	checkAuto(false)
	click("OpenAI")
	click("编辑自定义翻译指令")
	tt.Type("术语")
	click("切换自动执行")
	flush()
	if !cfg.Services.IsManual("openai") || cfg.Services.PromptFor("openai").Translate != "" {
		t.Fatal("toggling execution must save only the switch")
	}
	if field, ok := tt.AccessByRole(ui.RoleTextField, "编辑自定义翻译指令"); !ok || field.Value != "术语" {
		t.Fatal("toggling execution lost the prompt draft")
	}
	click("放弃更改")
	checkAuto(false)
	click("自动执行")
	flush()
	checkAuto(true)
	if btn, ok := tt.AccessByRole(ui.RoleButton, "保存配置"); !ok || !btn.Disabled || cfg.Services.IsManual("openai") {
		t.Fatal("switch remained pending after restoring automatic execution")
	}
	click("总结模式")
	checkAuto(true)
	save()
	if cfg.Services.IsManual("openai") || cfg.Services.PromptFor("openai").Mode != config.Summarize {
		t.Fatal("saving a summary changed automatic execution")
	}
	click("自动执行")
	flush()
	click("编辑总结补充指令")
	tt.Type("一句话")
	save()
	checkAuto(false)
	if !cfg.Services.IsManual("openai") || !cfg.Services.IsManual("google") {
		t.Fatal("editing instructions reset an explicit execution preference")
	}
}

func TestNewServicesDefaultToAutomaticExecution(t *testing.T) {
	// Selecting a document task during setup used to silently make the service manual.
	for _, tile := range []string{"添加 OpenAI 兼容", "配置智谱"} {
		t.Run(tile, func(t *testing.T) {
			cfg := testSettingsConfig()
			var added string
			v := NewView(TabServices, cfg, Actions{
				GetSettings: func() config.Settings { return cfg },
				Credentials: func(string) (CredentialStatus, error) {
					if added == "" {
						return CredentialStatus{}, nil
					}
					return CredentialStatus{Configured: []string{added}, Stored: keys.ForServices(added)}, nil
				},
				SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
					cfg = cfg.Clone()
					if changes.Create {
						cfg.Services = append(cfg.Services, config.NewOpenAICompatibleService(name))
					}
					applyServiceTestOptions(&cfg, name, changes)
					added = name
					return ServiceSaveResult{}, nil
				},
			})
			defer v.Dispose()
			drainSettingsTasks(v)
			tt := ui.NewTester(v.Render, 980, 900)
			settingsClick(t, tt, "添加服务")
			settingsClick(t, tt, tile)
			settingsClick(t, tt, "编辑API Key")
			tt.Type("test-key")
			settingsClick(t, tt, "总结模式")
			if _, ok := tt.AccessByRole(ui.RoleSwitch, "切换自动执行"); ok {
				t.Fatal("execution switch is available in the add dialog")
			}
			settingsClick(t, tt, "保存配置")
			drainSettingsTasks(v)
			tt.Frame()
			if added == "" || cfg.Services.IsManual(added) || cfg.Services.PromptFor(added).Mode != config.Summarize {
				t.Fatal("new summary service did not default to automatic execution")
			}
			if sw, ok := tt.AccessByRole(ui.RoleSwitch, "切换自动执行"); !ok || !sw.Checked {
				t.Fatal("new service details did not offer automatic execution")
			}
			settingsClick(t, tt, "切换自动执行")
			drainSettingsTasks(v)
			if !cfg.Services.IsManual(added) {
				t.Fatal("the service panel did not save the manual choice")
			}
		})
	}
}

func TestServiceExecutionWriteFailure(t *testing.T) {
	// Failed immediate writes must restore the switch without clearing unrelated edits.
	cfg := testSettingsConfig()
	cfg.Services = cfg.Services.Reorder("openai")
	v := NewView(TabServices, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		Credentials: func(string) (CredentialStatus, error) {
			return CredentialStatus{Configured: []string{"openai"}, Stored: []string{keys.OpenAIKey}}, nil
		},
		SaveService: func(string, ServiceChanges) (ServiceSaveResult, error) {
			return ServiceSaveResult{}, errors.New("read only")
		},
	})
	defer v.Dispose()
	drainSettingsTasks(v)
	tt := ui.NewTester(v.Render, 820, 600)
	settingsClick(t, tt, "编辑连接")
	settingsClick(t, tt, "编辑模型")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("draft-model")
	settingsClick(t, tt, "切换自动执行")
	drainSettingsTasks(v)
	tt.Frame()
	if sw, ok := tt.AccessByRole(ui.RoleSwitch, "切换自动执行"); !ok || !sw.Checked {
		t.Fatal("failed write left the switch in manual mode")
	}
	if field, ok := tt.AccessByRole(ui.RoleTextField, "编辑模型"); !ok || field.Value != "draft-model" {
		t.Fatal("failed execution write discarded the model draft")
	}
}

func TestLongServiceNameKeepsExecutionSwitchInPlace(t *testing.T) {
	// Wrapping the status badge moved the execution switch when changing services.
	cfg := testSettingsConfig()
	const title = "DeepSeek · 学术翻译与科研文献精读专用服务 · Research Assistant"
	cfg.Services.Find("openai").Name = title
	v := NewView(TabServices, cfg, Actions{Credentials: func(string) (CredentialStatus, error) {
		return CredentialStatus{Configured: []string{"openai"}, Stored: []string{keys.OpenAIKey}}, nil
	}})
	defer v.Dispose()
	drainSettingsTasks(v)
	tt := ui.NewTester(v.Render, 820, 560)
	const toggle = "切换自动执行"
	for _, width := range []int{820, 600} {
		tt.Resize(float32(width), 560)
		tt.Frame()
		settingsClick(t, tt, "Google")
		short, ok := tt.Find(toggle)
		if !ok {
			t.Fatal("missing execution switch")
		}
		settingsClick(t, tt, title)
		// Mixed CJK and Latin titles can shift vertical centering by a fraction of a DIP on Windows.
		long, ok := tt.Find(toggle)
		if !ok || long.X != short.X || long.W != short.W || long.H != short.H || math.Abs(float64(long.Y-short.Y)) > 0.5 {
			t.Fatalf("switch moved at width %d: %+v -> %+v", width, short, long)
		}
		tt.ClickAt(ui.Point{X: short.X + short.W/2, Y: short.Y + short.H/2})
		if sw, ok := tt.AccessByRole(ui.RoleSwitch, toggle); !ok || sw.Checked {
			t.Fatal("long name prevented switching to manual execution")
		}
		settingsClick(t, tt, toggle)
	}
}

func TestCompactServiceModePreservesDraft(t *testing.T) {
	// All modes must stay usable with a pending draft on a small display.
	cfg := testSettingsConfig()
	cfg.Services = cfg.Services.Reorder("openai")
	v := NewView(TabServices, cfg, Actions{Credentials: func(string) (CredentialStatus, error) {
		return CredentialStatus{Configured: []string{"openai"}, Stored: []string{keys.OpenAIKey}}, nil
	}})
	defer v.Dispose()
	drainSettingsTasks(v)
	tt := ui.NewTester(v.Render, 600, 800)
	settingsClick(t, tt, "润色模式")
	settingsClick(t, tt, "编辑润色补充指令")
	tt.Type("简洁")
	tt.Resize(820, 800)
	tt.Frame()
	settingsClick(t, tt, "总结模式")
	tt.Resize(600, 800)
	tt.Frame()
	settingsClick(t, tt, "润色模式")
	if input, ok := tt.AccessByRole(ui.RoleTextField, "编辑润色补充指令"); !ok || input.Value != "简洁" {
		t.Fatal("switching modes after resize lost the draft")
	}
	if sw, ok := tt.AccessByRole(ui.RoleSwitch, "切换自动执行"); !ok || !sw.Checked {
		t.Fatal("changing modes changed automatic execution")
	}
}

func TestSettingsDeepLCustomBaseURLAndAddDeepLX(t *testing.T) {
	cfg := testSettingsConfig()
	cfg.Services = cfg.Services.WithEnabled("deepl", "google")
	cfg.Services = cfg.Services.Reorder("deepl", "google")
	cfg.Services.Find("deepl").BaseURL = "https://example.org/deepl"
	var saved []struct {
		svc     string
		changes ServiceChanges
	}
	usageCalled := 0
	v := NewView(TabServices, cfg, Actions{
		GetSettings: func() config.Settings { return cfg },
		Credentials: func(service string) (CredentialStatus, error) {
			return CredentialStatus{Stored: []string{keys.DeeplKey}, Configured: []string{"deepl", "google"}}, nil
		},
		DeeplUsage: func(context.Context) (DeeplUsage, error) {
			usageCalled++
			return DeeplUsage{}, nil
		},
		SaveService: func(name string, changes ServiceChanges) (ServiceSaveResult, error) {
			saved = append(saved, struct {
				svc     string
				changes ServiceChanges
			}{name, changes})
			if item := cfg.Services.Find(name); item != nil && changes.BaseURL != nil {
				item.BaseURL = *changes.BaseURL
			}
			return ServiceSaveResult{}, nil
		},
	})
	defer v.Dispose()
	drainSettingsTasks(v)

	tt := ui.NewTester(v.Render, 820, 560)
	baseField, ok := tt.AccessByRole(ui.RoleTextField, "编辑Base URL")
	if !ok || baseField.Value != "https://example.org/deepl" {
		t.Fatalf("deepl base field = %+v, ok=%v", baseField, ok)
	}
	if _, ok := tt.Find("额度查询中…"); ok || usageCalled != 0 {
		t.Fatalf("unexpected usage query for custom /deepl endpoint: called=%d", usageCalled)
	}

	settingsClick(t, tt, "添加服务")
	settingsClick(t, tt, "配置DeepLX")
	settingsClick(t, tt, "编辑接口地址")
	tt.Type("http://127.0.0.1:1188")
	settingsClick(t, tt, "保存配置")
	drainSettingsTasks(v)
	tt.Frame()

	if len(saved) != 1 || saved[0].svc != "deeplx" || saved[0].changes.BaseURL == nil || *saved[0].changes.BaseURL != "http://127.0.0.1:1188" {
		t.Fatalf("saved = %+v", saved)
	}
}

func TestSettingsCanDisableIncompleteRelay(t *testing.T) {
	// An invalid endpoint hid the switch while automatic dispatch stayed enabled.
	cfg := config.Default()
	relay := config.NewOpenAICompatibleService("openai-work")
	relay.Name, relay.Enabled = "Relay", true
	cfg.Services = append(cfg.Services.WithEnabled(), relay)
	v := NewView(TabServices, cfg, Actions{
		GetSettings:  func() config.Settings { return cfg },
		SaveSettings: func(next config.Settings) error { cfg = next; return nil },
		Credentials: func(string) (CredentialStatus, error) {
			return CredentialStatus{Stored: []string{keys.OpenAIKeyFor(relay.ID)}}, nil
		},
	})
	defer v.Dispose()
	waitSettingsIdle(t, v)
	tt := ui.NewTester(v.Render, 980, 700)
	settingsClick(t, tt, "启用Relay")
	waitSettingsIdle(t, v)
	tt.Frame()
	if cfg.Services.IsEnabled(relay.ID) || !tt.HasText("请填写自定义服务的 Base URL") {
		t.Fatal("could not disable the relay and identify its missing address")
	}
	if _, ok := tt.Find("启用Relay"); ok {
		t.Fatal("offered to reactivate an incomplete connection")
	}
}
