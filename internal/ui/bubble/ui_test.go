package bubble

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/plugin"
	"sotto/internal/plugin/spec"
	"sotto/internal/translate"
	"sotto/internal/usermessage"
)

func testBubbleConfig() config.Settings {
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("google", "baidu")
	cfg.Services = cfg.Services.Reorder("google", "baidu")
	cfg.Translation.CopyFormats = []string{"lowerCamel", "snake"}
	return cfg
}

func TestBubbleBodyFontZoomScalesComposerTranslationAndDictionary(t *testing.T) {
	// Zoom must reflow original text and every part of a dictionary result.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("google", "dictionary")
	cfg.Services = cfg.Services.Reorder(cfg.Services.EnabledIDs()...)
	var v *bubbleView
	v = newBubbleView(1, cfg, bubbleViewActions{
		adjustBodyFontSize: func(step int) {
			cfg.Appearance.BodyFontSize = config.NormalizeBodyFontSize(cfg.Appearance.BodyFontSize + step)
			v.ApplySettings(cfg)
		},
	})
	st := BubbleState{
		ID: 1, ShowID: 1, Generation: 1, SessionID: "zoom", ReqID: "zoom",
		Text: "classical", Trigger: "input", TargetLang: "zh-HANS", Settings: cfg,
	}
	v.applyState(st, true)
	v.applyMeta(RunMetaMsg{ReqID: "zoom", Services: cfg.Services.EnabledIDs()})
	v.applyResult(TranslationUpdateMsg{ReqID: "zoom", Service: "google", Text: "古典的"})
	entry := translate.DictionaryEntry{
		Word:           "classical",
		Pronunciations: []translate.Pronunciation{{IPA: "ˈklæsikl"}},
		Definitions:    []translate.Definition{{Label: "a.", Text: "古典的"}},
		Examples:       []translate.Example{{Source: "A classical piece.", Translation: "一首古典乐曲。"}},
	}
	result := entry.Result("dictionary")
	v.applyResult(TranslationUpdateMsg{ReqID: "zoom", Service: result.Service, Text: result.Text, Dictionary: result.Dictionary})
	tt := ui.NewTester(v.render, 480, 760)
	labels := []string{"要翻译的原文", "古典的", "/ˈklæsikl/", "A classical piece.", "一首古典乐曲。"}
	heights := make(map[string]float32, len(labels))
	for _, label := range labels {
		bounds, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q: %v", label, tt.Texts())
		}
		heights[label] = bounds.H
	}
	tt.Key(ui.Cmd, ui.KeyEqual)
	if cfg.Appearance.BodyFontSize != config.DefaultBodyFontSize+1 {
		t.Fatalf("equals shortcut selected %d DIP", cfg.Appearance.BodyFontSize)
	}
	for range 5 {
		tt.Key(ui.Cmd|ui.Shift, ui.KeyEqual)
	}
	tt.CodeDown(ui.Cmd, ui.CodeNumpadAdd)
	tt.CodeUp(ui.Cmd, ui.CodeNumpadAdd)
	if cfg.Appearance.BodyFontSize != 21 || !tt.Focused("要翻译的原文") || v.composerText.Peek() != st.Text {
		t.Fatalf("size=%d, original text=%q, focused=%t", cfg.Appearance.BodyFontSize, v.composerText.Peek(), tt.Focused("要翻译的原文"))
	}
	for _, label := range labels {
		if bounds, ok := tt.Find(label); !ok || bounds.H <= heights[label] {
			t.Errorf("%q did not grow from %v DIP: bounds=%+v", label, heights[label], bounds)
		}
	}
	v.applyState(st, false)
	if v.settings.Appearance.BodyFontSize != 21 {
		t.Fatal("an older translation snapshot restored the previous font size")
	}
}

func TestBubbleComposerMatchesBodyFontSize(t *testing.T) {
	// A separate composer font scale made both the prompt and typed text larger than the saved size.
	const prompt = "输入要翻译的文本，回车翻译…"
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{SessionID: "font", Trigger: "input", Settings: cfg}, true)
	tt := ui.NewTester(v.render, 480, 700)
	tt.SetDark(false)

	inkWidth := func(tester *ui.Tester, label string) int {
		t.Helper()
		bounds, ok := tester.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		img := tester.Image()
		left, right := int(bounds.X+bounds.W), -1
		for y := int(bounds.Y); y < int(bounds.Y+bounds.H); y++ {
			for x := int(bounds.X); x < int(bounds.X+bounds.W); x++ {
				if img.RGBAAt(x, y).B < 225 {
					left, right = min(left, x), max(right, x)
				}
			}
		}
		if right < left {
			t.Fatalf("%q drew no text", label)
		}
		return right - left + 1
	}
	for _, size := range []int{config.MinBodyFontSize, config.DefaultBodyFontSize, config.MaxBodyFontSize} {
		cfg.Appearance.BodyFontSize = size
		v.ApplySettings(cfg)
		tt.Frame()
		reference := ui.NewTester(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Hex("#ffffff"))).Children(func() {
				ui.Text(prompt).Style(s.FontSize(float32(size)), s.TextColor(s.Hex("#202020")), s.LineHeight(1.5))
			})
		}, 480, 60)
		reference.SetDark(false)
		want := inkWidth(reference, prompt)
		for _, state := range []string{"placeholder", "entered text"} {
			if state == "entered text" {
				tt.Type(prompt)
			}
			if got := inkWidth(tt, "要翻译的原文"); got < want-2 || got > want+2 {
				t.Errorf("%d DIP %s drew %d pixels wide, want about %d", size, state, got, want)
			}
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(0, ui.KeyBackspace)
	}
}

func TestComposerActionsStayVisible(t *testing.T) {
	// The source toolbar used to disappear when the pointer moved to a result.
	cfg := testBubbleConfig()
	var runs []RunReq
	v := newBubbleView(1, cfg, bubbleViewActions{run: func(req RunReq) { runs = append(runs, req) }})
	v.applyState(BubbleState{SessionID: "draft", Trigger: "input", Settings: cfg}, true)
	tt := ui.NewTester(v.render, 480, 420)
	if _, ok := tt.Find("复制原文"); ok {
		t.Fatal("copy visible on empty input")
	}
	tt.Type(" hello ")
	if err := tt.Click("复制原文"); err != nil || tt.Clipboard() != " hello " {
		t.Fatalf("copy before hover: %v, clipboard=%q", err, tt.Clipboard())
	}
	if err := tt.Click("翻译"); err != nil || len(runs) != 1 {
		t.Fatalf("submit: %v, runs=%v", err, runs)
	}
	v.applyMeta(RunMetaMsg{ReqID: runs[0].ReqID, Services: []string{"google"}})
	v.applyResult(TranslationUpdateMsg{ReqID: runs[0].ReqID, Service: "google", Text: "你好"})
	tt.Frame()
	result, ok := tt.Find("复制 Google")
	if !ok {
		t.Fatal("missing result copy action")
	}
	tt.MoveTo(ui.Point{X: result.X + result.W/2, Y: result.Y + result.H/2})
	tt.Advance(design.StateTransition)
	if _, ok := tt.Find("复制原文"); !ok {
		t.Fatal("source copy disappeared after leaving composer")
	}
	tt.Type("!")
	if err := tt.Click("翻译"); err != nil || len(runs) != 2 || runs[1].Text != " hello !" {
		t.Fatalf("edit after submit: %v, runs=%v", err, runs)
	}
}

func TestComposerClearWhitespace(t *testing.T) {
	// Whitespace must stay clearable without offering an empty translation.
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{SessionID: "blank", Trigger: "input", Settings: cfg}, true)
	tt := ui.NewTester(v.render, 480, 420)
	tt.Type("  ")
	tt.Key(ui.Shift, ui.KeyEnter)
	if _, ok := tt.Find("翻译"); ok {
		t.Fatal("whitespace offered translation")
	}
	if err := tt.Click("清空"); err != nil || !tt.Focused("要翻译的原文") || v.composerText.Peek() != "" {
		t.Fatalf("clear whitespace: %v, text=%q", err, v.composerText.Peek())
	}
	if _, ok := tt.Find("清空"); ok {
		t.Fatal("clear still visible after clearing input")
	}
}

