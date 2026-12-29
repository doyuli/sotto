package bubble

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/translate"
)

func TestManualCardRunsInPlace(t *testing.T) {
	// Manual tasks must never take over the request of a still-streaming peer.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("google", "openai", "zhipu").Reorder("openai", "google", "zhipu")
	cfg.Services.Find("openai").Manual = true
	cfg.Services.Find("openai").Prompt.Mode = config.Summarize
	cfg.Services.Find("zhipu").Manual = true
	cfg.Services.Find("zhipu").Prompt.Mode = config.Polish
	var runs []RunReq
	v := newBubbleView(1, cfg, bubbleViewActions{run: func(req RunReq) { runs = append(runs, req) }})
	v.applyState(BubbleState{SessionID: "session", ReqID: "full", Trigger: "selection", Text: "  Example", Settings: cfg}, false)
	meta := RunMetaMsg{ReqID: "full", Services: []string{"google"}, Manual: []string{"openai", "zhipu"}, TargetLang: "zh-HANS"}
	v.applyMeta(meta)
	v.applyResult(TranslationUpdateMsg{ReqID: "full", Service: "google", Streaming: true, Text: "示"})
	tt := ui.NewTester(v.render, 480, 700)
	tt.Frame()
	const execute = "执行 OpenAI · 总结"
	before, ok := tt.Find(execute)
	google, _ := tt.Find("折叠 Google")
	if !ok || before.Y >= google.Y || len(runs) != 0 {
		t.Fatalf("unexpected initial cards %v, runs %v", tt.Texts(), runs)
	}
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	click(execute)
	if _, ok := tt.Find(execute); ok {
		t.Fatal("execution still offered during loading")
	}
	click("执行 智谱 · 润色")
	if len(runs) != 2 || runs[0].Service != "openai" || runs[1].Service != "zhipu" || runs[0].Text != "  Example" {
		t.Fatalf("requests: %+v", runs)
	}
	v.applyMeta(RunMetaMsg{ReqID: runs[1].ReqID, Services: []string{"zhipu"}})
	v.applyMeta(RunMetaMsg{ReqID: runs[0].ReqID, Services: []string{"openai"}})
	v.applyResult(TranslationUpdateMsg{ReqID: runs[1].ReqID, Service: "zhipu", Text: "Polished", Mode: config.Polish})
	v.applyResult(TranslationUpdateMsg{ReqID: "full", Service: "google", Text: "示例"})
	v.applyResult(TranslationUpdateMsg{ReqID: runs[0].ReqID, Service: "openai", Text: "Summary", Mode: config.Summarize})
	tt.Frame()
	if !tt.HasText("示例") || !tt.HasText("Polished") || !tt.HasText("Summary") {
		t.Fatalf("lost independent results: %v", tt.Texts())
	}
	click("折叠 OpenAI · 总结")
	click("要翻译的原文")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Next")
	tt.Key(0, ui.KeyEnter)
	if len(runs) != 3 || runs[2].Service != "" || runs[2].Text != "Next" {
		t.Fatalf("resubmit: %+v", runs)
	}
	meta.ReqID = runs[2].ReqID
	v.applyMeta(meta)
	v.applyResult(TranslationUpdateMsg{ReqID: runs[1].ReqID, Service: "zhipu", Text: "stale"})
	tt.Frame()
	if tt.HasText("stale") || tt.HasText("Polished") {
		t.Fatal("new input retained the previous manual result")
	}
	click(execute)
	if len(runs) != 4 || runs[3].Text != "Next" {
		t.Fatalf("second execution: %+v", runs)
	}
	v.applyResult(TranslationUpdateMsg{ReqID: runs[3].ReqID, Service: "openai", Mode: config.Summarize, Text: "Fresh"})
	tt.Frame()
	if !tt.HasText("Fresh") {
		t.Fatal("previous collapse hid the newly requested result")
	}
}

