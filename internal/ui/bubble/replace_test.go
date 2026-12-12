package bubble

import (
	"context"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/selection"
)

func TestBubbleReplacesWithChosenCompletedTranslation(t *testing.T) {
	// A partial result or a second click must never write back to the editor.
	cfg := testBubbleConfig()
	var written []string
	var copied string
	v := newBubbleView(1, cfg, bubbleViewActions{
		replaceText: func(_ string, _ int64, text string) {
			written = append(written, text)
		},
		copyText: func(text string) error { copied = text; return nil },
	})
	v.applyState(BubbleState{SessionID: "sel", ShowID: 1, ReqID: "run", Trigger: "selection", CanReplace: true,
		Text: "hello", Settings: cfg}, false)
	v.applyMeta(RunMetaMsg{ReqID: "run", Services: []string{"google", "baidu"}})
	v.applyResult(TranslationUpdateMsg{ReqID: "run", Service: "google", Text: "你好"})
	v.applyResult(TranslationUpdateMsg{ReqID: "run", Service: "baidu", Text: "您", Streaming: true})
	tt := ui.NewTester(v.render, 480, 700)
	const google = "替换原文（Google）"
	const baidu = "替换原文（百度翻译）"
	if err := tt.Click("复制 Google"); err != nil || copied != "你好" {
		t.Fatalf("could not copy completed translation: copied=%q, error=%v", copied, err)
	}
	if _, ok := tt.Find(google); !ok {
		t.Fatal("completed translation missing its replacement action")
	}
	if err := tt.Click(baidu); err == nil || len(written) != 0 {
		t.Fatalf("streaming card attempted replacement: %v, %v", written, err)
	}
	v.applyResult(TranslationUpdateMsg{ReqID: "run", Service: "baidu", Text: "您好"})
	tt.Frame()
	if err := tt.Click(baidu); err != nil || len(written) != 1 || written[0] != "您好" {
		t.Fatalf("clicked card wrote %v, error=%v", written, err)
	}
	if err := tt.Click(google); err == nil || len(written) != 1 {
		t.Fatalf("second card attempted replacement: %v, %v", written, err)
	}
}

func TestBubbleReuseDropsPreviousReplacement(t *testing.T) {
	// A reused selection bubble must get its availability from the new grab.
	m, b := newDismissTestBubble(t, "selection", "")
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{replaceText: func(string, int64, string) {}})
	tt := ui.NewTester(v.render, 480, 700)
	for _, target := range []*selection.Replacement{{}, nil} {
		b.replaceContent(cfg, "selection", "hello", "", "", nil)
		b.replacement = target
		v.applyState(m.state(b, cfg), false)
		v.applyMeta(RunMetaMsg{ReqID: b.reqID, Services: []string{"google"}})
		v.applyResult(TranslationUpdateMsg{ReqID: b.reqID, Service: "google", Text: "你好"})
		tt.Frame()
		if _, ok := tt.Find("替换原文（Google）"); ok != (target != nil) {
			t.Fatalf("target present=%t, replace button visible=%t", target != nil, ok)
		}
	}
}

func TestBubbleRevokesReplacementWhenComposerIsEdited(t *testing.T) {
	// Keeping the selection entry open while changing its draft used to
	// risk writing a translation that no longer matched the original source.
	cfg := testBubbleConfig()
	discarded := false
	v := newBubbleView(1, cfg, bubbleViewActions{
		replaceText: func(_ string, _ int64, _ string) {
			t.Fatal("edited source attempted replacement")
		},
		discardReplacement: func(sessionID string, showID int64) {
			discarded = sessionID == "sel" && showID == 1
		},
	})
	v.applyState(BubbleState{SessionID: "sel", ShowID: 1, ReqID: "run", Trigger: "selection", CanReplace: true,
		Text: "hello", Settings: cfg}, false)
	v.applyMeta(RunMetaMsg{ReqID: "run", Services: []string{"google"}})
	v.applyResult(TranslationUpdateMsg{ReqID: "run", Service: "google", Text: "你好"})
	tt := ui.NewTester(v.render, 480, 700)
	if _, ok := tt.Find("替换原文（Google）"); !ok {
		t.Fatal("editable selection is missing its replacement action")
	}
	if err := tt.Click("要翻译的原文"); err != nil {
		t.Fatal(err)
	}
	tt.Type("!")
	if err := tt.Click("替换原文（Google）"); err == nil || !discarded {
		t.Fatalf("edited source: discarded=%t, click error=%v", discarded, err)
	}
}

