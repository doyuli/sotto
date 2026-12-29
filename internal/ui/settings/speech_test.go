package settings

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/plugin"
	"sotto/internal/plugin/spec"
	"sotto/internal/service/synthesis"
	"sotto/internal/usermessage"
)

func TestSpeechSettingsPlayback(t *testing.T) {
	// A preview or editor click must never opt the user into sending selected text.
	cfg := config.Default()
	s := config.NewSpeechService()
	s.Name, s.Model, s.Voice, s.BaseURL = "工作", "sample-tts", "coral", "https://example.com/v1"
	cfg.Speech.Services = []config.SpeechService{s}
	var saved config.SpeechSettings
	var preview SpeechEdit
	var previewRate float64
	stops := 0
	v := NewView(TabGeneral, cfg, Actions{
		SaveSettings: func(next config.Settings) error { saved = next.Speech; return nil },
		PreviewSpeech: func(edit SpeechEdit, text, lang string, rate float64, waiting func(bool), done func(error)) func() {
			preview = edit
			previewRate = rate
			return func() { stops++; done(nil) }
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 560)
	click := func(name string) { t.Helper(); settingsClick(t, tt, name); drainSettingsTasks(v); tt.Frame() }
	click("语音合成")
	backupPreview(t, tt, "speech")
	tt.SetDark(true)
	tt.Frame()
	backupPreview(t, tt, "speech-dark")
	tt.SetDark(false)
	tt.Frame()
	click("试听 工作")
	if preview.Service.ID != s.ID || saved.Engine != "" {
		t.Fatal("preview selected the service")
	}
	click("停止 工作")
	click("编辑 工作")
	backupPreview(t, tt, "speech-edit")
	click("取消")
	if stops != 1 || saved.Engine != "" {
		t.Fatal("editor changed the selection")
	}
	// A sample should stop when its engine or rate changes, but not for unrelated settings.
	click("试听 系统语音")
	click("使用 工作")
	if saved.Engine != s.ID || stops != 2 {
		t.Fatal("switching services left the previous sample playing")
	}
	click("试听 工作")
	click("在线合成失败时使用系统语音")
	if saved.Fallback || saved.Engine != s.ID || stops != 2 {
		t.Fatal("fallback preference changed the service or its sample")
	}
	slider, ok := tt.Find("调整朗读速度")
	if !ok {
		t.Fatal("missing speech rate slider")
	}
	tt.ClickAt(ui.Point{X: slider.X + slider.W - 2, Y: slider.Y + slider.H/2})
	drainSettingsTasks(v)
	tt.Frame()
	if stops != 3 || saved.Rate == previewRate {
		t.Fatal("speed change left the old sample playing")
	}
	click("试听 系统语音")
	if previewRate != saved.Rate {
		t.Fatal("next preview used the old speed")
	}
	click("通用")
	if stops != 4 {
		t.Fatal("preview survived navigation")
	}
}

// Rebuilding the cancel button when synthesis finished lost the release
// and left the sample playing after the user clicked to stop it.
func TestSpeechPreviewStopDuringSynthesis(t *testing.T) {
	for _, menu := range []bool{false, true} {
		name := "有道智云"
		if menu {
			name = "有小美 · 美式英语"
		}
		t.Run(name, func(t *testing.T) {
			cfg := config.Default()
			cfg.Speech.Services = []config.SpeechService{config.NewProviderSpeech(config.SpeechYoudao)}
			var progress func(bool)
			var finish func(error)
			var starts, stops int
			v := NewView(TabSpeech, cfg, Actions{
				PreviewSpeech: func(_ SpeechEdit, _, _ string, _ float64, waiting func(bool), done func(error)) func() {
					starts++
					progress, finish = waiting, done
					return func() { stops++ }
				},
			})
			defer v.Dispose()
			tt := ui.NewTester(v.Render, 820, 660)
			defer tt.Close()
			if menu {
				settingsClick(t, tt, "编辑 有道智云")
				settingsClick(t, tt, "自动匹配语言")
			}
			settingsClick(t, tt, "试听 "+name)
			progress(true)
			tt.Frame()
			button, ok := tt.Find("取消合成 " + name)
			if !ok {
				t.Fatal("missing cancel button")
			}
			tt.Press(button.Center(), 0)
			progress(false)
			tt.Frame()
			tt.Release(button.Center())
			tt.Frame()
			if starts != 1 || stops != 1 {
				t.Fatalf("starts %d, stops %d", starts, stops)
			}
			// A release after natural completion must not start another preview.
			settingsClick(t, tt, "试听 "+name)
			tt.Press(button.Center(), 0)
			synctest.Test(t, func(t *testing.T) {
				finish(nil)
				synctest.Wait()
			})
			tt.Release(button.Center())
			tt.Frame()
			if starts != 2 || stops != 1 {
				t.Fatalf("release after completion: starts %d, stops %d", starts, stops)
			}
			checkSettingsBindings(t, tt)
		})
	}
}

func TestSpeechVoicePreviewFailure(t *testing.T) {
	// The popup covered the dialog error, leaving failed previews indistinguishable from silence.
	complete := func(done func(error), message string) {
		t.Helper()
		synctest.Test(t, func(t *testing.T) {
			done(usermessage.New(message))
			synctest.Wait()
		})
	}
	cfg := config.Default()
	cfg.Speech.Services = []config.SpeechService{config.NewProviderSpeech(config.SpeechYoudao)}
	var finish func(error)
	v := NewView(TabSpeech, cfg, Actions{
		PreviewSpeech: func(edit SpeechEdit, text, lang string, rate float64, waiting func(bool), done func(error)) func() {
			finish = done
			return func() {}
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 560)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label) }
	click("编辑 有道智云")
	click("添加语言")
	click("英语")
	click("试听 有小美 · 美式英语")
	first := finish
	click("试听 有小英 · 英式英语")
	complete(first, "连接超时")
	tt.Frame()
	if tt.HasText("试听失败") || tt.HasText("连接超时") {
		t.Fatal("stale failure replaced the current preview")
	}
	complete(finish, "请检查凭证")
	tt.Frame()
	backupPreview(t, tt, "speech-preview-error")
	assertSettingsTooltip(t, tt, "试听失败", "请检查凭证")
	click("试听 有小英 · 英式英语")
	if tt.HasText("试听失败") || tt.HasText("请检查凭证") {
		t.Fatal("retry kept the previous error")
	}
}

func TestSpeechDraft(t *testing.T) {
	// Editing the draft during playback must cancel the old sample and keep credentials private.
	var saved, preview SpeechEdit
	var sample string
	stopped := false
	v := NewView(TabSpeech, config.Default(), Actions{
		SaveSpeech: func(edit SpeechEdit, remove bool) error { saved = edit; return nil },
		PreviewSpeech: func(edit SpeechEdit, text, lang string, rate float64, waiting func(bool), done func(error)) func() {
			preview = edit
			sample = lang
			return func() { stopped = true }
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 740)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label) }
	click("添加在线语音服务")
	click("添加 OpenAI 兼容")
	for _, field := range [][2]string{{"Base URL", "https://example.com/v1/"}, {"API Key", "test-key"}, {"语音模型", "model"}} {
		click("编辑" + field[0])
		tt.Type(field[1])
	}
	backupPreview(t, tt, "speech-config")
	// Switching to an empty voice list used to move the tabs and save button.
	bounds := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		return r
	}
	tab, save := bounds("音色设置"), bounds("保存配置")
	click("音色设置")
	backupPreview(t, tt, "speech-empty-voice")
	if bounds("音色设置") != tab || bounds("保存配置") != save {
		t.Error("switching tabs moved the speech editor")
	}
	// A missing ID should leave a discoverable control without sending a request.
	play := bounds("试听 默认音色")
	tt.ClickAt(ui.Point{X: play.X + play.W/2, Y: play.Y + play.H/2})
	if sample != "" {
		t.Fatal("preview sent without a voice ID")
	}
	click("编辑默认音色")
	tt.Type("alloy")
	click("试听 默认音色")
	if sample != "zh-HANS" {
		t.Fatalf("unexpected default sample %q", sample)
	}
	click("添加语言")
	click("英语")
	if !stopped {
		t.Fatal("switching language left the default sample playing")
	}
	tt.Type("alloy")
	// Identical IDs in different rows still need distinct language samples.
	stopped = false
	click("试听 英语音色")
	backupPreview(t, tt, "speech-manual")
	if sample != "en" || preview.Service.For("en") != "alloy" || preview.Credentials["key"] != "test-key" {
		t.Fatalf("wrong preview %q %+v", sample, preview)
	}
	click("编辑英语音色")
	tt.Key(0, ui.KeyEnd)
	tt.Type("2")
	click("保存配置")
	drainSettingsTasks(v)
	if !stopped || saved.Service.Voice != "alloy" || saved.Service.For("en") != "alloy2" || preview.Service.For("en") != "alloy" || saved.Service.BaseURL != "https://example.com/v1" {
		t.Fatalf("stopped=%v saved=%+v preview=%+v", stopped, saved, preview)
	}
}

func TestSystemSpeechEditor(t *testing.T) {
	// Restoring settings from another device must leave stale voice IDs replaceable.
	cfg := config.Default()
	cfg.Speech.System.Voice = "unavailable"
	var saved SpeechEdit
	v := NewView(TabSpeech, cfg, Actions{SaveSpeech: func(edit SpeechEdit, remove bool) error { saved = edit; return nil }})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 560)
	settingsClick(t, tt, "编辑 系统语音")
	settingsClick(t, tt, "音色不可用，将自动匹配")
	settingsClick(t, tt, "自动匹配语言")
	backupPreview(t, tt, "speech-system")
	settingsClick(t, tt, "保存配置")
	drainSettingsTasks(v)
	if saved.Service.ID != config.SystemSpeech || saved.Service.Voice != "" {
		t.Fatal("failed to reset voice")
	}
}

