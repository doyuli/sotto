package translate

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"sotto/internal/config"
	"sotto/internal/keys"
	"sotto/internal/plugin"
	"sotto/internal/plugin/spec"
	"sotto/internal/service"
)

// fakeKeys is a KeyStore over a map.
type fakeKeys map[string]string

func (f fakeKeys) Get(name string) string { return f[name] }

type connectionProbe struct {
	calls chan service.Connection
}

func (connectionProbe) Definition() config.ServiceDefinition {
	return config.TranslationDefinition("openai")
}

func (p connectionProbe) Translate(_ context.Context, _ service.Request, c service.Connection) (Result, error) {
	p.calls <- c
	return Result{Text: "ok"}, nil
}

func TestInstanceConnectionScope(t *testing.T) {
	// Sharing an implementation must never share the credentials, model or
	// effective instruction of another instance, even across chunks.
	cfg := config.Default()
	cfg.Services = nil
	store := fakeKeys{keys.AzureKey: "unrelated", keys.OpenAIKey: "builtin", "ocr-openai-example-secret": "vision"}
	for _, id := range []string{"openai-one", "openai-two"} {
		item := config.NewOpenAICompatibleService(id)
		item.Enabled = true
		item.Name = "Same"
		item.BaseURL = "https://" + id + ".example"
		item.Model = id
		item.Prompt.Translate = "use " + id
		cfg.Services = append(cfg.Services, item)
		store[keys.OpenAIKeyFor(id)] = "secret-" + id
	}
	// Neither a known ID with a different provider nor an unowned ID is valid.
	cfg.Services = append(cfg.Services, config.Service{ID: "azure", Provider: "openai-compatible", Enabled: true}, config.Service{ID: "foreign", Provider: "openai-compatible", Enabled: true})
	probe := connectionProbe{calls: make(chan service.Connection, 10)}
	RunWith(t.Context(), []service.Translator{probe}, cfg, store, Request{Text: strings.Repeat("x", maxChunkRunes+1)}, func(result Result) {
		if result.Text != "ok\nok" || result.Err != "" {
			t.Errorf("incorrect result: %+v", result)
		}
	})
	close(probe.calls)
	counts := map[string]int{}
	for c := range probe.calls {
		id := c.InstanceID
		counts[id]++
		if c.BaseURL != "https://"+id+".example" || c.Model != id || c.Instructions != "use "+id || len(c.Credentials) != 1 || c.Credentials["key"] != "secret-"+id {
			t.Fatalf("incorrect connection scope for %q", id)
		}
	}
	if len(counts) != 2 || counts["openai-one"] != 2 || counts["openai-two"] != 2 {
		t.Fatal(counts)
	}
}

func TestChatModelIsolation(t *testing.T) {
	// Sharing chat transport must not share a model, destination or API key.
	cfg := config.Default()
	cfg.Services.Find("openai").BaseURL = "https://unrelated.example"
	store := fakeKeys{keys.OpenAIKey: "other", keys.SiliconFlowKey: "silicon", keys.ZhipuKey: "zhipu"}
	for _, id := range []string{"openai", "siliconflow", "zhipu"} {
		cfg.Services.Find(id).Model = "  " + id + "-model  "
	}
	for id, key := range map[string]string{"siliconflow": "silicon", "zhipu": "zhipu"} {
		conn := connection(cfg, id, store)
		if conn.BaseURL != "" || conn.Model != id+"-model" || len(conn.Credentials) != 1 || conn.Credentials["key"] != key {
			t.Errorf("mixed connection for %s", id)
		}
	}
	// Unrelated options from a restored settings file must stay out of requests.
	cfg.Services.Find("index-translate").ServiceOptions = config.ServiceOptions{
		Model: "Index-Translate-2B", BaseURL: "https://unrelated.example", Port: 1234,
	}
	if c := connection(config.Normalize(cfg), "index-translate", store); len(c.Credentials) != 0 || c.ServiceOptions != (config.ServiceOptions{Model: "Index-Translate-2B"}) {
		t.Error("anonymous connection inherited another account")
	}
}

func TestCustomOpenAIMissingEndpoint(t *testing.T) {
	// A missing relay URL must never route a custom service to the built-in host.
	const id = "openai-work"
	cfg := config.Default()
	cfg.Services = append(cfg.Services, config.NewOpenAICompatibleService(id))
	for _, settings := range []config.Settings{cfg, config.Normalize(cfg)} {
		store := fakeKeys{keys.OpenAIKeyFor(id): "fixture"}
		if c := connection(settings, id, store); c.BaseURL != "" {
			t.Fatalf("custom service inherited %q", c.BaseURL)
		}
		if _, err := prepareConnection(settings, id, store); err != ErrNotConfigured {
			t.Fatalf("missing endpoint: %v", err)
		}
	}
}

func TestAccountAvailability(t *testing.T) {
	cfg := config.Default()
	cfg.Services.Find("azure").Manual = true
	for _, tc := range []struct {
		id   string
		keys fakeKeys
		want bool
	}{
		{"google", nil, true},
		{"volcengine", fakeKeys{keys.VolcAccessKey: "access"}, false},
		{"volcengine", fakeKeys{keys.VolcSecretKey: "secret"}, false},
		{"volcengine", fakeKeys{keys.VolcAccessKey: "access", keys.VolcSecretKey: "secret"}, true},
		{"azure", fakeKeys{keys.AzureKey: "key"}, true},
		{"azure", fakeKeys{keys.AzureRegion: "region"}, false},
		{"deeplx", nil, false},
	} {
		if Available(tc.id, tc.keys, cfg) != tc.want || slices.Contains(Configured(cfg, tc.keys), tc.id) != tc.want {
			t.Errorf("availability for %s with %d fields, want %v", tc.id, len(tc.keys), tc.want)
		}
	}
	cfg.Services.Find("deeplx").BaseURL = "http://127.0.0.1:1188"
	if !Available("deeplx", nil, cfg) {
		t.Error("valid relay requires an optional token")
	}
}

