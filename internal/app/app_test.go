package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/capture"
	"sotto/internal/config"
	"sotto/internal/selection"
	"sotto/internal/translate"
	"sotto/internal/ui/bubble"
	"sotto/internal/ui/settings"
)

func TestMissingUserDirectoryLeavesWorkingDirectorySettingsAlone(t *testing.T) {
	// Falling back to "." could migrate an unrelated file during startup.
	t.Chdir(t.TempDir())
	const legacy = `{"targetLanguage":"ja"}`
	if err := os.WriteFile("settings.json", []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, path, _, err := loadUserSettings("", os.ErrNotExist)
	if !errors.Is(err, os.ErrNotExist) || path != "" || cfg.Translation.TargetLanguage != config.Default().Translation.TargetLanguage {
		t.Fatalf("fallback: path=%q language=%q err=%v", path, cfg.Translation.TargetLanguage, err)
	}
	a := &application{cfgPath: path}
	if err := a.persistSettings(cfg); err == nil {
		t.Fatal("saved during read-only startup")
	}
	data, err := os.ReadFile("settings.json")
	if err != nil || string(data) != legacy {
		t.Fatalf("working directory settings changed: %s, %v", data, err)
	}
}

func TestOpenAtLoginSurvivesQueuedSettingsSave(t *testing.T) {
	// Saving an unrelated form snapshot used to undo a newer tray login choice.
	cfg := config.Default()
	a := &application{cfg: cfg, cfgPath: filepath.Join(t.TempDir(), "settings.json"), bubbles: bubble.NewManager(nil, bubble.Actions{})}
	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	view := settings.NewView(settings.TabBehavior, cfg, settings.Actions{
		GetSettings: a.settings,
		SaveSettings: func(s config.Settings) error {
			close(started)
			<-release
			err := a.updateSettings(s)
			done <- err
			return err
		},
	})
	defer view.Dispose()
	a.settingsView = view
	tt := ui.NewTester(view.Render, 780, 600)
	if err := tt.Click("切换气泡失焦自动隐藏"); err != nil {
		t.Fatal(err)
	}
	<-started
	var applied []bool
	apply := func(open bool) error { applied = append(applied, open); return nil }
	err := a.commitOpenAtLogin(true, apply)
	close(release)
	if saveErr := <-done; saveErr != nil || err != nil {
		t.Fatalf("tray save=%v, form save=%v", err, saveErr)
	}
	saved, err := config.Load(a.cfgPath)
	if err != nil || !saved.App.OpenAtLogin || saved.Translation.Bubble.AutoHide || !a.settings().App.OpenAtLogin {
		t.Fatalf("saved login=%v autoHide=%v active login=%v err=%v", saved.App.OpenAtLogin, saved.Translation.Bubble.AutoHide, a.settings().App.OpenAtLogin, err)
	}
	// Reassert the native choice even when the saved preference already matches.
	if err := a.commitOpenAtLogin(true, apply); err != nil || !slices.Equal(applied, []bool{true, true}) {
		t.Fatalf("login item updates=%v err=%v", applied, err)
	}
}

func TestBodyFontShortcutsSurviveStaleSettingsSave(t *testing.T) {
	// A busy settings writer must neither drop shortcut steps nor replay its old size.
	cfg := config.Default()
	cfg.Appearance.BodyFontSize = config.MaxBodyFontSize
	a := &application{cfg: cfg, cfgPath: filepath.Join(t.TempDir(), "settings.json"), bubbles: bubble.NewManager(nil, bubble.Actions{})}
	// The settings window has never been opened. Shortcuts still share its
	// writer, including its existing quit-and-flush behavior.
	a.configWriteMu.Lock()
	a.adjustBodyFontSize(1)
	a.adjustBodyFontSize(-1)
	a.adjustBodyFontSize(-1)
	retry := make(chan struct{})
	ready := a.settingsController().PrepareQuit(func() { close(retry) })
	a.configWriteMu.Unlock()
	if !ready {
		<-retry
	}

	cfg.Selection.ProtectClipboard = true
	if err := a.updateSettings(cfg); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(a.cfgPath)
	if err != nil || !saved.Selection.ProtectClipboard || saved.Appearance.BodyFontSize != config.MaxBodyFontSize-2 {
		t.Fatalf("saved size = %d, clipboard protection = %t, err = %v", saved.Appearance.BodyFontSize, saved.Selection.ProtectClipboard, err)
	}
}

func TestBodyFontShortcutCanIncreaseFromMinimum(t *testing.T) {
	// A decrease at the minimum must leave the next increase effective and saveable.
	cfg := config.Default()
	cfg.Appearance.BodyFontSize = config.MinBodyFontSize
	a := &application{cfg: cfg, cfgPath: filepath.Join(t.TempDir(), "settings.json"), bubbles: bubble.NewManager(nil, bubble.Actions{})}
	a.adjustBodyFontSize(-1)
	a.adjustBodyFontSize(-1)
	a.adjustBodyFontSize(1)
	done := make(chan struct{})
	if !a.settingsController().PrepareQuit(func() { close(done) }) {
		<-done
	}
	saved, err := config.Load(a.cfgPath)
	if err != nil || saved.Appearance.BodyFontSize != config.MinBodyFontSize+1 {
		t.Fatalf("saved size after shrinking at minimum and increasing = %d, err = %v", saved.Appearance.BodyFontSize, err)
	}
}

func TestPresentSettingsWindowFitsAfterRestore(t *testing.T) {
	// On Windows, fitting before Focus used to skip the minimized window's first reopen.
	saved := mygo.Rectangle{X: 100, Y: 160, Width: 780, Height: 600}
	work := mygo.Rectangle{X: -700, Y: 30, Width: 700, Height: 540}
	for _, tc := range []struct {
		name                                            string
		minimized, maximized, fullScreen, showUnfocused bool
		want                                            mygo.Rectangle
	}{
		{name: "minimized on another display", minimized: true, want: work},
		{name: "minimized from maximized", minimized: true, maximized: true, want: saved},
		{name: "already maximized", maximized: true, want: saved},
		{name: "full screen", fullScreen: true, want: saved},
		{name: "shown without focus", showUnfocused: true, want: work},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &testSettingsWindow{
				bounds: saved, minimized: tc.minimized, maximized: tc.maximized,
				fullScreen: tc.fullScreen, showUnfocused: tc.showUnfocused,
			}
			presentSettingsWindow(w, work)
			if !w.focused || w.minimized || w.maximized != tc.maximized || w.fullScreen != tc.fullScreen || w.presented != tc.want {
				t.Fatalf("window state after open = %+v, want focused window with presented bounds %+v", w, tc.want)
			}
		})
	}
}