func TestSpeechProviderCatalog(t *testing.T) {
	// Going back from a draft must discard credentials before selecting another provider.
	var saved, preview SpeechEdit
	v := NewView(TabSpeech, config.Default(), Actions{
		SaveSpeech: func(edit SpeechEdit, remove bool) error { saved = edit; return nil },
		PreviewSpeech: func(edit SpeechEdit, text, lang string, rate float64, waiting func(bool), done func(error)) func() {
			preview = edit
			return func() {}
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 660)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label) }
	click("添加在线语音服务")
	backupPreview(t, tt, "speech-catalog")
	tt.SetDark(true)
	tt.Frame()
	backupPreview(t, tt, "speech-catalog-dark")
	tt.SetDark(false)
	tt.Frame()
	click("添加 微软 Azure")
	click("编辑API Key")
	tt.Type("azure-secret")
	backupPreview(t, tt, "speech-azure")
	click("返回添加服务")
	click("添加 有道智云")
	click("编辑应用 ID")
	tt.Type("sample")
	click("编辑应用密钥")
	tt.Type("another")
	click("音色设置")
	click("添加语言")
	click("英语")
	click("试听 有梅梅 · 词典美音")
	click("有梅梅 · 词典美音")
	if preview.Service.For("en") != "youmeimei" || preview.Credentials["secret"] != "another" || preview.Credentials["key"] != "" {
		t.Fatalf("wrong draft: %+v", preview)
	}
	backupPreview(t, tt, "speech-youdao")
	click("保存配置")
	drainSettingsTasks(v)
	if saved.Service.Provider != config.SpeechYoudao || saved.Service.For("zh-HANS") != "youxiaoqin" || saved.Credentials["appkey"] != "sample" {
		t.Fatal(saved)
	}
}

