package bubble

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/dictionary/mdict"
	"sotto/internal/translate"
)

func TestMDictShowsLoadingUntilPreviewLoads(t *testing.T) {
	// The WebView used to show a blank surface before its first page loaded.
	v := newBubbleView(1, testBubbleConfig(), bubbleViewActions{})
	v.visible = true
	// The headless Tester uses these only as placement identities.
	current, previous := new(ui.TestWebView), new(ui.TestWebView)
	v.mdict.view = current
	v.mdict.loading = true
	v.publishPreview()
	hit := translate.MDictHit{Definition: "みず"}
	tt := ui.NewTester(func() {
		ui.Column().Children(func() {
			v.renderMDict(lightBubblePalette, &hit)
			ui.Text("下一本词典")
		})
	}, 480, 500)
	belowLoading, ok := tt.Find("下一本词典")
	if !ok {
		t.Fatal("the next dictionary should be visible")
	}
	if !tt.HasText("正在加载词条…") || tt.HasText(hit.Definition) || tt.WebViewAt(ui.Point{X: 100, Y: 20}) != nil {
		t.Fatal("the loading indicator should occupy the preview before the first page loads")
	}
	if got := tt.Image().RGBAAt(100, 20).A; got != 255 {
		t.Fatalf("the loading surface did not cover the WebView: alpha = %d", got)
	}
	v.applyMDictLayout(previous, 0, 52, -1, false)
	tt.Frame()
	if !tt.HasText("正在加载词条…") || tt.WebViewAt(ui.Point{X: 100, Y: 20}) != nil {
		t.Fatal("a finished load from a previous WebView replaced the indicator")
	}
	v.applyMDictLayout(current, 0, 52, -1, false)
	v.failMDictLoad(current) // A failed subsequent link must leave Back available.
	tt.Frame()
	if tt.HasText("正在加载词条…") || tt.HasText(hit.Definition) || tt.WebViewAt(ui.Point{X: 100, Y: 20}) != current {
		t.Fatal("the finished WebView did not replace the indicator")
	}
	if belowPage, ok := tt.Find("下一本词典"); !ok || belowPage.Y >= belowLoading.Y {
		t.Fatal("a short word retained the loading placeholder's height")
	}
	// A font-size change can leave the measured CSS height unchanged.
	v.settings.Appearance.BodyFontSize = 24
	v.publishPreview()
	tt.Frame()
	if belowZoomed, ok := tt.Find("下一本词典"); !ok || belowZoomed.Y <= 52 {
		t.Fatal("enlarging the text left the preview at its old height")
	}
}