type testSettingsWindow struct {
	bounds, presented                mygo.Rectangle
	minimized, maximized, fullScreen bool
	showUnfocused, focused           bool
}

func (w *testSettingsWindow) IsMinimized() bool  { return w.minimized }
func (w *testSettingsWindow) IsMaximized() bool  { return w.maximized }
func (w *testSettingsWindow) IsFullScreen() bool { return w.fullScreen }
func (w *testSettingsWindow) Bounds() mygo.Rectangle {
	if w.minimized {
		return mygo.Rectangle{X: -32000, Y: -32000, Width: 160, Height: 24}
	}
	return w.bounds
}
func (*testSettingsWindow) SetMinimumSize(int, int)      {}
func (w *testSettingsWindow) SetBounds(r mygo.Rectangle) { w.bounds = r }
func (w *testSettingsWindow) Restore()                   { w.minimized = false }
func (w *testSettingsWindow) IsFocused() bool            { return w.focused }
func (w *testSettingsWindow) Show() {
	w.presented = w.Bounds()
	w.focused = !w.showUnfocused
}
func (w *testSettingsWindow) Focus() {
	w.Restore()
	w.focused = true
}

func TestPrepareTranslationRequestCleansAndValidatesSource(t *testing.T) {
	// Cleanup can make the input empty or expand an identifier past the limit.
	cfg := config.Default()
	cfg.Translation.Input.StripMarkdown = true
	for _, tc := range []struct {
		name, text, want string
		wantErr          error
	}{
		{name: "trim and split", text: " \tgetUserInfo\n ", want: "get User Info"},
		{name: "empty after cleanup", text: " \n---\n ", wantErr: translate.ErrEmptySource},
		{name: "too long after splitting", text: strings.Repeat("aB", translate.MaxInputRunes/2), wantErr: translate.ErrInputLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := prepareTranslationRequest(tc.text, "", "", cfg)
			if !errors.Is(err, tc.wantErr) || req.Text != tc.want {
				t.Fatalf("request text length=%d, err=%v, want length=%d and err=%v", len(req.Text), err, len(tc.want), tc.wantErr)
			}
		})
	}
}

