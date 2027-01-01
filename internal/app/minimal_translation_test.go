package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/selection"
	"sotto/internal/translate"
	"sotto/internal/ui/bubble"
)

func TestMinimalJobLoadingOnlyWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A quick translation must not leave a delayed placeholder behind.
		var task entryTask
		updates, complete := make(chan string, 2), make(chan translate.Result, 1)
		show := func(text string) { updates <- text }
		done := func(result translate.Result) bool { complete <- result; return true }
		task.runMinimalJob(t.Context(), func(context.Context, func(string)) translate.Result {
			return translate.Result{Text: "快速译文"}
		}, show, done)
		time.Sleep(minimalLoadingDelay)
		synctest.Wait()
		if len(updates) != 0 || (<-complete).Text != "快速译文" {
			t.Fatal("fast result displayed a loading state")
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go task.runMinimalJob(ctx, func(ctx context.Context, _ func(string)) translate.Result {
			<-ctx.Done()
			return translate.Result{}
		}, show, done)
		synctest.Wait()
		time.Sleep(minimalLoadingDelay - time.Millisecond)
		if len(updates) != 0 {
			t.Fatal("loading appeared before the delay")
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if len(updates) != 1 || <-updates != "" || len(complete) != 0 {
			t.Fatal("pending job did not display loading")
		}
		cancel()
		if (<-complete).Text != "" {
			t.Fatal("canceled job returned a translation")
		}
	})
}

func TestMinimalJobFirstChunkSkipsTheLoadingState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var task entryTask
		updates := make(chan string, 2)
		done := make(chan translate.Result, 1)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go task.runMinimalJob(ctx, func(ctx context.Context, progress func(string)) translate.Result {
			progress("第一段")
			<-ctx.Done()
			progress("已经取消")
			return translate.Result{}
		}, func(text string) { updates <- text }, func(result translate.Result) bool { done <- result; return true })
		if got := <-updates; got != "第一段" {
			t.Fatalf("first update = %q", got)
		}
		time.Sleep(2 * minimalLoadingDelay)
		synctest.Wait()
		cancel()
		<-done
		if len(updates) != 0 {
			t.Fatal("loading or stale text arrived after the first chunk")
		}
	})
}

func TestMinimalJobsOutliveTheirEntries(t *testing.T) {
	// Reusing the acquisition context would discard the first translation.
	a := &application{}
	first := a.entry.begin(true)
	firstCtx, ok := a.beginMinimalJob(first)
	if !ok {
		t.Fatal("first job rejected")
	}
	second := a.entry.begin(true)
	secondCtx, ok := a.beginMinimalJob(second)
	if !ok || first.Valid() || firstCtx.Err() != nil {
		t.Fatal("second acquisition canceled the accepted first job")
	}
	if !a.finishMinimalJob(second.ID()) || secondCtx.Err() == nil || firstCtx.Err() != nil {
		t.Fatal("finishing the second job affected the first")
	}
	if !a.finishMinimalJob(first.ID()) || a.finishMinimalJob(first.ID()) {
		t.Fatal("first job must finish successfully exactly once")
	}
}

func TestMinimalJobsSurviveModeSwitch(t *testing.T) {
	// Switching while acquiring input or streaming used to discard both translations.
	cfg := config.Default()
	cfg.Translation.SetMinimal(true)
	a := &application{cfg: cfg, cfgPath: filepath.Join(t.TempDir(), "settings.json"), bubbles: bubble.NewManager(nil, bubble.Actions{})}
	streaming := a.entry.begin(true)
	ctx, ok := a.beginMinimalJob(streaming)
	if !ok {
		t.Fatal("streaming job rejected")
	}
	acquiring := a.entry.begin(true)
	if err := a.setMinimalTranslation(false); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil || !a.finishMinimalJob(streaming.ID()) {
		t.Fatal("switching modes discarded the streaming translation")
	}
	if _, ok := a.beginMinimalJob(acquiring); !ok || !a.finishMinimalJob(acquiring.ID()) {
		t.Fatal("input acquired after switching could not complete in its original mode")
	}
}

