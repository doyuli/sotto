package app

import (
	"context"
	"slices"
	"sync"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/langdetect"
	"sotto/internal/plugin"
	"sotto/internal/providers/azure"
	"sotto/internal/providers/openai"
	"sotto/internal/providers/volcengine"
	"sotto/internal/providers/youdao"
	"sotto/internal/service"
	"sotto/internal/service/synthesis"
	"sotto/internal/speech"
	"sotto/internal/ui/settings"
	"sotto/internal/usermessage"
)

// Callers hold configWriteMu so a changed destination can never inherit a key.
func (a *application) speechCredentials(edit settings.SpeechEdit) (service.Credentials, error) {
	s := edit.Service
	if err := s.Validate(); err != nil {
		return nil, err
	}
	old, exists := a.settings().Speech.Find(s.ID)
	reuse := exists && old.SameEndpoint(s)
	fields := s.CredentialFields()
	creds, err := a.accountCredentials(s.ID, fields, edit.Credentials, reuse)
	if err != nil {
		return nil, err
	}
	if f, missing := fields.Missing(creds.Get); missing {
		return nil, usermessage.New("请填写" + f.Label)
	}
	return creds, nil
}

func (a *application) speechVoices(ctx context.Context, edit settings.SpeechEdit) ([]synthesis.Voice, error) {
	s := edit.Service
	ctx, stop := plugin.Watch(ctx, s.ID)
	defer stop()
	a.configWriteMu.Lock()
	creds, err := a.speechCredentials(edit)
	a.configWriteMu.Unlock()
	if err != nil {
		return nil, err
	}
	if s.Kind() == config.SpeechAzure {
		return azure.Voices(ctx, s.Region, creds["key"])
	}
	if p := s.Plugin.Package("tts"); p != nil && p.HasVoices() {
		result, err := s.Plugin.Run(ctx, "tts", map[string]any{"voices": true}, creds, nil)
		return result.Voices, err
	}
	return nil, usermessage.New("插件未提供音色列表，请手动填写音色 ID")
}

func (a *application) speechIssues() map[string]string {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	issues := make(map[string]string)
	for _, s := range a.settings().Speech.Services {
		if s.CredentialFields().Complete(nil) || s.Validate() != nil {
			continue
		}
		stored := a.keys.Snapshot(keys.ForSpeech(s))
		if stored.Err() != nil {
			issues[s.ID] = "暂时无法读取系统凭证，请稍后重试"
		} else if s.AccountStatus(stored.Get) != config.AccountComplete {
			issues[s.ID] = "待配置，缺少服务凭证"
		}
	}
	return issues
}

func (a *application) saveSpeech(edit settings.SpeechEdit, remove bool) error {
	a.configWriteMu.Lock()
	defer a.configWriteMu.Unlock()
	next := a.settings()
	cfg := &next.Speech
	cfg.Services = slices.Clone(cfg.Services)
	s := edit.Service
	if s.ID == config.SystemSpeech {
		cfg.System = s.VoiceSettings
		return a.commitService(next, true, nil)
	}
	idx := slices.IndexFunc(cfg.Services, func(old config.SpeechService) bool { return old.ID == s.ID })
	var writes map[string]string
	if remove {
		writes = make(map[string]string)
		if idx < 0 {
			return usermessage.New("语音服务不存在")
		}
		for _, name := range keys.ForSpeech(cfg.Services[idx]) {
			writes[name] = ""
		}
		cfg.Services = slices.Delete(cfg.Services, idx, idx+1)
		if cfg.Engine == s.ID {
			cfg.Engine = config.SystemSpeech
		}
	} else {
		creds, err := a.speechCredentials(edit)
		if err != nil {
			return err
		}
		reuse := idx >= 0 && s.SameEndpoint(cfg.Services[idx])
		writes = accountWrites(s.ID, creds, edit.Credentials, reuse)
		if idx < 0 {
			cfg.Services = append(cfg.Services, s)
		} else {
			if !reuse && cfg.Engine == s.ID {
				cfg.Engine = config.SystemSpeech
			}
			cfg.Services[idx] = s
		}
	}
	return a.commitService(next, true, writes)
}

