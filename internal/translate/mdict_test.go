package translate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"sotto/internal/config"
	"sotto/internal/mdict"
	"sotto/internal/mdict/mdicttest"
)

func testMDictConfig(t *testing.T) config.Settings {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dict.mdx")
	if err := mdicttest.WriteMDX(path, []mdicttest.Entry{
		{Key: "apple", Data: []byte("<p>apple</p>")},
		{Key: "classical", Data: []byte("<p>classical</p>")},
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mdict.CloseAll)
	cfg := config.Default()
	cfg.Services.MDict.Path = path
	return cfg
}

func TestMDictPublishesOnlyMatchingWords(t *testing.T) {
	cfg := testMDictConfig(t)
	service := MDict{}
	if !service.Available(nil, cfg) {
		t.Fatal("a readable .mdx file should be available")
	}

	result, err := service.Translate(t.Context(), Request{Text: "Apple", SourceLang: "auto", TargetLang: "zh-HANS"}, nil, cfg)
	if err != nil || result.MDict == nil || result.MDict.Word != "apple" || result.Text != "" {
		t.Fatalf("apple lookup = %+v, %v", result, err)
	}
	if _, err := service.Translate(t.Context(), Request{Text: "missing"}, nil, cfg); !errors.Is(err, ErrSkip) {
		t.Fatalf("missing word = %v, want ErrSkip", err)
	}
	if _, err := service.Translate(t.Context(), Request{Text: "two words"}, nil, cfg); !errors.Is(err, ErrSkip) {
		t.Fatalf("phrase = %v, want ErrSkip", err)
	}
	if _, err := service.Translate(t.Context(), Request{Text: "apple", TranslationOnly: true}, nil, cfg); !errors.Is(err, ErrSkip) {
		t.Fatalf("translation-only request = %v, want ErrSkip", err)
	}
	if err := service.Validate(t.Context(), cfg); err != nil {
		t.Fatalf("validate = %v", err)
	}
}

func TestMDictAvailableRequiresReadableMDX(t *testing.T) {
	cfg := config.Default()
	if (MDict{}).Available(nil, cfg) {
		t.Fatal("an empty path should not be available")
	}
	cfg.Services.MDict.Path = filepath.Join(t.TempDir(), "missing.mdx")
	if (MDict{}).Available(nil, cfg) {
		t.Fatal("a missing file should not be available")
	}
	path := filepath.Join(t.TempDir(), "dict.txt")
	if err := os.WriteFile(path, []byte("not a dictionary"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Services.MDict.Path = path
	if (MDict{}).Available(nil, cfg) {
		t.Fatal("a non-mdx file should not be available")
	}
}

func TestMDictSkipsMissesDuringFanOut(t *testing.T) {
	cfg := testMDictConfig(t)
	cfg.Services.Enabled = []string{"a", "mdict"}
	all := []Translator{
		fakeTranslator{name: "a", res: Result{Service: "a", Text: "甲"}},
		MDict{},
	}
	credentials := fakeKeys{"a": "1"}

	var hit []Result
	RunWith(t.Context(), all, cfg, credentials, Request{Text: "apple", TargetLang: "zh-HANS"}, func(result Result) {
		hit = append(hit, result)
	})
	if len(hit) != 2 {
		t.Fatalf("hit results = %+v, want translation and dictionary", hit)
	}

	var miss []Result
	RunWith(t.Context(), all, cfg, credentials, Request{Text: "missing", TargetLang: "zh-HANS"}, func(result Result) {
		miss = append(miss, result)
	})
	if len(miss) != 1 || miss[0].Service != "a" {
		t.Fatalf("miss results = %+v, want only the translation", miss)
	}
}

func TestMDictValidateRespectsContext(t *testing.T) {
	cfg := testMDictConfig(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := (MDict{}).Validate(ctx, cfg); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled validate = %v", err)
	}
}
