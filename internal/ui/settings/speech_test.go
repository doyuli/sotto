package settings

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/plugin"
	"sotto/internal/plugin/spec"
	"sotto/internal/service/synthesis"
)

func TestSpeechSettingsPlayback(t *testing.T) {
	// A preview or editor click must never opt the user into sending selected text.
	cfg := config.Default()
	s := config.NewSpeechService()
	s.Name, s.Model, s.Voice, s.BaseURL = "工作", "sample-tts", "coral", "https://example.com/v1"
	cfg.Speech.Services = []config.SpeechService{s}
	var saved config.SpeechSettings
	var preview SpeechEdit
	stops := 0
	v := NewView(TabGeneral, cfg, Actions{
		SaveSettings: func(next config.Settings) error { saved = next.Speech; return nil },
		PreviewSpeech: func(edit SpeechEdit, text, lang string, rate float64, done func(error)) func() {
			preview = edit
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
	click("使用 工作")
	if saved.Engine != s.ID {
		t.Fatal("could not select online service")
	}
	click("在线合成失败时使用系统语音")
	if saved.Fallback || saved.Engine != s.ID {
		t.Fatal("preference lost engine")
	}
	click("试听 系统语音")
	click("通用")
	if stops != 2 {
		t.Fatal("preview survived navigation")
	}
}

func TestSpeechDraft(t *testing.T) {
	// Editing the draft during playback must cancel the old sample and keep credentials private.
	var saved, preview SpeechEdit
	var sample string
	stopped := false
	v := NewView(TabSpeech, config.Default(), Actions{
		SaveSpeech: func(edit SpeechEdit, remove bool) error { saved = edit; return nil },
		PreviewSpeech: func(edit SpeechEdit, text, lang string, rate float64, done func(error)) func() {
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
	for _, field := range [][2]string{{"Base URL", "https://example.com/v1/"}, {"API Key", "test-key"}, {"语音模型", "model"}, {"默认音色", "coral"}} {
		click("编辑" + field[0])
		tt.Type(field[1])
	}
	click("添加语言")
	click("英语")
	click("编辑英语音色")
	tt.Type("alloy")
	click("试听")
	if sample != "en" || preview.Service.For("en") != "alloy" || preview.Credentials["key"] != "test-key" {
		t.Fatalf("wrong preview %q %+v", sample, preview)
	}
	click("编辑英语音色")
	tt.Key(0, ui.KeyEnd)
	tt.Type("2")
	click("保存配置")
	drainSettingsTasks(v)
	if !stopped || saved.Service.For("en") != "alloy2" || preview.Service.For("en") != "alloy" || saved.Service.BaseURL != "https://example.com/v1" {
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
		PreviewSpeech: func(edit SpeechEdit, text, lang string, rate float64, done func(error)) func() {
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
	click("添加语言")
	click("英语")
	click("英语音色")
	click("有梅梅 · 词典美音")
	click("试听")
	if preview.Service.For("en") != "youmeimei" || preview.Credentials["secret"] != "another" || preview.Credentials["key"] != "" {
		t.Fatalf("wrong draft: %+v", preview)
	}
	backupPreview(t, tt, "speech-youdao")
	click("保存配置")
	drainSettingsTasks(v)
	if saved.Service.Kind() != config.SpeechYoudao || saved.Service.For("zh-HANS") != "youxiaoqin" || saved.Credentials["appkey"] != "sample" {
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
	click("获取音色")
	first := <-calls
	click("编辑资源区域")
	tt.Type("2")
	if first.Err() == nil {
		t.Fatal("stale voice lookup still running")
	}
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
