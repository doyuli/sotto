package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/plugin"
	"sotto/internal/service"
	"sotto/internal/service/synthesis"
	"sotto/internal/speech"
	"sotto/internal/ui/settings"
)

func TestSpeechChangeEndpoint(t *testing.T) {
	// An explicit address edit used to require a new key and reset the selected service.
	a, k := ocrApp(t)
	s := config.NewSpeechService()
	s.BaseURL, s.Model, s.Voice = "https://example.com/v1", "model", "voice"
	s.Languages = map[string]string{"zh-HANS": "chinese"}
	edit := settings.SpeechEdit{Service: s, Credentials: map[string]string{"key": "sample-secret"}}
	if err := a.saveSpeech(edit, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(a.cfgPath)
	if err != nil || strings.Contains(string(raw), edit.Credentials["key"]) || k.values[s.KeyName()] != edit.Credentials["key"] || a.cfg.Speech.Engine != config.SystemSpeech {
		t.Fatal("unsafe initial save")
	}
	cfg := a.settings().Clone()
	cfg.Speech.Engine = s.ID
	if err := a.updateSettings(cfg); err != nil {
		t.Fatal(err)
	}
	edit.Credentials["key"] = ""
	edit.Service.BaseURL = "https://changed.example/v1"
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	var target, auth string
	http.DefaultTransport = directionTransport(func(r *http.Request) (*http.Response, error) {
		target, auth = r.URL.String(), r.Header.Get("Authorization")
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ID3clip"))}, nil
	})
	preview := a.speechSynthesizer(t.Context(), edit, "en", 1, true)
	if _, err := preview(t.Context(), "sample"); err != nil || target != edit.Service.BaseURL+"/audio/speech" || auth != "Bearer sample-secret" || a.cfg.Speech.Services[0].BaseURL != s.BaseURL {
		t.Fatal("preview lost the saved key or committed the draft", err)
	}
	if err := a.saveSpeech(edit, false); err != nil || a.cfg.Speech.Engine != s.ID || !a.cfg.Speech.Services[0].Equal(edit.Service) || len(k.writes) != 1 {
		t.Fatal("editing the address changed selection or rewrote the key", err)
	}
	edit.Credentials["key"] = "changed-secret"
	edit.Service.BaseURL = "https://other.example/v1"
	if err := a.saveSpeech(edit, false); err != nil || a.cfg.Speech.Engine != s.ID || k.values[s.KeyName()] != "changed-secret" {
		t.Fatal("explicit key replacement lost the selection or key", err)
	}
	// A draft moved to loopback may drop authentication without losing selection.
	localEdit := settings.SpeechEdit{Service: s, Cleared: map[string]bool{"key": true}}
	localEdit.Service.BaseURL = "http://localhost:8787/v1"
	if len(a.speechIssues()[s.ID].Stored) != 1 {
		t.Fatal("missing saved credential in editor")
	}
	auth = "unexpected"
	if _, err := a.speechSynthesizer(t.Context(), localEdit, "en", 1, true)(t.Context(), "sample"); err != nil || auth != "" || k.values[s.KeyName()] != "changed-secret" {
		t.Fatal("draft removal sent or deleted the saved key", err)
	}
	if err := a.saveSpeech(localEdit, false); err != nil || a.cfg.Speech.Engine != s.ID || k.values[s.KeyName()] != "" || len(a.speechIssues()[s.ID].Stored) != 0 {
		t.Fatal("clearing an optional key changed selection or left a saved key", err)
	}
	localEdit.Cleared = nil
	localEdit.Credentials = map[string]string{"key": "local-key"}
	if err := a.saveSpeech(localEdit, false); err != nil {
		t.Fatal(err)
	}
	if status := a.speechIssues()[s.ID]; status.Issue != "" || len(status.Stored) != 1 || status.Stored[0] != "key" {
		t.Fatal("saved optional key cannot be cleared from the local account")
	}
	local := a.settings().Clone()
	local.Speech.Engine = config.SystemSpeech
	if err := a.updateSettings(local); err != nil {
		t.Fatal(err)
	}
	if err := a.updateSettings(cfg); err == nil {
		t.Fatal("stale service enabled")
	}
	if err := a.saveSpeech(edit, true); err != nil || k.values[s.KeyName()] != "" {
		t.Fatal("delete left key", err)
	}
}

func TestSpeechRegionEdit(t *testing.T) {
	// A resource region is editable on the same Azure account. A new account
	// in that region must still provide its own key.
	a, k := ocrApp(t)
	s := config.NewProviderSpeech(config.SpeechAzure)
	s.Region = "eastasia"
	a.cfg.Speech.Services = []config.SpeechService{s}
	a.cfg.Speech.Engine = s.ID
	k.values[s.KeyName()] = "azure-key"
	s.Region = "westus"
	if err := a.saveSpeech(settings.SpeechEdit{Service: s}, false); err != nil || a.cfg.Speech.Engine != s.ID || a.cfg.Speech.Services[0].Region != s.Region || len(k.writes) != 0 {
		t.Fatal("region change reset the account or rewrote its key", err)
	}
	s.ID = config.NewProviderSpeech(config.SpeechAzure).ID
	if err := a.saveSpeech(settings.SpeechEdit{Service: s}, false); err == nil {
		t.Fatal("new Azure account inherited a key")
	}
}

func TestSpeechCredentialIssues(t *testing.T) {
	// After a partial restore, an unreadable account must not hide a missing
	// second credential or mark a local endpoint as needing a key.
	a, store := ocrApp(t)
	cloud := config.NewProviderSpeech(config.SpeechYoudao)
	local := config.NewSpeechService()
	local.BaseURL, local.Model, local.Voice = "http://localhost:8787/v1", "model", "voice"
	other := config.NewProviderSpeech(config.SpeechSiliconFlow)
	a.cfg.Speech.Services = []config.SpeechService{cloud, local, other}
	store.values[cloud.CredentialName("appkey")] = "account"
	store.failRead = other.KeyName()
	issues := a.speechIssues()
	if len(issues) != 2 || !strings.Contains(issues[cloud.ID].Issue, "待配置") || !strings.Contains(issues[other.ID].Issue, "无法读取") {
		t.Fatalf("unexpected credential status: %v", issues)
	}
	store.values[cloud.CredentialName("secret")] = "secret"
	if issue := a.speechIssues()[cloud.ID].Issue; issue != "" {
		t.Fatalf("complete account still pending: %s", issue)
	}
}

func TestSpeechBackupMissingKey(t *testing.T) {
	// A settings-only restore must stay local when the selected service needs a key.
	a, _ := ocrApp(t)
	s := config.NewSpeechService()
	s.BaseURL, s.Model, s.Voice = "https://example.com/v1", "model", "voice"
	cfg := config.Default().Speech
	cfg.Services = []config.SpeechService{s}
	cfg.Engine = s.ID
	merge := serviceMerge{local: a.keys.Snapshot(nil), writes: map[string]string{}}
	got := merge.speech(a.cfg.Speech, cfg, true)
	if got.Engine != config.SystemSpeech || len(got.Services) != 1 || len(merge.pending) != 1 {
		t.Fatal("incomplete account activated")
	}
	merge.incoming = map[string]string{s.KeyName(): "restored"}
	got = merge.speech(a.cfg.Speech, cfg, true)
	if got.Engine != s.ID || merge.writes[s.KeyName()] != "restored" {
		t.Fatal("lost account on restore")
	}
}

func TestSpeechProviders(t *testing.T) {
	// Text must stay literal in SSML, and protocol-specific signing and
	// encoding must preserve the voice and rate selected for this clip.
	const input = "a <break/> & 你好"
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = directionTransport(func(r *http.Request) (*http.Response, error) {
		result := "ID3clip"
		switch r.URL.Host {
		case "eastasia.tts.speech.microsoft.com":
			if r.Header.Get("Ocp-Apim-Subscription-Key") != "token" {
				t.Fatal("Azure key")
			}
			if r.Method == "GET" {
				if r.URL.Path != "/cognitiveservices/voices/list" {
					t.Fatal(r.URL)
				}
				result = `[{"ShortName":"en-US-TestNeural","LocalName":"Test","Locale":"en-US"}]`
			} else {
				b, _ := io.ReadAll(r.Body)
				if r.URL.Path != "/cognitiveservices/v1" || !strings.Contains(string(b), `rate="+20%"`) || !strings.Contains(string(b), "a &lt;break/&gt; &amp; 你好") || !strings.Contains(string(b), "zh-CN-XiaoxiaoNeural") {
					t.Fatal(string(b))
				}
			}
		case "openapi.youdao.com":
			get := r.PostFormValue
			sign := fmt.Sprintf("%x", sha256.Sum256([]byte("app"+input+get("salt")+get("curtime")+"secret")))
			if r.URL.Path != "/ttsapi" || get("q") != input || get("sign") != sign || get("voiceName") != "youxiaoqin" || get("speed") != "1.2" {
				t.Fatal("Youdao request")
			}
		case "openspeech.bytedance.com":
			var body struct {
				Params struct {
					Text, Speaker string
					Audio         struct {
						Rate int `json:"speech_rate"`
					} `json:"audio_params"`
				} `json:"req_params"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Params.Text != input || body.Params.Speaker == "" || body.Params.Audio.Rate != 20 || r.Header.Get("X-Api-Key") != "token" || r.Header.Get("X-Api-Resource-Id") != "seed-tts-2.0" {
				t.Fatal("Doubao request")
			}
			result = `{"code":0,"data":"SUQz"}{"code":0,"data":null}{"code":0,"data":"Y2xpcA=="}{"code":20000000}`
		case "api.siliconflow.cn":
			var body struct{ Model, Voice, Input string }
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Input != input || body.Voice != body.Model+":anna" || r.URL.Path != "/v1/audio/speech" || r.Header.Get("Authorization") != "Bearer token" {
				t.Fatal("SiliconFlow request")
			}
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(result))}, nil
	})
	a, k := ocrApp(t)
	for _, kind := range []string{config.SpeechAzure, config.SpeechYoudao, config.SpeechVolcengine, config.SpeechSiliconFlow} {
		s := config.NewProviderSpeech(kind)
		creds := service.Credentials{"key": "token"}
		if kind == config.SpeechAzure {
			s.Region = "eastasia"
		}
		if kind == config.SpeechYoudao {
			creds = service.Credentials{"appkey": "app", "secret": "secret"}
		}
		if err := a.saveSpeech(settings.SpeechEdit{Service: s, Credentials: creds}, false); err != nil {
			t.Fatal(err)
		}
		edit := settings.SpeechEdit{Service: s}
		saved, err := a.speechCredentials(edit)
		if err != nil || len(saved) != len(creds) {
			t.Fatal("missing credential", kind, err)
		}
		if kind == config.SpeechAzure {
			list, err := a.speechVoices(t.Context(), edit)
			if err != nil || len(list) != 1 || list[0].ID != "en-US-TestNeural" {
				t.Fatal(list, err)
			}
		}
		data, err := synthesize(t.Context(), s, saved, synthesis.Request{Text: input, Lang: "zh-HANS", Rate: 1.2, Voice: s.For("zh")})
		if err != nil || string(data) != "ID3clip" {
			t.Fatal(kind, err)
		}
		if err = a.saveSpeech(edit, true); err != nil {
			t.Fatal(err)
		}
		for _, name := range keys.ForSpeech(s) {
			if k.values[name] != "" {
				t.Fatal("orphan key", name)
			}
		}
	}
}

func TestSpeechPluginLifecycle(t *testing.T) {
	// A restored binding must retain its credentials without loading or authorizing code.
	t.Cleanup(plugin.Close)
	a, k := ocrApp(t)
	p := testPluginCapabilities(t, `export function tts({text,voice,lang,rate},ctx){
 if(ctx.settings.apiKey!=="tts-secret"||voice!=="guest"||text!=="hi"||lang!=="en"||rate!==1)throw Error()
 return {type:"base64",value:"SUQzY2xpcA=="}
 }`, `["tts"]`)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(a.changePlugin(p.Prefix(), p, plugin.NetworkEdit{}))
	s := a.settings().Speech.Services[0]
	edit := settings.SpeechEdit{Service: s, Credentials: map[string]string{"apiKey": "tts-secret"}}
	must(a.saveSpeech(edit, false))
	cfg := a.settings().Clone()
	cfg.Speech.Engine = s.ID
	must(a.updateSettings(cfg))
	names := keys.ForSpeech(s)
	if len(names) != 1 || k.values[names[0]] != "tts-secret" {
		t.Fatal("missing speech secret")
	}
	// Editing a plugin option must keep its account and permissions intact.
	s.Plugin = s.Plugin.WithValues(plugin.Encode(map[string]string{"model": "new"}))
	must(a.saveSpeech(settings.SpeechEdit{Service: s}, false))
	cfg = a.settings().Clone()
	if cfg.Speech.Engine != s.ID || cfg.Speech.Services[0].Plugin != s.Plugin || p.NetworkAllowed() {
		t.Fatal("plugin option edit changed activation or network permissions")
	}
	creds, err := a.speechCredentials(settings.SpeechEdit{Service: s})
	must(err)
	audio, err := synthesize(t.Context(), s, creds, synthesis.Request{Text: "hi", Voice: "guest", Lang: "en", Rate: 1})
	must(err)
	if string(audio) != "ID3clip" {
		t.Fatal("plugin audio")
	}
	raw, err := json.Marshal(cfg)
	must(err)
	if strings.Contains(string(raw), "tts-secret") {
		t.Fatal("secret serialized")
	}
	must(a.changePlugin(p.Prefix(), nil, plugin.NetworkEdit{}))
	if a.settings().Speech.Engine != config.SystemSpeech || len(a.settings().Speech.Services) != 0 || k.values[names[0]] != "" {
		t.Fatal("uninstall failed")
	}
	var restored config.Settings
	must(json.Unmarshal(raw, &restored))
	merge := serviceMerge{local: k.Snapshot(nil), incoming: map[string]string{names[0]: "tts-secret"}, writes: map[string]string{}}
	got := merge.speech(config.Default().Speech, restored.Speech, true)
	if got.Engine != config.SystemSpeech || len(got.Services) != 1 || merge.missingPlugin != 1 || merge.writes[names[0]] != "tts-secret" {
		t.Fatal("lost restored binding")
	}
}

func TestSpeechPluginChunkLimit(t *testing.T) {
	// The host must split the very first request before the plugin sees the text.
	t.Cleanup(plugin.Close)
	received := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.URL.Query().Get("text")
		io.WriteString(w, "ok")
	}))
	defer server.Close()
	a, _ := ocrApp(t)
	a.speaker = speech.New()
	defer a.speaker.Close()
	p := testPluginCapabilities(t, `export async function tts({text},ctx){
		await ctx.http.get("`+server.URL+`/?text="+encodeURIComponent(text))
		throw Error("stop before native playback")
	}`, `{"tts":{"maxChars":2}}`)
	if err := a.changePlugin(p.Prefix(), p, plugin.NetworkEdit{Value: server.URL}); err != nil {
		t.Fatal(err)
	}
	edit := settings.SpeechEdit{Service: a.settings().Speech.Services[0], Credentials: map[string]string{"apiKey": "test"}}
	done := make(chan error, 1)
	if a.previewSpeech(edit, "一二三", "zh", 1, nil, func(err error) { done <- err }) == nil {
		t.Fatal("preview rejected")
	}
	err := <-done
	if err == nil || len(received) != 1 || <-received != "一二" {
		t.Fatalf("plugin did not receive the bounded first segment: %v", err)
	}
}

func TestSpeechSwitchCancelsOnlineRequest(t *testing.T) {
	// A request started under the old selection must not play after the user switches to local speech.
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	synctest.Test(t, func(t *testing.T) {
		a, _ := ocrApp(t)
		a.speaker = speech.New()
		defer a.speaker.Close()
		s := config.NewSpeechService()
		s.Model, s.BaseURL, s.Voice = "test", "http://localhost/v1", "test"
		a.cfg.Speech.Services = []config.SpeechService{s}
		a.cfg.Speech.Engine = s.ID
		started := make(chan context.Context, 1)
		http.DefaultTransport = directionTransport(func(r *http.Request) (*http.Response, error) {
			started <- r.Context()
			<-r.Context().Done()
			return nil, r.Context().Err()
		})
		done := make(chan error, 1)
		a.speak("hello", "en", nil, func(err error) { done <- err })
		request := <-started
		cfg := a.settings().Clone()
		cfg.Speech.Rate = 1.4
		a.applySettings(cfg)
		synctest.Wait()
		if request.Err() != nil {
			t.Fatal("unrelated preference interrupted speech")
		}
		cfg.Speech.Engine = config.SystemSpeech
		a.applySettings(cfg)
		synctest.Wait()
		if request.Err() == nil || len(done) != 1 || <-done != nil {
			t.Fatal("in-flight speech survived engine switch")
		}
	})
}

func TestSpeechCredentialSnapshot(t *testing.T) {
	// A transient keyring failure after the first clip must not break an active reading.
	a, k := ocrApp(t)
	s := config.NewProviderSpeech(config.SpeechSiliconFlow)
	a.cfg.Speech.Services = []config.SpeechService{s}
	a.cfg.Speech.Engine = s.ID
	k.values[s.KeyName()] = "sample"
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	calls := 0
	http.DefaultTransport = directionTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "Bearer sample" {
			t.Error("wrong credential")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ID3clip"))}, nil
	})
	ctx, release := plugin.Watch(t.Context(), s.ID)
	defer release()
	synth := a.speechSynthesizer(ctx, settings.SpeechEdit{Service: s}, "en", 1, false)
	if _, err := synth(t.Context(), "first"); err != nil {
		t.Fatal(err)
	}
	k.failRead = s.KeyName()
	if _, err := synth(t.Context(), "second"); err != nil {
		t.Fatal(err)
	}
	k.failRead = ""
	if err := a.saveSpeech(settings.SpeechEdit{Service: s, Credentials: map[string]string{"key": "new"}}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := synth(t.Context(), "third"); err == nil || calls != 2 {
		t.Fatal("committed key change did not retire speech snapshot")
	}
}

func TestSpeechRestoreAccountAndUndo(t *testing.T) {
	// A settings-only backup must not mix its voice or endpoint with the
	// local account's key. Explicit replacement and undo move all three.
	a, k := ocrApp(t)
	s := config.NewSpeechService()
	s.BaseURL, s.Model, s.Voice = "https://local.example/v1", "old", "one"
	a.cfg.Speech.Engine = s.ID
	a.cfg.Speech.Services = []config.SpeechService{s}
	k.values[s.KeyName()] = "local-key"
	next := a.settings().Clone()
	next.Speech.Rate = 1.3
	incoming := &next.Speech.Services[0]
	incoming.Voice = "two"
	incoming.Languages = map[string]string{"en": "three"}
	selection := config.BackupSelection{Sections: config.BackupSpeech}
	check := func(want config.SpeechService, key string) {
		t.Helper()
		cfg, err := config.Load(a.cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		for _, got := range []config.SpeechSettings{a.settings().Speech, cfg.Speech} {
			if got.Engine != want.ID || got.Rate != 1.3 || len(got.Services) != 1 || !got.Services[0].Equal(want) || k.values[want.KeyName()] != key {
				t.Fatalf("unexpected restored account: %+v", got)
			}
		}
	}
	if _, err := a.restoreSettingsBackup(t.Context(), fullBackup(next, nil), selection); err != nil {
		t.Fatal(err)
	}
	check(s, "local-key")
	incoming.BaseURL = "https://new.example/v1"
	if _, err := a.restoreSettingsBackup(t.Context(), fullBackup(next, nil), selection); err != nil {
		t.Fatal(err)
	}
	check(s, "local-key")
	data := fullBackup(next, map[string]string{s.KeyName(): "new-key"})
	if _, err := restoreWithChoice(t, a, data, selection.Sections, true); err != nil {
		t.Fatal(err)
	}
	check(*incoming, "new-key")
	file, err := a.previousBackup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.undoSettingsBackup(t.Context(), file); err != nil {
		t.Fatal(err)
	}
	check(s, "local-key")
}

func TestSpeechClearCredential(t *testing.T) {
	// Neither voice discovery nor playback should fall back to a key marked for removal.
	a, k := ocrApp(t)
	s := config.NewProviderSpeech(config.SpeechAzure)
	s.Region = "eastasia"
	a.cfg.Speech.Services, a.cfg.Speech.Engine = []config.SpeechService{s}, s.ID
	k.values[s.KeyName()] = "saved"
	edit := settings.SpeechEdit{Service: s, Cleared: map[string]bool{"key": true}}
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = directionTransport(func(*http.Request) (*http.Response, error) {
		t.Error("sent request without required credentials")
		return nil, fmt.Errorf("unexpected request")
	})
	if _, err := a.speechVoices(t.Context(), edit); err == nil {
		t.Fatal("loaded voices with a cleared key")
	}
	if _, err := a.speechSynthesizer(t.Context(), edit, "en", 1, true)(t.Context(), "sample"); err == nil || k.values[s.KeyName()] != "saved" {
		t.Fatal("preview used or deleted the saved key")
	}
	if err := a.saveSpeech(edit, false); err != nil {
		t.Fatal(err)
	}
	status := a.speechIssues()[s.ID]
	if a.cfg.Speech.Engine != config.SystemSpeech || status.Issue == "" || len(status.Stored) != 0 || k.values[s.KeyName()] != "" {
		t.Fatal("clearing a required key did not switch to system speech and retain the pending service")
	}
}

func TestSpeechClearOneOfTwoRequiredCredentials(t *testing.T) {
	// Clearing one key must not silently waive a different missing field when saving other edits.
	a, k := ocrApp(t)
	s := config.NewProviderSpeech(config.SpeechYoudao)
	a.cfg.Speech.Services = []config.SpeechService{s}
	key := s.CredentialName("appkey")
	k.values[key] = "saved"
	edit := settings.SpeechEdit{Service: s, Cleared: map[string]bool{"appkey": true}}
	edit.Service.Name = "renamed"
	if err := a.saveSpeech(edit, false); err == nil || k.values[key] != "saved" || !a.cfg.Speech.Services[0].Equal(s) {
		t.Fatal("clearing the app ID bypassed validation of the missing secret")
	}
	edit.Service = s
	if err := a.saveSpeech(edit, false); err != nil || k.values[key] != "" {
		t.Fatal("could not revoke the remaining credential without editing settings", err)
	}
}