func TestSpeechVoiceLoading(t *testing.T) {
	// A lookup belongs to the current editor, including while the user revises the region.
	calls := make(chan context.Context, 2)
	release := make(chan struct{})
	var saved SpeechEdit
	v := NewView(TabSpeech, config.Default(), Actions{
		SpeechVoices: func(ctx context.Context, edit SpeechEdit) ([]synthesis.Voice, error) {
			calls <- ctx
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-release:
				return []synthesis.Voice{{ID: "en-US-SampleNeural", Name: "Sample", Lang: "en-US"}}, nil
			}
		},
		SaveSpeech: func(edit SpeechEdit, remove bool) error { saved = edit; return nil },
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 660)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label) }
	click("添加在线语音服务")
	click("添加 微软 Azure")
	click("编辑资源区域")
	tt.Type("eastasia")
	click("音色设置")
	click("获取音色")
	first := <-calls
	click("服务配置")
	click("编辑资源区域")
	tt.Type("2")
	if first.Err() == nil {
		t.Fatal("stale voice lookup still running")
	}
	click("音色设置")
	click("获取音色")
	second := <-calls
	close(release)
	<-second.Done()
	tt.Frame()
	click("自动匹配语言")
	backupPreview(t, tt, "speech-voices")
	click("Sample")
	click("保存配置")
	drainSettingsTasks(v)
	if saved.Service.Voice != "en-US-SampleNeural" {
		t.Fatal("voice not selected")
	}
}