func TestNewEntryDismissesAutoHidingMinimalResults(t *testing.T) {
	// A slow selection used to surface after opening the panel or starting another translation.
	for _, action := range []string{"panel", "selection", "translateReplace", "ocr", "ocrText"} {
		t.Run(action, func(t *testing.T) {
			for _, autoHide := range []bool{true, false} {
				a := &application{cfg: config.Settings{Translation: config.TranslationSettings{DisplayMode: config.ModeMinimal, Minimal: config.MinimalSettings{AutoHide: autoHide}}}}
				task := a.beginEntry("selection")
				ctx, ok := a.beginMinimalJob(task)
				if !ok {
					t.Fatal("minimal job rejected")
				}
				next := a.beginEntry(action)
				if action == "ocrText" && (next.minimal || next.action != bubble.TriggerOCRText) {
					t.Fatal("screenshot recognition did not keep its own mode")
				}
				if canceled := ctx.Err() != nil; canceled != autoHide {
					t.Errorf("auto-hide=%t: previous translation canceled=%t", autoHide, canceled)
				}
				if present := a.finishMinimalJob(task.ID()); present == autoHide {
					t.Errorf("auto-hide=%t: previous translation accepted=%t", autoHide, present)
				}
			}
		})
	}
}

func TestTranslateReplaceOverlayLifetime(t *testing.T) {
	// Replacement errors used to stay open indefinitely with auto-hide off.
	for _, autoHide := range []bool{false, true} {
		cfg := config.Default()
		cfg.Translation.SetMinimal(true)
		cfg.Translation.Minimal.AutoHide = autoHide
		a := &application{cfg: cfg}
		for action, want := range map[string]time.Duration{"translateReplace": 2 * time.Second, "selection": 0, "ocr": 0} {
			task := a.beginEntry(action)
			if got := task.overlaySource(task.source()).DismissAfter; got != want {
				t.Errorf("%s with auto-hide=%t: dismiss after %v, want %v", action, autoHide, got, want)
			}
		}
	}
}

func TestTranslateReplaceTarget(t *testing.T) {
	// The normal shortcut can copy a line at a caret, and a button can
	// carry a manual target into minimal mode. Neither authorizes an edit.
	target := &selection.Replacement{}
	for _, tc := range []struct {
		action       string
		via          string
		target, want *selection.Replacement
	}{
		{"translateReplace", "clipboard", target, target},
		{"translateReplace", "", target, nil},
		{"translateReplace", "uia", target, target},
		{"selection", "ax", target, nil},
		{"translateReplace", "uia", nil, nil},
		{"translateReplace", "ax", target, target},
		{"translateReplace", "edit", target, target},
		{"translateReplace", "msaa", target, target},
		// Writer's toolbar offered replacement but the entry gate rejected its native target.
		{"translateReplace", "nativeom", target, target},
		{"selection", "nativeom", target, nil},
	} {
		task := entryTask{action: tc.action}
		sel := selection.Selection{Text: "hello", Via: tc.via, Replacement: tc.target}
		if got := task.automaticTarget(sel); got != tc.want {
			t.Errorf("%s via %s: got target %p, want %p", tc.action, tc.via, got, tc.want)
		}
	}
}

func TestTranslateReplaceCanceledByNextEntry(t *testing.T) {
	// Keeping previous results visible must never keep a pending edit alive.
	for _, minimal := range []bool{false, true} {
		cfg := config.Default()
		cfg.Translation.SetMinimal(minimal)
		cfg.Translation.Minimal.AutoHide = false
		a := &application{cfg: cfg}
		task := a.beginEntry("translateReplace")
		ctx, ok := a.beginMinimalJob(task)
		if !ok || ctx.Err() != nil {
			t.Fatalf("could not start replacement in minimal=%t", minimal)
		}
		next := a.beginEntry("selection")
		if ctx.Err() == nil || next.minimal != minimal {
			t.Fatalf("stale edit or changed display mode: canceled=%t, minimal=%t", ctx.Err() != nil, next.minimal)
		}
		if a.finishMinimalJob(task.ID()) {
			t.Fatal("canceled edit could still present a stale result")
		}
	}
}