func TestAutomaticTargetForMixedHanAndLatin(t *testing.T) {
	// A Chinese button label used to send the entire English instruction to English.
	cfg := config.Default()
	for _, tc := range []struct{ name, text, want string }{
		{"English instructions with a Chinese button label", "Click **替换原文** with the bubble focused, with auto-hide enabled and disabled.", "zh-HANS"},
		{"single Han character", "Click 替 to continue.", "zh-HANS"},
		{"Chinese with a Go reference", "使用 Go 编写", "en"},
		{"short bilingual greeting", "Hello 你好", "en"},
		{"OCR acronym without a separator", "查看OCR结果", "en"},
		{"Chinese screenshot instructions with platform and engine names", "在 Windows 上使用 PP-OCR 识别截图。", "en"},
		{"bilingual copy action with equal counts", "Click 复制 twice", "zh-HANS"},
		{"hyphenated term", "启用 auto-hide", "en"},
		{"nonbreaking hyphen in a term", "启用 auto‑hide", "en"},
		{"mixed text stays intact with auto split enabled", "getUser中saveFile", "zh-HANS"},
		{"camel case identifier", "调用 getUserInfo", "en"},
		{"snake case identifier", "变量 current_user_name", "en"},
		{"digits inside identifier", "查询 sha256Digest", "en"},
		{"decomposed Latin letters", "Re\u0301essayer 重试", "en"},
		{"accented Latin words", "Cliquez ici pour accéder 确认", "zh-HANS"},
		{"kana takes precedence", "Click Continue to proceed 日本語で", "zh-HANS"},
		{"other script is present", "Click Continue to proceed 确认 θ", "en"},
		{"unsupported script is present", "Click Continue to proceed 确认 अ", "en"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := prepareTranslationRequest(tc.text, "auto", "auto", cfg)
			if err != nil || req.TargetLang != tc.want || req.SourceLang != "auto" || req.Text != tc.text {
				t.Fatalf("request = %+v, err = %v, want original text, auto source and target %q", req, err, tc.want)
			}
		})
	}
}

func TestExplicitTargetWins(t *testing.T) {
	cases := []struct{ script, requested, configured, want string }{
		{"latin", "en", "zh-HANS", "en"},
		{"zh", "zh-HANS", "en", "zh-HANS"},
		{"latin", "", "en", "en"},
		{"zh", "", "zh-HANS", "en"},
		{"ja", "", "ja", "zh-HANS"},
		{"zh", "auto", "zh-HANS", "en"},
		{"latin", "auto", "en", "zh-HANS"},
	}
	for _, c := range cases {
		if got := resolveTarget(c.script, c.requested, c.configured); got != c.want {
			t.Errorf("%+v: got %s", c, got)
		}
	}
}

func TestEntryOwnership(t *testing.T) {
	var g entryGate
	old := g.begin(false)
	next := g.begin(false)
	if old.Valid() || old.Context().Err() == nil || !next.Valid() {
		t.Fatal("new entry must revoke old acquisition")
	}
	old.Cancel()
	if !next.Valid() {
		t.Fatal("old cancellation revoked the new entry")
	}
	next.Cancel()
	if next.Valid() {
		t.Fatal("canceled entry still owns the UI")
	}
}

func TestSelectionPlacementUsesCapturedSource(t *testing.T) {
	// A slow clipboard grab used to place the full bubble at the new cursor.
	task := entryTask{cursor: mygo.Point{X: -320, Y: 400}}
	if got := task.selectionSource(selection.Selection{Via: "clipboard"}); got != (mygo.Rectangle{X: -320, Y: 400}) {
		t.Fatalf("clipboard selection moved away from the shortcut: %+v", got)
	}
	sel := selection.Selection{HasRect: true, Rect: selection.Rect{X: 10, Y: 12, W: 40, H: 18}}
	if got := task.selectionSource(sel); got != (mygo.Rectangle{X: 10, Y: 12, Width: 40, Height: 18}) {
		t.Fatalf("selection bounds lost: %+v", got)
	}
}