func TestSpeechPluginEditor(t *testing.T) {
	// Credentials must not be copied into portable plugin options.
	defer plugin.Close()
	pack := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{
		Source: plugin.SourceBob, ID: "test.voice", Name: "Sample TTS", Version: "1.0", Capabilities: spec.Capabilities{TTS: &spec.TTSCapability{MaxChars: 400}},
		Settings: map[string]plugin.Field{"apiKey": {Type: "secret", Label: "插件密钥", Required: true}, "speaker": {Type: "text", Label: "发音人", Default: ""}},
	}}
	plugin.Publish(pack.Prefix(), pack, "")
	var saved SpeechEdit
	v := NewView(TabSpeech, config.Default(), Actions{SaveSpeech: func(edit SpeechEdit, remove bool) error { saved = edit; return nil }})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 580)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label) }
	click("添加在线语音服务")
	click("添加 Sample TTS")
	click("编辑发音人")
	tt.Type("Alice")
	click("编辑插件密钥")
	tt.Type("private")
	backupPreview(t, tt, "speech-plugin")
	click("保存配置")
	drainSettingsTasks(v)
	opts := saved.Service.Plugin.Data().Values.Map()
	if saved.Credentials["apiKey"] != "private" || len(opts) != 1 || opts["speaker"] != "Alice" || saved.Service.Plugin.Package("tts") != pack {
		t.Fatal("plugin settings not isolated")
	}
}

func TestSpeechVoiceAudition(t *testing.T) {
	// Trying a candidate must neither commit it nor use an existing language override.
	cfg := config.Default()
	s := config.NewProviderSpeech(config.SpeechYoudao)
	s.Languages = map[string]string{"en": "youmeimei"}
	cfg.Speech.Services = []config.SpeechService{s}
	var saved SpeechEdit
	var samples []string
	var progress func(bool)
	stops := 0
	v := NewView(TabSpeech, cfg, Actions{
		SaveSpeech: func(edit SpeechEdit, remove bool) error { saved = edit; return nil },
		PreviewSpeech: func(edit SpeechEdit, text, lang string, rate float64, waiting func(bool), done func(error)) func() {
			if text == "" || text != speechSamples[lang] {
				t.Fatal("wrong sample", lang, text)
			}
			progress = waiting
			samples = append(samples, lang+"/"+edit.Service.For(lang))
			return func() { stops++; done(nil) }
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 660)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label) }
	hover := func(name string) {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("missing voice %q", name)
		}
		tt.MoveTo(ui.Point{X: r.X + 6, Y: r.Y + r.H/2})
		tt.Frame()
	}
	click("编辑 有道智云")
	click("自动匹配语言")
	backupPreview(t, tt, "speech-choices")
	hover("试听 有小美 · 美式英语")
	backupPreview(t, tt, "speech-audition")
	click("试听 有小美 · 美式英语")
	if progress == nil {
		t.Fatal("missing synthesis progress callback")
	}
	first := progress
	first(true)
	tt.Frame()
	backupPreview(t, tt, "speech-loading")
	if _, ok := tt.Find("取消合成 有小美 · 美式英语"); !ok {
		t.Fatal("pending sample cannot be canceled")
	}
	first(false)
	tt.Frame()
	if _, ok := tt.Find("停止试听 有小美 · 美式英语"); !ok {
		t.Fatal("completed synthesis still pending")
	}
	hover("有小英 · 英式英语")
	backupPreview(t, tt, "speech-compare")
	click("试听 有小英 · 英式英语")
	// A late update from the first sample must not change the second button.
	first(true)
	tt.Frame()
	click("停止试听 有小英 · 英式英语")
	click("试听 有小绍 · 中英混读")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if got := strings.Join(samples, ","); got != "en/youxiaomei,en/youxiaoying,zh-HANS/youxiaoshao" || stops != 3 {
		t.Fatalf("samples %q, stops %d", got, stops)
	}
	tt.SetDark(true)
	tt.Frame()
	click("英语音色")
	hover("试听 有小绍 · 中英混读")
	backupPreview(t, tt, "speech-audition-dark")
	click("试听 有小绍 · 中英混读")
	hover("试听 有小英 · 英式英语")
	backupPreview(t, tt, "speech-compare-dark")
	if samples[len(samples)-1] != "en/youxiaoshao" {
		t.Fatal("preview ignored the language row", samples)
	}
	click("有小英 · 英式英语")
	if stops != 4 {
		t.Fatal("selection left candidate playing")
	}
	click("英语音色")
	click("试听 有小美 · 美式英语")
	tt.ClickAt(ui.Point{X: 10, Y: 10})
	tt.Frame()
	if stops != 5 {
		t.Fatal("dismissing the voice menu left a candidate playing")
	}
	click("英语音色")
	click("试听 有小美 · 美式英语")
	progress(true)
	tt.Frame()
	click("取消合成 有小美 · 美式英语")
	if stops != 6 {
		t.Fatal("cancel left synthesis running")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click("保存配置")
	drainSettingsTasks(v)
	if saved.Service.Voice != "" || saved.Service.Languages["en"] != "youxiaoying" {
		t.Fatal("only selecting a name should change the draft", saved.Service.VoiceSettings)
	}
}