func TestIndependentAccounts(t *testing.T) {
	// Removing one key must not change the availability of other accounts.
	cfg := config.Default()
	creds := fakeKeys{keys.OpenAIKey: "unrelated"}
	for _, tc := range []struct{ id, key string }{{"siliconflow", keys.SiliconFlowKey}, {"zhipu", keys.ZhipuKey}} {
		if Available(tc.id, creds, cfg) {
			t.Errorf("%s inherited another account's credentials", tc.id)
		}
		creds[tc.key] = "own-key"
		if !Available(tc.id, creds, cfg) || !slices.Contains(Configured(cfg, creds), tc.id) {
			t.Errorf("%s not configured with its own key", tc.id)
		}
	}
	delete(creds, keys.SiliconFlowKey)
	if Available("siliconflow", creds, cfg) || !Available("zhipu", creds, cfg) {
		t.Error("removing SiliconFlow key affected Zhipu")
	}
}

func TestConnectionInstructions(t *testing.T) {
	// Older settings keep templates intact until the selected provider expands them.
	var cfg config.Settings
	if err := json.Unmarshal([]byte(`{"services":{"globalTranslationInstructions":"{{source}} / {{target}} / {{text}}"}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	const global = "{{source}} / {{target}} / {{text}}"
	const local = "Translate workspace as 工作区.\n\nUse concise phrasing."
	cfg.Services.Find("zhipu").Prompt.Translate = "unrelated"
	for _, tc := range []struct {
		prompt config.PromptSettings
		want   string
	}{
		{config.PromptSettings{}, global},
		{config.PromptSettings{Translate: " \n\t "}, global},
		{config.PromptSettings{Translate: " \n" + local + "\t "}, local},
		{config.PromptSettings{Mode: config.Polish, Polish: "tone {{target}}"}, "tone {{target}}"},
		{config.PromptSettings{Mode: config.Summarize, Summarize: "short {{text}}"}, "short {{text}}"},
		{config.PromptSettings{Mode: config.Custom, Custom: "{{text}} / {{text}}"}, "{{text}} / {{text}}"},
	} {
		cfg.Services.Find("openai").Prompt = tc.prompt
		got := connection(cfg, "openai", nil)
		if got.Mode != tc.prompt.Mode || got.Instructions != tc.want {
			t.Errorf("mode=%v, instructions=%q, want %q", got.Mode, got.Instructions, tc.want)
		}
	}
}

func TestRelayAddressErrorReachesProbeAndBubble(t *testing.T) {
	// The generic readiness check used to hide which setting needed repair.
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("deepl")
	item := cfg.Services.Find("deepl")
	item.BaseURL = "invalid-address"
	store := fakeKeys{keys.DeeplKey: "fixture"}
	want := UserMessage(item.ValidateEndpoint())
	if got := UserMessage(Test(t.Context(), item.ID, cfg, store)); got != want {
		t.Errorf("probe: %q, want %q", got, want)
	}
	var result Result
	Run(t.Context(), cfg, store, nil, Request{Text: "hello", TargetLang: "zh-HANS"}, func(r Result) { result = r })
	if result.Service != item.ID || result.Err != want {
		t.Errorf("bubble: %+v, want %q", result, want)
	}
}

// RunWith must never start a JS service omitted from the caller's provider list.
func TestRunWithExcludesUnlistedPlugins(t *testing.T) {
	t.Cleanup(plugin.Close)
	p := &plugin.Package{Digest: strings.Repeat("a", 64), Manifest: plugin.Manifest{Source: plugin.SourceSotto, ID: "test", Name: "Demo", Capabilities: spec.Capabilities{Translate: &spec.TranslateCapability{}}}}
	cfg := config.Default()
	cfg.ChangePlugin(p.Prefix(), p, "")
	plugin.Publish(p.Prefix(), p, "")
	id := cfg.Services[len(cfg.Services)-1].ID
	cfg.Services = cfg.Services.WithEnabled(id)
	req := Request{Text: "hello", SourceLang: "en", TargetLang: "zh-HANS"}
	if got := NewPlan(cfg.Services, nil, req).IDs(); !slices.Equal(got, []string{id}) {
		t.Fatalf("missing plugin in normal plan: %v", got)
	}
	RunWith(t.Context(), nil, cfg, nil, req, func(r Result) { t.Errorf("unexpected service %q", r.Service) })
}

// Include the default service list and credential selection, without network
// or keyring latency masking the cost of an unused provider.
func BenchmarkNoPlugin(b *testing.B) {
	cfg := config.Default()
	req := Request{Text: "Testing", SourceLang: "en", TargetLang: "zh-HANS"}
	b.Run("Clone", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			cfg.Clone()
		}
	})
	b.Run("Plan", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			NewPlan(cfg.Services, nil, req).CredentialNames()
		}
	})
	b.Run("Connection", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := prepareConnection(cfg, "google", nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}