func TestComposerActionsAfterLanguageChange(t *testing.T) {
	// Retranslation should be available immediately after a language change.
	cfg := testBubbleConfig()
	var runs []RunReq
	v := newBubbleView(1, cfg, bubbleViewActions{run: func(req RunReq) { runs = append(runs, req) }})
	v.applyState(BubbleState{SessionID: "selection", Trigger: "selection", Text: "hello", TargetLang: "zh-HANS", Settings: cfg}, false)
	tt := ui.NewTester(v.render, 480, 420)
	if err := tt.Click("目标语言"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("英语"); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(ui.Point{X: 0, Y: 0})
	tt.Advance(design.StateTransition)
	if err := tt.Click("重新翻译"); err != nil || len(runs) != 2 || runs[1].TargetLang != "en" {
		t.Fatalf("resubmit after language change: %v, runs=%v", err, runs)
	}
}

func TestComposerActionsKeyboardAccess(t *testing.T) {
	// Keyboard users must be able to reach source actions without moving a pointer.
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{SessionID: "keyboard", Trigger: "input", Settings: cfg}, true)
	tt := ui.NewTester(v.render, 480, 420)
	tt.Type("hello")
	for range 10 {
		tt.Key(0, ui.KeyTab)
		if tt.Focused("复制原文") {
			tt.Key(0, ui.KeyEnter)
			if tt.Clipboard() != "hello" {
				t.Fatal("keyboard copy did not use the source")
			}
			return
		}
	}
	t.Fatal("source copy not reachable by Tab")
}

func TestComposerActionsWithoutHover(t *testing.T) {
	// Touch-only devices need a visible way to copy a submitted source.
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{SessionID: "touch", Trigger: "selection", Text: "hello", Settings: cfg}, false)
	tt := ui.NewTester(v.render, 480, 420)
	tt.SetPreferences(ui.Preferences{NoHover: true})
	if err := tt.Click("复制原文"); err != nil || tt.Clipboard() != "hello" {
		t.Fatalf("copy without hover: %v, clipboard=%q", err, tt.Clipboard())
	}
}

func TestBubbleViewClickTranslate(t *testing.T) {
	// Mouse submission must use the latest edit, even after a previous translation.
	cfg := testBubbleConfig()
	var runs []RunReq
	v := newBubbleView(1, cfg, bubbleViewActions{run: func(req RunReq) { runs = append(runs, req) }})
	v.applyState(BubbleState{SessionID: "session", Trigger: "input", Settings: cfg}, true)
	tt := ui.NewTester(v.render, 480, 420)
	tt.Type("hello")
	tt.Key(0, ui.KeyEnter)
	tt.Type(" world")
	if err := tt.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || runs[1].Text != "hello world" || runs[1].SessionID != "session" {
		t.Fatalf("click submit = %+v", runs)
	}
}

func TestBubbleViewComposerSubmitAndClear(t *testing.T) {
	var runs []RunReq
	var canceled []int64
	var closed bool

	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{
		run:    func(req RunReq) { runs = append(runs, req) },
		cancel: func(_ string, rev int64) { canceled = append(canceled, rev) },
		close:  func(_ string, _, _ int64) bool { closed = true; return true },
	})
	v.applyState(BubbleState{
		ID:         1,
		Generation: 1,
		SessionID:  "sess-1",
		ShowID:     1,
		Revision:   0,
		Trigger:    "input",
		SourceLang: "auto",
		TargetLang: "zh-HANS",
		Settings:   cfg,
	}, true)

	tt := ui.NewTester(v.render, 480, 420)
	tt.Type("hello")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("world")
	if len(runs) != 0 {
		t.Fatalf("Shift+Enter submitted unexpectedly: %+v", runs)
	}
	tt.Key(0, ui.KeyEnter)
	if len(runs) != 1 || runs[0].Text != "hello\nworld" || runs[0].SessionID != "sess-1" {
		t.Fatalf("Enter submit = %+v, want text hello\\nworld", runs)
	}

	if err := tt.Click("复制原文"); err != nil {
		t.Fatalf("Click 复制原文: %v", err)
	}
	if got := tt.Clipboard(); got != "hello\nworld" {
		t.Fatalf("clipboard = %q, want %q", got, "hello\nworld")
	}

	if err := tt.Click("清空"); err != nil {
		t.Fatalf("Click 清空: %v", err)
	}
	if len(canceled) != 1 || v.composerText.Peek() != "" {
		t.Fatalf("clear failed: canceled=%v text=%q", canceled, v.composerText.Peek())
	}

	tt.Key(0, ui.KeyEscape)
	if !closed {
		t.Fatal("Escape did not invoke close")
	}
}

func TestBubbleCopyFailureShowsUserMessage(t *testing.T) {
	// The copy toast used to expose MyGo's clipboard error verbatim.
	const raw = "mygo: cannot write pasteboard items"
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{
		copyText: func(string) error {
			return usermessage.Explain(errors.New(raw), "请稍后重试")
		},
	})
	v.applyState(BubbleState{
		ID: 1, Generation: 1, SessionID: "copy-failure", ShowID: 1,
		Trigger: "selection", Text: "hello", Settings: cfg,
	}, true)
	tt := ui.NewTester(v.render, 480, 420)
	if err := tt.Click("复制原文"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("复制失败：请稍后重试") || tt.HasText(raw) || tt.HasText("已复制原文") {
		t.Fatalf("copy failure toast = %v", tt.Texts())
	}
}

func TestBubbleViewInputErrorKeepsSourceAndAllowsResubmit(t *testing.T) {
	// Cleanup failures belong to the input and should be visible even before choosing services.
	cfg := testBubbleConfig()
	var runs []RunReq
	v := newBubbleView(1, cfg, bubbleViewActions{
		run: func(req RunReq) { runs = append(runs, req) },
	})
	v.applyState(BubbleState{
		ID: 1, Generation: 1, SessionID: "invalid-selection", ShowID: 1,
		ReqID: "invalid-source", Trigger: "selection", Text: "---", Settings: cfg,
	}, true)
	tt := ui.NewTester(v.render, 480, 420)
	message := translate.UserMessage(translate.ErrEmptySource)
	v.applyMeta(RunMetaMsg{ReqID: "invalid-source", InputError: message})
	tt.Frame()
	if !tt.HasText(message) || v.composerText.Peek() != "---" || len(v.showingServices()) != 0 ||
		tt.HasText("没有可用的翻译服务") {
		t.Fatalf("validation should show a single input error and keep the source: %v", tt.Texts())
	}

	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("review")
	tt.Key(0, ui.KeyEnter)
	if len(runs) != 1 || runs[0].Text != "review" {
		t.Fatalf("edited source was not submitted: %+v", runs)
	}
	v.applyMeta(RunMetaMsg{ReqID: "invalid-source", InputError: message})
	v.applyMeta(RunMetaMsg{ReqID: runs[0].ReqID, Services: []string{"google"}})
	v.applyResult(TranslationUpdateMsg{ReqID: runs[0].ReqID, Service: "google", Text: "审查"})
	tt.Frame()
	if tt.HasText(message) || !tt.HasText("审查") {
		t.Fatalf("a previous input error affected the new result: %v", tt.Texts())
	}
}

func TestBubbleCopyAfterDisablingLastNamingFormat(t *testing.T) {
	// Removing the last format from an open bubble must leave the translation copyable.
	const result = "User name!"
	cfg := testBubbleConfig()
	cfg.Translation.CopyFormats = []string{"lowerCamel"}
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{ID: 1, Generation: 1, SessionID: "plain-copy", ShowID: 1,
		ReqID: "req", Trigger: "selection", Text: "用户名", TargetLang: "en", Settings: cfg}, false)
	v.applyMeta(RunMetaMsg{ReqID: "req", TargetLang: "en", Services: []string{"google"}})
	v.applyResult(TranslationUpdateMsg{ReqID: "req", Service: "google", Text: result})
	tt := ui.NewTester(v.render, 480, 560)
	if !tt.HasText("aB") {
		t.Fatal("missing enabled lowerCamel format")
	}
	cfg.Translation.CopyFormats = []string{}
	v.ApplySettings(cfg)
	tt.Frame()
	if tt.HasText("aB") {
		t.Fatal("disabled lowerCamel format still visible")
	}
	if err := tt.Click("复制 Google"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != result {
		t.Fatalf("clipboard = %q, want %q", got, result)
	}
}