func TestSpeechCompareServices(t *testing.T) {
	// The page used to send a Chinese sample even when comparing English overrides.
	cfg := config.Default()
	s := config.NewProviderSpeech(config.SpeechYoudao)
	s.Languages = map[string]string{"en": "youmeimei"}
	cfg.Speech.Services = []config.SpeechService{s}
	cfg.Speech.System.Languages = map[string]string{"en": "local"}
	cfg.Speech.Rate = 1.3
	var calls []string
	var stops int
	var progress func(bool)
	v := NewView(TabSpeech, cfg, Actions{
		PreviewSpeech: func(edit SpeechEdit, text, lang string, rate float64, waiting func(bool), done func(error)) func() {
			if lang != "en" || text != speechSamples["en"] || rate != 1.3 {
				t.Fatalf("wrong sample %q, %q at %v", lang, text, rate)
			}
			progress = waiting
			calls = append(calls, edit.Service.For(lang))
			return func() { stops++; done(nil) }
		},
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 560)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label) }
	click("选择试听语言")
	click("英语")
	click("试听 系统语音")
	click("试听 有道智云")
	progress(true)
	tt.Frame()
	click("取消合成 有道智云")
	click("试听 有道智云")
	click("选择试听语言")
	click("日语")
	if stops != 3 || strings.Join(calls, ",") != "local,youmeimei,youmeimei" {
		t.Fatal(stops, calls)
	}
}

func TestSpeechRestoreLanguageDefault(t *testing.T) {
	// Hearing the inherited voice must ignore only the override, without saving or clearing it.
	cfg := config.Default()
	s := config.NewProviderSpeech(config.SpeechYoudao)
	s.Voice = "youxiaoying"
	s.Languages = map[string]string{"en": "youmeimei", "ja": "youkejiang"}
	cfg.Speech.Services = []config.SpeechService{s}
	var saved SpeechEdit
	var samples []string
	v := NewView(TabSpeech, cfg, Actions{
		PreviewSpeech: func(edit SpeechEdit, text, lang string, rate float64, waiting func(bool), done func(error)) func() {
			samples = append(samples, lang+"/"+edit.Service.For(lang))
			return func() {}
		},
		SaveSpeech: func(edit SpeechEdit, remove bool) error { saved = edit; return nil },
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 560)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label) }
	click("选择试听语言")
	click("英语")
	click("编辑 有道智云")
	// The automatic option must bypass both the explicit default and the English override.
	click("有小英 · 英式英语")
	// The select centers its current choice. Scroll back to the automatic option.
	menu, ok := tt.Find("选择音色")
	if !ok {
		t.Fatal("missing voice menu")
	}
	tt.Scroll(ui.Point{X: menu.X + menu.W/2, Y: menu.Y + menu.H/2}, 0, -menu.H)
	click("试听 自动匹配语言")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click("英语音色")
	click("试听 使用默认音色")
	click("试听 有小美 · 美式英语")
	backupPreview(t, tt, "speech-english")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click("取消")
	click("试听 有道智云")
	if strings.Join(samples, ",") != "en/youxiaomei,en/youxiaoying,en/youxiaomei,en/youmeimei" || saved.Service.ID != "" {
		t.Fatal(samples, saved)
	}
	click("编辑 有道智云")
	click("英语音色")
	click("使用默认音色")
	click("服务配置")
	click("音色设置")
	click("保存配置")
	drainSettingsTasks(v)
	if saved.Service.Voice != "youxiaoying" || len(saved.Service.Languages) != 1 || saved.Service.Languages["ja"] != "youkejiang" {
		t.Fatal(saved)
	}
}

