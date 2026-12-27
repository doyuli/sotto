package bubble

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/providers/dictionary"
	"sotto/internal/service"
	"sotto/internal/translate"
	"sotto/internal/ui/shared"
)

func TestDictionaryCardWaitsForLookupResult(t *testing.T) {
	// A loading card could stay visible forever because skipped lookups emit no update.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("google", "dictionary")
	cfg.Services = cfg.Services.Reorder(cfg.Services.EnabledIDs()...)
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{
		ID: 1, ShowID: 1, Generation: 1, SessionID: "sess-1", ReqID: "req-1",
		Text: "古典", Trigger: "selection", TargetLang: "en", Settings: cfg,
	}, false)
	tt := ui.NewTester(v.render, 480, 560)
	assertDictionaryVisible := func(visible bool, stage string) {
		t.Helper()
		tt.Frame()
		if _, found := tt.Find("折叠 词典"); found != visible {
			t.Fatalf("dictionary visibility after %s = %t, want %t", stage, found, visible)
		}
	}
	assertDictionaryVisible(false, "a pending lookup")
	if _, found := tt.Find("折叠 Google"); !found {
		t.Fatal("translation service disappeared while loading")
	}
	v.submitComposer("zzznodictionaryentry")
	v.applyMeta(RunMetaMsg{ReqID: v.reqID, Services: cfg.Services.EnabledIDs()})
	v.applyResult(TranslationUpdateMsg{ReqID: v.reqID, Service: "google", Text: "未收录"})
	assertDictionaryVisible(false, "an unanswered lookup alongside a completed translation")
	if !tt.HasText("未收录") {
		t.Fatalf("missing translation: %v", tt.Texts())
	}

	v.submitComposer("classical")
	entry := &translate.DictionaryEntry{Word: "classical", Definitions: []translate.Definition{{Label: "a.", Text: "古典的"}}, Pronunciations: []translate.Pronunciation{{Accent: "", IPA: "ˈklæsikl"}}}
	result := entry.Result("dictionary")
	v.applyResult(TranslationUpdateMsg{ReqID: v.reqID, Service: result.Service, Text: result.Text, Dictionary: result.Dictionary})
	assertDictionaryVisible(true, "a successful lookup")
	v.StartRun("classical", "dictionary")
	assertDictionaryVisible(false, "retrying a lookup")
}

func TestDictionaryOnlyLeavesResultsEmptyWhenSkipped(t *testing.T) {
	// A skipped lookup used to show a dictionary card with a settings prompt.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("dictionary")
	for _, text := range []string{"古典", "This is a sentence.", "zzznodictionaryentry"} {
		t.Run(text, func(t *testing.T) {
			v := newBubbleView(1, cfg, bubbleViewActions{})
			v.applyState(BubbleState{
				ID: 1, ShowID: 1, Generation: 1, SessionID: "sess-1", ReqID: "req-1",
				Text: text, Trigger: "selection", Settings: cfg,
			}, false)
			v.applyMeta(RunMetaMsg{ReqID: "req-1", Services: cfg.Services.EnabledIDs()})
			var results []translate.Result
			translate.Run(t.Context(), cfg, nil, nil, translate.Request{Text: text}, func(res translate.Result) {
				results = append(results, res)
			})
			for _, res := range results {
				v.applyResult(TranslationUpdateMsg{ReqID: "req-1", Service: res.Service, Text: res.Text, Dictionary: res.Dictionary, Err: res.Err})
			}
			tt := ui.NewTester(v.render, 480, 480)
			tt.Frame()
			if _, found := tt.Find("折叠 词典"); found {
				t.Fatal("skipped lookup rendered a dictionary card")
			}
			if _, found := tt.Find("配置翻译服务"); found {
				t.Fatal("skipped lookup rendered a settings prompt")
			}
		})
	}
}

