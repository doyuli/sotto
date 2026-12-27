package config

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"sotto/internal/languages"
)

func TestSpeechMigrationAndVoices(t *testing.T) {
	// An upgrade must keep local playback even for legacy settings with cloud OCR.
	var cfg Settings
	if err := json.Unmarshal([]byte(`{"schemaVersion":2,"ocr":{"engine":"vision"}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Speech.Engine != SystemSpeech || cfg.Speech.Rate != 1 || !cfg.Speech.Fallback {
		t.Fatal("lost local defaults")
	}
	s := NewSpeechService()
	s.BaseURL, s.Model, s.Voice = "https://voice.example/v1", "custom", "default"
	s.Languages = map[string]string{"zh-HANS": "chinese", "en": "english"}
	cfg.Speech.Services = []SpeechService{s}
	cfg.Speech.Engine = s.ID
	copy := cfg.Clone()
	copy.Speech.Services[0].Languages["en"] = "new"
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	saved, ok := cfg.Speech.Find(cfg.Speech.Engine)
	if !ok || saved.For("en_US") != "english" || saved.For("zh") != "chinese" || saved.For("zh-HANS") != "chinese" || saved.For("fr") != "default" {
		t.Fatal("voice mapping lost")
	}
}

func TestSpeechProviderIdentity(t *testing.T) {
	// A restored endpoint may not borrow a key from another provider or embed a host in a region.
	s := NewSpeechService()
	s.BaseURL, s.Model, s.Voice = "https://example.org/v1", "tts", "alloy"
	s.Provider = ""
	if s.validateStored() == nil {
		t.Fatal("accepted missing provider")
	}
	s.Provider, s.BaseURL = SpeechSiliconFlow, ""
	if s.validateStored() == nil {
		t.Fatal("accepted borrowed ID")
	}
	s = NewProviderSpeech(SpeechAzure)
	s.Region = "example.org/"
	if s.Validate() == nil {
		t.Fatal("accepted untrusted region")
	}
	for _, provider := range []string{SpeechAzure, SpeechYoudao} {
		item := NewProviderSpeech(provider)
		seen := map[string]bool{}
		for _, lang := range languages.List {
			id := item.For(lang)
			if id == "" || seen[id] {
				t.Fatal("missing language voice", provider, lang)
			}
			seen[id] = true
		}
		item.Languages = map[string]string{"en": "override"}
		if item.For("en_GB") != "override" {
			t.Fatal("lost override")
		}
	}
}

func TestSpeechServiceJSON(t *testing.T) {
	// Pin the service shape independently of the Go structs used to read it back.
	const document = `{"schemaVersion":2,"speech":{"engine":"tts-openai-ABCDEFGHIJKLMNOP","services":[
        {"id":"tts-openai-ABCDEFGHIJKLMNOP","name":"Local","provider":"openai","options":{"baseURL":"https://example.org/v1","model":"tts","voice":"one","languages":{"en":"two"}}},
        {"id":"tts-azure-ABCDEFGHIJKLMNOP","provider":"azure","options":{"region":"eastasia"}},
        {"id":"tts-youdao-ABCDEFGHIJKLMNOP","provider":"youdao"}]}}`
	var cfg Settings
	if err := json.Unmarshal([]byte(document), &cfg); err != nil {
		t.Fatal(err)
	}
	if s, ok := cfg.Speech.Find(cfg.Speech.Engine); !ok || s.KeyName() != "tts-openai-ABCDEFGHIJKLMNOP-key" || s.For("en") != "two" {
		t.Fatal("lost speech selection, language, or keyring identity")
	}
	rows := func(raw []byte) []map[string]any {
		t.Helper()
		var doc struct {
			Speech struct{ Services []map[string]any }
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		return doc.Speech.Services
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rows(raw), rows([]byte(document))) {
		t.Fatalf("unexpected speech service document: %+v", rows(raw))
	}
}

func TestUnavailableSpeechProvider(t *testing.T) {
	// Do not drop a newer service or copy its opaque options into a backup.
	const raw = `{"schemaVersion":2,"speech":{"engine":"tts-future-1","services":[
        {"id":"tts-future-1","provider":"future","name":"Next","options":{"voice":["opaque"],"token":"never-copy"}}]}}`
	data, err := decodeSections(backupVersion, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	cfg := data.Settings
	s, ok := cfg.Speech.Find("tts-future-1")
	if !ok || s.DisplayName() != "Next" || s.Supported() || s.Validate() == nil || len(s.CredentialFields()) != 0 || cfg.Speech.Engine != SystemSpeech {
		t.Fatalf("lost or activated unsupported account: %+v", cfg.Speech)
	}
	saved, err := data.marshalSettings()
	if err != nil || strings.Contains(string(saved), "never-copy") {
		t.Fatal("retained opaque fields", err)
	}
	for _, id := range []string{"tts-openai-ABCDEFGHIJKLMNOP", "tts-plugin-example", "ocr-other"} {
		cfg.Speech.Services[0].ID = id
		if _, err := json.Marshal(cfg); err == nil {
			t.Fatal("accepted borrowed identity", id)
		}
	}
}