func TestBubbleHeaderOpensSettings(t *testing.T) {
	var openedSettings int
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{
		openSettings:        func() { openedSettings++ },
		openServiceSettings: func() { t.Error("header opened translation service settings") },
	})
	v.applyState(BubbleState{Trigger: "input", Settings: cfg}, true)
	tt := ui.NewTester(v.render, 480, 240)

	// The header opens regular settings even when there is no translation result.
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("Click 设置: %v", err)
	}
	if openedSettings != 1 {
		t.Fatalf("settings opened %d times after click, want 1", openedSettings)
	}
	tt.Key(0, ui.KeySpace)
	if openedSettings != 2 {
		t.Fatalf("settings opened %d times after Space, want 2", openedSettings)
	}
}

func TestBubbleViewStreamingErrorRetryAndNamingChips(t *testing.T) {
	var runs []RunReq
	var openedServices int

	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{
		run:                 func(req RunReq) { runs = append(runs, req) },
		openSettings:        func() { t.Error("service link opened regular settings") },
		openServiceSettings: func() { openedServices++ },
	})
	v.applyState(BubbleState{
		ID:         1,
		Generation: 1,
		SessionID:  "sess-1",
		ShowID:     1,
		Revision:   0,
		ReqID:      "req-1",
		Trigger:    "selection",
		Text:       "用户名",
		SourceLang: "auto",
		TargetLang: "en",
		Settings:   cfg,
	}, false)

	tt := ui.NewTester(v.render, 480, 560)
	v.applyMeta(RunMetaMsg{
		ReqID:      "req-1",
		SourceLang: "auto",
		TargetLang: "en",
		Services:   []string{"google", "baidu"},
	})
	v.applyResult(TranslationUpdateMsg{
		ReqID:        "req-1",
		Service:      "google",
		Text:         "user",
		DetectedLang: "zh-HANS",
		Streaming:    true,
	})
	tt.Frame()
	if !tt.HasText("生成中") {
		t.Fatal("expected streaming badge while Streaming=true")
	}
	if tt.HasText("aB") {
		t.Fatal("naming chips rendered prematurely while streaming")
	}
	if err := tt.Click("复制原文"); err != nil || tt.Clipboard() != "用户名" {
		t.Fatalf("copy source while streaming: %v, clipboard=%q", err, tt.Clipboard())
	}
	if err := tt.Click("复制 Google"); err != nil || tt.Clipboard() != "用户名" {
		t.Fatalf("streaming result overwrote clipboard: %v, clipboard=%q", err, tt.Clipboard())
	}

	v.applyResult(TranslationUpdateMsg{
		ReqID:        "req-1",
		Service:      "google",
		Text:         "user name",
		DetectedLang: "zh-HANS",
		Streaming:    false,
	})
	v.applyResult(TranslationUpdateMsg{
		ReqID:   "req-1",
		Service: "baidu",
		Err:     "请先在设置中配置密钥",
	})
	tt.Frame()

	if !tt.HasText("自动 · 中文（简体）") {
		t.Fatalf("missing detected badge, texts=%v", tt.Texts())
	}
	if err := tt.Click("aB"); err != nil {
		t.Fatalf("Click chip: %v", err)
	}
	if got := tt.Clipboard(); got != "userName" {
		t.Fatalf("clipboard = %q, want userName", got)
	}

	if err := tt.Click("折叠 Google"); err != nil {
		t.Fatalf("collapse Google: %v", err)
	}
	if tt.HasText("user name") {
		t.Fatal("collapsed Google card body still visible")
	}
	if err := tt.Click("展开 Google"); err != nil {
		t.Fatalf("expand Google: %v", err)
	}
	if !tt.HasText("user name") {
		t.Fatal("expanded Google card body missing")
	}

	if err := tt.Click("配置翻译服务"); err != nil {
		t.Fatalf("Click 配置翻译服务: %v", err)
	}
	if openedServices != 1 {
		t.Fatalf("service settings opened %d times, want 1", openedServices)
	}

	if err := tt.Click("重试"); err != nil {
		t.Fatalf("Click 重试: %v", err)
	}
	if len(runs) != 1 || runs[0].Service != "baidu" {
		t.Fatalf("retry run = %+v, want baidu", runs)
	}
	if v.cards["baidu"] == nil || !v.cards["baidu"].Loading {
		t.Fatal("expected loading state after retry")
	}
	// Retrying one card must preserve its completed peer and reject old updates
	// that were queued before the retry acquired a new request identity.
	v.applyMeta(RunMetaMsg{ReqID: "req-1", Services: []string{"google", "baidu"}})
	v.applyResult(TranslationUpdateMsg{ReqID: "req-1", Service: "baidu", Text: "stale"})
	tt.Frame()
	if !tt.HasText("user name") || tt.HasText("stale") || !v.cards["baidu"].Loading {
		t.Fatal("retry lost its peer or accepted an old response")
	}
	v.applyMeta(RunMetaMsg{ReqID: runs[0].ReqID, Services: []string{"google", "baidu"}})
	v.applyResult(TranslationUpdateMsg{ReqID: runs[0].ReqID, Service: "baidu", Text: "new result"})
	v.onPresented(BubblePresentedMsg{SessionID: v.sessionID, ShowID: v.showID + 1, Revision: v.revision})
	tt.Frame()
	if !tt.HasText("user name") || !tt.HasText("new result") {
		t.Fatal("refocusing failed to retain both rendered results")
	}
}

func TestBubbleViewLanguageMenuAndSwap(t *testing.T) {
	var runs []RunReq

	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{
		run: func(req RunReq) { runs = append(runs, req) },
	})
	v.applyState(BubbleState{
		ID:         1,
		Generation: 1,
		SessionID:  "sess-1",
		ShowID:     1,
		Revision:   0,
		ReqID:      "req-1",
		Trigger:    "selection",
		Text:       "hello",
		SourceLang: "auto",
		TargetLang: "zh-HANS",
		Settings:   cfg,
	}, false)

	tt := ui.NewTester(v.render, 480, 160)
	swap, ok := tt.Find("交换语言")
	if !ok || swap.H <= 0 {
		t.Fatal("swap button should be visible between source and target")
	}
	tt.ClickAt(ui.Point{X: swap.X + swap.W/2, Y: swap.Y + swap.H/2})
	if len(runs) != 0 {
		t.Fatalf("swap ran while source was auto with no detection: %+v", runs)
	}

	if err := tt.Click("源语言"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("英语"); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].SourceLang != "en" || runs[0].TargetLang != "zh-HANS" {
		t.Fatalf("after choosing source=en runs=%+v", runs)
	}

	if err := tt.Click("交换语言"); err != nil {
		t.Fatalf("Click 交换语言: %v", err)
	}
	if len(runs) != 2 || runs[1].SourceLang != "zh-HANS" || runs[1].TargetLang != "en" {
		t.Fatalf("after swap runs=%+v", runs)
	}
}

func TestBubbleViewOCRPin(t *testing.T) {
	var pinnedCalls []bool
	var startOCRCalled int
	var closed bool

	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{
		setPinned: func(_ string, _ int64, pinned bool) bool { pinnedCalls = append(pinnedCalls, pinned); return true },
		startOCR:  func(string) { startOCRCalled++ },
		close:     func(_ string, _, _ int64) bool { closed = true; return true },
	})
	v.applyState(BubbleState{
		ID:         1,
		Generation: 1,
		SessionID:  "sess-ocr",
		ShowID:     1,
		Revision:   -1,
		Trigger:    "ocr",
		Phase:      "recognizing",
		Settings:   cfg,
	}, false)

	tt := ui.NewTester(v.render, 480, 420)
	if !tt.HasText("正在识别文字…") {
		t.Fatal("missing recognizing banner")
	}
	if err := tt.Click("钉住"); err != nil {
		t.Fatalf("Click 钉住: %v", err)
	}
	if len(pinnedCalls) != 0 {
		t.Fatalf("pin allowed while recognizing: %v", pinnedCalls)
	}
	if err := tt.Click("取消识别"); err != nil {
		t.Fatalf("Click 取消识别: %v", err)
	}
	if !closed {
		t.Fatal("cancel OCR did not close bubble")
	}

	// OCR completion replaces progress within the same presentation.
	v.applyState(BubbleState{
		ID:         1,
		Generation: 2,
		SessionID:  "sess-ocr-2",
		ShowID:     2,
		Revision:   -1,
		Trigger:    "ocr",
		Phase:      "recognizing",
		Settings:   cfg,
	}, false)
	v.applyState(BubbleState{
		ID:         1,
		Generation: 2,
		SessionID:  "sess-ocr-2",
		ShowID:     2,
		Revision:   -1,
		Trigger:    "ocr",
		Text:       "recognized",
		Settings:   cfg,
	}, false)
	tt.Frame()
	if !tt.HasText("识别文字可直接修改，按 Enter 重新翻译") {
		t.Fatal("missing OCR hint banner")
	}
	if err := tt.Click("重新框选"); err != nil {
		t.Fatalf("Click 重新框选: %v", err)
	}
	if startOCRCalled != 1 {
		t.Fatalf("startOCRCalled = %d, want 1", startOCRCalled)
	}

	if err := tt.Click("钉住"); err != nil {
		t.Fatalf("Click 钉住 after OCR: %v", err)
	}
	if len(pinnedCalls) != 1 || !pinnedCalls[0] {
		t.Fatalf("pinnedCalls = %v, want [true]", pinnedCalls)
	}
}