func TestTrayAutoDismissSuppression(t *testing.T) {
	// A tray mouse-down can dismiss the window before mouse-up reaches OnClick.
	trayBounds := mygo.Rectangle{X: 1180, Y: 0, Width: 28, Height: 24}
	inside := mygo.Point{X: 1192, Y: 12}
	dismissedAt := time.Unix(0, 0)
	press := selection.PrimaryPress{At: dismissedAt, Point: inside}
	for _, tc := range []struct {
		name    string
		action  string
		elapsed time.Duration
		point   mygo.Point
		bounds  mygo.Rectangle
		want    bool
	}{
		{"tray press", config.TrayActionHistory, 150 * time.Millisecond, inside, trayBounds, true},
		{"outside press next to tray", config.TrayActionHistory, 150 * time.Millisecond, mygo.Point{X: trayBounds.X + trayBounds.Width, Y: inside.Y}, trayBounds, false},
		{"different action", config.TrayActionPanel, 150 * time.Millisecond, inside, trayBounds, false},
		{"expired dismissal", config.TrayActionHistory, trayAutoDismissWindow + time.Millisecond, inside, trayBounds, false},
		{"tray bounds unavailable", config.TrayActionHistory, 150 * time.Millisecond, mygo.Point{}, mygo.Rectangle{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &application{cfg: config.Settings{App: config.AppSettings{TrayClickAction: config.TrayActionHistory}}}
			a.recordTrayAutoDismiss(config.TrayActionHistory, selection.PrimaryPress{At: dismissedAt, Point: tc.point})
			now := dismissedAt.Add(tc.elapsed)
			bounds := func() mygo.Rectangle { return tc.bounds }
			if got := a.consumeTrayAutoDismissAt(tc.action, now, bounds); got != tc.want {
				t.Fatalf("suppress reopening = %t, want %t", got, tc.want)
			}
			if a.consumeTrayAutoDismissAt(tc.action, now, bounds) {
				t.Fatal("a dismissal should suppress reopening only once")
			}
		})
	}

	a := &application{cfg: config.Settings{App: config.AppSettings{TrayClickAction: config.TrayActionHistory}}}
	a.recordTrayAutoDismiss(config.TrayActionHistory, press)
	a.popUpTrayMenu()
	if a.consumeTrayAutoDismissAt(config.TrayActionHistory, dismissedAt, func() mygo.Rectangle { return trayBounds }) {
		t.Fatal("opening the tray menu should clear a pending dismissal")
	}
}

func TestTrayMenuDoesNotReopenAfterNativeDismissal(t *testing.T) {
	// The popup can close before the left-click callback arrives, even when opened by right-click.
	a := &application{cfg: config.Settings{App: config.AppSettings{TrayClickAction: config.TrayActionMenu}}}
	press := selection.PrimaryPress{At: time.Unix(0, 0), Point: mygo.Point{X: 1200, Y: 12}}
	a.recordTrayAutoDismiss(config.TrayActionMenu, press)
	bounds := func() mygo.Rectangle { return mygo.Rectangle{X: 1196, Y: 8, Width: 9, Height: 9} }
	now := press.At.Add(150 * time.Millisecond)
	if !a.consumeTrayAutoDismissAt(config.TrayActionMenu, now, bounds) {
		t.Fatal("the click that closed the menu reopened it")
	}
	if a.consumeTrayAutoDismissAt(config.TrayActionMenu, now, bounds) {
		t.Fatal("the next click should open the menu")
	}
}

