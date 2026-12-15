package translate

import (
	"context"
	"regexp"
	"strings"
	"unicode"

	"sotto/internal/config"
	"sotto/internal/mdict"
	"sotto/internal/translate/dictionarydata"
	"sotto/internal/usermessage"
)

// ECDICT can put several labels before a gloss, with or without spaces.
var offlineLabels = regexp.MustCompile(`^(?:(?:\[[^\[\]\n]+\]|(?:v[ti]\.\s*[,/&]?\s*v[ti]|abbr|adj|adv|art|aux|conj|det|interj|int|num|phr|pref|prep|pron|pl|vt|vi|vbl|v|n|a)\.)\s*)+`)

func offlineDefinitions(meanings string) []Definition {
	var definitions []Definition
	for line := range strings.SplitSeq(meanings, "\n") {
		text := strings.TrimSpace(line)
		labels := offlineLabels.FindString(text)
		d := Definition{Text: line}
		if labels != "" && len(labels) < len(text) {
			d = Definition{Label: strings.TrimSpace(labels), Text: text[len(labels):]}
		}
		definitions = append(definitions, d)
	}
	return definitions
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

// Dictionary searches imported books, then the bundled English dictionary.
type Dictionary struct{ MDict *mdict.Library }

func (Dictionary) Name() string { return "dictionary" }

// Available is always true because the dictionary is bundled with the app.
func (Dictionary) Available(KeyStore, config.Settings) bool { return true }

func (d Dictionary) Translate(ctx context.Context, req Request, _ KeyStore, _ config.Settings) (Result, error) {
	result, importedErr := d.lookupMDict(ctx, req)
	if importedErr == nil || importedErr == ErrResultLimit || !req.allowsEnglishLookup() {
		return result, importedErr
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	record, ok, err := dictionarydata.Lookup(req.Text)
	if err != nil {
		return Result{}, usermessage.Explain(err, "无法读取离线词典")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if !ok {
		return Result{}, importedErr
	}
	// An English spelling match cannot identify the source language.
	entry := DictionaryEntry{
		Word:           record.Word,
		Definitions:    offlineDefinitions(record.Meanings),
		Pronunciations: []Pronunciation{{IPA: record.Phonetic}},
	}
	return entry.Result(d.Name()), nil
}