func TestSpeechVoiceSearch(t *testing.T) {
	// Searching a long catalog should not hide candidates after switching languages.
	cfg := config.Default()
	s := config.NewProviderSpeech(config.SpeechAzure)
	s.Region = "eastasia"
	cfg.Speech.Services = []config.SpeechService{s}
	var saved SpeechEdit
	fetched := make(chan context.Context, 1)
	v := NewView(TabSpeech, cfg, Actions{
		SpeechVoices: func(ctx context.Context, edit SpeechEdit) ([]synthesis.Voice, error) {
			fetched <- ctx
			voices := []synthesis.Voice{{ID: "ja-JP-Test", Name: "测试日语", Lang: "ja-JP"}}
			for _, r := range "ABCDEFGHIJKLM" {
				voices = append(voices, synthesis.Voice{ID: "en-US-" + string(r), Name: "Speaker " + string(r), Lang: "en-US"})
			}
			// Repeated IDs cannot represent separate choices. A blank ID
			// would silently erase the override when the draft is saved.
			return append(voices, synthesis.Voice{ID: "en-US-M", Name: "Duplicate"}, synthesis.Voice{ID: " ", Name: "Blank"}), nil
		},
		SaveSpeech: func(edit SpeechEdit, remove bool) error { saved = edit; return nil },
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 560)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label) }
	click("编辑 微软 Azure")
	click("获取音色")
	request := <-fetched
	<-request.Done()
	tt.Frame()
	click("添加语言")
	click("英语")
	if tt.HasText("Duplicate") || tt.HasText("Blank") {
		t.Fatal("offered ambiguous voice choices")
	}
	click("搜索音色名称或 ID")
	tt.Type("us-m")
	backupPreview(t, tt, "speech-search")
	click("Speaker M")
	click("英语音色")
	if _, ok := tt.Find("Speaker A"); !ok {
		t.Fatal("reopening the voice menu kept the previous filter")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click("添加语言")
	click("日语")
	click("测试日语")
	click("保存配置")
	drainSettingsTasks(v)
	if saved.Service.For("en") != "en-US-M" || saved.Service.For("ja") != "ja-JP-Test" {
		t.Fatal(saved.Service.Languages)
	}
}

func TestSpeechLanguageRows(t *testing.T) {
	// A row preview must use its own language, even while the page previews another one.
	cfg := config.Default()
	s := config.NewProviderSpeech(config.SpeechYoudao)
	s.Languages = map[string]string{"ja": "youkejiang"}
	cfg.Speech.Services = []config.SpeechService{s}
	var saved SpeechEdit
	var samples []string
	var stops int
	v := NewView(TabSpeech, cfg, Actions{
		PreviewSpeech: func(edit SpeechEdit, text, lang string, rate float64, waiting func(bool), done func(error)) func() {
			samples = append(samples, lang+"/"+edit.Service.For(lang))
			return func() { stops++ }
		},
		SaveSpeech: func(edit SpeechEdit, remove bool) error { saved = edit; return nil },
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 660)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label) }
	click("编辑 有道智云")
	click("添加语言")
	backupPreview(t, tt, "speech-add-language")
	click("英语")
	click("有小英 · 英式英语")
	backupPreview(t, tt, "speech-language-rows")
	click("试听 英语音色")
	click("移除英语音色")
	if stops != 1 || strings.Join(samples, ",") != "en/youxiaoying" {
		t.Fatal(samples, stops)
	}
	click("添加语言")
	click("英语")
	click("试听 有小美 · 美式英语")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click("试听 日语音色")
	click("保存配置")
	drainSettingsTasks(v)
	if stops != 3 || strings.Join(samples, ",") != "en/youxiaoying,en/youxiaomei,ja/youkejiang" || len(saved.Service.Languages) != 1 || saved.Service.Languages["ja"] != "youkejiang" {
		t.Fatal(samples, stops, saved.Service.Languages)
	}
}