func TestTranslateReplaceLoadingEndsBeforePaste(t *testing.T) {
	// A fast translation used to show "translating" during the clipboard grace period.
	for _, slow := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			a := &application{}
			task := a.beginEntry("translateReplace")
			ctx, ok := a.beginMinimalJob(task)
			if !ok {
				t.Fatal("replacement rejected")
			}
			updates := make(chan string, 3)
			run := func(_ context.Context, progress func(string)) translate.Result {
				progress("你")
				if slow {
					time.Sleep(minimalLoadingDelay)
					synctest.Wait()
				}
				return translate.Result{Text: "你好"}
			}
			translated := task.runMinimalJob(ctx, run, func(text string) { updates <- text }, func(result translate.Result) bool {
				if result.Text != "" || result.Err != "" {
					t.Fatalf("unexpected replacement overlay: %+v", result)
				}
				if slow && (len(updates) != 1 || <-updates != "") {
					t.Fatal("slow translation should show only loading")
				}
				return a.finishMinimalJob(task.ID())
			})
			if translated != "你好" || ctx.Err() == nil || task.Context().Err() != nil {
				t.Fatal("loading must finish while the edit is still valid")
			}
			wrote := false
			err := task.applyTranslation("hello", translated, func(writeCtx context.Context, _ string) error {
				wrote = true
				time.Sleep(2 * minimalLoadingDelay)
				synctest.Wait()
				if len(updates) != 0 || writeCtx.Err() != nil {
					t.Fatal("late loading, partial text or canceled paste")
				}
				a.beginEntry("selection")
				if writeCtx.Err() == nil {
					t.Fatal("new entry did not revoke the edit")
				}
				return nil
			})
			if err != nil || !wrote {
				t.Fatalf("paste: wrote=%t err=%v", wrote, err)
			}
		})
	}
}

