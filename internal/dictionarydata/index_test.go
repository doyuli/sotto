package dictionarydata

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestDictionaryExpiresAfterLastLookupAndReloads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A warm lookup must postpone eviction, including when it misses.
		index := &dictionaryIndex{}
		read := func(word string) Entry {
			t.Helper()
			entry, _, err := index.lookup(word)
			if err != nil {
				t.Fatal(err)
			}
			return entry
		}
		want := read("went")
		time.Sleep(dictionaryIdleTimeout / 2)
		_ = read("zzznodictionaryentry")
		index.releaseIfIdle() // An expired timer callback can race with renewal.
		time.Sleep(dictionaryIdleTimeout - time.Nanosecond)
		synctest.Wait()
		if index.entries == nil {
			t.Fatal("evicted the index after a recent lookup")
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if index.entries != nil {
			t.Fatal("idle cache still holds the dictionary")
		}
		if got := read("went"); want.Meanings == "" || got != want {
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
		if entries[i-1].Word >= entries[i].Word {
			t.Fatalf("%q precedes %q", entries[i-1].Word, entries[i].Word)
		}
	}
}