func TestBubbleReplacementDismissesBeforeWriting(t *testing.T) {
	// The old focus handoff hid and re-showed the same presentation.
	m, b := newDismissTestBubble(t, "selection", "")
	b.claimShow()
	entry, cancelEntry := context.WithCancel(t.Context())
	defer cancelEntry()
	editor := &selection.Replacement{}
	b.replacement, b.replacementContext = editor, entry
	session, showID := b.sessionID, b.showID
	target, owner, stopped := m.claimReplacement(b, session, showID)
	if target != editor || owner != entry || owner.Err() != nil {
		t.Fatal("dismissing the bubble revoked its accepted write")
	}
	defer target.Close()
	if !b.closeClaimed || b.canShow() || b.claimShow() || stopped.SessionID != session {
		t.Fatal("the accepted replacement left its presentation open")
	}
	if again, _, _ := m.claimReplacement(b, session, showID); again != nil {
		t.Fatal("the dismissed presentation accepted a second replacement")
	}
	cancelEntry()
	if !errors.Is(owner.Err(), context.Canceled) {
		t.Fatal("a newer entry could not cancel the detached write")
	}
}

func TestReplacementFeedbackWhenPasteIsUnavailable(t *testing.T) {
	// A disabled Paste command never dispatched a write to the editor.
	if got := replacementErrorMessage(selection.ErrPasteUnavailable); got != "当前位置无法粘贴译文" {
		t.Fatalf("disabled paste reported %q", got)
	}
}

func TestReplacementFeedbackAvoidsRetryForUnconfirmedWrite(t *testing.T) {
	if got := replacementErrorMessage(selection.ErrSourceChanged); got != "原选区已变化，请重新划词" {
		t.Fatalf("changed selection reported %q", got)
	}
	// Clipboard ownership can change while the editor still selects the same word.
	clipboardErr := errors.Join(selection.ErrClipboardVerification, selection.ErrSourceChanged)
	if got := replacementErrorMessage(clipboardErr); got != "无法核实剪贴板来源或内容，已取消替换" {
		t.Fatalf("clipboard verification failure reported %q", got)
	}
	err := errors.Join(selection.ErrReplacementUnconfirmed, clipboardErr)
	if got := replacementErrorMessage(err); got != "未能确认替换结果，请检查原应用" {
		t.Fatalf("unconfirmed write reported %q", got)
	}
}

func TestBubblePromptActions(t *testing.T) {
	// A summary should not replace the selection or use the translation target voice.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("openai", "zhipu")
	var written, spoken string
	v := newBubbleView(1, cfg, bubbleViewActions{
		replaceText: func(_ string, _ int64, text string) { written = text },
		speakText:   func(_, lang string, _ func(error)) func() { spoken = lang; return func() {} },
	})
	v.applyState(BubbleState{SessionID: "s", ShowID: 1, ReqID: "run", Trigger: "selection", CanReplace: true, Text: "input", Settings: cfg}, false)
	v.applyMeta(RunMetaMsg{ReqID: "run", Services: []string{"openai", "zhipu"}, TargetLang: "zh-HANS"})
	v.applyResult(TranslationUpdateMsg{ReqID: "run", Service: "openai", Mode: config.Summarize, Text: "Short answer"})
	v.applyResult(TranslationUpdateMsg{ReqID: "run", Service: "zhipu", Mode: config.Polish, Text: "Polished answer"})
	tt := ui.NewTester(v.render, 480, 700)
	if err := tt.Click("朗读 OpenAI · 总结"); err != nil || spoken != "en" {
		t.Fatalf("speech: %s %v", spoken, err)
	}
	if _, ok := tt.Find("替换原文（OpenAI · 总结）"); ok {
		t.Fatal("summary offered replacement")
	}
	if err := tt.Click("替换原文（智谱 · 润色）"); err != nil || written != "Polished answer" {
		t.Fatalf("replacement: %q %v", written, err)
	}
}
