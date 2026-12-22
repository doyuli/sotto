// Package langdetect guesses the script-level language of a text from its
// Unicode script. Latin-script languages are deliberately not distinguished:
// the translation services detect them better than a local heuristic can.
package langdetect

import (
	"strings"
	"unicode"
)

// Detect reports the script used for speech and identifier handling, and the
// dominant script used to choose a translation target. For mixed Han and Latin
// text, ties favor Latin so that automatic translation targets Chinese.
func Detect(text string) (script, dominant string) {
	counts := make(map[string]int)
	latinWords := 0
	inLatinWord := false
	for _, r := range text {
		if !unicode.IsLetter(r) {
			inLatinWord = inLatinWord && continuesLatinWord(r)
			continue
		}
		if unicode.Is(unicode.Latin, r) {
			if !inLatinWord {
				latinWords++
			}
			inLatinWord = true
			continue
		}
		inLatinWord = false
		if unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			// Even one kana identifies Japanese in kanji-heavy text.
			return "ja", "ja"
		}
		// Count unknown scripts too: their presence excludes the Han/Latin rule.
		counts[scriptOf(r)]++
	}

	if han := counts["zh"]; han > 0 && len(counts) == 1 && latinWords >= han {
		return "zh", "latin"
	}
	script = "unknown"
	if latinWords > 0 {
		script = "latin"
	}
	bestCount := 0
	for _, candidate := range scripts {
		if count := counts[candidate.name]; count > bestCount {
			script, bestCount = candidate.name, count
		}
	}
	return script, script
}

// SpeechLanguage maps script labels to voice languages. Latin script alone
// cannot distinguish English from other languages with the same alphabet.
func SpeechLanguage(text, latinHint string) string {
	script, _ := Detect(text)
	switch script {
	case "latin":
		switch latinHint {
		case "fr", "de", "es", "pt", "it":
			return latinHint
		}
		return "en"
	case "unknown":
		return "auto"
	default:
		return script
	}
}

// Combining marks, digits and joiners keep identifiers and hyphenated words together.
func continuesLatinWord(r rune) bool {
	return unicode.IsMark(r) || unicode.IsDigit(r) || strings.ContainsRune("-_'’\u2010\u2011", r)
}

// Earlier entries win ties between recognized non-Latin scripts.
var scripts = []struct {
	name  string
	table *unicode.RangeTable
}{
	{"zh", unicode.Han},
	{"ko", unicode.Hangul},
	{"ru", unicode.Cyrillic},
	{"ar", unicode.Arabic},
	{"th", unicode.Thai},
	{"he", unicode.Hebrew},
	{"el", unicode.Greek},
}

func scriptOf(r rune) string {
	for _, s := range scripts {
		if unicode.Is(s.table, r) {
			return s.name
		}
	}
	return "unknown"
}