func TestTranslateReplaceOnlyWritesCompleteText(t *testing.T) {
	// An interrupted stream can leave a nonempty partial translation.
	for _, tc := range []struct {
		name        string
		interrupted bool
		dismissed   bool
		applyErr    error
	}{
		{name: "complete"},
		{name: "interrupted", interrupted: true},
		{name: "dismissed before write", dismissed: true},
		{name: "moved selection", applyErr: selection.ErrSourceChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, `data: {"choices":[{"delta":{"content":"你"}}]}`+"\n\n")
				if !tc.interrupted {
					io.WriteString(w, `data: {"choices":[{"delta":{"content":"好"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
				}
			}))
			defer server.Close()
			cfg := config.Default()
			cfg.Services = cfg.Services.WithEnabled("openai", "dictionary")
			cfg.Services.Find("openai").BaseURL = server.URL
			a := &application{cfg: cfg, keys: &serviceTestKeyring{values: map[string]string{keys.OpenAIKey: "test"}}}
			task := a.beginEntry("translateReplace")
			translated := task.runMinimalJob(task.Context(), func(ctx context.Context, progress func(string)) translate.Result {
				return a.minimalTranslation(ctx, "hello", progress)
			}, func(string) {}, func(result translate.Result) bool {
				if result.Text != "" || (result.Err != "") != tc.interrupted {
					t.Fatalf("unexpected overlay result: %+v", result)
				}
				return !tc.dismissed
			})
			var writes []string
			err := task.applyTranslation("\ufeff\thello\r\n", translated, func(_ context.Context, text string) error {
				writes = append(writes, text)
				return tc.applyErr
			})
			var want []string
			if !tc.interrupted && !tc.dismissed {
				want = []string{"\ufeff\t你好\r\n"}
			}
			if !errors.Is(err, tc.applyErr) || !slices.Equal(writes, want) {
				t.Fatalf("editor writes = %q, want %q, err=%v", writes, want, err)
			}
		})
	}
}

func TestStoppedMinimalJobsRejectLateResults(t *testing.T) {
	a := &application{}
	first := a.entry.begin(true)
	ctx, ok := a.beginMinimalJob(first)
	if !ok {
		t.Fatal("job rejected")
	}
	a.stopMinimalJobs()
	if ctx.Err() == nil || a.finishMinimalJob(first.ID()) {
		t.Fatal("stopped job could still present a late result")
	}
}

func (a *application) prepareMinimalRequest(ctx context.Context, text string) (minimalRequest, error) {
	return a.prepareMinimalLanguages(ctx, text, "", "")
}

func TestMinimalTranslationOnlyReadsFirstEnabledProvider(t *testing.T) {
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("azure", "openai", "dictionary")
	cfg.Services = cfg.Services.Reorder("dictionary", "google", "openai", "azure")
	keyring := &minimalTestKeyring{serviceTestKeyring: serviceTestKeyring{
		values: map[string]string{keys.OpenAIKey: "openai", keys.AzureKey: "azure", keys.AzureRegion: "region"},
	}}
	a := &application{cfg: cfg, keys: keyring}
	got, err := a.prepareMinimalRequest(t.Context(), "测试文本")
	if err != nil || got.instance == nil || got.instance.ID != "openai" ||
		!slices.Equal(keyring.read, []string{keys.OpenAIKey}) || got.request.TargetLang != "en" {
		t.Fatalf("provider=%v target=%s credentials=%v err=%v", got.instance, got.request.TargetLang, keyring.read, err)
	}
	a.cfg.Services = a.cfg.Services.Reorder("azure", "openai")
	a.cfg.Translation.TargetLanguage = "ja"
	keyring.read = nil
	got, err = a.prepareMinimalRequest(t.Context(), "测试文本")
	if err != nil || got.instance == nil || got.instance.ID != "azure" ||
		!slices.Equal(keyring.read, []string{keys.AzureKey, keys.AzureRegion}) || got.request.TargetLang != "ja" {
		t.Fatalf("after settings change: provider=%v target=%s credentials=%v err=%v", got.instance, got.request.TargetLang, keyring.read, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	keyring.read = nil
	_, err = a.prepareMinimalRequest(ctx, "测试文本")
	if len(keyring.read) != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled job: credentials=%v err=%v", keyring.read, err)
	}
}

func TestMinimalTranslationUsesUpdatedEnabledServices(t *testing.T) {
	// The input snapshot used to exclude a newly enabled service after a settings write.
	original := config.Default()
	original.Services = original.Services.WithEnabled("openai", "google")
	original.Services = original.Services.Reorder("openai", "google", "youdaoweb")
	current := original
	current.Services = current.Services.WithEnabled("youdaoweb")
	a := &application{cfg: current, keys: &unusedKeyring{t: t}}

	prepared := minimalRequest{settings: original, request: translate.Request{TargetLang: "zh-HANS"}}
	err := a.pickMinimalProvider(t.Context(), &prepared)
	provider := prepared.instance
	if err != nil || provider == nil || provider.ID != "youdaoweb" {
		t.Fatalf("provider = %v, err = %v", provider, err)
	}
}

func TestMinimalTranslationSkipsUnavailableMagpie(t *testing.T) {
	// A failed Magpie probe used to re-read credentials for providers it had
	// already checked. The settings lock must also be free during the probe.
	probing, release := make(chan struct{}, 2), make(chan struct{})
	var released sync.Once
	defer released.Do(func() { close(release) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probing <- struct{}{}
		<-release
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)
	cfg := config.Default()
	cfg.Services.Find("magpie").Port = server.Listener.Addr().(*net.TCPAddr).Port
	cfg.Services = cfg.Services.WithEnabled("openai", "magpie", "google")
	cfg.Services = cfg.Services.Reorder("openai", "magpie", "azure", "google")
	keyring := &minimalTestKeyring{serviceTestKeyring: serviceTestKeyring{
		values: map[string]string{keys.AzureKey: "azure"},
	}}
	a := &application{cfg: cfg, keys: keyring}
	done := make(chan error, 1)
	go func() {
		got, err := a.prepareMinimalRequest(t.Context(), "Hello world")
		if err == nil && (got.instance == nil || got.instance.ID != "azure") {
			err = errors.New("the enabled fallback was not selected")
		}
		done <- err
	}()
	select {
	case <-probing:
	case <-time.After(time.Second):
		t.Fatal("Magpie was not probed")
	}
	if !a.configWriteMu.TryLock() {
		t.Fatal("Magpie probe blocked settings writes")
	}
	// Azure was enabled while discovery was in flight and was absent from the original candidates.
	a.mu.Lock()
	a.cfg.Services = a.cfg.Services.WithEnabled("openai", "magpie", "azure")
	a.mu.Unlock()
	a.configWriteMu.Unlock()
	released.Do(func() { close(release) })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(keyring.read, []string{keys.OpenAIKey, keys.AzureKey, keys.AzureRegion}) {
		t.Fatalf("unexpected credential reads during fallback: %v", keyring.read)
	}
	a.cfg.Services = a.cfg.Services.WithEnabled("magpie")
	if _, err := a.prepareMinimalRequest(t.Context(), "Hello world"); !strings.Contains(translate.UserMessage(err), "未发现 Magpie") {
		t.Fatalf("offline Magpie without a fallback: %v", err)
	}
}

func TestMinimalTranslationUsesYoudaoWebAsTranslator(t *testing.T) {
	// Minimal results show translated text, while the full bubble displays dictionary entries.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("dictionary", "youdaoweb")
	cfg.Services = cfg.Services.Reorder("dictionary", "youdaoweb")
	a := &application{cfg: cfg, keys: &unusedKeyring{t: t}}
	minimal, err := a.prepareMinimalRequest(t.Context(), "classical")
	if err != nil || !minimal.request.TranslationOnly || minimal.request.Text != "classical" ||
		minimal.instance == nil || minimal.instance.ID != "youdaoweb" {
		t.Fatalf("minimal request = %+v, provider = %v, err = %v", minimal.request, minimal.instance, err)
	}
}

func TestMinimalTranslationSkipsMissingCredentialsButReportsReadFailures(t *testing.T) {
	// A key removed outside Settings used to block its visible first service.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("openai", "baidu", "google", "deepl")
	cfg.Services = cfg.Services.Reorder("openai", "baidu", "google", "deepl")
	keyring := &minimalTestKeyring{serviceTestKeyring: serviceTestKeyring{
		values: map[string]string{keys.BaiduAppID: "baidu"},
	}}
	a := &application{cfg: cfg, keys: keyring}
	got, err := a.prepareMinimalRequest(t.Context(), "Test input")
	if err != nil || got.instance == nil || got.instance.ID != "google" ||
		!slices.Equal(keyring.read, []string{keys.OpenAIKey, keys.BaiduAppID, keys.BaiduKey}) {
		t.Fatalf("provider=%v credentials=%v err=%v", got.instance, keyring.read, err)
	}
	keyring.failRead = keys.OpenAIKey
	keyring.read = nil
	_, err = a.prepareMinimalRequest(t.Context(), "Test input")
	if !errors.Is(err, keys.ErrUnavailable) || !slices.Equal(keyring.read, []string{keys.OpenAIKey}) {
		t.Fatalf("unavailable keyring: credentials=%v err=%v", keyring.read, err)
	}
}

func TestMinimalTranslationRejectsEmptyPreparedSourceBeforeReadingCredentials(t *testing.T) {
	// Cleaning the source can reject a request before the keyring prompts the user.
	cfg := config.Default()
	cfg.Translation.Input.StripMarkdown = true
	cfg.Services = cfg.Services.WithEnabled("openai")
	a := &application{cfg: cfg, keys: &unusedKeyring{t: t}}
	got := a.minimalTranslation(t.Context(), "---", nil)
	if got.Err != translate.UserMessage(translate.ErrEmptySource) {
		t.Fatalf("empty source result: %+v", got)
	}
}

type minimalTestKeyring struct {
	serviceTestKeyring
	read []string
}

func (k *minimalTestKeyring) Snapshot(names []string) keys.Snapshot {
	k.read = append(k.read, names...)
	return k.serviceTestKeyring.Snapshot(names)
}

func TestMinimalTranslationUsesBubbleLanguageRules(t *testing.T) {
	// The overlay used to infer the source language and override the saved target.
	for _, tc := range []struct{ name, text, configured, target string }{
		{"Chinese with default target", "请审查这次改动。", "zh-HANS", "English"},
		{"English with Greek symbol", "\t The angle θ is measured in radians. \n", "zh-HANS", "Simplified Chinese"},
		{"configured Japanese target", "Review the change.", "ja", "Japanese"},
		{"French with English target", "Bonjour, comment allez-vous ?", "en", "English"},
		{"automatic target", "今日は晴れです。", "auto", "Simplified Chinese"},
		{"automatic target with Chinese button label", "Click 替换原文 to replace the selected text.", "auto", "Simplified Chinese"},
		{"automatic target with a product name in Chinese", "欢迎使用 Sotto", "auto", "English"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload struct {
					Messages []struct{ Role, Content string }
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Errorf("decode translation request: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if !slices.ContainsFunc(payload.Messages, func(m struct{ Role, Content string }) bool {
					return m.Role == "system" && strings.Contains(m.Content, "Translate the user's input into "+tc.target+".")
				}) {
					t.Errorf("expected auto source and target %q, messages=%+v", tc.target, payload.Messages)
				}
				if !slices.ContainsFunc(payload.Messages, func(m struct{ Role, Content string }) bool {
					return m.Role == "user" && m.Content == strings.TrimSpace(tc.text)
				}) {
					t.Errorf("expected trimmed source %q, messages=%+v", strings.TrimSpace(tc.text), payload.Messages)
				}
				io.WriteString(w, `{"choices":[{"message":{"content":"translated"}}]}`)
			}))
			defer server.Close()
			cfg := config.Default()
			cfg.Translation.TargetLanguage = tc.configured
			cfg.Services = cfg.Services.WithEnabled("openai")
			cfg.Services.Find("openai").BaseURL = server.URL
			a := &application{cfg: cfg, keys: &serviceTestKeyring{values: map[string]string{keys.OpenAIKey: "test"}}}
			if got := a.minimalTranslation(t.Context(), tc.text, func(string) {}); got.Text != "translated" || got.Err != "" {
				t.Fatalf("expected provider result, got %+v", got)
			}
		})
	}
}

func TestMinimalTranslationPublishesTextBeforeFirstProviderFinishes(t *testing.T) {
	// The first chunk must reach the overlay while the provider is still waiting.
	var calls atomic.Int32
	release := make(chan struct{})
	finishResponse := sync.OnceFunc(func() { close(release) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var request struct {
			Stream   bool
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || !request.Stream {
			t.Errorf("expected a supported streaming request: %+v, %v", request, err)
		}
		if !slices.ContainsFunc(request.Messages, func(message struct{ Role, Content string }) bool {
			return message.Role == "user" && strings.Contains(message.Content, "review")
		}) {
			t.Error("request missing the selected word")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"审\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"查\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	defer finishResponse()
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("deepl", "openai", "dictionary")
	cfg.Services = cfg.Services.Reorder("openai", "deepl")
	cfg.Services.Find("openai").BaseURL = server.URL
	a := &application{cfg: cfg, keys: &serviceTestKeyring{values: map[string]string{keys.OpenAIKey: "test"}}}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	updates, done := make(chan string, 2), make(chan translate.Result, 1)
	go func() {
		done <- a.minimalTranslation(ctx, "review", func(text string) { updates <- text })
	}()
	select {
	case first := <-updates:
		if first != "审" {
			t.Fatalf("first chunk = %q", first)
		}
	case <-ctx.Done():
		t.Fatal("no streamed text before the service finished")
	}
	finishResponse()
	select {
	case got := <-done:
		if got.Text != "审查" || got.Err != "" || calls.Load() != 1 {
			t.Fatalf("result=%+v, calls=%d", got, calls.Load())
		}
	case <-ctx.Done():
		t.Fatal("no final translation")
	}
}

func TestMinimalSkipsNonTranslationTasks(t *testing.T) {
	// The first configured AI task may be a summary and must not trigger a key read.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("openai", "google").Reorder("openai", "google")
	cfg.Services.Find("openai").Prompt.Mode = config.Summarize
	keyring := &minimalTestKeyring{}
	a := &application{cfg: cfg, keys: keyring}
	req, err := a.prepareMinimalRequest(t.Context(), "Hello")
	if err != nil || req.instance == nil || req.instance.ID != "google" || len(keyring.read) != 0 {
		t.Fatalf("provider=%v reads=%v err=%v", req.instance, keyring.read, err)
	}
	a.cfg.Services = a.cfg.Services.WithEnabled("openai")
	if res := a.minimalTranslation(t.Context(), "Hello", func(string) {}); res.Err == "" || len(keyring.read) != 0 {
		t.Fatalf("no translation: %+v %v", res, keyring.read)
	}
}

func TestMinimalSkipsIncompleteRelay(t *testing.T) {
	// An unusable first relay used to block the next provider in minimal mode.
	const id = "openai-work"
	cfg := config.Default()
	cfg.Services = append(cfg.Services, config.NewOpenAICompatibleService(id))
	cfg.Services = cfg.Services.WithEnabled(id, "google").Reorder(id, "google")
	a := &application{cfg: cfg, keys: &unusedKeyring{t}}
	got, err := a.prepareMinimalRequest(t.Context(), "Test input")
	if err != nil || got.instance == nil || got.instance.ID != "google" {
		t.Fatalf("provider=%v err=%v", got.instance, err)
	}
}

func TestMinimalUsesOnlySelectedInstance(t *testing.T) {
	// Both rows resolve to the same implementation. Running it without the
	// chosen ID would let the second account overwrite the minimal result.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/first/chat/completions" || r.Header.Get("Authorization") != "Bearer first" {
			t.Error("wrong account")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"selected"}}]}`)
	}))
	defer server.Close()
	cfg := config.Default()
	cfg.Services = nil
	store := &serviceTestKeyring{values: map[string]string{}}
	for _, name := range []string{"first", "second"} {
		item := config.NewOpenAICompatibleService("openai-" + name)
		item.Enabled = true
		item.BaseURL = server.URL + "/" + name
		cfg.Services = append(cfg.Services, item)
		store.values[keys.OpenAIKeyFor(item.ID)] = name
	}
	a := &application{cfg: cfg, keys: store}
	got := a.minimalTranslation(t.Context(), "review", func(string) {})
	if got.Service != "openai-first" || got.Text != "selected" || got.Err != "" {
		t.Fatalf("result = %+v", got)
	}
}