func TestBubbleOCRTextWaitsForSubmission(t *testing.T) {
	// A recognized draft must stay editable until submitted. Enter used to copy and close.
	for _, tc := range []struct {
		name               string
		early, edit, click bool
	}{
		{name: "Enter"},
		{name: "Enter after immediate recognition", early: true},
		{name: "edit then Enter", edit: true},
		{name: "copy then click", click: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testBubbleConfig()
			m := NewManager(nil, Actions{})
			w := &mygo.Window{}
			b := &bubble{win: w}
			m.byID[1] = b
			b.replaceContent(cfg, TriggerOCRText, "", "recognizing", "", nil)
			b.present()
			defer b.stopWork()
			var runs []RunReq
			v := newBubbleView(1, cfg, bubbleViewActions{
				run: func(req RunReq) {
					if _, ok := m.StartRun(w, req); !ok {
						t.Fatal("manager rejected manual OCR translation")
					}
					runs = append(runs, req)
				},
				close: func(string, int64, int64) bool { t.Fatal("submission closed the bubble"); return false },
			})
			v.applyState(m.state(b, cfg), focusComposerOnShow(b.trigger))
			var tt *ui.Tester
			if !tc.early {
				tt = ui.NewTester(v.render, 480, 420)
				tt.Key(0, ui.KeyEnter)
			}
			if !m.CompleteCapture(cfg, Shown{Win: w, ReqID: b.sessionID}, "first", TaskStatus{}) {
				t.Fatal("capture rejected")
			}
			v.applyState(m.state(b, cfg), false)
			if tc.early {
				tt = ui.NewTester(v.render, 480, 420)
			} else {
				tt.Frame()
			}
			if !tt.Focused("要翻译的原文") || tt.HasText("Google") || len(runs) != 0 {
				t.Fatalf("expected focused draft, got %v, runs=%v", tt.Texts(), runs)
			}
			want := "first"
			if tc.edit {
				tt.Key(0, ui.KeyEnd)
				tt.Key(ui.Shift, ui.KeyEnter)
				tt.Type("second")
				want += "\nsecond"
			}
			if tc.click {
				if err := tt.Click("复制原文"); err != nil || tt.Clipboard() != want || len(runs) != 0 {
					t.Fatalf("copy draft: err=%v, clipboard=%q, runs=%v", err, tt.Clipboard(), runs)
				}
			}
			tt.SetClipboard("previous")
			if tc.click {
				if err := tt.Click("翻译"); err != nil {
					t.Fatal(err)
				}
			} else {
				tt.Key(0, ui.KeyEnter)
			}
			if len(runs) != 1 || runs[0].Text != want || tt.Clipboard() != "previous" {
				t.Fatalf("runs=%v, clipboard=%q", runs, tt.Clipboard())
			}
			v.applyResult(TranslationUpdateMsg{ReqID: runs[0].ReqID, Service: "google", Text: "第一"})
			tt.Frame()
			if !tt.HasText("第一") {
				t.Fatalf("missing translation: %v", tt.Texts())
			}
		})
	}
}

func TestBubbleOCRDraftLanguageChanges(t *testing.T) {
	// Changing the direction used to send recognized text before explicit submission.
	cfg := testBubbleConfig()
	var runs []RunReq
	view := newBubbleView(1, cfg, bubbleViewActions{run: func(req RunReq) { runs = append(runs, req) }})
	view.applyState(BubbleState{
		SessionID: "draft", Trigger: TriggerOCRText, Text: "bonjour", TargetLang: "zh-HANS", Settings: cfg,
	}, true)
	tester := ui.NewTester(view.render, 480, 420)
	choose := func(label, language string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		if err := tester.ChooseMenuItem(language); err != nil {
			t.Fatal(err)
		}
	}
	choose("源语言", "英语")
	choose("目标语言", "法语")
	if err := tester.Click("交换语言"); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 0 {
		t.Fatalf("language changes submitted the draft: %+v", runs)
	}
	if err := tester.Click("要翻译的原文"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnter)
	if len(runs) != 1 || runs[0].Text != "bonjour" || runs[0].SourceLang != "fr" || runs[0].TargetLang != "en" {
		t.Fatalf("first submission: %+v", runs)
	}
	choose("目标语言", "日语")
	if len(runs) != 2 || runs[1].SourceLang != "fr" || runs[1].TargetLang != "ja" {
		t.Fatalf("retranslation: %+v", runs)
	}
}

func TestBubbleOCRCopyShortcuts(t *testing.T) {
	// Copy with just a caret used to do nothing. A selection still belongs to the editor.
	cfg := testBubbleConfig()
	var tt *ui.Tester
	var closed []string
	v := newBubbleView(1, cfg, bubbleViewActions{
		run: func(RunReq) { t.Fatal("copy submitted a translation") },
		close: func(string, int64, int64) bool {
			closed = append(closed, tt.Clipboard())
			return true
		},
	})
	v.applyState(BubbleState{SessionID: "draft", Trigger: TriggerOCRText, Text: "  原文", Settings: cfg}, true)
	tt = ui.NewTester(v.render, 480, 420)
	tt.Key(0, ui.KeyEnd)
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("新字")
	const want = "  原文\n新字"
	// macOS can deliver Cmd+C through the Edit menu.
	checkCopy := func(expected string) {
		t.Helper()
		tt.SetClipboard("previous")
		tt.Key(ui.Cmd, ui.KeyC)
		if tt.Clipboard() != expected || len(closed) != 0 {
			t.Fatalf("copy key: %q, closed=%v", tt.Clipboard(), closed)
		}
		tt.SetClipboard("previous")
		tt.Command("copy")
		if tt.Clipboard() != expected || len(closed) != 0 {
			t.Fatalf("copy command: %q, closed=%v", tt.Clipboard(), closed)
		}
	}
	checkCopy(want)
	tt.Key(ui.Shift, ui.KeyLeft)
	checkCopy("字")
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if len(closed) != 1 || closed[0] != want {
		t.Fatalf("clipboard at close: %q", closed)
	}
}

func TestBubbleOCRCopyAndCloseFailure(t *testing.T) {
	// Closing before a successful clipboard write would discard the corrected draft.
	cfg := testBubbleConfig()
	var closed, writes int
	v := newBubbleView(1, cfg, bubbleViewActions{
		copyText: func(string) error {
			writes++
			return usermessage.Explain(errors.New("clipboard unavailable"), "请稍后重试")
		},
		close: func(string, int64, int64) bool { closed++; return true },
	})
	v.applyState(BubbleState{SessionID: "draft", Trigger: TriggerOCRText, Text: "原文", Settings: cfg}, true)
	tt := ui.NewTester(v.render, 480, 420)
	tt.Key(ui.Cmd, ui.KeyEnter)
	if writes != 1 || closed != 0 || !tt.Focused("要翻译的原文") || !tt.HasText("复制失败：请稍后重试") {
		t.Fatalf("writes=%d closed=%d texts=%v", writes, closed, tt.Texts())
	}
}

func TestBubbleOCRCopyShortcutScope(t *testing.T) {
	// Incomplete input and other entry points must not overwrite the clipboard.
	cfg := testBubbleConfig()
	for _, tc := range []struct {
		name, trigger, text, phase string
		composing                  bool
	}{
		{name: "recognizing", trigger: TriggerOCRText, phase: "recognizing"},
		{name: "blank", trigger: TriggerOCRText, text: "  "},
		{name: "composing", trigger: TriggerOCRText, text: "草稿", composing: true},
		{name: "translation", trigger: "ocr", text: "hello"},
		{name: "panel", trigger: "input", text: "hello"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newBubbleView(1, cfg, bubbleViewActions{
				close: func(string, int64, int64) bool { t.Fatal("unexpected close"); return false },
				run:   func(RunReq) { t.Fatal("unexpected translation") },
			})
			v.applyState(BubbleState{SessionID: "scope", Trigger: tc.trigger, Text: tc.text, Phase: tc.phase, Settings: cfg}, true)
			tt := ui.NewTester(v.render, 480, 420)
			tt.SetClipboard("previous")
			for _, key := range []ui.Key{ui.KeyC, ui.KeyEnter} {
				if tc.composing {
					tt.Compose("han", 3)
				}
				tt.Key(ui.Cmd, key)
				if tt.Clipboard() != "previous" {
					t.Fatalf("key=%v, clipboard=%q", key, tt.Clipboard())
				}
			}
		})
	}
}

