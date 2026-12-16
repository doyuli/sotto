package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestOCRServiceSettings(t *testing.T) {
	cfg := Default()
	a, b := NewOCRService(OCROpenAI), NewOCRService(OCROpenAI)
	a.Name, a.Model, a.Prompt.Recognize = "one", "model", "verbatim"
	b.Name, b.Model, b.BaseURL = "two", "vl", "http://127.0.0.1:11434/v1"
	cfg.OCR = OCRSettings{Engine: b.ID, Services: []OCRService{a, b, NewOCRService(OCRBaidu), NewOCRService(OCRTencent), NewOCRService(OCRVolcengine)}}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	saved, err := Load(path)
	if err != nil || saved.OCR.Engine != b.ID || !slices.Equal(saved.OCR.Services, cfg.OCR.Services) {
		t.Fatalf("%v %+v", err, saved.OCR)
	}
	copy := cfg.Clone()
	copy.OCR.Services[0].Name = "new"
	if cfg.OCR.Services[0] != a {
		t.Fatal("shared mutable OCR service list")
	}
	copy.OCR.Services = copy.OCR.Services[:1]
	if Normalize(copy).OCR.Engine != Default().OCR.Engine {
		t.Fatal("missing service should revert to local")
	}
	for _, bad := range []string{"https://user:pass@example.com", "https://example.com/?key=oops", "http://example.com", "file:///abc"} {
		copy.OCR.Services[0].BaseURL = bad
		if _, err := json.Marshal(copy); err == nil {
			t.Fatal("unsafe endpoint accepted", bad)
		}
	}
	copy.OCR.Services = []OCRService{a, a}
	if _, err := json.Marshal(copy); err == nil {
		t.Fatal("duplicate ID accepted")
	}
}

func TestOCRServiceJSON(t *testing.T) {
	// Pin the service shape independently of the Go structs used to read it back.
	const raw = `{
    "schemaVersion":2,
    "ocr":{
      "engine":"ocr-openai-JBSWY3DPEHPK3PXP",
      "services":[
        {
          "id":"ocr-openai-JBSWY3DPEHPK3PXP",
          "provider":"openai-compatible",
          "name":"Magpie OCR",
          "prompt":{"recognize":"保留代码缩进"},
          "options":{"baseURL":"http://127.0.0.1:3425/v1","model":"workbuddy/deepseek-v4.1-flash"}
        },
        {"id":"ocr-baidu","provider":"baidu"}
      ]
    }
 } `
	var cfg Settings
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatal(err)
	}
	s, ok := cfg.OCR.Find(cfg.OCR.Engine)
	if !ok || s.Provider != OCROpenAI || s.Model != "workbuddy/deepseek-v4.1-flash" || s.BaseURL != "http://127.0.0.1:3425/v1" || s.Prompt.Recognize != "保留代码缩进" {
		t.Fatalf("lost OCR options: %+v", s)
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var before, after struct {
		OCR map[string]any `json:"ocr"`
	}
	if err := json.Unmarshal([]byte(raw), &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &after); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("unexpected stored OCR shape: %+v", after.OCR)
	}
}

func TestUnavailableOCRProvider(t *testing.T) {
	// A newer OCR provider must not cause unrelated settings to reset or take over capture.
	const raw = `{"schemaVersion":2,"translation":{"targetLanguage":"ja"},"ocr":{
 "engine":"ocr-example","services":[
 {"id":"ocr-example","provider":"example","name":"My OCR","prompt":{"recognize":["future"]},"options":{"model":"v2","secret":"never-copy"}},
 {"id":"ocr-tencent","provider":"tencent"}
 ]}}`
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, reset, err := LoadWithStatus(path)
	if err != nil || reset || cfg.Translation.TargetLanguage != "ja" || cfg.OCR.Engine != Default().OCR.Engine || len(cfg.OCR.Services) != 2 {
		t.Fatalf("reset unrelated settings: reset=%t err=%v OCR=%+v", reset, err, cfg.OCR)
	}
	item, ok := cfg.OCR.Find("ocr-example")
	if !ok || item.DisplayName() != "My OCR" || item.Supported() || item.Validate() == nil {
		t.Fatal("unknown service was lost or allowed to run")
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(path)
	if err != nil || bytes.Contains(stored, []byte("never-copy")) {
		t.Fatal("unknown option persisted")
	}
	got, err := Load(path)
	if err != nil || !slices.Equal(cfg.OCR.Services, got.OCR.Services) {
		t.Fatal("service identities changed on save")
	}
}

func TestUnnamedVisionService(t *testing.T) {
	// An optional display name used to decide whether a saved vision service
	// stayed selected on startup, even though importing the same backup worked.
	cfg := Default()
	service := NewOCRService(OCROpenAI)
	service.Model = "vision"
	cfg.OCR = OCRSettings{Engine: service.ID, Services: []OCRService{service}}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	saved, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	item, ok := saved.OCR.Find(saved.OCR.Engine)
	if !ok || item.ID != service.ID || item.DisplayName() == "" || item.Validate() != nil {
		t.Fatalf("lost unnamed model: %+v", saved.OCR)
	}
}
