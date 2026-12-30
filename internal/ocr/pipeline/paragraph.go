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
	possibleHeading     bool
}

const headingRatio = 4.0 / 3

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
		case ListMarker(r.text) != "" || missingBulletSpace(rows, i):
			r.kind = "list"
		case isHeading(rows, i, m.height):
			r.kind = "heading"
			continue
		default:
			r.kind = "paragraph"
		}
		m.left = min(m.left, r.box.x0)
		m.right = max(m.right, r.box.x1)
	}
	// A two-row crop has no second body row to confirm a font change.
	// Keep both rows as prose and check the boundary before joining them.
	m.possibleHeading = len(rows) == 2 && rows[0].kind == "paragraph" && rows[1].kind == "paragraph" &&
		rows[0].box.height() >= headingRatio*rows[1].box.height()
	return m
}

func isHeading(rows []layoutRow, i int, height float64) bool {
	row := rows[i]
	if row.box.height() > 1.5*height {
		return true
	}
	// With only two boxes, detector padding can look like a font change.
	// Confirm a moderate heading against two similarly sized body rows.
	if i != 0 || len(rows) < 3 || row.box.height() < headingRatio*height {
		return false
	}
	next, after := rows[1], rows[2]
	if next.box.y0-row.box.y1 < -.25*height || after.box.y0-next.box.y1 < -.25*height ||
		math.Abs(next.box.height()-after.box.height()) > .2*height {
		return false
	}
	first, _ := utf8.DecodeRuneInString(next.text)
	last, _ := utf8.DecodeLastRuneInString(row.text)
	return !unicode.IsLower(first) && !linkDestination(last, next.text)
}

// A dash can be a sign or part of a command. Infer a lost space only
// from a nearby matching marker, without changing the recognized text.
func missingBulletSpace(rows []layoutRow, i int) bool {
	compact := func(s string) bool {
		rest, ok := strings.CutPrefix(strings.TrimSpace(s), "-")
		if !ok {
			return false
		}
		r, _ := utf8.DecodeRuneInString(rest)
		return cjk(r) || unicode.Is(unicode.Hangul, r)
	}
	if !compact(rows[i].text) {
		return false
	}
	for _, j := range [...]int{i - 1, i + 1} {
		if j < 0 || j >= len(rows) {
			continue
		}
		a, b := rows[min(i, j)].box, rows[max(i, j)].box
		h := min(a.height(), b.height())
		gap := b.y0 - a.y1
		if math.Abs(a.x0-b.x0) > .6*h || gap < -.25*h || gap > .8*h {
			continue
		}
		s := strings.TrimSpace(rows[j].text)
		if (strings.HasPrefix(s, "- ") || compact(s)) && !literal(s) {
			return true
		}
	}
	return false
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
	first, firstSize := utf8.DecodeRuneInString(next.text)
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
		// Once a flush list item has wrapped, a full stop at the margin
		// can be followed by another line of prose. Check the remaining
		// space below as for ordinary paragraphs.
		if ended {
			if len(block) == 1 || gap > .5*h || b.width() < .75*a.width() {
				return paragraphBreak
			}
		} else if n < 20 && !cjk(last) {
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
	// Full-width glyphs grow in both dimensions. Extra vertical padding
	// alone should not split a sentence.
	if m.possibleHeading && cjk(last) && cjk(first) {
		advance := a.width() / float64(n)
		nextAdvance := b.width() / float64(utf8.RuneCountInString(next.text))
		if advance >= headingRatio*nextAdvance {
			return lineBreak
		}
	}
	// Even a long title can precede a capitalized sentence. Apply the
	// same continuation checks as for shorter lines in that case.
	if n > 20 && !(m.possibleHeading && unicode.IsUpper(first)) {
		return wrap
	}
	end, _ := utf8.DecodeLastRuneInString(next.text)
	if strings.IndexFunc(prev.text, cjk) >= 0 {
		if n > 8 || utf8.RuneCountInString(next.text) > 8 {
			return wrap
		}
		if strings.ContainsRune("，、；：", last) || !ended && end == '。' {
			return wrap
		}
		// A cropped pair of controls can set its own right margin. Only use
		// that margin to join short rows once a paragraph is established.
		if !list && len(block) > 1 && !ended && gap <= .5*h && remaining < 1 {
			return wrap
		}
		return lineBreak
	}
	if len(strings.Fields(prev.text)) < 3 {
		// A short line in an uncased script may contain few spaces. Keep
		// word separators (e.g. in Korean) when the next line ends the sentence.
		if unicode.Is(unicode.Lo, last) && unicode.Is(unicode.Lo, first) && end == '.' && gap <= .5*h {
			return wrap
		}
		return lineBreak
	}
	if unicode.IsUpper(first) && !ended {
		// A single capitalized word or additional capitals can indicate a
		// wrapped name. A sentence-initial capital alone also fits a prompt.
		if gap > .5*h || end != '.' {
			return lineBreak
		}
		if strings.Contains(next.text, " ") && strings.IndexFunc(next.text[firstSize:], unicode.IsUpper) < 0 {
			return lineBreak
		}
	}
	return wrap
}

// writeWrap returns false without writing if a hyphen could belong to a
// path, flag or identifier. Keep those lines separate even in flowing prose.
func writeWrap(out *strings.Builder, prev, next string, knownWord func(string) bool) bool {
	last, size := utf8.DecodeLastRuneInString(prev)
	if last != '-' && last != '‐' {
		out.WriteString(prev)
		out.WriteString(joinSeparator(prev, next))
		return true
	}
	left := prev[:len(prev)-size]
	left = left[strings.LastIndexByte(left, ' ')+1:]
	right, _, _ := strings.Cut(next, " ")
	right = strings.TrimRight(right, ",.;:!?)")
	if len(left) < 2 || len(right) < 2 || len(left)+len(right) > 45 {
		return false
	}
	// Another internal hyphen is evidence for a compound such as
	// drag-to-reposition. Retain every hyphen, but reject empty segments
	// and nonletters so command flags and paths keep their line breaks.
	hyphens := 0
	letter := false
	for i, c := range left + "-" + right {
		switch {
		case c >= 'a' && c <= 'z' || i == 0 && c >= 'A' && c <= 'Z':
			letter = true
		case letter && (c == '-' || c == '‐'):
			hyphens++
			letter = false
		default:
			return false
		}
	}
	if !letter {
		return false
	}
	if hyphens > 1 {
		out.WriteString(prev)
		return true
	}
	if knownWord == nil || last != '-' {
		return false
	}
	// The index omits some productive prefixes. Treat them like standalone
	// words before a known base, without protecting arbitrary splits like mes-sage.
	prefix := strings.EqualFold(left, "co") || strings.EqualFold(left, "pre")
	// Check the singular form on both sides of the decision so a plural
	// compound gets the same protection as its singular form.
	known := func(s string) bool {
		return knownWord(s) || strings.HasSuffix(s, "s") && knownWord(strings.TrimSuffix(s, "s"))
	}
	if known(left+right) && !(known(right) && (prefix || knownWord(left))) {
		prev = prev[:len(prev)-1]
	}
	out.WriteString(prev)
	return true
}
