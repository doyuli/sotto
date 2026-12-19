package translate

import (
	"errors"
	"unicode"
	"unicode/utf8"

	"sotto/internal/service"
)

// A desktop selection may contain a whole document. Bound the entire job,
// independently of provider-specific per-request limits and service fan-out.
const MaxInputRunes = 18000
const maxResultBytes = service.MaxResultBytes

// Shared chunks also fit Baidu's 6000-byte text limit for four-byte characters.
const maxChunkRunes = 1800
const maxChunkBytes = 6000

var ErrInputLimit = errors.New("translation input exceeds budget")
var ErrResultLimit = service.ErrResultLimit
var ErrEmptySource = errors.New("translation source is empty after cleanup")

func ValidateInput(text string) error {
	if len(text) > MaxInputRunes*utf8.UTFMax || utf8.RuneCountInString(text) > MaxInputRunes {
		return ErrInputLimit
	}
	return nil
}

func prepareParts(text string) ([]string, error) {
	if err := ValidateInput(text); err != nil {
		return nil, err
	}
	return splitLongText(text), nil
}

// splitLongText cuts text at paragraph, sentence or whitespace
// boundaries within both per-request budgets.
func splitLongText(text string) []string {
	if len(text) <= maxChunkRunes {
		return []string{text}
	}
	var out []string
	for start := 0; start < len(text); {
		end, cut := start, start
		for count := 0; end < len(text) && count < maxChunkRunes; count++ {
			r, size := utf8.DecodeRuneInString(text[end:])
			if end-start+size > maxChunkBytes {
				break
			}
			end += size
			if isChunkBreak(r) {
				cut = end
			}
		}
		if end == len(text) || cut == start {
			cut = end
		}
		out = append(out, text[start:cut])
		start = cut
	}
	return out
}

// isChunkBreak reports runes a chunk may end on.
func isChunkBreak(r rune) bool {
	switch r {
	case '\n', '。', '！', '？', '；', '：', '，', '、',
		'.', '!', '?', ';', ':', ',':
		return true
	}
	return unicode.IsSpace(r)
}