func TestBubbleScreenshotManualCorrectionAfterEmptyCapture(t *testing.T) {
	// A failed capture used to keep showing its error after the user supplied usable text.
	for _, trigger := range []string{"ocr", TriggerOCRText} {
		t.Run(trigger, func(t *testing.T) {
			cfg := testBubbleConfig()
			var runs []RunReq
			var retry string
			v := newBubbleView(1, cfg, bubbleViewActions{
				run:      func(req RunReq) { runs = append(runs, req) },
				startOCR: func(action string) { retry = action },
			})
			const message = "未识别到文字，请框选包含文字的区域"
			v.applyState(BubbleState{
				Generation: 1, SessionID: "empty-capture", ShowID: 1, Revision: -1,
				Trigger: trigger, Phase: PhaseScreenshotRetry, Message: message, Settings: cfg,
			}, false)
			tt := ui.NewTester(v.render, 480, 420)
			if err := tt.Click("要翻译的原文"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEnter)
			if len(runs) != 0 || !tt.HasText(message) {
				t.Fatal("empty submission lost its recovery message or started translation")
			}
			tt.Type("corrected")
			if tt.HasText(message) {
				t.Fatalf("manual correction kept the capture error: %v", tt.Texts())
			}
			tt.Key(0, ui.KeyEnter)
			if len(runs) != 1 || runs[0].Text != "corrected" {
				t.Fatalf("runs=%v", runs)
			}
			if err := tt.Click("重新框选"); err != nil || retry != trigger {
				t.Fatalf("retry = %q, error = %v", retry, err)
			}
		})
	}
}

func TestBubbleOffersScreenshotForRecoverableSelectionFailure(t *testing.T) {
	// Editing and submitting manually must not carry over the prior capture action.
	cfg := testBubbleConfig()
	var started int
	v := newBubbleView(1, cfg, bubbleViewActions{startOCR: func(string) { started++ }})
	v.applyState(BubbleState{
		SessionID: "blocked", ReqID: "blocked", Trigger: "selection",
		Phase: PhaseScreenshotRetry, Message: "无法安全备份剪贴板，已取消操作",
		Settings: cfg,
	}, false)
	tt := ui.NewTester(v.render, 480, 420)
	if err := tt.Click("截图翻译"); err != nil || started != 1 {
		t.Fatalf("screenshot action: calls=%d err=%v", started, err)
	}
	if err := tt.Click("要翻译的原文"); err != nil {
		t.Fatal(err)
	}
	tt.Type("example")
	tt.Key(0, ui.KeyEnter)
	v.applyMeta(RunMetaMsg{ReqID: v.reqID, InputError: "原文过长，请分次提交"})
	tt.Frame()
	if _, found := tt.Find("截图翻译"); found {
		t.Fatal("manual input error kept the old screenshot action")
	}

	v.applyState(BubbleState{
		Generation: 1, SessionID: "permission", Trigger: "ocr", Phase: "error",
		Message: "请在系统设置中允许 Sotto 录制屏幕", Settings: cfg,
	}, false)
	tt.Frame()
	if _, found := tt.Find("重新框选"); found {
		t.Fatal("screen recording permission error offered to select a new region")
	}
}

func TestBubbleViewComposerStaysPutWhileEditingAndSubmitting(t *testing.T) {
	var runs []RunReq
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{
		run: func(req RunReq) { runs = append(runs, req) },
	})
	v.applyState(BubbleState{
		ID: 1, Generation: 1, SessionID: "sess-focus", ShowID: 1,
		ReqID: "req-focus", Trigger: "selection", Text: "hello",
		SourceLang: "auto", TargetLang: "zh-HANS", Settings: cfg,
	}, false)
	v.applyMeta(RunMetaMsg{ReqID: "req-focus", Services: []string{"google"}})
	v.applyResult(TranslationUpdateMsg{ReqID: "req-focus", Service: "google", Text: "你好", DetectedLang: "en"})

	tt := ui.NewTester(v.render, 480, 560)
	const dirtyBanner = "原文已修改，按 Enter 重新翻译"
	// Showing the edit hint above the editor used to move it as the user typed.
	before := bubbleScrollInputRect(t, tt)
	if got := v.statusMessage(); got != "" {
		t.Fatalf("initial banner = %q, want none", got)
	}
	if err := tt.Click("要翻译的原文"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyRight)
	tt.Type("X")
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText(dirtyBanner) {
		t.Errorf("dirty banner missing after edit, texts=%v", tt.Texts())
	}
	if edited := bubbleScrollInputRect(t, tt); edited != before {
		t.Errorf("edit moved the composer from %+v to %+v", before, edited)
	}
	tt.Type("Y")
	if v.composerText.Peek() != "hXYello" || !tt.Focused("要翻译的原文") {
		t.Errorf("editing across banner: text=%q focused=%v, want hXYello and true", v.composerText.Peek(), tt.Focused("要翻译的原文"))
	}
	tt.Key(0, ui.KeyEnter)
	for range 3 {
		tt.Frame()
	}
	if len(runs) != 1 || runs[0].Text != "hXYello" || runs[0].Service != "" {
		t.Errorf("submit after editing = %+v, want one full run for hXYello", runs)
	}
	if tt.HasText(dirtyBanner) {
		t.Error("dirty banner remained after submit")
	}
	if !tt.Focused("要翻译的原文") {
		t.Error("composer lost focus when submit removed the dirty banner")
	}
	if submitted := bubbleScrollInputRect(t, tt); submitted != before {
		t.Errorf("submit moved the composer from %+v to %+v", before, submitted)
	}
}

func TestBubbleEditingReplacesContextHintWithoutMovingComposer(t *testing.T) {
	for _, tc := range []struct {
		name, trigger, message, hint string
	}{
		{name: "OCR", trigger: "ocr", hint: "识别文字可直接修改，按 Enter 重新翻译"},
		{
			name: "clipboard", trigger: "selection",
			message: "剪贴板未恢复，已保留较新的剪贴板内容", hint: "剪贴板未恢复，已保留较新的剪贴板内容",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testBubbleConfig()
			v := newBubbleView(1, cfg, bubbleViewActions{})
			v.applyState(BubbleState{
				SessionID: "editing", Trigger: tc.trigger, Message: tc.message, Text: "original", Settings: cfg,
			}, true)
			tt := ui.NewTester(v.render, 480, 300)
			before := bubbleScrollInputRect(t, tt)
			if !tt.HasText(tc.hint) {
				t.Fatalf("initial hint is missing: %v", tt.Texts())
			}
			// OCR showed both hints at once, and submitting a clipboard warning moved the editor.
			tt.Type("text")
			if tt.HasText(tc.hint) || !tt.HasText("原文已修改，按 Enter 重新翻译") {
				t.Fatalf("edit did not replace the initial hint: %v", tt.Texts())
			}
			if tc.trigger == "ocr" && !tt.HasText("重新框选") {
				t.Fatal("editing hid the OCR action")
			}
			if edited := bubbleScrollInputRect(t, tt); edited != before {
				t.Fatalf("editing moved the composer from %+v to %+v", before, edited)
			}
			tt.Key(0, ui.KeyEnter)
			if submitted := bubbleScrollInputRect(t, tt); submitted != before {
				t.Fatalf("submitting moved the composer from %+v to %+v", before, submitted)
			}
		})
	}
}

