package pipeline

import (
	"math"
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
	height, gap float64
	left, right float64
	listRight   float64
}

func measureRows(rows []layoutRow, lines []Line, preserve bool) rowMetrics {
	heights := make([]float64, len(rows))
	for i, r := range rows {
		heights[i] = r.box.height()
	}
	m := rowMetrics{
		height: medianInPlace(heights),
		left:   math.Inf(1), right: math.Inf(-1), listRight: math.Inf(-1),
	}
	var gaps []float64
	for i := range rows {
		r := &rows[i]
		q := lines[r.indices[0]].Quad
		switch {
		case preserve || literal(r.text) || math.Abs(q[1].Y-q[0].Y) > .3*r.box.height():
			r.kind = "lines"
		case listItem(r.text):
			r.kind = "list"
			if !r.cell {
				m.listRight = max(m.listRight, r.box.x1)
			}
		case r.box.height() > 1.3*m.height:
			r.kind = "heading"
		default:
			r.kind = "paragraph"
		}
		// A wide title should not set the wrapping width for the body.
		if r.kind != "paragraph" || r.cell {
			continue
		}
		m.left = min(m.left, r.box.x0)
		m.right = max(m.right, r.box.x1)
		if i > 0 && rows[i-1].kind == "paragraph" && !rows[i-1].cell {
			if gap := r.box.y0 - rows[i-1].box.y1; gap >= 0 && gap <= .65*m.height {
				gaps = append(gaps, gap)
			}
		}
	}
	m.gap = medianInPlace(gaps)
	return m
}

func (m rowMetrics) breakBefore(block []layoutRow, next layoutRow) rowBreak {
	prev := block[len(block)-1]
	list := block[0].kind == "list"
	if next.kind != "paragraph" || (block[0].kind != "paragraph" && !list) {
		return paragraphBreak
	}
	if prev.cell && next.cell {
		return lineBreak
	}
	if prev.cell || next.cell {
		return paragraphBreak
	}
	a, b := prev.box, next.box
	h := min(a.height(), b.height())
	gap := b.y0 - a.y1
	// Expanded detector boxes may overlap slightly even on consecutive baselines.
	if gap < -.25*h || gap > h || b.x0 >= a.x1 || a.x0 >= b.x1 {
		return paragraphBreak
	}
	// A size change can distinguish a heading from body text. In a list,
	// a single wrapped word often has a much tighter box than the full line.
	if !list && max(a.height(), b.height()) > 1.3*h {
		return paragraphBreak
	}
	dx := b.x0 - a.x0
	last, _ := utf8.DecodeLastRuneInString(prev.text)
	ended := strings.ContainsRune("。！？.!?", last)
	n := utf8.RuneCountInString(prev.text)
	if list {
		if gap > .8*h {
			return paragraphBreak
		}
		// A hanging indent identifies the continuation even after punctuation.
		if len(block) == 1 && dx > .6*h && dx <= 3*h {
			return wrap
		}
		if math.Abs(dx) > .6*h {
			return paragraphBreak
		}
		if a.x0-block[0].box.x0 > .6*h {
			return wrap
		}
		// Editors can wrap at the marker's margin. Require an unfinished
		// line of prose and apply the same right-margin test as body text.
		longEnough := n >= 20 || cjk(last) && n >= 8
		if ended || !longEnough {
			return paragraphBreak
		}
		m.right = max(m.right, m.listRight)
	} else if math.Abs(dx) > .6*m.height {
		// An indented first line can return to the body margin.
		if len(block) != 1 || dx >= 0 || -dx > 2.5*m.height || b.x0-m.left > .5*m.height {
			return paragraphBreak
		}
	}

	first, _ := utf8.DecodeRuneInString(next.text)
	wideGap := gap > max(.7*h, m.gap+.4*h)
	if wideGap && (ended || !unicode.IsLower(first)) {
		return paragraphBreak
	}

	// Estimate what would have fit at the right margin. A long first word can
	// wrap even when the previous line occupied much less than the column width.
	remaining := (m.right - a.x1) * float64(n) / a.width()
	limit := 2.0
	if !cjk(first) && !cjk(last) && !ended {
		word, _, _ := strings.Cut(next.text, " ")
		limit += float64(utf8.RuneCountInString(word))
	}
	// A lowercase continuation in tightly set long prose can still be a
	// wrap when another paragraph extends farther to the right.
	continuous := n >= 30 && !ended && unicode.IsLower(first) && gap <= .5*h && a.width() >= .75*(m.right-m.left)
	if remaining > limit && !continuous {
		if list || ended || wideGap {
			return paragraphBreak
		}
		return lineBreak
	}
	if last == '-' || last == '‐' {
		return wrap
	}
	// Two compact, unpunctuated labels give little evidence of a wrapped sentence.
	if n < 20 && len(strings.Fields(prev.text)) < 3 {
		chars := 0
		for _, r := range prev.text {
			if cjk(r) {
				chars++
			}
		}
		if chars < 4 || (n <= 7 && utf8.RuneCountInString(next.text) <= 7 &&
			!strings.ContainsAny(prev.text+next.text, "，。！？、；：")) {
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
	if knownWord(word) && !(knownWord(right) && (prefix || knownWord(left))) {
		prev = prev[:len(prev)-1]
	}
	out.WriteString(prev)
	return true
}