func TestMinimalDirectionSelection(t *testing.T) {
	// An incompatible first service used to block every later translation.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("caiyun", "google").Reorder("caiyun", "google")
	cfg.Translation.TargetLanguage = "fr"
	ring := &minimalTestKeyring{serviceTestKeyring: serviceTestKeyring{values: map[string]string{"caiyun-token": "token"}}}
	a := &application{cfg: cfg, keys: ring}
	prepared, err := a.prepareMinimalRequest(t.Context(), "Hello world")
	if err != nil || prepared.instance == nil || prepared.instance.ID != "google" || len(ring.read) != 0 {
		t.Fatalf("provider %v, keys %v, error %v", prepared.instance, ring.read, err)
	}
	// Quoting Japanese in a Chinese sentence must not disqualify the first provider.
	a.cfg.Translation.TargetLanguage = "en"
	prepared, err = a.prepareMinimalRequest(t.Context(), "请解释一下ありがとう的含义")
	if err != nil || prepared.instance == nil || prepared.instance.ID != "caiyun" {
		t.Fatalf("supported source skipped: %v %v", prepared.instance, err)
	}
	a.cfg.Services = a.cfg.Services.WithEnabled("caiyun")
	a.cfg.Translation.TargetLanguage = "fr"
	if got := a.minimalTranslation(t.Context(), "Hello world", nil); got.Err != translate.NoSupportedDirection || got.Text != "" {
		t.Fatalf("unexpected result %+v", got)
	}
}

