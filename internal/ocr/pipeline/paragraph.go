package pipeline

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type rowBreak int

const (
	paragraphBreak rowBreak = iota
	lineBreak
	wrap
)

type rowMetrics struct {
	height, left, right float64
}

func measureRows(rows []layoutRow, lines []Line, preserve bool) rowMetrics {
	heights := make([]float64, len(rows))
	for i, r := range rows {
		heights[i] = r.box.height()
	}
	// Use the lower median so a title followed by one line stays a title.
	slices.Sort(heights)
	m := rowMetrics{height: heights[(len(rows)-1)/2], left: math.Inf(1), right: math.Inf(-1)}
	for i := range rows {
		r := &rows[i]
		q := lines[r.indices[0]].Quad
		switch {
		case preserve || literal(r.text) || math.Abs(q[1].Y-q[0].Y) > .3*r.box.height():
			r.kind = "lines"
			continue
		case listItem(r.text):
			r.kind = "list"
		case r.box.height() > 1.5*m.height:
			r.kind = "heading"
			continue
		default:
			r.kind = "paragraph"
		}
		m.left = min(m.left, r.box.x0)
		m.right = max(m.right, r.box.x1)
	}
	return m
}

func (m rowMetrics) breakBefore(block []layoutRow, next layoutRow) rowBreak {
	prev := block[len(block)-1]
	list := block[0].kind == "list"
	if next.kind != "paragraph" || (!list && block[0].kind != "paragraph") {
		return paragraphBreak
	}
	a, b := prev.box, next.box
	h := min(a.height(), b.height())
	gap, dx := b.y0-a.y1, b.x0-a.x0
	if prev.columns && next.columns {
		return lineBreak
	}
	if gap < -.25*h || gap > h || b.x0 >= a.x1 || a.x0 >= b.x1 {
		return paragraphBreak
	}
	first, _ := utf8.DecodeRuneInString(next.text)
	last, _ := utf8.DecodeLastRuneInString(prev.text)
	if linkDestination(last, next.text) {
		return wrap
	}
	ended := strings.ContainsRune("。！？.!?", last)
	n := utf8.RuneCountInString(prev.text)
	if list {
		// Follow a hanging indent, but stop when the text returns to the margin.
		if gap > .8*h {
			return paragraphBreak
		}
		if len(block) == 1 && dx > .6*h && dx <= 3*h {
			return wrap
		}
		if math.Abs(dx) > .6*h {
			return paragraphBreak
		}
		if a.x0-block[0].box.x0 > .6*h {
			return wrap
		}
		if ended || n < 20 && !cjk(last) {
			return paragraphBreak
		}
	} else if math.Abs(dx) > .6*m.height {
		// Only an indented first line can return to the body margin.
		if len(block) != 1 || dx >= 0 || -dx > 2.5*m.height || b.x0-m.left > .5*m.height {
			return paragraphBreak
		}
	}
	if gap > .7*h && (ended || !unicode.IsLower(first)) {
		return paragraphBreak
	}

	// A natural wrap leaves too little room for the next word. Allow for
	// ragged margins when a long line continues in lowercase.
	remaining := (m.right - a.x1) * float64(n) / a.width()
	limit := 2
	if !cjk(first) && !cjk(last) && !ended {
		word, _, _ := strings.Cut(next.text, " ")
		limit += utf8.RuneCountInString(word)
	}
	continuous := n >= 20 && !ended && unicode.IsLower(first) && a.width() >= .75*(m.right-m.left)
	if remaining > float64(limit) && !continuous {
		if list || ended {
			return paragraphBreak
		}
		return lineBreak
	}
	if last == '-' || last == '‐' {
		return wrap
	}
	// Compact labels often form aligned rows without a visible gutter.
	if n <= 20 {
		if strings.IndexFunc(prev.text, cjk) >= 0 {
			if n <= 8 && utf8.RuneCountInString(next.text) <= 8 && !strings.ContainsAny(prev.text+next.text, "，。！？、；：") {
				return lineBreak
			}
		} else if len(strings.Fields(prev.text)) < 3 || unicode.IsUpper(first) && !ended {
			return lineBreak
		}
	}
	return wrap
}

// writeWrap returns false without writing if a hyphen could belong to a
// path, flag or identifier. Keep those lines separate even in flowing prose.
func writeWrap(out *strings.Builder, prev, next string, knownWord func(string) bool) bool {
	if !strings.HasSuffix(prev, "-") && !strings.HasSuffix(prev, "‐") {
		out.WriteString(prev)
		out.WriteString(joinSeparator(prev, next))
		return true
	}
	if knownWord == nil || !strings.HasSuffix(prev, "-") {
		return false
	}
	left := prev[:len(prev)-1]
	left = left[strings.LastIndexByte(left, ' ')+1:]
	right, _, _ := strings.Cut(next, " ")
	right = strings.TrimRight(right, ",.;:!?)")
	if len(left) < 2 || len(right) < 2 || len(left)+len(right) > 45 {
		return false
	}
	word := left + right
	for i, c := range word {
		if i == 0 && c >= 'A' && c <= 'Z' {
			continue
		}
		if c < 'a' || c > 'z' {
			return false
		}
	}
	// The index omits some productive prefixes. Treat them like standalone
	// words before a known base, without protecting arbitrary splits like mes-sage.
	prefix := strings.EqualFold(left, "co") || strings.EqualFold(left, "pre")
	// Check the singular form on both sides of the decision so a plural
	// compound gets the same protection as its singular form.
	known := func(s string) bool {
		return knownWord(s) || strings.HasSuffix(s, "s") && knownWord(strings.TrimSuffix(s, "s"))
	}
	if known(word) && !(known(right) && (prefix || knownWord(left))) {
		prev = prev[:len(prev)-1]
	}
	out.WriteString(prev)
	return true
}