func TestDictionaryDoesNotOverrideDetectedLanguage(t *testing.T) {
	// English spelling matches used to survive non-English detection for online lookups.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("google", "dictionary", "youdaoweb")
	cfg.Services = cfg.Services.Reorder(cfg.Services.EnabledIDs()...)
	request := service.Request{Text: "Gift", SourceLang: "auto", TargetLang: "zh-HANS"}
	entry, err := (dictionary.Provider{}).Translate(t.Context(), request, service.Connection{})
	if err != nil || entry.Dictionary == nil {
		t.Fatalf("dictionary lookup = %+v, %v", entry, err)
	}
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{
		ID: 1, ShowID: 1, Generation: 1, SessionID: "sess-1", ReqID: "req-1",
		Text: request.Text, Trigger: "selection", TargetLang: request.TargetLang, Settings: cfg,
	}, false)
	v.applyResult(TranslationUpdateMsg{ReqID: "req-1", Service: entry.Service, Dictionary: entry.Dictionary, Text: entry.Text, DetectedLang: entry.DetectedLang})
	v.applyResult(TranslationUpdateMsg{ReqID: "req-1", Service: "youdaoweb", Dictionary: entry.Dictionary, Text: entry.Text})
	tt := ui.NewTester(v.render, 480, 480)
	tt.Frame()
	for _, service := range []string{"dictionary", "youdaoweb"} {
		if _, found := tt.Find("折叠 " + shared.ServiceName(service)); !found {
			t.Fatalf("%s entry should be visible before source detection", service)
		}
	}
	v.applyResult(TranslationUpdateMsg{ReqID: "req-1", Service: "google", Text: "毒药", DetectedLang: "de"})
	tt.Frame()
	for _, service := range []string{"dictionary", "youdaoweb"} {
		if _, found := tt.Find("折叠 " + shared.ServiceName(service)); found {
			t.Fatalf("%s entry stayed visible after German detection", service)
		}
	}
	v.applyResult(TranslationUpdateMsg{ReqID: "req-1", Service: "youdaoweb", Text: "毒物", DetectedLang: "de"})
	tt.Frame()
	if !tt.HasText("毒物") || !tt.HasText("毒药") {
		t.Fatalf("expected both German translations: %v", tt.Texts())
	}
	if err := tt.Click("交换语言"); err != nil || v.targetLang != "de" {
		t.Fatalf("swapped target language = %q, click error = %v", v.targetLang, err)
	}
}

func TestDictionaryCardPhonetics(t *testing.T) {
	// The card used to merge the accent labels when the transcriptions matched.
	for _, tc := range []struct {
		name  string
		entry translate.DictionaryEntry
		shown []string
		hide  []string
	}{
		{
			name: "different accents",
			entry: translate.DictionaryEntry{
				Word:           "water",
				Definitions:    []translate.Definition{{Label: "n.", Text: "水"}},
				Pronunciations: []translate.Pronunciation{{Accent: "英", IPA: "ˈwɔːtə"}, {Accent: "美", IPA: "ˈwɔːtər"}},
			},
			shown: []string{"英 /ˈwɔːtə/", "美 /ˈwɔːtər/"},
		},
		{
			name: "shared transcription",
			entry: translate.DictionaryEntry{
				Word:           "run",
				Definitions:    []translate.Definition{{Label: "v.", Text: "跑"}},
				Pronunciations: []translate.Pronunciation{{Accent: "英", IPA: "rʌn"}, {Accent: "美", IPA: "rʌn"}},
			},
			shown: []string{"英 /rʌn/", "美 /rʌn/"},
			hide:  []string{"英美"},
		},
		{
			name: "one accent",
			entry: translate.DictionaryEntry{
				Word:           "water",
				Definitions:    []translate.Definition{{Label: "n.", Text: "水"}},
				Pronunciations: []translate.Pronunciation{{Accent: "英", IPA: "ˈwɔːtə"}},
			},
			shown: []string{"英 /ˈwɔːtə/"},
			hide:  []string{"美 /"},
		},
		{
			name: "unlabeled transcription",
			entry: translate.DictionaryEntry{
				Word:           "run",
				Definitions:    []translate.Definition{{Label: "v.", Text: "跑"}},
				Pronunciations: []translate.Pronunciation{{Accent: "", IPA: "rʌn"}},
			},
			shown: []string{"/rʌn/"},
			hide:  []string{"英", "美"},
		},
		{
			name:  "no transcription",
			entry: translate.DictionaryEntry{Word: "run", Definitions: []translate.Definition{{Label: "v.", Text: "跑"}}},
			shown: []string{"run", "跑"},
			hide:  []string{"/"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newBubbleView(1, testBubbleConfig(), bubbleViewActions{})
			tt := ui.NewTester(func(c *ui.Context) {
				v.renderDictionary(c, lightBubblePalette, "dictionary", &tc.entry, true)
			}, 480, 110)
			tt.Frame()
			for _, text := range tc.shown {
				if !tt.HasText(text) {
					t.Errorf("missing %q in %v", text, tt.Texts())
				}
			}
			for _, text := range tc.hide {
				if tt.HasText(text) {
					t.Errorf("unexpected %q in %v", text, tt.Texts())
				}
			}
		})
	}
}

func TestDictionaryCardActions(t *testing.T) {
	// The generic translation card used to read the whole dictionary entry in the target language.
	for _, service := range []string{"dictionary", "youdaoweb"} {
		t.Run(service, func(t *testing.T) {
			testDictionaryCardActions(t, service)
		})
	}
}

