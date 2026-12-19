package dictionary

import (
	"context"
	"regexp"
	"strings"

	"sotto/internal/dictionary/ecdict"
	"sotto/internal/dictionary/mdict"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

// ECDICT can put several labels before a gloss, with or without spaces.
var offlineLabels = regexp.MustCompile(`^(?:(?:\[[^\[\]\n]+\]|(?:v[ti]\.\s*[,/&]?\s*v[ti]|abbr|adj|adv|art|aux|conj|det|interj|int|num|phr|pref|prep|pron|pl|vt|vi|vbl|v|n|a)\.)\s*)+`)

func offlineDefinitions(meanings string) []service.DictionaryDefinition {
	var definitions []service.DictionaryDefinition
	for line := range strings.SplitSeq(meanings, "\n") {
		text := strings.TrimSpace(line)
		labels := offlineLabels.FindString(text)
		d := service.DictionaryDefinition{Text: line}
		if labels != "" && len(labels) < len(text) {
			d = service.DictionaryDefinition{Label: strings.TrimSpace(labels), Text: text[len(labels):]}
		}
		definitions = append(definitions, d)
	}
	return definitions
}

// Dictionary searches imported books, then the bundled English dictionary.
type Provider struct{ MDict *mdict.Library }

func (Provider) Definition() service.ServiceDefinition {
	return service.ServiceDefinition{ID: "dictionary", Name: "词典"}
}

func (d Provider) Translate(ctx context.Context, req service.Request, conn service.Connection) (service.Result, error) {
	result, importedErr := d.lookupMDict(ctx, req)
	if importedErr == nil || importedErr == service.ErrResultLimit || !req.AllowsEnglishLookup() {
		return result, importedErr
	}
	if err := ctx.Err(); err != nil {
		return service.Result{}, err
	}
	record, ok, err := ecdict.Lookup(req.Text)
	if err != nil {
		return service.Result{}, usermessage.Explain(err, "无法读取离线词典")
	}
	if err := ctx.Err(); err != nil {
		return service.Result{}, err
	}
	if !ok {
		return service.Result{}, importedErr
	}
	// An English spelling match cannot identify the source language.
	entry := service.DictionaryEntry{
		Word:           record.Word,
		Definitions:    offlineDefinitions(record.Meanings),
		Pronunciations: []service.Pronunciation{{IPA: record.Phonetic}},
	}
	return entry.Result(d.Definition().ID), nil
}
