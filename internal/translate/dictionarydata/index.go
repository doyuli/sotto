// Package dictionarydata reads the bundled English dictionary without loading
// translation providers or consulting user-installed dictionaries.
package dictionarydata

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed ecdict.csv.gz
var bundledDictionary []byte

// Load the index on the first eligible lookup, off the UI thread.
var bundledIndex dictionaryIndex

const dictionaryIdleTimeout = 90 * time.Second

type dictionaryIndex struct {
	mu       sync.Mutex
	entries  []Entry
	deadline time.Time
	timer    *time.Timer
}

func (d *dictionaryIndex) lookup(word string) (Entry, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.entries == nil {
		entries, err := loadDictionary()
		if err != nil {
			return Entry{}, false, err
		}
		d.entries = entries
	}
	d.deadline = time.Now().Add(dictionaryIdleTimeout)
	if d.timer == nil {
		d.timer = time.AfterFunc(dictionaryIdleTimeout, d.releaseIfIdle)
	} else {
		d.timer.Reset(dictionaryIdleTimeout)
	}
	// The bundled CSV is sorted by word by scripts/build_dictionary.ts.
	i, ok := slices.BinarySearchFunc(d.entries, word, func(entry Entry, word string) int {
		return strings.Compare(entry.Word, word)
	})
	if !ok {
		return Entry{}, false, nil
	}
	return d.entries[i], true, nil
}

func (d *dictionaryIndex) releaseIfIdle() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.timer != nil && !time.Now().Before(d.deadline) {
		d.timer.Stop()
		d.timer = nil
		d.entries = nil
	}
}

type Entry struct {
	Word, Phonetic, Meanings string
}

// Lookup shares one lazily loaded index across OCR and offline translation.
func Lookup(word string) (Entry, bool, error) {
	return bundledIndex.lookup(strings.ToLower(word))
}

// Contains is a conservative spelling check. If the data is unavailable,
// callers should leave the recognized spelling alone.
func Contains(word string) bool {
	_, found, err := Lookup(word)
	return err == nil && found
}

func loadDictionary() ([]Entry, error) {
	archive, err := gzip.NewReader(bytes.NewReader(bundledDictionary))
	if err != nil {
		return nil, fmt.Errorf("open ECDICT data: %w", err)
	}
	defer archive.Close()
	reader := csv.NewReader(archive)
	reader.Comment = '#'
	reader.FieldsPerRecord = 3
	reader.ReuseRecord = true
	// Capacity hint for the bundled 47,582 entries. Larger dictionaries still grow.
	entries := make([]Entry, 0, 48_000)
	for {
		record, err := reader.Read()
		if err == io.EOF {
			return entries, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read ECDICT record: %w", err)
		}
		entries = append(entries, Entry{Word: record[0], Phonetic: record[1], Meanings: record[2]})
	}
}