func TestManualOnlyBubble(t *testing.T) {
	// With no automatic workers, manual rows must still be actionable after OCR.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("dictionary", "google")
	for _, id := range cfg.Services.EnabledIDs() {
		cfg.Services.Find(id).Manual = true
	}
	var runs []RunReq
	v := newBubbleView(1, cfg, bubbleViewActions{run: func(req RunReq) { runs = append(runs, req) }})
	v.applyState(BubbleState{SessionID: "ocr", ReqID: "full", Trigger: "ocr", Text: "hello there", Settings: cfg}, false)
	v.applyMeta(RunMetaMsg{ReqID: "full", Manual: cfg.Services.ActiveIDs()})
	v.finishRun("full")
	tt := ui.NewTester(v.render, 480, 500)
	if err := tt.Click("执行 词典"); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].Service != "dictionary" {
		t.Fatalf("requests: %+v", runs)
	}
	req := runs[0]
	var result translate.Result
	translate.Run(t.Context(), cfg, nil, nil, translate.Request{Text: req.Text, OnlyService: req.Service}, func(res translate.Result) {
		result = res
	})
	v.applyResult(TranslationUpdateMsg{ReqID: req.ReqID, Service: result.Service, Err: result.Err})
	v.finishRun(req.ReqID)
	tt.Frame()
	if !tt.HasText("词典没有找到词条") {
		t.Fatalf("silent dictionary miss: %v", tt.Texts())
	}
	if err := tt.Click("要翻译的原文"); err != nil {
		t.Fatal(err)
	}
	tt.Type("!")
	if btn, ok := tt.AccessByRole(ui.RoleButton, "执行 Google"); !ok || !btn.Disabled {
		t.Fatal("edited source still allows dispatch of the old text")
	}
	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("执行 Google"); ok {
		t.Fatal("empty source still offers manual actions")
	}
}

// Returning to the submitted text must re-enable manual translation without
// restoring permission to replace the previously selected text in another app.
func TestManualCardAfterRestoringDraft(t *testing.T) {
	cfg := testBubbleConfig()
	cfg.Services.Find("baidu").Manual = true
	var run RunReq
	v := newBubbleView(1, cfg, bubbleViewActions{
		run:         func(req RunReq) { run = req },
		replaceText: func(string, int64, string) { t.Fatal("replaced a revoked selection") },
	})
	v.applyState(BubbleState{SessionID: "edit", ReqID: "full", Trigger: "selection", Text: "hello", CanReplace: true, Settings: cfg}, true)
	v.applyMeta(RunMetaMsg{ReqID: "full", Services: []string{"google"}, Manual: []string{"baidu"}})
	v.applyResult(TranslationUpdateMsg{ReqID: "full", Service: "google", Text: "你好"})
	tt := ui.NewTester(v.render, 480, 600)
	defer tt.Close()
	const replace = "替换原文（Google）"
	const manual = "执行 百度翻译"
	if _, ok := tt.Find(replace); !ok {
		t.Fatal("missing initial replacement action")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("hello!")
	tt.Type("!")
	if btn, ok := tt.AccessByRole(ui.RoleButton, manual); !ok || !btn.Disabled {
		t.Fatal("manual action enabled for an edited draft")
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyBackspace)
	if _, ok := tt.Find(replace); ok {
		t.Fatal("restoring the draft restored the old replacement target")
	}
	if err := tt.Click(manual); err != nil || run.Text != "hello" || run.Service != "baidu" {
		t.Fatalf("manual run after restoring draft: %+v, err=%v", run, err)
	}
}

func TestManualDictionarySurvivesLanguageDetection(t *testing.T) {
	// Automatic detection used to hide even a dictionary entry explicitly requested by the user.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("google", "dictionary")
	cfg.Services.Find("dictionary").Manual = true
	var run RunReq
	v := newBubbleView(1, cfg, bubbleViewActions{run: func(req RunReq) { run = req }})
	v.applyState(BubbleState{SessionID: "session", ReqID: "full", Trigger: "selection", Text: "Gift", Settings: cfg}, false)
	v.applyMeta(RunMetaMsg{ReqID: "full", Services: []string{"google"}, Manual: []string{"dictionary"}})
	tt := ui.NewTester(v.render, 480, 560)
	if err := tt.Click("执行 词典"); err != nil {
		t.Fatal(err)
	}
	v.applyResult(TranslationUpdateMsg{ReqID: run.ReqID, Service: "dictionary", Dictionary: &translate.DictionaryEntry{Word: "gift", Definitions: []translate.Definition{{Text: "礼物"}}}})
	v.applyResult(TranslationUpdateMsg{ReqID: "full", Service: "google", Text: "毒药", DetectedLang: "de"})
	tt.Frame()
	if _, found := tt.Find("折叠 词典"); !found {
		t.Fatal("language detection hid the requested dictionary entry")
	}
}

func TestBubbleUnsupportedDirection(t *testing.T) {
	// A skipped worker must settle its loading card without hiding a peer or
	// suppressing a manual failure on the same language pair.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("caiyun", "niutrans")
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{SessionID: "session", ReqID: "full", Trigger: "selection", Text: "Hello", Settings: cfg}, false)
	v.applyMeta(RunMetaMsg{ReqID: "full", Services: []string{"caiyun", "niutrans"}, TargetLang: "ja"})
	tt := ui.NewTester(v.render, 480, 700)
	tt.Frame()
	v.applyResult(TranslationUpdateMsg{ReqID: "full", Service: "caiyun", SkippedDirection: true})
	tt.Frame()
	if tt.HasText(translate.NoSupportedDirection) || len(v.showingServices()) != 1 {
		t.Fatalf("pending peer lost: %v", tt.Texts())
	}
	v.applyResult(TranslationUpdateMsg{ReqID: "full", Service: "niutrans", SkippedDirection: true})
	tt.Frame()
	if !tt.HasText(translate.NoSupportedDirection) || len(v.showingServices()) != 0 {
		t.Fatalf("missing empty state: %v", tt.Texts())
	}
	cfg.Services.Find("caiyun").Manual = true
	var run RunReq
	v.actions.run = func(req RunReq) { run = req }
	v.applyState(BubbleState{SessionID: "second", ReqID: "next", Trigger: "selection", Text: "Hello", Settings: cfg}, false)
	v.applyMeta(RunMetaMsg{ReqID: "next", Services: []string{"niutrans"}, Manual: []string{"caiyun"}, TargetLang: "ja"})
	v.applyResult(TranslationUpdateMsg{ReqID: "next", Service: "niutrans", Text: "こんにちは"})
	tt.Frame()
	if err := tt.Click("执行 彩云小译"); err != nil {
		t.Fatal(err)
	}
	v.applyResult(TranslationUpdateMsg{ReqID: run.ReqID, Service: "caiyun", Err: "不支持该翻译方向"})
	tt.Frame()
	if !tt.HasText("不支持该翻译方向") || !tt.HasText("こんにちは") || tt.HasText(translate.NoSupportedDirection) {
		t.Fatalf("manual failure: %v", tt.Texts())
	}
}

