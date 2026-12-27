package config

import (
	"encoding/json"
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
	s.Provider = ""
	s.Model, s.BaseURL, s.Voice = "legacy", "https://example.org/v1", "alloy"
	if s.Validate() != nil || s.Kind() != SpeechOpenAI {
		t.Fatal("legacy speech account lost")
	}
	s.Provider = SpeechSiliconFlow
	s.BaseURL = ""
	if s.Validate() == nil {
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