func testDictionaryCardActions(t *testing.T, service string) {
	t.Helper()
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled(service, "google")
	cfg.Services = cfg.Services.Reorder(cfg.Services.EnabledIDs()...)
	var spokenText, spokenLanguage string
	v := newBubbleView(1, cfg, bubbleViewActions{
		speakText: func(text, lang string, _ func(bool), _ func(error)) func() {
			spokenText, spokenLanguage = text, lang
			return func() {}
		},
	})
	v.applyState(BubbleState{
		ID: 1, ShowID: 1, Generation: 1, SessionID: "sess-1", ReqID: "req-1",
		Text: "CLASSICAL", Trigger: "selection", TargetLang: "zh-HANS", Settings: cfg,
	}, false)
	entry := translate.DictionaryEntry{Word: "classical", Definitions: []translate.Definition{{Label: "a.", Text: "古典的, 经典的"}}, Pronunciations: []translate.Pronunciation{{Accent: "", IPA: "ˈklæsikl"}}}
	dictionaryText := entry.Result(service).Text
	v.applyResult(TranslationUpdateMsg{ReqID: "req-1", Service: service, Text: dictionaryText, Dictionary: &entry})
	v.applyResult(TranslationUpdateMsg{ReqID: "req-1", Service: "google", Text: "古典的"})
	tt := ui.NewTester(v.render, 480, 480)
	if err := tt.Click("朗读单词"); err != nil {
		t.Fatal(err)
	}
	if spokenText != entry.Word || spokenLanguage != "en" {
		t.Fatalf("dictionary spoke %q in %q, want the English word", spokenText, spokenLanguage)
	}
	if err := tt.Click("复制词条"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != dictionaryText {
		t.Fatalf("dictionary clipboard = %q", got)
	}
	if err := tt.Click("复制 Google"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "古典的" {
		t.Fatalf("translation clipboard = %q", got)
	}
	if err := tt.Click("折叠 " + shared.ServiceName(service)); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("复制词条"); ok {
		t.Fatal("collapsed dictionary still exposes its copy action")
	}
}

func TestDictionaryAccentPlaybackAndCopy(t *testing.T) {
	// Equal transcriptions can have separate recordings; copying must retain the
	// text of both accents and examples without leaking their playback references.
	cfg := testBubbleConfig()
	cfg.Services = cfg.Services.WithEnabled("youdaoweb")
	cfg.Services = cfg.Services.Reorder(cfg.Services.EnabledIDs()...)
	var played string
	var stopped []string
	v := newBubbleView(1, cfg, bubbleViewActions{playAudio: func(url string, _ func(error)) func() {
		played = url
		return func() { stopped = append(stopped, url) }
	}})
	v.applyState(BubbleState{ID: 1, Generation: 1, ShowID: 1, SessionID: "word", ReqID: "r", Text: "went", Trigger: "selection", Settings: cfg}, false)
	entry := translate.DictionaryEntry{
		Word:           "went",
		Pronunciations: []translate.Pronunciation{{Accent: "英", IPA: "went", AudioURL: "uk-recording"}, {Accent: "美", IPA: "went", AudioURL: "us-recording"}},
		Definitions:    []translate.Definition{{Text: "go 的过去式"}},
		Examples:       []translate.Example{{Source: "She went home.", Translation: "她回家了。"}},
	}
	result := entry.Result("youdaoweb")
	v.applyResult(TranslationUpdateMsg{ReqID: "r", Service: result.Service, Text: result.Text, Dictionary: result.Dictionary})
	tt := ui.NewTester(v.render, 480, 580)
	for _, click := range []struct{ label, url string }{{"播放英音", "uk-recording"}, {"播放美音", "us-recording"}} {
		if err := tt.Click(click.label); err != nil || played != click.url {
			t.Fatalf("click %s: played %q, err %v", click.label, played, err)
		}
	}
	// Accent buttons share the same player and must also be able to stop it.
	if err := tt.Click("停止播放美音"); err != nil {
		t.Fatal(err)
	}
	if len(stopped) != 2 || stopped[0] != "uk-recording" || stopped[1] != "us-recording" {
		t.Fatalf("stopped recordings = %v", stopped)
	}
	if !tt.HasText("她回家了。") {
		t.Fatal("missing translated example")
	}
	if err := tt.Click("复制词条"); err != nil {
		t.Fatal(err)
	}
	if got, want := tt.Clipboard(), "went\n英 /went/  美 /went/\ngo 的过去式\n\n例句\nShe went home.\n她回家了。"; got != want {
		t.Fatalf("copied %q, want %q", got, want)
	}
}