func TestBubbleViewResubmitKeepsHeightUntilRunFinishes(t *testing.T) {
	for _, dictionaryOnly := range []bool{false, true} {
		name := "shorter translation"
		if dictionaryOnly {
			name = "dictionary miss"
		}
		t.Run(name, func(t *testing.T) {
			cfg := testBubbleConfig()
			service := "google"
			if dictionaryOnly {
				service = "dictionary"
			}
			cfg.Services = cfg.Services.WithEnabled(service)
			cfg.Services = cfg.Services.Reorder(cfg.Services.EnabledIDs()...)
			var runs []RunReq
			var heights []int
			height := 240
			v := newBubbleView(1, cfg, bubbleViewActions{
				run: func(req RunReq) { runs = append(runs, req) },
				onHeightMeasured: func(m bubbleHeightMeasurement) {
					height = m.targetHeight(height, bubbleMaxHeight)
					heights = append(heights, height)
				},
			})
			v.applyState(BubbleState{
				SessionID: "input", ReqID: "old", Trigger: "input", Text: "hello", Settings: cfg,
			}, true)
			old := TranslationUpdateMsg{ReqID: "old", Service: service, Text: strings.Repeat("Previous result\n", 14)}
			if dictionaryOnly {
				entry := &translate.DictionaryEntry{
					Word: "hello", Definitions: []translate.Definition{{Text: old.Text}},
				}
				old.Dictionary = entry
			}
			v.applyResult(old)
			tt := ui.NewTester(v.render, 480, float32(height))
			settle := func() {
				for range 4 {
					tt.Frame()
					tt.Resize(float32(480), float32(height))
				}
			}
			settle()
			before := height
			if before < 300 {
				t.Fatalf("fixture did not size to the long result: %v", heights)
			}
			heights = nil

			// The short loading layout used to collapse a window with long results.
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("world")
			tt.Key(0, ui.KeyEnter)
			settle()
			tt.Key(0, ui.KeyEnter)
			if len(runs) != 2 || runs[1].Text != "world" {
				t.Fatalf("expected two submissions for the edited query, got %+v", runs)
			}
			current := runs[1].ReqID
			v.finishRun(runs[0].ReqID)
			v.applyMeta(RunMetaMsg{ReqID: current, Services: cfg.Services.EnabledIDs()})
			settle()
			if !tt.Focused("要翻译的原文") {
				t.Fatal("refresh lost composer focus")
			}
			if tt.HasText(old.Text) {
				t.Fatal("the previous result remained visible in the new query")
			}
			if !dictionaryOnly {
				msg := TranslationUpdateMsg{ReqID: current, Service: service, Text: "新译文", Streaming: true}
				v.applyResult(msg)
				settle()
				msg.Streaming = false
				v.applyResult(msg)
				settle()
				if !tt.HasText(msg.Text) {
					t.Fatal("the new translation did not appear")
				}
			}
			for _, pending := range heights {
				if pending != before {
					t.Fatalf("refresh resized the panel before completion: %d → %v", before, heights)
				}
			}

			// A dictionary miss completes without a result update.
			v.finishRun(current)
			settle()
			if height >= before {
				t.Fatalf("refresh did not fit its final content: %d → %v", before, heights)
			}
		})
	}
}

func TestBubbleViewRetryUsesCurrentComposer(t *testing.T) {
	for _, tc := range []struct {
		name    string
		edit    bool
		text    string
		service string
	}{
		{name: "unchanged retries one service", text: "A", service: "google"},
		{name: "edited starts all services", edit: true, text: "B"},
		// Whole-document prompts preserve indentation, so whitespace edits also invalidate other cards.
		{name: "indentation starts all services", edit: true, text: "  A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var runs []RunReq
			cfg := testBubbleConfig()
			v := newBubbleView(1, cfg, bubbleViewActions{
				run: func(req RunReq) { runs = append(runs, req) },
			})
			v.applyState(BubbleState{
				ID: 1, Generation: 1, SessionID: "sess-retry", ShowID: 1,
				ReqID: "req-retry", Trigger: "selection", Text: "A",
				SourceLang: "auto", TargetLang: "zh-HANS", Settings: cfg,
			}, false)
			v.applyMeta(RunMetaMsg{ReqID: "req-retry", Services: []string{"google", "baidu"}})
			v.applyResult(TranslationUpdateMsg{ReqID: "req-retry", Service: "google", Err: "网络连接失败"})
			v.applyResult(TranslationUpdateMsg{ReqID: "req-retry", Service: "baidu", Text: "百度译文"})
			tt := ui.NewTester(v.render, 480, 760)
			if tc.edit {
				if err := tt.Click("要翻译的原文"); err != nil {
					t.Fatal(err)
				}
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type(tc.text)
				if !v.isDirty() {
					t.Fatalf("edit to %q did not invalidate the submitted text", tc.text)
				}
			}
			if err := tt.Click("重试"); err != nil {
				t.Fatal(err)
			}
			if len(runs) != 1 {
				t.Fatalf("retry runs = %+v, want exactly one", runs)
			}
			if runs[0].Text != tc.text || runs[0].Service != tc.service {
				t.Errorf("retry = %+v, want text=%q service=%q", runs[0], tc.text, tc.service)
			}
			if !tc.edit && !tt.HasText("百度译文") {
				t.Error("single-service retry removed the other service's result")
			}
		})
	}
}

func TestBubbleViewKeyboardEmptyCancelsAndRejectsLateResult(t *testing.T) {
	type cancellation struct {
		session string
		rev     int64
	}
	var canceled []cancellation
	var runs []RunReq
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{
		run: func(req RunReq) { runs = append(runs, req) },
		cancel: func(session string, rev int64) {
			canceled = append(canceled, cancellation{session, rev})
		},
	})
	v.applyState(BubbleState{
		ID: 1, Generation: 1, SessionID: "sess-empty", ShowID: 1,
		ReqID: "req-empty", Trigger: "input", Text: "hello",
		SourceLang: "auto", TargetLang: "zh-HANS", Settings: cfg,
	}, true)
	v.applyMeta(RunMetaMsg{ReqID: "req-empty", Services: []string{"google"}})
	v.applyResult(TranslationUpdateMsg{
		ReqID: "req-empty", Service: "google", Text: "old result", DetectedLang: "en", Streaming: true,
	})
	tt := ui.NewTester(v.render, 480, 420)
	if !tt.HasText("old result") || v.detected != "en" {
		t.Fatal("expected an active streaming result with detected language before clearing")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	if v.composerText.Peek() != "" {
		t.Fatalf("keyboard clear left composer=%q", v.composerText.Peek())
	}
	if len(canceled) != 1 || canceled[0].session != "sess-empty" || canceled[0].rev <= 0 {
		t.Errorf("keyboard clear cancellations = %+v, want one current-session cancellation with a new revision", canceled)
	}
	if v.reqID != "" || len(v.cards) != 0 || v.detected != "" {
		t.Errorf("keyboard clear left reqID=%q cards=%v detected=%q", v.reqID, v.cards, v.detected)
	}
	for range 3 {
		tt.Frame()
	}
	v.applyResult(TranslationUpdateMsg{
		ReqID: "req-empty", Service: "google", Text: "late result", DetectedLang: "en",
	})
	tt.Frame()
	if len(v.cards) != 0 || v.reqID != "" || v.detected != "" || tt.HasText("late result") || tt.HasText("old result") {
		t.Errorf("stale result survived keyboard clear: reqID=%q cards=%v detected=%q texts=%v", v.reqID, v.cards, v.detected, tt.Texts())
	}
	if len(canceled) != 1 || len(runs) != 0 {
		t.Errorf("clear and later frames dispatched cancellations=%+v runs=%+v, want one cancel and no run", canceled, runs)
	}
}

