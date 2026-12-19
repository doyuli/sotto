package dictionary

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sotto/internal/dictionary/mdict"
	"sotto/internal/service"
)

func TestOfflineDefinitionLabels(t *testing.T) {
	// Labels in bundled glosses can be adjacent to the definition or to each other.
	for line, want := range map[string]service.DictionaryDefinition{
		"[医]生物物理学的":      {Label: "[医]", Text: "生物物理学的"},
		"abbr. 缩写":       {Label: "abbr.", Text: "缩写"},
		"phr. 短语":        {Label: "phr.", Text: "短语"},
		" [医]调谐":         {Label: "[医]", Text: "调谐"},
		"vt.& vi. 用母乳喂养": {Label: "vt.& vi.", Text: "用母乳喂养"},
		"n. [建] 回廊":      {Label: "n. [建]", Text: "回廊"},
		"go的过去式":         {Text: "go的过去式"},
		"[主美用英语]":        {Text: "[主美用英语]"},
	} {
		if got := offlineDefinitions(line); len(got) != 1 || got[0] != want {
			t.Errorf("%q: got %+v, want %+v", line, got, want)
		}
	}
}

func TestDictionarySkipsUnsupportedSelections(t *testing.T) {
	for _, req := range []service.Request{
		{Text: "hello world", SourceLang: "en"},
		{Text: "zzznodictionaryentry", SourceLang: "en"},
		{Text: "古典", TargetLang: "en"},
		{Text: "chat", SourceLang: "fr"},
		{Text: "hello", SourceLang: "en", TranslationOnly: true},
	} {
		res, err := (Provider{}).Translate(t.Context(), req, service.Connection{})
		if !errors.Is(err, service.ErrSkip) || res.Text != "" || res.Dictionary != nil {
			t.Errorf("lookup %q = %+v, %v, want a skipped lookup", req.Text, res, err)
		}
	}
}

func TestDictionaryWithMissingImportStillUsesBundledWords(t *testing.T) {
	// A moved MDX must not disable offline English lookup. A miss should still report the broken path.
	dir := t.TempDir()
	path := filepath.Join(dir, "paths.json")
	manifest, err := json.Marshal([]mdict.Book{{Title: "Moved", Path: filepath.Join(dir, "missing.mdx")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, manifest, 0600); err != nil {
		t.Fatal(err)
	}
	lib, err := mdict.OpenLibrary(path)
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	d := Provider{MDict: lib}
	res, err := d.Translate(t.Context(), service.Request{Text: "water"}, service.Connection{})
	if err != nil || res.Dictionary == nil || res.Dictionary.Word != "water" {
		t.Fatalf("fallback = %+v, %v", res, err)
	}
	_, err = d.Translate(t.Context(), service.Request{Text: "zzznodictionaryentry"}, service.Connection{})
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file diagnostic = %v", err)
	}
}

func TestMDictCopyKeepsSourceTitle(t *testing.T) {
	hit := service.MDictHit{Word: "水", Title: "日汉", Definition: "みず"}
	if got := hit.CopyText(); got != "水\n\n日汉\nみず" {
		t.Fatal(got)
	}
	hit.Definition = ""
	if got := hit.CopyText(); got != "水\n\n日汉" {
		t.Fatal(got)
	}
}

func TestDictionaryWord(t *testing.T) {
	for _, tc := range []struct {
		word   string
		target string
		want   []string
	}{
		// The old service gave English definitions for English selections.
		{"CLASSICAL", "zh-HANS", []string{"/ˈklæsikl/\n", "古典的", "经典的", "\n[医]"}},
		// Common inflections keep their own pronunciation and dictionary gloss.
		{"went", "en", []string{"/went/\n", "go的过去式"}},
	} {
		t.Run(tc.word, func(t *testing.T) {
			got, err := (Provider{}).Translate(t.Context(), service.Request{Text: tc.word, TargetLang: tc.target}, service.Connection{})
			if err != nil || got.Service != "dictionary" || got.DetectedLang != "" || got.Err != "" {
				t.Fatalf("lookup = %+v, err = %v", got, err)
			}
			entry := got.Dictionary
			if entry == nil || entry.Word != strings.ToLower(tc.word) || len(entry.Definitions) == 0 || len(entry.Pronunciations) != 1 || entry.Pronunciations[0].IPA == "" || entry.Pronunciations[0].Accent != "" {
				t.Fatalf("incomplete dictionary entry: %+v", entry)
			}
			for _, want := range tc.want {
				if !strings.Contains(got.Text, want) {
					t.Errorf("dictionary text %q missing %q", got.Text, want)
				}
			}
			if tc.word == "went" && entry.Definitions[0].Text != "go的过去式" {
				t.Errorf("went gloss = %q, want the original dictionary gloss", entry.Definitions[0].Text)
			}
		})
	}
}
