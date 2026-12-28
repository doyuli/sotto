package bubble

import (
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBubbleSpeechTogglesAndUsesCurrentLanguages(t *testing.T) {
	// Re-clicking a playing button used to start the same utterance again.
	cfg := testBubbleConfig()
	var spoken [][2]string
	var stops int
	v := newBubbleView(1, cfg, bubbleViewActions{speakText: func(text, lang string, _ func(bool), _ func(error)) func() {
		spoken = append(spoken, [2]string{text, lang})
		return func() { stops++ }
	}})
	v.applyState(BubbleState{ID: 1, Generation: 1, SessionID: "speech", ShowID: 1, ReqID: "req", Trigger: "selection", Text: " hello ", SourceLang: "en", TargetLang: "zh-HANS", Settings: cfg}, false)
	tt := ui.NewTester(v.render, 480, 700)
	if err := tt.Click("朗读输入"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("停止朗读输入"); err != nil {
		t.Fatal(err)
	}
	if len(spoken) != 1 || spoken[0] != ([2]string{"hello", "en"}) || stops != 1 {
		t.Fatalf("source speech=%v, stops=%d", spoken, stops)
	}
	v.applyMeta(RunMetaMsg{ReqID: "req", SourceLang: "ja", TargetLang: "zh-HANS", Services: []string{"google"}})
	v.applyResult(TranslationUpdateMsg{ReqID: "req", Service: "google", Text: "你好", Streaming: true})
	tt.Frame()
	if err := tt.Click("朗读 Google"); err != nil {
		t.Fatal(err)
	}
	if len(spoken) != 1 {
		t.Fatal("streaming card spoke")
	}
	if err := tt.Click("朗读输入"); err != nil {
		t.Fatal(err)
	}
	if len(spoken) != 2 || spoken[1][1] != "ja" {
		t.Fatalf("detected language ignored: %v", spoken)
	}
	v.applyResult(TranslationUpdateMsg{ReqID: "req", Service: "google", Text: "你好"})
	tt.Frame()
	if err := tt.Click("朗读 Google"); err != nil {
		t.Fatal(err)
	}
	if len(spoken) != 3 || spoken[2] != ([2]string{"你好", "zh-HANS"}) || stops != 2 {
		t.Fatalf("target speech=%v", spoken)
	}
	v.applyResult(TranslationUpdateMsg{ReqID: "req", Service: "google", Text: "未完成", Err: "中断"})
	tt.Frame()
	if err := tt.Click("停止朗读 Google"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("朗读 Google"); err != nil {
		t.Fatal(err)
	}
	if len(spoken) != 3 || stops != 3 {
		t.Fatal("failed card spoke")
	}
}

func TestBubbleClearStopsSpeech(t *testing.T) {
	// Clearing the composer removes the stop button along with the text.
	cfg := testBubbleConfig()
	var stops int
	v := newBubbleView(1, cfg, bubbleViewActions{speakText: func(_, _ string, _ func(bool), _ func(error)) func() {
		return func() { stops++ }
	}})
	v.applyState(BubbleState{ID: 1, SessionID: "speech", ShowID: 1, Text: "hello", Settings: cfg}, false)
	tt := ui.NewTester(v.render, 480, 420)
	if err := tt.Click("朗读输入"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	if stops != 1 {
		t.Fatalf("clearing the bubble requested %d stops", stops)
	}
}

func TestBubbleSpeechStopsWhenHiddenAndIgnoresLateCompletion(t *testing.T) {
	// Dismissing the bubble previously left the active speaker running.
	cfg := testBubbleConfig()
	var completed []func(error)
	var stops int
	v := newBubbleView(1, cfg, bubbleViewActions{speakText: func(_, _ string, _ func(bool), done func(error)) func() {
		completed = append(completed, done)
		return func() { stops++ }
	}})
	v.applyState(BubbleState{ID: 1, Generation: 1, SessionID: "speech", ShowID: 1, Trigger: "selection", Text: "hello", Settings: cfg}, false)
	tt := ui.NewTester(v.render, 480, 420)
	clickPlay := func() {
		t.Helper()
		if err := tt.Click("朗读输入"); err != nil {
			t.Fatal(err)
		}
	}
	clickPlay()
	v.onHidden()
	tt.Frame()
	if stops != 1 {
		t.Fatalf("hide requested %d stops", stops)
	}
	clickPlay()
	failure := errors.New("voice unavailable")
	completed[0](failure)
	tt.Frame()
	if _, ok := tt.Find("停止朗读输入"); !ok || tt.HasText("朗读不可用") {
		t.Fatal("a hidden presentation changed the new playback")
	}
	completed[1](nil)
	tt.Frame()
	clickPlay()
	completed[2](failure)
	tt.Frame()
	if !tt.HasText("朗读不可用") {
		t.Fatal("missing error toast")
	}
}

// Language detection used to cancel a press before the speaker received its click.
func TestSourceSpeechDuringDetection(t *testing.T) {
	cfg := testBubbleConfig()
	var waiting func(bool)
	var spoken, language string
	var stopped bool
	v := newBubbleView(1, cfg, bubbleViewActions{speakText: func(text, lang string, wait func(bool), _ func(error)) func() {
		spoken, language, waiting = text, lang, wait
		wait(true)
		return func() { stopped = true }
	}})
	v.applyState(BubbleState{SessionID: "speech", ReqID: "req", Text: "old", Settings: cfg}, false)
	tt := ui.NewTester(v.render, 480, 420)
	defer tt.Close()
	if err := tt.Focus("要翻译的原文"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("  こんにちは ")
	r, ok := tt.Find("朗读输入")
	if !ok {
		t.Fatal("missing source speaker")
	}
	at := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Press(at, 0)
	v.applyMeta(RunMetaMsg{ReqID: "req", SourceLang: "ja", Services: []string{"google"}})
	tt.Frame()
	tt.Release(at)
	if spoken != "こんにちは" || language != "ja" {
		t.Fatalf("speech after detection = %q (%s)", spoken, language)
	}
	if err := tt.Focus("停止朗读输入"); err != nil {
		t.Fatal(err)
	}
	// The same Stop press remains valid as synthesis becomes playback.
	tt.KeyPress(0, ui.KeySpace)
	waiting(false)
	tt.Frame()
	tt.KeyRelease(0, ui.KeySpace)
	if !stopped || !tt.Focused("朗读输入") {
		t.Fatal("keyboard could not stop the playing utterance")
	}
	if issues := slices.Concat(tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites(), tt.StoreWrites()); len(issues) != 0 {
		t.Errorf("unexpected reactive diagnostics: %v", issues)
	}
}

// Releasing Stop after natural completion used to start speech again.
func TestSourceStopPressDuringCompletion(t *testing.T) {
	cfg := testBubbleConfig()
	var starts int
	var done func(error)
	v := newBubbleView(1, cfg, bubbleViewActions{speakText: func(_, _ string, _ func(bool), finish func(error)) func() {
		starts++
		done = finish
		return func() {}
	}})
	v.applyState(BubbleState{SessionID: "speech", Text: "hello", Settings: cfg}, false)
	tt := ui.NewTester(v.render, 480, 420)
	defer tt.Close()
	if err := tt.Click("朗读输入"); err != nil {
		t.Fatal(err)
	}
	r, ok := tt.Find("停止朗读输入")
	if !ok {
		t.Fatal("missing stop button")
	}
	at := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	tt.Press(at, 0)
	done(nil)
	tt.Frame()
	tt.Release(at)
	if starts != 1 {
		t.Fatalf("Stop started speech %d times", starts)
	}
	if err := tt.Click("朗读输入"); err != nil || starts != 2 {
		t.Fatalf("next click starts=%d, err=%v", starts, err)
	}
}