func TestBubbleViewCollapseAnimatesWithConcurrentStream(t *testing.T) {
	var heights []float64
	var animate bool
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{
		onHeightMeasured: func(m bubbleHeightMeasurement) {
			heights = append(heights, m.height)
			animate = m.animate
		},
	})
	v.applyState(BubbleState{
		ID: 1, Generation: 1, SessionID: "sess-collapse", ShowID: 1,
		ReqID: "req-collapse", Trigger: "selection", Text: "hello", Settings: cfg,
	}, false)
	v.applyMeta(RunMetaMsg{ReqID: "req-collapse", Services: []string{"google", "baidu"}})
	translation := strings.Repeat("translation line\n", 20)
	v.applyResult(TranslationUpdateMsg{ReqID: "req-collapse", Service: "google", Text: translation})
	other := TranslationUpdateMsg{ReqID: "req-collapse", Service: "baidu", Text: "Still", Streaming: true}
	v.applyResult(other)
	delivered := false
	tt := ui.NewTester(func() {
		// An unrelated same-line chunk used to cancel the click animation
		// when it arrived before the collapsed layout was measured.
		ui.Watch(v.ui.service["google"].layout.Get, func(l, _ cardLayout) {
			if l.collapsed && !delivered {
				delivered = true
				other.Text += " streaming"
				v.applyResult(other)
			}
		})
		v.render()
	}, 480, 760)
	for range 5 {
		tt.Frame()
	}
	if len(heights) == 0 || !tt.HasText(translation) {
		t.Fatalf("expanded result did not settle: heights=%v", heights)
	}
	expanded := heights[len(heights)-1]
	beforeCollapse := len(heights)
	if err := tt.Click("折叠 Google"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		tt.Frame()
	}
	collapsed := heights[len(heights)-1]
	if !delivered || !tt.HasText(other.Text) {
		t.Fatal("concurrent stream update did not render")
	}
	if tt.HasText(translation) {
		t.Error("collapsed translation remained visible")
	}
	if len(heights) <= beforeCollapse || collapsed >= expanded {
		t.Errorf("collapse height callbacks = %v, want final height below %v", heights, expanded)
	}
	if !animate {
		t.Error("clicking to collapse did not animate the height")
	}
	beforeExpand := len(heights)
	if err := tt.Click("展开 Google"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		tt.Frame()
	}
	if !tt.HasText(translation) {
		t.Error("expanded translation did not return")
	}
	if len(heights) <= beforeExpand || heights[len(heights)-1] != expanded {
		t.Errorf("expand height callbacks = %v, want final height restored to %v", heights, expanded)
	}
	if !animate {
		t.Error("clicking to expand did not animate the height")
	}
}

func TestBubbleViewHeightLimitChangeReportsUnchangedContent(t *testing.T) {
	var heights []float64
	limit := float64(760)
	applied := 240
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{
		onHeightMeasured: func(m bubbleHeightMeasurement) {
			heights = append(heights, m.height)
			applied = bubbleLayoutHeight(m.height, limit)
		},
	})
	v.applyState(BubbleState{
		ID: 1, Generation: 1, SessionID: "sess-limit", ShowID: 1,
		ReqID: "req-limit", Trigger: "selection", Text: "hello", Settings: cfg,
	}, false)
	v.applyMeta(RunMetaMsg{ReqID: "req-limit", Services: []string{"google"}})
	translation := strings.Repeat("translation line\n", 80)
	v.applyResult(TranslationUpdateMsg{ReqID: "req-limit", Service: "google", Text: translation})
	tt := ui.NewTester(v.render, 480, 760)
	for range 5 {
		tt.Frame()
	}
	if len(heights) == 0 || heights[len(heights)-1] <= 760 || applied != 760 {
		t.Fatalf("long translation setup: heights=%v applied=%d, want intrinsic above 760 and applied 760", heights, applied)
	}
	// Keep the viewport and content unchanged so only the window's height limit changes.
	for _, nextLimit := range []float64{400, 760} {
		before := len(heights)
		limit = nextLimit
		v.setMaxHeight(limit)
		for range 5 {
			tt.Frame()
		}
		if len(heights) <= before {
			t.Errorf("limit %v did not trigger a height callback: %v", limit, heights)
		}
		if applied != int(limit) {
			t.Errorf("limit %v applied height = %d, want %d", limit, applied, int(limit))
		}
		if !tt.HasText(translation) {
			t.Errorf("limit %v removed the translation", limit)
		}
	}
}

func TestBubbleViewHeightMeasurementSettled(t *testing.T) {
	var heights []float64
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{
		onHeightMeasured: func(m bubbleHeightMeasurement) { heights = append(heights, m.height) },
	})
	v.applyState(BubbleState{
		ID:         1,
		Generation: 1,
		SessionID:  "sess-h",
		ShowID:     1,
		ReqID:      "req-h",
		Trigger:    "selection",
		Text:       strings.Repeat("word ", 20),
		Settings:   cfg,
	}, false)

	tt := ui.NewTester(v.render, 480, 240)
	tt.Frame()
	tt.Frame()
	if len(heights) != 1 {
		t.Fatalf("heights = %v, want exactly 1 settled measurement", heights)
	}
	tt.Frame()
	if len(heights) != 1 {
		t.Fatalf("extra frame re-triggered height measurement: %v", heights)
	}
}

func TestBubbleViewStreamKeepsReadingPosition(t *testing.T) {
	var heights []float64
	var firstResults int
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{
		onHeightMeasured: func(m bubbleHeightMeasurement) {
			heights = append(heights, m.height)
			if m.firstResult {
				firstResults++
			}
			// Every intermediate resize used to move text in upward-opening bubbles.
			if m.animate {
				t.Errorf("automatic update animated the resize to %v", m.height)
			}
		},
	})
	v.applyState(BubbleState{
		ID: 1, Generation: 1, SessionID: "sess-stream-height", ShowID: 1,
		ReqID: "req-stream-height", Trigger: "selection", Text: "hello", Settings: cfg,
	}, false)
	v.applyMeta(RunMetaMsg{ReqID: "req-stream-height", TargetLang: "zh-HANS", Services: []string{"google"}})
	tt := ui.NewTester(v.render, 480, 420)
	result := TranslationUpdateMsg{
		ReqID: "req-stream-height", Service: "google", Text: "The translation", Streaming: true,
	}
	v.applyResult(result)
	tt.Frame()
	tt.Frame()
	if len(heights) == 0 || firstResults != 1 || !tt.HasText(result.Text) {
		t.Fatalf("first line did not render and produce a height: %v", heights)
	}
	firstHeight := heights[len(heights)-1]
	firstCount := len(heights)
	work := mygo.Rectangle{X: -1200, Y: -100, Width: 1200, Height: 900}
	p := newBubblePlacement(mygo.Display{WorkArea: work}, mygo.Point{X: -600, Y: 700}, besidePoint, 480)
	frame := fitBubbleFrame(mygo.Rectangle{Width: 480, Height: bubbleLayoutHeight(firstHeight, bubbleMaxHeight)}, work, &p, false)
	if frame.Y+frame.Height != p.point.Y-bubbleGap {
		t.Fatalf("first result did not open above the anchor: %+v", frame)
	}
	tt.Resize(float32(frame.Width), float32(frame.Height))

	result.Text += " is streaming."
	v.applyResult(result)
	tt.Frame()
	tt.Frame()
	if len(heights) != firstCount || !tt.HasText(result.Text) {
		t.Fatalf("same-line text resized the bubble or failed to render: %v", heights)
	}
	firstLine, ok := tt.Find(result.Text)
	if !ok {
		t.Fatal("could not locate the first line")
	}

	result.Text += "\nThis is the next line."
	v.applyResult(result)
	tt.Frame()
	tt.Frame()
	if len(heights) != firstCount+1 || heights[len(heights)-1] <= firstHeight || !tt.HasText(result.Text) {
		t.Fatalf("the next line did not render and grow the bubble: %v", heights)
	}
	readX, readY := float32(frame.X)+firstLine.X, float32(frame.Y)+firstLine.Y
	for _, extra := range []int{0, 12} {
		if extra > 0 {
			result.Text += strings.Repeat("\nAnother streamed line.", extra)
			v.applyResult(result)
			tt.Frame()
			tt.Frame()
		}
		frame.Height = bubbleLayoutHeight(heights[len(heights)-1], bubbleMaxHeight)
		frame = fitBubbleFrame(frame, work, &p, true)
		tt.Resize(float32(frame.Width), float32(frame.Height))
		lines, ok := tt.Find(result.Text)
		if !ok || float32(frame.X)+lines.X != readX || float32(frame.Y)+lines.Y != readY {
			t.Fatalf("the first line changed screen position: before=(%v, %v), frame=%+v, text=%+v", readX, readY, frame, lines)
		}
	}
	if frame.Y+frame.Height != work.Y+work.Height-bubbleMargin {
		t.Fatalf("long result did not use the remaining work area: %+v", frame)
	}
	tt.Scroll(ui.Point{X: 470, Y: float32(frame.Height - 10)}, 0, 120)
	if v.scroll.Y() <= 0 {
		t.Fatal("translation overflow could not scroll")
	}

	// Finishing a stream used to shrink the window by its reserved space
	// even when the final chunk had identical text.
	beforeFinish := len(heights)
	result.Streaming = false
	v.applyResult(result)
	tt.Frame()
	tt.Frame()
	if len(heights) != beforeFinish || firstResults != 1 || tt.HasText("生成中") || !tt.HasText(result.Text) {
		t.Fatalf("finishing unchanged text changed height or lost the result: %v", heights)
	}
}

