package translate

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"sotto/internal/config"
	"sotto/internal/mdict"
)

func TestDictionaryWord(t *testing.T) {
	cfg := config.Default()
	cfg.Services.Enabled = []string{"dictionary"}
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
			var results []Result
			Run(t.Context(), cfg, nil, nil, Request{Text: tc.word, TargetLang: tc.target}, func(r Result) {
				results = append(results, r)
			})
			if len(results) != 1 || results[0].Service != "dictionary" || results[0].DetectedLang != "" || results[0].Err != "" {
				t.Fatalf("dictionary results = %+v", results)
			}
			entry := results[0].Dictionary
			if entry == nil || entry.Word != strings.ToLower(tc.word) || len(entry.Definitions) == 0 || len(entry.Pronunciations) != 1 || entry.Pronunciations[0].IPA == "" || entry.Pronunciations[0].Accent != "" {
				t.Fatalf("incomplete dictionary entry after translation fan-out: %+v", entry)
			}
			for _, want := range tc.want {
				if !strings.Contains(results[0].Text, want) {
					t.Errorf("dictionary text %q missing %q", results[0].Text, want)
				}
			}
			if tc.word == "went" && entry.Definitions[0].Text != "go的过去式" {
				t.Errorf("went gloss = %q, want the original dictionary gloss", entry.Definitions[0].Text)
			}
		})
	}
}

func TestDictionarySkipsUnsupportedSelections(t *testing.T) {
	for _, req := range []Request{
		{Text: "hello world", SourceLang: "en"},
		{Text: "古典", TargetLang: "en"},
		{Text: "chat", SourceLang: "fr"},
		{Text: "hello", SourceLang: "en", TranslationOnly: true},
	} {
		res, err := (Dictionary{}).Translate(t.Context(), req, nil, config.Settings{})
		if !errors.Is(err, ErrSkip) || res.Text != "" || res.Dictionary != nil {
			t.Errorf("lookup %q = %+v, %v, want a skipped lookup", req.Text, res, err)
		}
	}
}

func TestRunWithOmitsDictionaryMissAlongsideTranslation(t *testing.T) {
	// A missing dictionary word should emit no card while other providers complete.
	all := []Translator{
		fakeTranslator{name: "a", res: Result{Service: "a", Text: "甲"}},
		Dictionary{},
	}
	cfg := config.Default()
	cfg.Services.Enabled = []string{"a", "dictionary"}
	results := make(chan Result, len(all))
	RunWith(t.Context(), all, cfg, fakeKeys{"a": "1"}, Request{Text: "zzznodictionaryentry"}, func(r Result) {
		results <- r
	})
	close(results)
	got := make(map[string]Result)
	for res := range results {
		got[res.Service] = res
	}
	if len(got) != 1 || got["a"].Text != "甲" {
		t.Fatalf("expected only the translation, got %+v", got)
	}
}

func TestDictionaryServiceProbe(t *testing.T) {
	// The default translation probe is a phrase, which the dictionary rejects.
	if err := Test(t.Context(), "dictionary", config.Default(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestDictionaryExpiresAfterLastLookupAndReloads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A warm lookup must postpone eviction, including when it misses.
		index := &dictionaryIndex{}
		read := func(word string) dictionaryRecord {
			t.Helper()
			entry, _, err := index.lookup(word)
			if err != nil {
				t.Fatal(err)
			}
			return entry
		}
		want := read("went")
		time.Sleep(4 * time.Minute)
		_ = read("zzznodictionaryentry")
		index.releaseIfIdle() // An expired timer callback can race with renewal.
		time.Sleep(5*time.Minute - time.Nanosecond)
		synctest.Wait()
		if index.entries == nil {
			t.Fatal("evicted the index after a recent lookup")
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if index.entries != nil {
			t.Fatal("idle cache still holds the dictionary")
		}
		if got := read("went"); want.meanings == "" || got != want {
			t.Fatalf("lookup after eviction = %+v, want %+v", got, want)
		}
	})
}

func TestBundledDictionaryIsSorted(t *testing.T) {
	// Binary search requires every generated entry to be in strict key order.
	entries, err := loadDictionary()
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(entries); i++ {
		if entries[i-1].word >= entries[i].word {
			t.Fatalf("%q precedes %q", entries[i-1].word, entries[i].word)
		}
	}
}

func TestOfflineDefinitionLabels(t *testing.T) {
	// Labels in bundled glosses can be adjacent to the definition or to each other.
	for line, want := range map[string]Definition{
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
	d := Dictionary{MDict: lib}
	res, err := d.Translate(t.Context(), Request{Text: "water"}, nil, config.Settings{})
	if err != nil || res.Dictionary == nil || res.Dictionary.Word != "water" {
		t.Fatalf("fallback = %+v, %v", res, err)
	}
	_, err = d.Translate(t.Context(), Request{Text: "zzznodictionaryentry"}, nil, config.Settings{})
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file diagnostic = %v", err)
	}
}

func TestMDictCopyAndHistoryKeepSourceTitles(t *testing.T) {
	// Native cards only need the definition, while copied and stored results identify the source.
	hits := []MDictHit{{Word: "水", Title: "汉英", Definition: "water"}, {Word: "水", Title: "日汉", Definition: "みず"}}
	if got := mdictText(hits); got != "水\n\n汉英\nwater\n\n日汉\nみず" {
		t.Fatal(got)
	}
	if got := hits[1].CopyText(); got != "水\n\n日汉\nみず" {
		t.Fatal(got)
	}
}
