package service

import (
	"strings"
	"unicode"

	"sotto/internal/dictionary/mdict"
)

// DictionaryEntry is the provider-independent content of a word lookup.
type DictionaryEntry struct {
	Word           string                 `json:"word"`
	Pronunciations []Pronunciation        `json:"pronunciations,omitempty"`
	Definitions    []DictionaryDefinition `json:"definitions"`
	Examples       []Example              `json:"examples,omitempty"`
}

type Pronunciation struct {
	Accent   string `json:"accent,omitempty"` // "英", "美", or empty for an unspecified accent
	IPA      string `json:"ipa,omitempty"`
	AudioURL string `json:"audioURL,omitempty"` // optional, used only during the live lookup
}

func (p Pronunciation) Transcription() string {
	if p.IPA == "" {
		return ""
	}
	return strings.TrimSpace(p.Accent + " /" + p.IPA + "/")
}

type DictionaryDefinition struct {
	Label string `json:"label,omitempty"`
	Text  string `json:"text"`
}

type Example struct {
	Source      string `json:"source"`
	Translation string `json:"translation,omitempty"`
}

// Result formats the copyable text once for the size limit, clipboard and history.
// History readers use its first line to speak the headword offline.
func (e *DictionaryEntry) Result(service string) Result {
	lines := []string{e.Word}
	var ipa []string
	for _, p := range e.Pronunciations {
		if text := p.Transcription(); text != "" {
			ipa = append(ipa, text)
		}
	}
	if len(ipa) > 0 {
		lines = append(lines, strings.Join(ipa, "  "))
	}
	for _, d := range e.Definitions {
		if d.Label == "" {
			lines = append(lines, d.Text)
		} else {
			lines = append(lines, d.Label+" "+d.Text)
		}
	}
	if len(e.Examples) > 0 {
		lines = append(lines, "", "例句")
	}
	for _, ex := range e.Examples {
		lines = append(lines, ex.Source)
		if ex.Translation != "" {
			lines = append(lines, ex.Translation)
		}
	}
	return Result{Service: service, Dictionary: e, Text: strings.Join(lines, "\n")}
}

type MDictHit struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Word       string `json:"word"`
	Definition string `json:"definition"`
}

type MDictResult struct {
	Opening *mdict.Entry `json:"-"`
	Hits    []MDictHit   `json:"hits"`
}

func (h MDictHit) CopyText() string {
	text := h.Word + "\n\n" + h.Title
	if h.Definition != "" {
		text += "\n" + h.Definition
	}
	return text
}

func (r Request) AllowsEnglishLookup() bool {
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
