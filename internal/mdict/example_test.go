package mdict

import (
	"os"
	"strings"
	"testing"
)

// TestExampleDictionary checks the reader against a real MDict dictionary when
// one is available. Set SOTTO_MDICT_EXAMPLE to the .mdx path to run it.
func TestExampleDictionary(t *testing.T) {
	path := os.Getenv("SOTTO_MDICT_EXAMPLE")
	if path == "" {
		t.Skip("SOTTO_MDICT_EXAMPLE is not set")
	}
	dict, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"apple", "good", "classical"} {
		entry, err := dict.Lookup(word)
		if err != nil {
			t.Fatalf("lookup %q: %v", word, err)
		}
		if !strings.Contains(entry.HTML, word) {
			t.Fatalf("lookup %q returned unrelated HTML", word)
		}
	}
	if _, err := dict.Lookup("zzzz-no-such-entry"); err != ErrNotFound {
		t.Fatalf("missing lookup = %v, want ErrNotFound", err)
	}

	set, err := OpenResourceSet(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, key, ok, err := set.LookupResource("css/oaldpex.config.css"); err != nil || !ok {
		t.Fatalf("lookup css = %q, %t, %v", key, ok, err)
	}
	if _, key, ok, err := set.LookupResource("apple__gb_5.mp3"); err != nil || !ok {
		t.Fatalf("lookup sound = %q, %t, %v", key, ok, err)
	}
}