func TestMDictPreviewHeightHoldIsScopedToARefresh(t *testing.T) {
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("dictionary")
	cfg.Services = cfg.Services.Reorder(cfg.Services.EnabledIDs()...)
	height := 480
	var run RunReq
	v := newBubbleView(1, cfg, bubbleViewActions{
		run: func(req RunReq) { run = req },
		onHeightMeasured: func(m bubbleHeightMeasurement) {
			height = m.targetHeight(height, bubbleMaxHeight)
		},
	})
	v.applyState(BubbleState{
		SessionID: "mdict-refresh", ReqID: "old", Text: "hello", Settings: cfg,
	}, true)
	v.setMDictVisible(true)
	msg := TranslationUpdateMsg{
		ReqID: "old", Service: "dictionary", MDict: &translate.MDictResult{
			Hits: []translate.MDictHit{{ID: "book", Title: "词典", Definition: "你好"}},
		},
	}
	v.applyResult(msg)
	// Stand in for the native preview's loading state while Tester lays out its text fallback.
	v.mdict.loading = true
	tt := ui.NewTester(v.render, 480, 480)
	tt.Frame()
	if height >= 480 {
		t.Fatalf("an ordinary preview retained the opening height of %d DIP", height)
	}

	msg.MDict.Hits[0].Definition = strings.Repeat("较长释义\n", 15)
	v.applyResult(msg)
	tt.Frame()
	before := height
	if before < 400 {
		t.Fatalf("the long entry only reached %d DIP", before)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("world")
	tt.Key(0, ui.KeyEnter)
	if run.Text != "world" {
		t.Fatalf("the edited query was not submitted: %+v", run)
	}
	msg.ReqID = run.ReqID
	msg.MDict.Hits[0].Definition = "世界"
	v.applyResult(msg)
	v.mdict.loading = true
	v.finishRun(run.ReqID)
	tt.Frame()
	if height != before {
		t.Fatalf("the refreshed entry resized during preview load: %d → %d", before, height)
	}
	v.applyMDictLayout(nil, 0, 52, -1, false)
	tt.Frame()
	if height >= before {
		t.Fatalf("the loaded preview retained the previous height of %d DIP", height)
	}
}

func TestMDictUsesBubbleScrollForLongEntriesAndLinks(t *testing.T) {
	// The fixed inner viewport hid the rest of the article from the bubble's scroll.
	v := newBubbleView(1, testBubbleConfig(), bubbleViewActions{})
	v.visible = true
	view := new(ui.TestWebView)
	v.mdict.view = view
	v.navigateMDict(false)
	first := v.mdict.navigation
	v.applyMDictLayout(view, first, 900, -1, false)
	hit := translate.MDictHit{ID: "book", Title: "词典", Word: "water"}
	tt := ui.NewTester(func() {
		ui.ScrollView().Ref(&v.viewport).Style(s.Width(s.Fill), s.Height(s.Fill)).TrackScroll(v.scroll).Children(func() {
			ui.Text("词典标题").Style(s.Height(60))
			v.renderMDict(lightBubblePalette, &hit)
			v.renderMDictTools(lightBubblePalette, &hit, true)
		})
	}, 480, 450)
	// A headword anchor that is already visible should not pull the whole bubble up.
	v.navigateMDict(false)
	v.applyMDictLayout(view, v.mdict.navigation, 920, 8, true)
	tt.Frame()
	tt.Frame()
	if v.scroll.Y() != 0 {
		t.Fatalf("the visible linked headword moved the viewport to %v", v.scroll.Y())
	}
	v.navigateMDict(true)
	v.applyMDictLayout(view, v.mdict.navigation, 900, -1, false)
	tt.Frame()
	tt.Scroll(ui.Point{X: 100, Y: 30}, 0, 2000)
	if button, ok := tt.Find("复制 词典 词条"); !ok || button.Y+button.H > 450 || v.scroll.Y() < 500 {
		t.Fatalf("the outer scroll did not reach the end of the entry: button=%v, y=%v", button, v.scroll.Y())
	}
	position := v.scroll.Y()
	v.navigateMDict(false)
	v.applyMDictLayout(view, first, 120, -1, false) // Old WebView work must not resize the new page.
	if v.mdict.height != 900 {
		t.Fatal("a stale measurement resized the linked entry")
	}
	v.applyMDictLayout(view, v.mdict.navigation, 1100, 380, true)
	tt.Frame()
	tt.Frame()
	if v.scroll.Y() != 440 {
		t.Fatalf("linked fragment scrolled to %v, want 440", v.scroll.Y())
	}
	// A link can revisit the first page before Back traverses both visits.
	v.navigateMDict(false)
	v.applyMDictLayout(view, v.mdict.navigation, 900, 110, true)
	tt.Frame()
	tt.Frame()
	v.navigateMDict(true)
	v.applyMDictLayout(view, v.mdict.navigation, 1100, -1, false)
	tt.Frame()
	tt.Frame()
	if v.scroll.Y() != 440 {
		t.Fatalf("first Back scrolled to %v, want 440", v.scroll.Y())
	}
	v.navigateMDict(true)
	v.applyMDictLayout(view, v.mdict.navigation, 900, -1, false)
	tt.Frame()
	tt.Frame()
	if v.scroll.Y() != position {
		t.Fatalf("Back scrolled to %v, want %v", v.scroll.Y(), position)
	}
}

func TestMDictFailedOpeningPageShowsCopyableDefinition(t *testing.T) {
	// A native load failure used to uncover an empty page despite a local definition.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("dictionary")
	cfg.Services = cfg.Services.Reorder(cfg.Services.EnabledIDs()...)
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.setMDictVisible(true)
	v.applyState(BubbleState{SessionID: "s", ReqID: "r", Text: "water", Settings: cfg}, false)
	hit := translate.MDictHit{ID: "book", Title: "词典", Word: "water", Definition: "水"}
	v.applyResult(TranslationUpdateMsg{ReqID: "r", Service: "dictionary",
		MDict: &translate.MDictResult{Hits: []translate.MDictHit{hit}}})
	view := new(ui.TestWebView)
	closed := 0
	v.mdict.view, v.mdict.loading = view, true
	v.mdict.close = func() { closed++ }
	v.failMDictLoad(new(ui.TestWebView))
	if closed != 0 {
		t.Fatal("a stale failure closed the current page")
	}
	v.failMDictLoad(view)
	tt := ui.NewTester(v.render, 480, 600)
	if closed != 1 || !tt.HasText("水") {
		t.Fatal("the failed preview was not replaced by its local definition")
	}
	// MDict used to place the copy button above the entry, unlike other cards.
	definition, foundDefinition := tt.Find(hit.Definition)
	copyButton, foundCopy := tt.Find("复制 词典 词条")
	if !foundDefinition || !foundCopy || copyButton.Y < definition.Y+definition.H {
		t.Fatalf("copy button should be below the definition: definition=%v, copy=%v", definition, copyButton)
	}
	if err := tt.Click("复制 词典 词条"); err != nil || tt.Clipboard() != hit.CopyText() {
		t.Fatalf("fallback copy = %q, %v", tt.Clipboard(), err)
	}
}

func TestMDictCardHeaderNavigatesWithoutCollapsing(t *testing.T) {
	// The back button is a sibling of the collapse control and only appears
	// once the embedded page has somewhere to go back to.
	title := "牛津高阶"
	canGoBack := ui.NewSignal(false)
	backs, toggles := 0, 0
	tt := ui.NewTester(func() {
		ui.Dynamic(func() {
			var back func()
			if canGoBack.Get() {
				back = func() {
					backs++
					canGoBack.Set(false)
				}
			}
			renderCardHeader(lightBubblePalette, title, false, false, back, func() { toggles++ })
		})
	}, 480, 80)
	root, ok := tt.Find("折叠 " + title)
	if !ok {
		t.Fatal("root card header is missing")
	}
	if _, ok := tt.Find("返回上一词条"); ok {
		t.Fatal("opening entry showed a back button")
	}
	canGoBack.Set(true)
	tt.Frame()
	linked, ok := tt.Find("折叠 " + title)
	if !ok {
		t.Fatal("linked entry card header is missing")
	}
	back, ok := tt.Find("返回上一词条")
	titleBounds, foundTitle := tt.Find(title)
	if !ok || !foundTitle || back.X < titleBounds.X+titleBounds.W || back.X+back.W >= linked.X+linked.W-24 {
		t.Fatalf("back control must sit beside the title and before the collapse icon: title=%v back=%v header=%v", titleBounds, back, linked)
	}
	if linked != root {
		t.Fatalf("jumping moved the collapse control from %v to %v", root, linked)
	}
	tt.ClickAt(ui.Point{X: linked.X + linked.W - 20, Y: linked.Y + linked.H/2})
	if toggles != 1 || backs != 0 {
		t.Fatal("clicking the right edge must still toggle the card")
	}
	if err := tt.Click("返回上一词条"); err != nil {
		t.Fatal(err)
	}
	if backs != 1 || toggles != 1 {
		t.Fatalf("back click ran back %d times and toggled the card %d times", backs, toggles)
	}
	if _, ok := tt.Find("返回上一词条"); ok {
		t.Fatal("back button remained visible at the opening entry")
	}
	if err := tt.Click("折叠 " + title); err != nil || toggles != 2 {
		t.Fatalf("collapse control failed: toggles=%d, err=%v", toggles, err)
	}
}

func TestMDictCardsOpenVisibleOriginalAndCopySelectedBook(t *testing.T) {
	// Only the expanded book opens, and a failed preview waits for an explicit retry.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("dictionary")
	cfg.Services = cfg.Services.Reorder(cfg.Services.EnabledIDs()...)
	var opened []string
	v := newBubbleView(1, cfg, bubbleViewActions{newMDictView: func(url string) (*mygo.WebView, error) {
		opened = append(opened, url)
		return nil, errors.New("no native WebView in the tester")
	}})
	v.setMDictVisible(true)
	v.applyState(BubbleState{ID: 1, Generation: 1, ShowID: 1, SessionID: "word", ReqID: "r", Text: "水", Trigger: "selection", Settings: cfg}, false)
	tt := ui.NewTester(v.render, 480, 600)
	if len(opened) != 0 {
		t.Fatal("created dictionary WebView without a match")
	}
	v.applyResult(TranslationUpdateMsg{ReqID: "r", Service: "dictionary", MDict: &translate.MDictResult{
		Hits: []translate.MDictHit{{ID: "oxford", Title: "牛津高阶 · 汉英反查", Word: "水", Definition: "water"}, {ID: "japanese", Title: "日汉双解学习词典", Word: "水", Definition: strings.Repeat("みず\n", 45)}},
	}})
	tt.Frame()
	if len(opened) != 1 || opened[0] != mdict.EntryURL("oxford", "水") || !tt.HasText("water") {
		t.Fatalf("initial preview: opened=%v, texts=%v", opened, tt.Texts())
	}
	if err := tt.Click("展开 日汉双解学习词典"); err != nil {
		t.Fatal(err)
	}
	if len(opened) != 2 || !tt.HasText("みず") {
		t.Fatal("switching books should open its preview once and fall back on failure")
	}
	tt.Frame()                                   // Present the fallback mounted by the visibility callback.
	tt.Scroll(ui.Point{X: 240, Y: 400}, 0, 2000) // A long definition puts the card actions below the viewport.
	if err := tt.Click("重试原版"); err != nil {
		t.Fatal(err)
	}
	if len(opened) != 3 || opened[2] != mdict.EntryURL("japanese", "水") {
		t.Fatalf("opened = %v", opened)
	}
	if _, ok := tt.Find("复制 牛津高阶 · 汉英反查 词条"); ok {
		t.Fatal("previous book remained expanded")
	}
	if !tt.HasText("みず") {
		t.Fatal("definition missing when the system WebView is unavailable")
	}
	tt.Frame() // Present the fallback mounted by the visibility callback.
	tt.Scroll(ui.Point{X: 240, Y: 400}, 0, 2000)
	if err := tt.Click("复制 日汉双解学习词典 词条"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); !strings.Contains(got, "みず") || strings.Contains(got, "water") {
		t.Fatalf("copy = %q", got)
	}
}

func TestMDictHiddenResultWaitsForVisibleWindow(t *testing.T) {
	// A pinned job may finish after its window has gone to another workspace.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("dictionary")
	cfg.Services = cfg.Services.Reorder(cfg.Services.EnabledIDs()...)
	opens := 0
	var height float64
	firstResults := 0
	v := newBubbleView(1, cfg, bubbleViewActions{onHeightMeasured: func(m bubbleHeightMeasurement) {
		height = m.height
		if m.firstResult {
			firstResults++
		}
	}, newMDictView: func(string) (*mygo.WebView, error) {
		opens++
		return nil, errors.New("no native WebView in the tester")
	}})
	v.applyState(BubbleState{ID: 1, SessionID: "word", ShowID: 1, Pinned: true, ReqID: "r", Text: "水", Settings: cfg}, false)
	msg := TranslationUpdateMsg{ReqID: "r", Service: "dictionary", MDict: &translate.MDictResult{
		Hits: []translate.MDictHit{{ID: "ja", Title: "日汉词典", Word: "水", Definition: "みず"}},
	}}
	v.setMDictVisible(false)
	v.applyResult(msg)
	if opens != 0 {
		t.Fatal("hidden window created a WebView")
	}
	tt := ui.NewTester(v.render, 480, 600)
	tt.Frame()
	hiddenHeight := height
	if firstResults != 0 {
		t.Fatal("hidden content claimed first-result placement")
	}
	v.setMDictVisible(true)
	tt.Frame()
	tt.Frame()
	if hiddenHeight == 0 || height <= hiddenHeight || firstResults != 1 {
		t.Fatalf("restored entry placement: hidden %v, visible %v, first results %d", hiddenHeight, height, firstResults)
	}
	if opens != 1 || !tt.HasText("みず") {
		t.Fatal("restoring the window should open the selected preview and fall back on failure")
	}
	if err := tt.Click("折叠 日汉词典"); err != nil {
		t.Fatal(err)
	}
	v.setMDictVisible(false)
	v.setMDictVisible(true)
	if opens != 1 {
		t.Fatal("restoring a collapsed card opened a WebView")
	}
	cfg.Services = cfg.Services.WithEnabled()
	v.ApplySettings(cfg)
	v.applyResult(msg)
	if opens != 1 {
		t.Fatal("late result opened a disabled dictionary")
	}
	v.onStopped(RunStoppedMsg{SessionID: "word", ShowID: 1, Revision: 2})
	if card := v.cards["dictionary"]; card != nil {
		t.Fatal("dismissed window retained the dictionary result")
	}
}

func TestMDictPreviewWaitsForScroll(t *testing.T) {
	// Slow or oversized results above the dictionary must not launch a WebView offscreen.
	opens := 0
	v := newBubbleView(1, testBubbleConfig(), bubbleViewActions{newMDictView: func(string) (*mygo.WebView, error) {
		opens++
		return nil, errors.New("native preview unavailable")
	}})
	hit := translate.MDictHit{ID: "book", Word: "water", Definition: "水"}
	v.setMDictVisible(true)
	v.selectMDict(hit.ID)
	tt := ui.NewTester(func() {
		ui.ScrollView().Style(s.Width(480), s.Height(300)).Children(func() {
			ui.Box().Style(s.Height(700))
			v.renderMDict(lightBubblePalette, &hit)
		})
	}, 480, 300)
	tt.Frame()
	if opens != 0 {
		t.Fatal("offscreen result opened a WebView")
	}
	tt.Scroll(ui.Point{X: 100, Y: 150}, 0, 1000)
	tt.Frame()
	if opens != 1 || !tt.HasText("水") {
		t.Fatalf("scroll: opens=%d, texts=%v", opens, tt.Texts())
	}
}