func TestTrayMenuToggleHandlesNativeReentry(t *testing.T) {
	// Windows can deliver the second tray click while the first popup is tracking.
	a := &application{}
	opened, closed := 0, 0
	show := func() { opened++ }
	closeMenu := func() { closed++ }
	a.toggleTrayMenu(func() {
		show()
		a.toggleTrayMenu(show, closeMenu)
	}, closeMenu)
	if opened != 1 || closed != 1 {
		t.Fatalf("after two clicks: opened=%d closed=%d, want 1 each", opened, closed)
	}
	a.toggleTrayMenu(show, closeMenu)
	if opened != 2 || closed != 1 {
		t.Fatalf("after three clicks: opened=%d closed=%d, want 2 and 1", opened, closed)
	}
}

func TestSelectionFeedbackByMode(t *testing.T) {
	// The selection error banner used to offer screenshot translation for every failure.
	const skipped = "无法安全备份剪贴板，已取消操作"
	const warning = "剪贴板未能完整还原，粘贴时请留意内容"
	const noSelection = "请先选中文字再试"
	current := selection.Selection{Text: "word", ClipboardRestore: selection.ClipboardRestoreFailed}
	empty := selection.Selection{}
	unrestored := selection.Selection{ClipboardRestore: selection.ClipboardRestoreFailed}
	for _, tc := range []struct {
		name                  string
		sel                   selection.Selection
		err                   error
		minimal               bool
		wantText, wantMessage string
		wantScreenshot        bool
	}{
		{"bubble continues", current, nil, false, "word", "", false},
		{"skipped restoration", selection.Selection{Text: "word", ClipboardRestore: selection.ClipboardRestoreSkipped}, nil, false, "word", "", false},
		{"minimal continues", current, nil, true, "word", "", false},
		{"bubble blocked", empty, selection.ErrClipboardBackupRequired, false, "", skipped, true},
		{"minimal blocked", empty, selection.ErrClipboardBackupRequired, true, "", skipped, false},
		{"could not read", empty, errors.New("read failed"), false, "", "未能读取选中的文字", true},
		{"could not read in minimal mode", empty, errors.New("read failed"), true, "", "未能读取选中的文字，可以试试截图翻译", false},
		{"timed out", empty, context.DeadlineExceeded, false, "", "读取选中文字超时，请重试", true},
		{"capture interrupted", empty, fmt.Errorf("clipboard owner: %w", selection.ErrSourceChanged), false, "", "读取选中的文字时被中断，请重试", false},
		{"shortcut held", empty, selection.ErrShortcutHeld, false, "", "请松开快捷键和鼠标按键后重试", false},
		{"own window", empty, selection.ErrSelfWindow, false, "", "请先在其他应用中选中文字", false},
		{"secure field", empty, selection.ErrProtectedSelection, false, "", "当前输入受保护，无法读取选中的文字", false},
		{"restored", selection.Selection{Text: "word"}, nil, false, "word", "", false},
		{"no text", empty, nil, false, "", noSelection, false},
		{"objects only", selection.Selection{Text: "\ufeff\ufffc\n\u3000\ufffc"}, nil, false, "", noSelection, false},
		{"embedded object", selection.Selection{Text: "a\ufffcb"}, nil, true, "a\ufffcb", "", false},
		{"empty unrestored copy", unrestored, selection.ErrNoSelection, false, "", noSelection + "\n" + warning, false},
		{"unrestored with read error", unrestored, errors.New("read failed"), false, "", "未能读取选中的文字\n" + warning, true},
		{"minimal empty copy", unrestored, selection.ErrNoSelection, true, "", noSelection, false},
		{"oversized unrestored copy", selection.Selection{Text: strings.Repeat("字", translate.MaxInputRunes+1), ClipboardRestore: selection.ClipboardRestoreFailed}, nil, false, "", translate.UserMessage(translate.ErrInputLimit) + "\n" + warning, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, status := selectionContent(tc.sel, tc.err, tc.minimal, nil)
			if text != tc.wantText || status.Message != tc.wantMessage || (!tc.minimal && status.Phase == bubble.PhaseScreenshotRetry) != tc.wantScreenshot ||
				(status.Phase != "") != (tc.wantText == "") {
				t.Fatalf("text=%q status=%+v", text, status)
			}
		})
	}
}