func TestSpeechLongVoiceList(t *testing.T) {
	// A newly added language below the fold must stay reachable without pushing
	// the save button out of the smallest settings window.
	cfg := config.Default()
	s := config.NewSpeechService()
	s.Name, s.Model, s.BaseURL, s.Voice = "工作", "model", "http://localhost/v1", "alloy"
	s.Languages = map[string]string{"en": "a", "ja": "b", "ko": "c", "fr": "d", "de": "e", "ru": "f", "es": "g", "pt": "h"}
	cfg.Speech.Services = []config.SpeechService{s}
	var saved SpeechEdit
	var preview string
	v := NewView(TabSpeech, cfg, Actions{
		PreviewSpeech: func(edit SpeechEdit, text, lang string, rate float64, waiting func(bool), done func(error)) func() {
			preview = lang + "/" + edit.Service.For(lang)
			return func() {}
		},
		SaveSpeech: func(edit SpeechEdit, remove bool) error { saved = edit; return nil },
	})
	defer v.Dispose()
	tt := ui.NewTester(v.Render, 820, 560)
	tt.SetDark(true)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label) }
	click("编辑 工作")
	click("添加语言")
	click("意大利语")
	tt.Type("nova")
	backupPreview(t, tt, "speech-long")
	click("试听 意大利语音色")
	if preview != "it/nova" {
		t.Fatalf("could not preview the newly focused row: %q", preview)
	}
	click("服务配置")
	click("编辑语音模型")
	tt.Key(0, ui.KeyEnd)
	tt.Type("2")
	click("保存配置")
	drainSettingsTasks(v)
	if saved.Service.For("it") != "nova" || saved.Service.Model != "model2" {
		t.Fatal("switching tabs lost focus or draft changes")
	}
}

func TestSpeechEditCredentialRemoval(t *testing.T) {
	// A staged removal must follow the draft across tabs, but never survive Cancel.
	cfg := config.Default()
	s := config.NewSpeechService()
	s.Name, s.BaseURL, s.Model, s.Voice = "工作", "https://example.com/v1", " model ", "alloy"
	cfg.Speech.Services, cfg.Speech.Engine = []config.SpeechService{s}, s.ID
	var preview, saved SpeechEdit
	v := NewView(TabSpeech, cfg, Actions{
		SpeechIssues: func() map[string]EngineCredentialStatus {
			if saved.Cleared["key"] {
				return map[string]EngineCredentialStatus{s.ID: {Issue: "待配置，缺少服务凭证"}}
			}
			return map[string]EngineCredentialStatus{s.ID: {Stored: []string{"key"}}}
		},
		PreviewSpeech: func(edit SpeechEdit, _, _ string, _ float64, _ func(bool), _ func(error)) func() {
			preview = edit
			return nil
		},
		SaveSpeech: func(edit SpeechEdit, _ bool) error { saved = edit; return nil },
	})
	defer v.Dispose()
	drainSettingsTasks(v)
	tt := ui.NewTester(v.Render, 820, 560)
	click := func(label string) { t.Helper(); settingsClick(t, tt, label) }
	click("编辑 工作")
	click("服务配置")
	click("清除API Key")
	backupPreview(t, tt, "speech-clear")
	click("音色设置")
	click("试听 默认音色")
	if !preview.Cleared["key"] {
		t.Fatal("preview dropped the staged removal")
	}
	click("取消")
	click("编辑 工作")
	click("服务配置")
	click("清除API Key")
	click("撤销清除API Key")
	// A pasted loopback URL should make the key optional before saving.
	click("编辑Base URL")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(" http://localhost:8787/v1/ ")
	assertServiceFieldOptional(t, tt, "编辑API Key", true)
	click("清除API Key")
	backupPreview(t, tt, "speech-clear-local")
	click("音色设置")
	click("试听 默认音色")
	if !preview.Cleared["key"] || preview.Service.BaseURL != "http://localhost:8787/v1" {
		t.Fatal("preview did not follow the edited address and key removal")
	}
	click("服务配置")
	// Return to the selected cloud service to verify required-key removal.
	click("编辑Base URL")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(s.BaseURL)
	assertServiceFieldOptional(t, tt, "编辑API Key", false)
	click("保存配置")
	drainSettingsTasks(v)
	drainSettingsTasks(v)
	// Trimming a restored model must not turn removal into a model edit.
	if !saved.Cleared["key"] || !saved.Service.Equal(s) {
		t.Fatal("save dropped the staged removal or changed the account")
	}
	// Saving and credential readback finish off the UI thread. Render the list before clicking Edit again.
	tt.Frame()
	click("编辑 工作")
	click("服务配置")
	if _, ok := tt.Find("清除API Key"); ok {
		t.Fatal("reopened editor still offered to remove a deleted key")
	}
}