type directionTransport func(*http.Request) (*http.Response, error)

func (f directionTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMinimalServerDirectionFallback(t *testing.T) {
	// Only a confirmed direction rejection may send the input to the next service.
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("niutrans", "openai").Reorder("niutrans", "openai")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"choices":[{"message":{"content":"你好"}}]}`)
	}))
	t.Cleanup(server.Close)
	cfg.Services.Find("openai").BaseURL = server.URL
	a := &application{cfg: cfg, keys: &serviceTestKeyring{values: map[string]string{"niutrans-key": "test", keys.OpenAIKey: "test"}}}
	for _, tc := range []struct {
		code     string
		fallback bool
	}{{"13007", true}, {"13001", false}, {"13002", false}, {"13008", false}} {
		calls.Store(0)
		var requests []string
		http.DefaultTransport = directionTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "api.niutrans.com" {
				return original.RoundTrip(r)
			}
			requests = append(requests, r.URL.Host)
			body := `{"error_code":"` + tc.code + `"}`
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		got := a.minimalTranslation(t.Context(), "Hello", func(string) {})
		if len(requests) != 1 {
			t.Fatalf("NiuTrans requests: %v", requests)
		}
		if tc.fallback {
			if calls.Load() != 1 || got.Service != "openai" || got.Text != "你好" || got.Err != "" {
				t.Fatalf("calls %v, result %+v", calls.Load(), got)
			}
		} else if calls.Load() != 0 || got.Err == "" {
			t.Fatalf("unexpected retry: %v %+v", calls.Load(), got)
		}
	}
}

func TestMinimalDirectionMixedFailures(t *testing.T) {
	// A rejected pair used to mask a missing credential or an invalid endpoint.
	for _, id := range []string{"openai", "deeplx"} {
		cfg := config.Default()
		cfg.Services = cfg.Services.WithEnabled("caiyun", id).Reorder("caiyun", id)
		cfg.Translation.TargetLanguage = "fr"
		a := &application{cfg: cfg, keys: &minimalTestKeyring{}}
		got := a.minimalTranslation(t.Context(), "Hello", nil)
		if !strings.Contains(got.Err, "配置") {
			t.Errorf("%s: %q", id, got.Err)
		}
	}
}

func TestMinimalPartialDirectionFailure(t *testing.T) {
	// A rejected second chunk must not discard the first or resend the document.
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	calls := 0
	http.DefaultTransport = directionTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "api.niutrans.com" {
			return nil, errors.New("unexpected fallback")
		}
		body := `{"tgt_text":"第一段"}`
		if calls > 1 {
			body = `{"error_code":"13007"}`
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("niutrans", "google").Reorder("niutrans", "google")
	a := &application{cfg: cfg, keys: &serviceTestKeyring{values: map[string]string{"niutrans-key": "fake"}}}
	got := a.minimalTranslation(t.Context(), strings.Repeat("a", 2000), func(string) {})
	if calls != 2 || got.Text != "第一段" || got.Err == "" || got.UnsupportedDirection {
		t.Fatalf("requests=%d result=%+v", calls, got)
	}
}

func TestCaiyunMixedDocumentDirection(t *testing.T) {
	// A Latin-only tail used to reject an otherwise eligible mixed document after
	// paying for its first chunk. Keep the original automatic direction throughout.
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	var chunks []string
	http.DefaultTransport = directionTransport(func(r *http.Request) (*http.Response, error) {
		var in struct {
			Source    []string
			Direction string `json:"trans_type"`
			Detect    bool
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, err
		}
		if r.URL.Host != "api.interpreter.caiyunai.com" || len(in.Source) != 1 || !in.Detect || in.Direction != "auto2en" {
			return nil, errors.New("unexpected direction")
		}
		chunks = append(chunks, in.Source[0])
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"target":["part"]}`))}, nil
	})
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("caiyun")
	cfg.Translation.TargetLanguage = "en"
	a := &application{cfg: cfg, keys: &serviceTestKeyring{values: map[string]string{"caiyun-token": "fake"}}}
	input := strings.Repeat("中", 1799) + "\nEnglish line"
	got := a.minimalTranslation(t.Context(), input, func(string) {})
	if len(chunks) != 2 || strings.Join(chunks, "") != input || got.Err != "" || got.Text != "part\npart" {
		t.Fatalf("requests=%d result=%+v", len(chunks), got)
	}
}

func TestMinimalDirectionFallbackAfterDisable(t *testing.T) {
	// A request can outlive its last enabled candidate. Never run a nil instance.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("niutrans", "google").Reorder("niutrans", "google")
	a := &application{cfg: cfg, keys: &serviceTestKeyring{values: map[string]string{"niutrans-key": "fake"}}}
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	calls := 0
	http.DefaultTransport = directionTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		a.mu.Lock()
		a.cfg.Services = a.cfg.Services.WithEnabled()
		a.mu.Unlock()
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error_code":"13007"}`))}, nil
	})
	got := a.minimalTranslation(t.Context(), "Hello", func(string) {})
	if calls != 1 || !strings.Contains(got.Err, "启用至少一个") {
		t.Fatalf("calls=%d, result=%+v", calls, got)
	}
}