func TestBubbleViewLightDarkThemeFollow(t *testing.T) {
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{
		ID:         1,
		Generation: 1,
		SessionID:  "sess-theme",
		ShowID:     1,
		Trigger:    "input",
		Settings:   cfg,
	}, true)

	tt := ui.NewTester(v.render, 480, 240)
	tt.Frame()
	lightImg := tt.Image()
	gotLight := lightImg.RGBAAt(2, 235)
	if gotLight.R != lightBubblePalette.panel.R || gotLight.G != lightBubblePalette.panel.G || gotLight.B != lightBubblePalette.panel.B {
		t.Fatalf("light panel pixel = %+v, want %+v", gotLight, lightBubblePalette.panel)
	}

	tt.SetDark(true)
	tt.Frame()
	darkImg := tt.Image()
	gotDark := darkImg.RGBAAt(2, 235)
	if gotDark.R != darkBubblePalette.panel.R || gotDark.G != darkBubblePalette.panel.G || gotDark.B != darkBubblePalette.panel.B {
		t.Fatalf("dark panel pixel = %+v, want %+v", gotDark, darkBubblePalette.panel)
	}

	tt.SetDark(false)
	tt.Frame()
	backLight := tt.Image().RGBAAt(2, 235)
	if backLight.R != lightBubblePalette.panel.R || backLight.G != lightBubblePalette.panel.G || backLight.B != lightBubblePalette.panel.B {
		t.Fatalf("reverted light panel pixel = %+v, want %+v", backLight, lightBubblePalette.panel)
	}
}

func TestBubbleSkipsUnknownProvider(t *testing.T) {
	// Unknown providers never publish a result and used to leave a loading card.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("google")
	cfg.Services = append(cfg.Services, config.Service{ID: "retired", Provider: "retired", Enabled: true})
	var run RunReq
	v := newBubbleView(1, cfg, bubbleViewActions{run: func(req RunReq) { run = req }})
	v.applyState(BubbleState{ID: 1, Generation: 1, SessionID: "mixed", ShowID: 1, Trigger: "input", Settings: cfg}, true)
	tt := ui.NewTester(v.render, 480, 420)
	tt.Type("hello")
	tt.Key(0, ui.KeyEnter)
	if run.ReqID == "" || v.cards["retired"] != nil {
		t.Fatalf("unexpected pending cards: %v", v.showingServices())
	}
	v.applyMeta(RunMetaMsg{ReqID: run.ReqID, Services: cfg.Services.ActiveIDs()})
	v.applyResult(TranslationUpdateMsg{ReqID: run.ReqID, Service: "google", Text: "你好"})
	v.finishRun(run.ReqID)
	tt.Frame()
	if !tt.HasText("你好") || len(v.showingServices()) != 1 {
		t.Fatalf("results include an unavailable provider: %v", tt.Texts())
	}
}

// A refusal previously offered only a retry that could not prompt again.
func TestBubblePluginPermission(t *testing.T) {
	cfg := config.Default()
	pack := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
		Source: plugin.SourceSotto, ID: "test.translate", Name: "示例翻译", Version: "1.0.0", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}},
	}}
	plugin.Publish(pack.Prefix(), pack, "")
	t.Cleanup(plugin.Close)
	cfg.ChangePlugin(pack.Prefix(), pack, "")
	svc := cfg.Services[len(cfg.Services)-1].ID
	cfg.Services = cfg.Services.WithEnabled(svc)
	var req RunReq
	v := newBubbleView(1, cfg, bubbleViewActions{run: func(r RunReq) { req = r }})
	v.applyState(BubbleState{SessionID: "permission", Trigger: "input", Settings: cfg}, true)
	tt := ui.NewTester(v.render, 360, 232)
	tt.Type("hello")
	tt.Key(0, ui.KeyEnter)
	// A second refusal can be for a different, wrapped address.
	for _, origin := range []string{
		"https://api.example.com:8443",
		"https://translation-api.region-a.very-long-subdomain.example.com:8443",
	} {
		v.applyMeta(RunMetaMsg{ReqID: req.ReqID, TargetLang: "zh-HANS", Services: []string{svc}})
		v.applyResult(TranslationUpdateMsg{
			ReqID: req.ReqID, Service: svc, DeniedOrigin: origin,
			Err: translate.UserMessage(&plugin.NetworkDenied{Origin: origin}),
		})
		tt.Frame()
		previous := req.ReqID
		if err := tt.Click("重新授权"); err != nil || req.RetryOrigin != origin || req.Service != svc {
			t.Fatalf("retry=%+v err=%v", req, err)
		}
		v.applyResult(TranslationUpdateMsg{ReqID: previous, Service: svc, Err: "连接失败"})
		tt.Frame()
		if !v.cards[svc].Loading {
			t.Fatal("an older result replaced the pending retry")
		}
	}
	// Editing the text must never carry a card's retry into an automatic run.
	v.applyResult(TranslationUpdateMsg{ReqID: req.ReqID, Service: svc, Err: "未允许访问", DeniedOrigin: req.RetryOrigin})
	tt.Frame()
	if err := tt.Click("要翻译的原文"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("another")
	if _, ok := tt.Find("重新授权"); ok {
		t.Fatal("stale permission action is still available after editing")
	}
	tt.Key(0, ui.KeyEnter)
	if req.Service != "" || req.RetryOrigin != "" || req.Text != "another" {
		t.Fatalf("new submission inherited the refusal: %+v", req)
	}
}

// A stream chunk must not remount the composer or discard an editing selection.
func TestBubbleStreamPreservesComposerSelection(t *testing.T) {
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{ID: 1, Generation: 1, SessionID: "edit", ReqID: "r", Text: "original", Settings: cfg}, true)
	msg := TranslationUpdateMsg{ReqID: "r", Service: "google", Text: "first", Streaming: true}
	v.applyResult(msg)
	tt := ui.NewTester(v.render, 480, 600)
	defer tt.Close()
	tt.Key(ui.Cmd, ui.KeyA)
	msg.Text = "first and second"
	v.applyResult(msg)
	tt.Frame()
	if !tt.HasText(msg.Text) || !tt.Focused("要翻译的原文") {
		t.Fatal("chunk failed to render with editor focused")
	}
	tt.Type("draft")
	if got := v.composerText.Peek(); got != "draft" {
		t.Fatalf("selection lost across streaming update: %q", got)
	}
	msg.Streaming = false
	v.applyResult(msg)
	tt.Frame()
	if err := tt.Click("复制 Google"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != msg.Text {
		t.Fatalf("copied stale stream: %q", got)
	}
}

func TestBubbleStreamPreservesResultSelection(t *testing.T) {
	// Publishing the final card used to replace the selectable text just
	// as its copy and speech controls became available.
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{SessionID: "stream", ReqID: "r", Trigger: "selection", Text: "原文", Settings: cfg}, false)
	msg := TranslationUpdateMsg{ReqID: "r", Service: "google", Text: "first", Streaming: true}
	v.applyResult(msg)
	tt := ui.NewTester(v.render, 480, 600)
	defer tt.Close()
	if err := tt.Click("first"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	check := func(stage string) {
		t.Helper()
		tt.Frame()
		tt.SetClipboard("")
		tt.Key(ui.Cmd, ui.KeyC)
		if got := tt.Clipboard(); got != "first" {
			t.Fatalf("selection after %s = %q", stage, got)
		}
	}
	check("select all")
	msg.Text += " second"
	v.applyResult(msg)
	check("append")
	msg.Streaming = false
	msg.Text += " third"
	v.applyResult(msg)
	check("completion")
	tt.SetDark(true)
	check("theme change")
	if err := tt.Click("复制 Google"); err != nil || tt.Clipboard() != msg.Text {
		t.Fatalf("full result = %q, err = %v", tt.Clipboard(), err)
	}
}

// Measure the work done by the composer change handler while results stay visible.
func BenchmarkBubbleEditDraft(b *testing.B) {
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("google", "baidu", "deepl", "openai", "zhipu")
	cfg.Services.Find("openai").Manual = true
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{SessionID: "draft", ReqID: "r", Text: "original", TargetLang: "en", Settings: cfg}, true)
	running, manual := cfg.Services.RunIDs("")
	v.applyMeta(RunMetaMsg{ReqID: "r", Services: running, Manual: manual})
	for _, id := range running {
		v.applyResult(TranslationUpdateMsg{ReqID: "r", Service: id, Text: "result"})
	}
	b.ReportAllocs()
	for b.Loop() {
		v.composerText.Set("draft")
		v.edited()
		v.composerText.Set("draft!")
		v.edited()
	}
}