func (a *application) speak(text, lang string, waiting func(bool), done func(error)) func() {
	if lang == "" || lang == "auto" {
		lang = langdetect.SpeechLanguage(text, "")
	}
	cfg := a.settings().Speech
	s, online := cfg.Find(cfg.Engine)
	if !online {
		s = config.SpeechService{ID: config.SystemSpeech, VoiceSettings: cfg.System}
	}
	return a.playSpeech(settings.SpeechEdit{Service: s}, text, lang, cfg.Rate, false, waiting, done)
}

func (a *application) previewSpeech(edit settings.SpeechEdit, text, lang string, rate float64, waiting func(bool), done func(error)) func() {
	return a.playSpeech(edit, text, lang, rate, true, waiting, done)
}

func (a *application) playSpeech(edit settings.SpeechEdit, text, lang string, rate float64, preview bool, waiting func(bool), done func(error)) func() {
	s := edit.Service
	if s.ID == config.SystemSpeech {
		return a.speaker.SpeakWith(text, lang, speech.Options{Rate: rate, Voice: s.VoiceSettings.For(lang)}, done)
	}
	cfg := a.settings().Speech
	opts := speech.Options{
		Rate: rate, Voice: cfg.System.For(lang), Waiting: waiting,
		// A preview must reveal a broken configuration, even with fallback enabled.
		Fallback: !preview && cfg.Fallback,
	}
	if p := s.Plugin.Package("tts"); p != nil {
		opts.MaxChars = p.Capabilities.TTS.MaxChars
	}
	// Watch the entire utterance, including audio already fetched for the
	// next clip. Credential changes retire this snapshot for all providers.
	watched, release := plugin.Watch(context.Background(), s.ID)
	opts.Synthesize = a.speechSynthesizer(watched, edit, lang, rate, preview)
	stop := a.speaker.SpeakWith(text, lang, opts, func(err error) {
		release()
		if done != nil {
			done(err)
		}
	})
	if stop == nil {
		release()
		return nil
	}
	context.AfterFunc(watched, stop)
	return stop
}

// Defer the keyring read until the worker starts. Clips share one account
// snapshot, so a long selection cannot mix credentials from different saves.
func (a *application) speechSynthesizer(watched context.Context, edit settings.SpeechEdit, lang string, rate float64, preview bool) func(context.Context, string) ([]byte, error) {
	s := edit.Service
	base := synthesis.Request{Lang: config.SpeechLanguage(lang), Voice: s.For(lang), Rate: rate}
	credentials := sync.OnceValues(func() (service.Credentials, error) {
		a.configWriteMu.Lock()
		defer a.configWriteMu.Unlock()
		if err := watched.Err(); err != nil {
			return nil, err
		}
		if !preview {
			active := a.settings().Speech
			current, ok := active.Find(active.Engine)
			if !ok || !current.SameSynthesis(s) {
				return nil, usermessage.New("语音服务已更改，请重新朗读")
			}
		}
		return a.speechCredentials(edit)
	})
	return func(ctx context.Context, chunk string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		creds, err := credentials()
		if err != nil {
			return nil, err
		}
		if err := watched.Err(); err != nil {
			return nil, err
		}
		request := base
		request.Text = chunk
		return synthesize(ctx, s, creds, request)
	}
}

func synthesize(ctx context.Context, s config.SpeechService, creds service.Credentials, r synthesis.Request) ([]byte, error) {
	switch s.Kind() {
	case config.SpeechAzure:
		return azure.Speech(ctx, s.Region, creds["key"], r)
	case config.SpeechVolcengine:
		return volcengine.Speech(ctx, creds["key"], s.Model, r)
	case config.SpeechYoudao:
		return youdao.Speech(ctx, creds["appkey"], creds["secret"], r)
	case config.SpeechSiliconFlow:
		return openai.Speech(ctx, config.SiliconSpeechURL, creds["key"], s.Model, r.Voice, r.Text, r.Rate)
	case config.SpeechOpenAI:
		return openai.Speech(ctx, s.BaseURL, creds["key"], s.Model, r.Voice, r.Text, r.Rate)
	case plugin.Provider:
		result, err := s.Plugin.Run(ctx, "tts", map[string]any{"text": r.Text, "lang": r.Lang, "voice": r.Voice, "rate": r.Rate}, creds, nil)
		return result.Audio, err
	default:
		return nil, usermessage.New("当前版本不支持此语音服务")
	}
}
