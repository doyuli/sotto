package mdict_test

import (
	"path/filepath"
	"strings"
	"testing"

	"sotto/internal/config"
	"sotto/internal/dictionary/mdict"
	"sotto/internal/translate"
)

func TestMDictBubbleAndHistoryLookup(t *testing.T) {
	// History used to discard a valid match when its unused definition exceeded
	// the bubble's text budget. Redirects must still resolve to a real article.
	dir := t.TempDir()
	lib, err := mdict.OpenLibrary(filepath.Join(dir, "paths.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	path := filepath.Join(dir, "example.mdx")
	mdict.WriteTestFixture(t, path, false, "Example", []string{"alias", "broken link", "short", "water"},
		[]string{"@@@LINK=water", "@@@LINK=missing", "<b>brief</b>", "<p>" + strings.Repeat("x", 256<<10) + "</p>"})
	if err := lib.Add(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Services = cfg.Services.WithEnabled("dictionary")
	lookup := func(word string, preview bool) translate.Result {
		var result translate.Result
		translate.Run(t.Context(), cfg, nil, lib, translate.Request{Text: word, PreviewMDict: preview}, func(r translate.Result) {
			result = r
		})
		return result
	}
	history := lookup("alias", false)
	if history.Err != "" || history.MDict == nil || len(history.MDict.Hits) != 1 {
		t.Fatalf("history lookup failed: %q", history.Err)
	}
	hit := history.MDict.Hits[0]
	if hit.Word != "alias" || hit.Title != "Example" || hit.Definition != "" || history.MDict.Opening != nil || history.Text != "" {
		t.Fatal("history lookup must return just the matched book and headword")
	}
	if broken := lookup("broken link", false); broken.MDict != nil || broken.Text != "" || broken.Err != "" {
		t.Fatal("history recorded a dangling redirect")
	}
	short := lookup("short", true)
	if short.Err != "" || short.Text != "" || short.MDict == nil || short.MDict.Opening == nil ||
		len(short.MDict.Hits) != 1 || short.MDict.Hits[0].CopyText() != "short\n\nExample\nbrief" {
		t.Fatal("bubble lookup lost its preview or copyable definition")
	}
	if large := lookup("water", true); large.Err != translate.UserMessage(translate.ErrResultLimit) || large.MDict != nil {
		t.Fatalf("oversized bubble result: %q", large.Err)
	}
}