func TestSnapshotFailureOffersRetryOnlyForTemporaryFailure(t *testing.T) {
	// The display snapshot is taken before a smaller region can be selected.
	limit := snapshotFailureStatus(fmt.Errorf("snapshot display: %w", capture.ErrLimit))
	temporary := snapshotFailureStatus(context.DeadlineExceeded)
	if limit.Phase != "error" || temporary.Phase != bubble.PhaseScreenshotRetry {
		t.Fatalf("limit=%+v temporary=%+v", limit, temporary)
	}
}

func TestCleanupOnlyBlocksTranslation(t *testing.T) {
	// Markdown-only input can be removed by translation cleanup but still be valid for another task.
	cfg := config.Default()
	cfg.Translation.Input.StripMarkdown = true
	cfg.Services = cfg.Services.WithEnabled("openai", "google")
	cfg.Services.Find("openai").Prompt.Mode = config.Polish
	const original = "  ---\n"
	req, err := prepareServiceRequest(original, "", "", cfg, "")
	if err != nil || req.Original != original || !errors.Is(req.TranslationErr, translate.ErrEmptySource) {
		t.Fatalf("request %+v, %v", req, err)
	}
	if _, err := prepareServiceRequest(original, "", "", cfg, "google"); !errors.Is(err, translate.ErrEmptySource) {
		t.Fatalf("translation-only retry: %v", err)
	}
	if _, err := prepareServiceRequest(strings.Repeat("x", translate.MaxInputRunes+1), "", "", cfg, "openai"); !errors.Is(err, translate.ErrInputLimit) {
		t.Fatalf("raw input limit: %v", err)
	}
}

func TestSelectionKeepsDocumentFormatting(t *testing.T) {
	// Trimming before dispatch removed indentation from the first line of a selection.
	sel := selection.Selection{Text: "\ufeff    getUserInfo\r\n"}
	services := config.Default().Services.WithEnabled("openai", "google")
	services.Find("openai").Prompt.Mode = config.Polish
	text, status := selectionContent(sel, nil, false, services)
	if status.Message != "" || text != "    getUserInfo\n" {
		t.Fatalf("selection %q, status %+v", text, status)
	}
	if got, _ := selectionContent(sel, nil, true, services); got != "getUserInfo" {
		t.Fatalf("minimal selection %q", got)
	}
	if got, _ := selectionContent(sel, nil, false, services.WithEnabled("google")); got != "getUserInfo" {
		t.Fatalf("translation-only selection %q", got)
	}
}

func TestScreenshotKeepsEngineAtEntry(t *testing.T) {
	// A preference change during selection must only affect the next screenshot.
	a := &application{cfg: config.Default()}
	defer a.entry.cancel()
	for _, action := range []string{"ocr", bubble.TriggerOCRText} {
		a.cfg.OCR.Engine = config.EngineWinRT
		shot := a.beginEntry(action)
		a.cfg.OCR.Engine = config.EnginePPOCR
		if shot.ocr.Engine != config.EngineWinRT || a.beginEntry(action).ocr.Engine != config.EnginePPOCR {
			t.Fatalf("%s did not keep its engine for one capture", action)
		}
	}
}

func TestUnsupportedDirectionDispatch(t *testing.T) {
	// An explicit request needs an explanation even when automatic runs hide the card.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("caiyun")
	a := &application{cfg: cfg, keys: &unusedKeyring{t}}
	for _, only := range []string{"", "caiyun"} {
		req := bubble.RunReq{ReqID: "run", Service: only}
		var got bubble.TranslationUpdateMsg
		emit := a.bubbleResultHandler(t.Context(), nil, nil, req, func(msg bubble.TranslationUpdateMsg) bool { got = msg; return true })
		plan, credentials, err := a.translationPlan(t.Context(), &cfg, translate.Request{OnlyService: only, SourceLang: "en", TargetLang: "ja", Text: "Hello"})
		if err != nil {
			t.Fatal(err)
		}
		plan.Run(t.Context(), cfg, credentials, emit)
		if only == "" {
			if len(plan.Running) != 0 || !slices.Equal(plan.Skipped, []string{"caiyun"}) || got.Service != "" {
				t.Fatalf("unexpected automatic run: %+v %+v", plan, got)
			}
			continue
		}
		if got.Service != "caiyun" || got.SkippedDirection || got.Err != "不支持该翻译方向" {
			t.Fatalf("only %q: %+v", only, got)
		}
	}
}
