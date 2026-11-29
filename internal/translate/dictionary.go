package translate

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"sotto/internal/config"
	"sotto/internal/usermessage"
)

//go:embed dictionarydata/ecdict.csv.gz
var bundledDictionary []byte

// Load the index on the first eligible lookup, off the UI thread.
var bundledIndex dictionaryIndex

const dictionaryIdleTimeout = 15 * time.Minute

type dictionaryIndex struct {
	mu       sync.Mutex
	entries  []dictionaryRecord
	deadline time.Time
	timer    *time.Timer
}

func (d *dictionaryIndex) lookup(word string) (dictionaryRecord, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.entries == nil {
		entries, err := loadDictionary()
		if err != nil {
			return dictionaryRecord{}, false, err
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
	i, ok := slices.BinarySearchFunc(d.entries, word, func(entry dictionaryRecord, word string) int {
		return strings.Compare(entry.word, word)
	})
	if !ok {
		return dictionaryRecord{}, false, nil
	}
	return d.entries[i], true, nil
}

// ReleaseIdleDictionary also checks the deadline before the app scavenges the
// heap, in case both timers are due and the app's callback runs first.
func ReleaseIdleDictionary() { bundledIndex.releaseIfIdle() }

func (d *dictionaryIndex) releaseIfIdle() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.timer != nil && !time.Now().Before(d.deadline) {
		d.timer.Stop()
		d.timer = nil
		d.entries = nil
	}
}

type dictionaryRecord struct {
	word     string
	phonetic string
	meanings string
}

// DictionaryEntry is the result shared by all dictionary providers.
type DictionaryEntry struct {
	Word       string `json:"word"`
	Meanings   string `json:"meanings"`
	Phonetic   string `json:"phonetic,omitempty"` // accent unspecified
	UKPhonetic string `json:"ukPhonetic,omitempty"`
	USPhonetic string `json:"usPhonetic,omitempty"`
}

// CopyText is the same complete plain text used by the dictionary card.
func (e *DictionaryEntry) CopyText(text string) string {
	return e.Word + "\n" + text
}

func (e DictionaryEntry) text() string {
	// Plain text retains a single pronunciation and prefers US when available.
	ipa := cmp.Or(e.USPhonetic, e.UKPhonetic, e.Phonetic)
	if ipa == "" {
		return e.Meanings
	}
	return "/" + ipa + "/\n" + e.Meanings
}

// AllowsEnglishLookup reports whether text and sourceLang qualify for a
// single-word English dictionary lookup.
func AllowsEnglishLookup(text, sourceLang string) bool {
	return Request{Text: text, SourceLang: sourceLang}.allowsEnglishLookup()
}

func (r Request) allowsEnglishLookup() bool {
	if r.TranslationOnly || (r.SourceLang != "" && r.SourceLang != "auto" && r.SourceLang != "en") {
		return false
	}
	// The bundled and web English dictionaries share the bare-word rule.
	if r.Text == "" || len(r.Text) > 45 {
		return false
	}
	for _, ch := range r.Text {
		if !unicode.IsLetter(ch) || !unicode.Is(unicode.Latin, ch) {
			return false
		}
	}
	return true
}

// Dictionary looks up single English words in the bundled ECDICT data.
type Dictionary struct{}

func (Dictionary) Name() string { return "dictionary" }

// Available is always true because the dictionary is bundled with the app.
func (Dictionary) Available(KeyStore, config.Settings) bool { return true }

func (d Dictionary) Translate(ctx context.Context, req Request, _ KeyStore, _ config.Settings) (Result, error) {
	if !req.allowsEnglishLookup() {
		return Result{}, ErrSkip
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	word := strings.ToLower(req.Text)
	entry, ok, err := bundledIndex.lookup(word)
	if err != nil {
		return Result{}, usermessage.Explain(err, "无法读取离线词典")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if !ok {
		return Result{}, ErrSkip
	}
	// An English spelling match cannot identify the source language.
	result := &DictionaryEntry{Word: word, Meanings: entry.meanings, Phonetic: entry.phonetic}
	return Result{Dictionary: result, Service: d.Name(), Text: result.text()}, nil
}

func loadDictionary() ([]dictionaryRecord, error) {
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
	entries := make([]dictionaryRecord, 0, 48_000)
	for {
		record, err := reader.Read()
		if err == io.EOF {
			return entries, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read ECDICT record: %w", err)
		}
		entries = append(entries, dictionaryRecord{word: record[0], phonetic: record[1], meanings: record[2]})
	}
}