func TestBubbleDirectionLoading(t *testing.T) {
	// Declaring language codes shouldn't hide eligible cards while the keyring is busy.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("aliyun", "niutrans", "caiyun")
	cfg.Translation.TargetLanguage = "auto"
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{SessionID: "session", ReqID: "full", Trigger: "selection", Text: "Hello", Settings: cfg}, false)
	tt := ui.NewTester(v.render, 480, 700)
	tt.Frame()
	if !tt.HasText("阿里云翻译") || !tt.HasText("小牛翻译") || tt.HasText("彩云小译") {
		t.Fatalf("unexpected pending cards: %v", tt.Texts())
	}
	v.applyMeta(RunMetaMsg{ReqID: "full", Services: []string{"aliyun", "niutrans", "caiyun"}, TargetLang: "zh-HANS"})
	tt.Frame()
	if !tt.HasText("彩云小译") {
		t.Fatalf("eligible card missing after target resolution: %v", tt.Texts())
	}
	for _, choice := range []struct {
		name string
		show bool
	}{{"法语", false}, {"日语", true}} {
		if err := tt.Click("目标语言"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(choice.name); err != nil {
			t.Fatal(err)
		}
		if tt.HasText("彩云小译") != choice.show || !tt.HasText("小牛翻译") {
			t.Fatalf("pending cards for %s: %v", choice.name, tt.Texts())
		}
	}
}

func TestBubbleDirectionPlan(t *testing.T) {
	// A locally rejected service used to flash a loading card before disappearing.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("caiyun")
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{SessionID: "session", ReqID: "full", Trigger: "selection", Text: "Hello", Settings: cfg}, false)
	tt := ui.NewTester(v.render, 480, 700)
	tt.Frame()
	if len(v.showingServices()) != 0 {
		t.Fatalf("unexpected pending service: %v", v.showingServices())
	}
	v.applyMeta(RunMetaMsg{ReqID: "full", Skipped: []string{"caiyun"}, TargetLang: "ja"})
	tt.Frame()
	if !tt.HasText(translate.NoSupportedDirection) {
		t.Fatalf("missing skipped state: %v", tt.Texts())
	}
	// Disabling the last skipped provider used to leave a stale direction warning.
	disabled := cfg.Clone()
	disabled.Services = disabled.Services.WithEnabled()
	v.ApplySettings(disabled)
	tt.Frame()
	if tt.HasText(translate.NoSupportedDirection) || !tt.HasText("没有可用的翻译服务") {
		t.Fatalf("stale direction after disable: %v", tt.Texts())
	}
	v.ApplySettings(cfg)
	v.StartRun("Hello", "")
	v.applyMeta(RunMetaMsg{ReqID: v.reqID, Services: []string{"caiyun"}, TargetLang: "zh-HANS"})
	tt.Frame()
	if len(v.showingServices()) != 1 || tt.HasText(translate.NoSupportedDirection) {
		t.Fatalf("eligible service missing: %v", tt.Texts())
	}
	v.applyResult(TranslationUpdateMsg{ReqID: v.reqID, Service: "caiyun", Text: "部分译文", Err: "不支持该翻译方向"})
	tt.Frame()
	if !tt.HasText("部分译文") || !tt.HasText("生成未完成：不支持该翻译方向") {
		t.Fatalf("lost partial translation: %v", tt.Texts())
	}
}
