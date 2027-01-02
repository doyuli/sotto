package pipeline

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
)

// ParseDictionary preserves order and whitespace labels. Index zero is blank;
// the appended space occupies Classes-1.
func ParseDictionary(data []byte) ([]string, error) {
	if len(data) > 1<<20 {
		return nil, fmt.Errorf("%w: dictionary", ErrLimit)
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("ocr dictionary: invalid UTF-8")
	}
	s := strings.ReplaceAll(string(data), "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	labels := strings.Split(s, "\n")
	if len(labels) != DictionaryEntries {
		return nil, fmt.Errorf("ocr dictionary: expected %d entries, got %d", DictionaryEntries, len(labels))
	}
	for i, label := range labels {
		if label == "" || strings.ContainsRune(label, '\r') {
			return nil, fmt.Errorf("ocr dictionary: invalid entry %d", i)
		}
	}
	return append(append([]string{""}, labels...), " "), nil
}

type decoded struct {
	text   string
	score  float64
	tokens []Token
}

func decode(ctx context.Context, t Tensor, labels []string, limit int) ([]decoded, error) {
	if err := validateTensor(ctx, t, 3, limit); err != nil {
		return nil, err
	}
	if int(t.Shape[2]) != len(labels) {
		return nil, fmt.Errorf("CTC classes %d do not match dictionary %d", t.Shape[2], len(labels))
	}
	n, steps, classes := int(t.Shape[0]), int(t.Shape[1]), int(t.Shape[2])
	out := make([]decoded, n)
	for b := 0; b < n; b++ {
		var tokens []Token
		previous := -1
		for step := 0; step < steps; step++ {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			row := t.Data[(b*steps+step)*classes : (b*steps+step+1)*classes]
			best := 0
			for i := 1; i < classes; i++ {
				if row[i] > row[best] {
					best = i
				}
			}
			if best != 0 && best != previous {
				p := min(1, max(0, float64(row[best])))
				tokens = append(tokens, Token{Text: labels[best], Score: p, Step: step})
			}
			previous = best
		}
		out[b] = decodedTokens(tokens)
	}
	return out, nil
}

func decodedTokens(tokens []Token) decoded {
	var text strings.Builder
	var score float64
	for _, token := range tokens {
		text.WriteString(token.Text)
		score += token.Score
	}
	return decoded{text.String(), score / float64(max(1, len(tokens))), tokens}
}

// Prefer a shared glyph near the seam. The same glyph can move one CTC
// step between inferences. If the overlap is blank, split by position.
func joinTokens(left, right []Token, seam int) []Token {
	i, j := len(left), 0
	for i > 0 && left[i-1].Step >= seam {
		i--
	}
	for j < len(right) && right[j].Step < seam {
		j++
	}
	// At 48 pixels high the model emits roughly six steps per square glyph.
	const radius = 6
	best := radius + 1
	for a := len(left) - 1; a >= 0 && left[a].Step >= seam-radius; a-- {
		for b := 0; b < len(right) && right[b].Step <= seam+radius; b++ {
			delta := left[a].Step - right[b].Step
			if delta < -1 || delta > 1 || left[a].Text != right[b].Text {
				continue
			}
			dist := max(seam-left[a].Step, left[a].Step-seam)
			if dist < best && (b+1 == len(right) || right[b+1].Step > left[a].Step) {
				i, j, best = a+1, b+1, dist
			}
		}
	}
	return append(left[:i], right[j:]...)
}
