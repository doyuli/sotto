package bubble

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
)

func TestBubbleTargetLanguageFallback(t *testing.T) {
	// A missing session and saved target used to force Simplified Chinese.
	for _, tc := range []struct{ session, saved, want string }{
		{"", "", "auto"},
		{"", "zh-HANS", "zh-HANS"},
		{"ja", "zh-HANS", "ja"},
	} {
		cfg := testBubbleConfig()
		cfg.Translation.TargetLanguage = tc.saved
		var req RunReq
		v := newBubbleView(1, cfg, bubbleViewActions{run: func(r RunReq) { req = r }})
		v.applyState(BubbleState{SessionID: "input", Trigger: "input", TargetLang: tc.session, Settings: cfg}, true)
		tt := ui.NewTester(v.render, 480, 700)
		tt.Type("早安")
		tt.Key(0, ui.KeyEnter)
		if req.TargetLang != tc.want {
			t.Errorf("session=%q saved=%q: submitted target %q, want %q", tc.session, tc.saved, req.TargetLang, tc.want)
		}
	}
}

func TestBubbleAutomaticTargetAcrossSubmissions(t *testing.T) {
	// Resolved metadata used to turn the next automatic submission into a fixed target.
	cfg := testBubbleConfig()
	cfg.Translation.TargetLanguage = "auto"
	var req RunReq
	var spokenLang string
	v := newBubbleView(1, cfg, bubbleViewActions{
		run: func(r RunReq) { req = r },
		speakText: func(_, lang string, _ func(bool), _ func(error)) func() {
			spokenLang = lang
			return func() {}
		},
	})
	v.applyState(BubbleState{SessionID: "auto", Trigger: "input", Settings: cfg}, true)
	tt := ui.NewTester(v.render, 480, 700)
	tt.Type("早安")
	tt.Key(0, ui.KeyEnter)
	if req.TargetLang != "auto" || req.Text != "早安" {
		t.Fatalf("first submission = %+v", req)
	}
	v.applyMeta(RunMetaMsg{ReqID: req.ReqID, TargetLang: "en", Services: cfg.Services.EnabledIDs()})
	v.applyResult(TranslationUpdateMsg{ReqID: req.ReqID, Service: "google", Text: "Good morning", DetectedLang: "zh"})
	v.applyResult(TranslationUpdateMsg{ReqID: req.ReqID, Service: "baidu", Err: "超时"})
	tt.Frame()
	if err := tt.Click("朗读 Google"); err != nil || spokenLang != "en" || !tt.HasText("aB") {
		t.Fatalf("English result actions: speech=%q err=%v", spokenLang, err)
	}
	if err := tt.Click("重试"); err != nil || req.Service != "baidu" || req.TargetLang != "en" {
		t.Fatalf("card retry = %+v, err=%v", req, err)
	}
	v.applyMeta(RunMetaMsg{ReqID: req.ReqID, TargetLang: "en", Services: cfg.Services.EnabledIDs()})
	if err := tt.Click("要翻译的原文"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Good morning")
	tt.Key(0, ui.KeyEnter)
	if req.Text != "Good morning" || req.TargetLang != "auto" || req.Service != "" {
		t.Fatalf("next full submission = %+v", req)
	}
	v.applyMeta(RunMetaMsg{ReqID: req.ReqID, TargetLang: "zh-HANS", Services: cfg.Services.EnabledIDs()})
	v.applyResult(TranslationUpdateMsg{ReqID: req.ReqID, Service: "google", Text: "早安", DetectedLang: "en"})
	tt.Frame()
	if err := tt.Click("交换语言"); err != nil || req.SourceLang != "zh-HANS" || req.TargetLang != "en" {
		t.Fatalf("swapped direction = %+v, err=%v", req, err)
	}
}

func TestBubbleCanLockResolvedTarget(t *testing.T) {
	// Selecting the displayed translation language must also leave automatic mode.
	cfg := testBubbleConfig()
	cfg.Translation.TargetLanguage = "auto"
	var runs []RunReq
	v := newBubbleView(1, cfg, bubbleViewActions{run: func(r RunReq) { runs = append(runs, r) }})
	v.applyState(BubbleState{SessionID: "lock", ReqID: "first", Trigger: "selection", Text: "早安", Settings: cfg}, false)
	v.applyMeta(RunMetaMsg{ReqID: "first", TargetLang: "en", Services: cfg.Services.EnabledIDs()})
	tt := ui.NewTester(v.render, 480, 700)
	if err := tt.Click("目标语言"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("英语"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("要翻译的原文"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Good morning")
	tt.Key(0, ui.KeyEnter)
	if len(runs) != 2 || runs[0].TargetLang != "en" || runs[1].Text != "Good morning" || runs[1].TargetLang != "en" {
		t.Fatalf("manual target submissions = %+v", runs)
	}
	if err := tt.Click("目标语言"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("自动互译"); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 3 || runs[2].TargetLang != "auto" {
		t.Fatalf("restore automatic target = %+v", runs)
	}
}

func TestBubbleCardWholeHeaderTogglesOnce(t *testing.T) {
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{ID: 1, Generation: 1, SessionID: "header", ShowID: 1,
		ReqID: "header-req", Trigger: "selection", Text: "hello", Settings: cfg}, false)
	v.applyMeta(RunMetaMsg{ReqID: "header-req", Services: []string{"google"}})
	v.applyResult(TranslationUpdateMsg{ReqID: "header-req", Service: "google", Text: "你好"})
	tt := ui.NewTester(v.render, 480, 560)
	for _, fraction := range []float32{0.06, 0.5, 0.96} {
		for _, wantCollapsed := range []bool{true, false} {
			label := "折叠 Google"
			if !wantCollapsed {
				label = "展开 Google"
			}
			header, ok := tt.Find(label)
			if !ok {
				t.Fatal("card header missing")
			}
			tt.ClickAt(ui.Point{X: header.X + header.W*fraction, Y: header.Y + header.H/2})
			if v.collapsed["google"] != wantCollapsed || tt.HasText("你好") == wantCollapsed {
				t.Fatalf("header position %v collapsed=%v bodyVisible=%v, want collapsed=%v", fraction,
					v.collapsed["google"], tt.HasText("你好"), wantCollapsed)
			}
		}
	}
	if err := tt.Click("折叠 Google"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeySpace)
	if v.collapsed["google"] {
		t.Fatal("Space did not expand the focused card header")
	}
}

func TestBubbleComposerGrowsWithText(t *testing.T) {
	// Short input used to reserve an unused second line above the results.
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{ID: 1, Generation: 1, SessionID: "two-lines", ShowID: 1,
		Trigger: "input", Settings: cfg}, true)
	tt := ui.NewTester(v.render, 480, 360)
	empty, ok := tt.Find("要翻译的原文")
	if !ok || empty.H >= 2*14*1.55 {
		t.Fatalf("empty composer bounds=%+v found=%v, want a compact single line", empty, ok)
	}
	tt.Type("one")
	one, ok := tt.Find("要翻译的原文")
	if !ok || one.H != empty.H {
		t.Fatalf("short text changed the composer height: empty=%+v one=%+v found=%v", empty, one, ok)
	}
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("two")
	two, ok := tt.Find("要翻译的原文")
	if !ok || two.H <= one.H || v.composerMaxY() > 0 {
		t.Fatalf("editor did not grow to fit the second line: one=%+v two=%+v maxY=%v", one, two, v.composerMaxY())
	}
}

func TestBubbleLanguageMenusKeyboardAndDismissal(t *testing.T) {
	// Native menus float outside compact bubbles without changing window size.
	cfg := testBubbleConfig()
	var runs []RunReq
	var closes int
	v := newBubbleView(1, cfg, bubbleViewActions{
		run:   func(req RunReq) { runs = append(runs, req) },
		close: func(string, int64, int64) bool { closes++; return true },
	})
	v.applyState(BubbleState{ID: 1, Generation: 1, SessionID: "language", ShowID: 1,
		Trigger: "selection", Text: "hello", Settings: cfg}, false)
	tt := ui.NewTester(v.render, 480, 112)
	for _, label := range []string{"源语言", "目标语言"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if got := tt.Menu(); len(got) < 10 {
			t.Fatalf("%s menu = %v, want full language list", label, got)
		}
		tt.CloseMenu()
		if tt.Menu() != nil || closes != 0 {
			t.Fatal("closing menu must leave bubble open")
		}
	}
	if err := tt.Click("目标语言"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("意大利语"); err != nil {
		t.Fatal(err)
	}
	if v.targetLang != "it" || len(runs) != 1 || runs[0].TargetLang != "it" {
		t.Fatalf("selected target=%q runs=%+v", v.targetLang, runs)
	}
	for _, key := range []ui.Key{ui.KeyEnter, ui.KeyUp, ui.KeyDown} {
		tt.Key(0, key)
		if tt.Menu() == nil {
			t.Fatalf("%v did not reopen focused language menu", key)
		}
		if err := tt.ChooseMenuItem("意大利语"); err != nil {
			t.Fatal(err)
		}
		if len(runs) != 1 {
			t.Fatalf("reselecting the current language sent another request: %+v", runs)
		}
	}
}

func TestBubbleOpeningFitsStatusActions(t *testing.T) {
	for _, tc := range []struct {
		trigger string
		status  TaskStatus
		action  string
	}{
		{trigger: "ocr", status: TaskStatus{Phase: "recognizing"}, action: "取消识别"},
		{trigger: "selection", status: TaskStatus{
			Phase: PhaseScreenshotRetry, Message: "无法安全备份剪贴板，已取消操作",
		}, action: "截图翻译"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			cfg := testBubbleConfig()
			cfg.Appearance.BodyFontSize = config.MaxBodyFontSize
			clicks := 0
			v := newBubbleView(1, cfg, bubbleViewActions{
				close:    func(string, int64, int64) bool { clicks++; return true },
				startOCR: func(string) { clicks++ },
			})
			v.applyState(BubbleState{
				SessionID: "opening", Trigger: tc.trigger, Phase: tc.status.Phase,
				Message: tc.status.Message, Settings: cfg,
			}, false)
			// Before the first resize, an empty panel still needs to show its status action.
			height := bubbleOpeningHeight(tc.trigger, "", tc.status)
			tt := ui.NewTester(v.render, 480, float32(height))
			if err := tt.Click(tc.action); err != nil {
				t.Fatal(err)
			}
			if clicks != 1 {
				t.Fatalf("status action was unavailable at the opening height of %d DIP", height)
			}
		})
	}
}

func TestBubbleEmptyHeightStaysCompactAcrossMenuOpen(t *testing.T) {
	// Empty input should stay tightly fitted without expanding to fit a popup.
	cfg := testBubbleConfig()
	var heights []int
	var tt *ui.Tester
	v := newBubbleView(1, cfg, bubbleViewActions{
		onHeightMeasured: func(m bubbleHeightMeasurement) {
			h := bubbleLayoutHeight(m.height, bubbleMaxHeight)
			heights = append(heights, h)
			if tt != nil {
				tt.Resize(float32(480), float32(h))
			}
		},
	})
	v.applyState(BubbleState{ID: 1, Generation: 1, SessionID: "empty-h", ShowID: 1,
		Trigger: "input", Settings: cfg}, true)
	tt = ui.NewTester(v.render, 480, float32(bubbleOpeningHeight("input", "", TaskStatus{})))
	for range 3 {
		tt.Frame()
	}
	if len(heights) == 0 || heights[len(heights)-1] >= 125 {
		t.Fatalf("empty input measured heights = %v, want tight height under 125 DIP", heights)
	}
	compact := heights[len(heights)-1]

	if err := tt.Click("源语言"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if tt.Menu() == nil {
		t.Fatal("source menu did not open")
	}
	if got := heights[len(heights)-1]; got != compact {
		t.Fatalf("open language menu changed height to %d, want %d", got, compact)
	}
}

// A transient window can be hidden without a blur. A held press must not
// copy the text of the next selection when the window is reused.
func TestBubbleSessionChangeCancelsSourcePress(t *testing.T) {
	cfg := testBubbleConfig()
	var copies []string
	v := newBubbleView(1, cfg, bubbleViewActions{copyText: func(text string) error {
		copies = append(copies, text)
		return nil
	}})
	v.applyState(BubbleState{SessionID: "first", ShowID: 1, Text: "hello", Trigger: "selection", Settings: cfg}, false)
	tt := ui.NewTester(v.render, 480, 380)
	defer tt.Close()
	r, ok := tt.Find("复制原文")
	if !ok {
		t.Fatal("missing source copy")
	}
	at := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Press(at, 0)
	tt.SetWindowHidden(true)
	v.onHidden()
	v.applyState(BubbleState{SessionID: "second", ShowID: 2, Generation: 2, Text: "world", Trigger: "selection", Settings: cfg}, false)
	tt.SetWindowHidden(false)
	tt.Frame()
	tt.Release(at)
	if len(copies) != 0 {
		t.Fatalf("old press copied %q", copies)
	}
	if err := tt.Click("复制原文"); err != nil || len(copies) != 1 || copies[0] != "world" {
		t.Fatalf("new click copied %q, err=%v", copies, err)
	}
}

// Finishing a stream used to remove the pressed header before release.
func TestBubbleCollapseDuringStreamCompletion(t *testing.T) {
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{SessionID: "stream", ReqID: "req", Text: "hello", Trigger: "selection", Settings: cfg}, false)
	v.applyResult(TranslationUpdateMsg{ReqID: "req", Service: "google", Text: "你", Streaming: true})
	tt := ui.NewTester(v.render, 480, 380)
	defer tt.Close()
	r, ok := tt.Find("折叠 Google")
	if !ok {
		t.Fatal("missing stream header")
	}
	at := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Press(at, 0)
	v.applyResult(TranslationUpdateMsg{ReqID: "req", Service: "google", Text: "你好"})
	tt.Frame()
	tt.Release(at)
	if tt.HasText("你好") || !tt.Focused("展开 Google") {
		t.Fatal("final result interrupted collapse")
	}
	tt.Key(0, ui.KeySpace)
	if !tt.HasText("你好") || tt.HasText("生成中") {
		t.Fatal("expanding did not reveal the completed result")
	}
}
