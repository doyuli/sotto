package bubble

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/translate"
	"sotto/internal/ui/shared"
)

func TestMDictCardWaitsForLookupResult(t *testing.T) {
	// A pending MDict lookup must not show a loading card: misses publish no update.
	cfg := testBubbleConfig()
	cfg.Services.Enabled = []string{"google", "mdict"}
	cfg.Services.Order = cfg.Services.Enabled
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{
		ID: 1, ShowID: 1, Generation: 1, SessionID: "sess-1", ReqID: "req-1",
		Text: "apple", Trigger: "selection", TargetLang: "zh-HANS", Settings: cfg,
	}, false)
	if v.cards["mdict"] != nil {
		t.Fatal("pending MDict lookup created a loading card")
	}
	tt := ui.NewTester(v.render, 480, 560)
	tt.Frame()
	if _, found := tt.Find("折叠 " + shared.ServiceName("mdict")); found {
		t.Fatal("pending MDict lookup rendered a card")
	}

	v.applyMeta(RunMetaMsg{ReqID: v.reqID, Services: cfg.Services.Enabled})
	v.applyResult(TranslationUpdateMsg{ReqID: v.reqID, Service: "google", Text: "苹果"})
	tt.Frame()
	if _, found := tt.Find("折叠 " + shared.ServiceName("mdict")); found {
		t.Fatal("an unanswered MDict lookup rendered a card")
	}

	v.applyResult(TranslationUpdateMsg{ReqID: v.reqID, Service: "mdict", MDict: &translate.MDictEntry{Word: "apple"}})
	tt.Frame()
	if _, found := tt.Find("折叠 " + shared.ServiceName("mdict")); !found {
		t.Fatalf("MDict hit did not render a card: %v", tt.Texts())
	}
	if !tt.HasText("当前环境不支持显示离线词典") {
		t.Fatalf("headless MDict card should explain the missing WebView: %v", tt.Texts())
	}

	v.StartRun("apple", "mdict")
	tt.Frame()
	if _, found := tt.Find("折叠 " + shared.ServiceName("mdict")); found {
		t.Fatal("MDict retry kept the previous card while pending")
	}
}

func TestMDictCardFollowsSourceDetection(t *testing.T) {
	// Like the bundled dictionary, an English spelling hit is hidden when the
	// source is detected as another language.
	cfg := testBubbleConfig()
	cfg.Services.Enabled = []string{"google", "mdict"}
	cfg.Services.Order = cfg.Services.Enabled
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{
		ID: 1, ShowID: 1, Generation: 1, SessionID: "sess-1", ReqID: "req-1",
		Text: "Gift", Trigger: "selection", TargetLang: "zh-HANS", Settings: cfg,
	}, false)
	v.applyMeta(RunMetaMsg{ReqID: v.reqID, Services: cfg.Services.Enabled})
	v.applyResult(TranslationUpdateMsg{ReqID: v.reqID, Service: "mdict", MDict: &translate.MDictEntry{Word: "Gift"}})
	tt := ui.NewTester(v.render, 480, 560)
	tt.Frame()
	if _, found := tt.Find("折叠 " + shared.ServiceName("mdict")); !found {
		t.Fatal("MDict entry should be visible before source detection")
	}
	v.applyResult(TranslationUpdateMsg{ReqID: v.reqID, Service: "google", Text: "礼物", DetectedLang: "de"})
	tt.Frame()
	if _, found := tt.Find("折叠 " + shared.ServiceName("mdict")); found {
		t.Fatal("MDict entry stayed visible after German detection")
	}
}
