package pipeline

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxLayoutLines = 2000
	MaxLayoutBytes = 1 << 20
)

type LayoutOptions struct {
	// PreserveLines still orders boxes spatially but skips all joining.
	PreserveLines bool
	// KnownWord optionally validates English words split across a line break.
	KnownWord func(string) bool
}

type Block struct {
	Kind string  `json:"kind"` // paragraph, heading, list, or lines
	Rows [][]int `json:"rows"` // Each row references original line indices, left to right.
	Text string  `json:"text"`
}

type Document struct {
	Blocks []Block `json:"blocks"`
	Text   string  `json:"text"`
}

type layoutRow struct {
	indices []int
	box     bounds
	text    string
	kind    string
	columns bool
}

// Layout separates strong whitespace gutters before joining fragments. It
// retains original line indices even when repairing a verified split word.
func Layout(lines []Line, options LayoutOptions) (Document, error) {
	var doc Document
	if len(lines) > MaxLayoutLines {
		return doc, fmt.Errorf("%w: layout lines", ErrTextLimit)
	}
	indices := make([]int, 0, len(lines))
	boxes := make([]bounds, len(lines))
	textBytes := 0
	for i, line := range lines {
		textBytes += len(line.Text)
		if textBytes > MaxLayoutBytes {
			return doc, fmt.Errorf("%w: layout text", ErrTextLimit)
		}
		if !utf8.ValidString(line.Text) || strings.ContainsAny(line.Text, "\r\n") {
			return doc, fmt.Errorf("layout line %d: expected one UTF-8 line", i)
		}
		if !line.Quad.Valid() {
			return doc, fmt.Errorf("layout line %d: invalid quad", i)
		}
		b := line.Quad.bounds()
		if max(math.Abs(b.x0), math.Abs(b.x1), math.Abs(b.y0), math.Abs(b.y1)) > 1e7 {
			return doc, fmt.Errorf("layout line %d: coordinate out of range", i)
		}
		boxes[i] = b
		if strings.TrimSpace(line.Text) != "" {
			indices = append(indices, i)
		}
	}
	var text strings.Builder
	text.Grow(textBytes + 2*len(indices))
	for _, group := range partition(indices, boxes, 0) {
		rows := baselines(group, boxes, options.PreserveLines)
		rows = mergeFragments(rows, lines, boxes)
		metrics := measureRows(rows, lines, options.PreserveLines)
		doc.appendRows(&text, rows, metrics, options.KnownWord)
	}
	doc.Text = text.String()
	return doc, nil
}

func (doc *Document) appendRows(text *strings.Builder, rows []layoutRow, metrics rowMetrics, knownWord func(string) bool) {
	var block Block
	var start, firstRow int
	action := paragraphBreak
	for i, row := range rows {
		if len(block.Rows) == 0 {
			if len(doc.Blocks) > 0 {
				prev := doc.Blocks[len(doc.Blocks)-1]
				if action == lineBreak {
					text.WriteByte('\n')
				} else {
					text.WriteString(BlockSeparator(prev.Kind, row.kind))
				}
			}
			start = text.Len()
			firstRow = i
			block.Kind = row.kind
		}
		block.Rows = append(block.Rows, row.indices)

		// Decide the boundary before writing a possible line-end hyphen.
		action = paragraphBreak
		if i+1 < len(rows) {
			action = metrics.breakBefore(rows[firstRow:i+1], rows[i+1])
			if action == wrap {
				if writeWrap(text, row.text, rows[i+1].text, knownWord) {
					continue
				}
				action = lineBreak
			}
		}
		text.WriteString(row.text)
		block.Text = text.String()[start:]
		doc.Blocks = append(doc.Blocks, block)
		block = Block{}
	}
}

// BlockSeparator keeps consecutive list items and literal lines together
// for both engine-provided blocks and locally reconstructed documents.
func BlockSeparator(prev, next string) string {
	if prev == next && (prev == "lines" || prev == "list") {
		return "\n"
	}
	return "\n\n"
}

func medianInPlace(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	slices.Sort(values)
	return values[len(values)/2]
}

func columnCut(indices []int, boxes []bounds) (left, right []int, height float64) {
	if len(indices) < 2 {
		return nil, nil, 0
	}
	ordered := slices.Clone(indices)
	slices.SortStableFunc(ordered, func(i, j int) int { return cmp.Compare(boxes[i].x0, boxes[j].x0) })
	heights := make([]float64, len(indices))
	for i, index := range indices {
		heights[i] = boxes[index].height()
	}
	height = medianInPlace(heights)
	minGap := max(12, height*2)
	end := boxes[ordered[0]].x1
	best, cut := minGap, -1
	for i := 1; i < len(ordered); i++ {
		b := boxes[ordered[i]]
		if b.x0-end > best {
			best, cut = b.x0-end, i
		}
		end = max(end, b.x1)
	}
	if cut < 0 {
		return nil, nil, height
	}
	return ordered[:cut], ordered[cut:], height
}

func hasColumns(indices []int, boxes []bounds) bool {
	left, _, _ := columnCut(indices, boxes)
	return len(left) > 0
}

func partition(indices []int, boxes []bounds, depth int) [][]int {
	if len(indices) == 0 {
		return nil
	}
	if len(indices) < 2 || depth >= 32 {
		return [][]int{indices}
	}
	left, right, height := columnCut(indices, boxes)
	if len(left) > 0 {
		return append(partition(left, boxes, depth+1), partition(right, boxes, depth+1)...)
	}
	ordered := slices.Clone(indices)
	slices.SortStableFunc(ordered, func(i, j int) int { return cmp.Compare(boxes[i].y0, boxes[j].y0) })
	end := boxes[ordered[0]].y1
	best, cut := 0.0, -1
	for i := 1; i < len(ordered); i++ {
		gap := boxes[ordered[i]].y0 - end
		if gap > best {
			best, cut = gap, i
		}
		end = max(end, boxes[ordered[i]].y1)
	}
	if cut > 0 {
		// A spanning heading can hide a column gutter. Split at its blank
		// band only when this exposes columns or a clear paragraph gap.
		if best > height || hasColumns(ordered[:cut], boxes) || hasColumns(ordered[cut:], boxes) {
			return append(partition(ordered[:cut], boxes, depth+1), partition(ordered[cut:], boxes, depth+1)...)
		}
	}
	return [][]int{ordered}
}

func baselines(indices []int, boxes []bounds, preserve bool) []layoutRow {
	ordered := slices.Clone(indices)
	slices.SortStableFunc(ordered, func(i, j int) int {
		a, b := boxes[i], boxes[j]
		return cmp.Or(cmp.Compare(a.y0, b.y0), cmp.Compare(a.x0, b.x0))
	})
	var rows []layoutRow
	for _, index := range ordered {
		b := boxes[index]
		// A tight word box can sit inside the line without sharing its bottom
		// edge. Group by vertical overlap before ordering fragments by X.
		if !preserve && len(rows) > 0 {
			row := &rows[len(rows)-1]
			r := row.box
			overlap := min(r.y1, b.y1) - b.y0
			if overlap >= .6*min(b.height(), r.height()) {
				row.indices = append(row.indices, index)
				row.box = r.union(b)
				continue
			}
		}
		rows = append(rows, layoutRow{indices: []int{index}, box: b})
	}
	for i := range rows {
		r := &rows[i]
		slices.SortStableFunc(r.indices, func(i, j int) int { return cmp.Compare(boxes[i].x0, boxes[j].x0) })
	}
	return rows
}

// A word-level engine can return hundreds of fragments on one baseline.
// Join each run once and retain the original indices for diagnostics.
func mergeFragments(rows []layoutRow, lines []Line, boxes []bounds) []layoutRow {
	merged := make([]layoutRow, 0, len(rows))
	var parts []string
	for i, row := range rows {
		indices := row.indices
		columns := false
		for len(indices) != 0 {
			first := indices[0]
			box := boxes[first]
			parts = append(parts[:0], lines[first].Text)
			n := 1
			for n < len(indices) {
				left, right := indices[n-1], indices[n]
				// Keep repeated gutters between controls, but allow a single
				// generous space in running text or after a leading icon.
				h := row.box.height()
				if boxes[right].x0-box.x1 >= h && boxes[left].width() > h &&
					(i > 0 && alignedGap(rows[i-1], boxes, boxes[right].x0) ||
						i+1 < len(rows) && alignedGap(rows[i+1], boxes, boxes[right].x0)) {
					columns = true
					break
				}
				next := fragmentTail(box, boxes[left], boxes[right], lines[left].Text, lines[right].Text)
				if next == "" {
					break
				}
				parts = append(parts, joinSeparator(lines[left].Text, next), next)
				box = box.union(boxes[right])
				n++
			}
			merged = append(merged, layoutRow{
				indices: indices[:n:n], box: box, columns: columns,
				text: strings.Join(parts, ""),
			})
			indices = indices[n:]
		}
	}
	return merged
}

func alignedGap(row layoutRow, boxes []bounds, x float64) bool {
	h := row.box.height()
	i, _ := slices.BinarySearchFunc(row.indices, x-.5*h, func(index int, target float64) int {
		return cmp.Compare(boxes[index].x0, target)
	})
	if i == 0 || i == len(row.indices) {
		return false
	}
	start := boxes[row.indices[i]].x0
	return start <= x+.5*h && start-boxes[row.indices[i-1]].x1 >= h
}

// fragmentTail returns the text that extends the current run, or an empty
// string when the observations should stay separate.
func fragmentTail(row, left, right bounds, prev, next string) string {
	if gap := right.x0 - row.x1; gap >= 0 {
		if gap > 1.5*min(row.height(), right.height()) {
			return ""
		}
		return next
	}
	if left.x0 == right.x0 || right.x1 <= left.x1 {
		return ""
	}
	// Even a small overlap can cover more than half of a narrow punctuation mark.
	height := min(left.height(), right.height())
	overlap := left.x1 - right.x0
	if overlap <= .1*height || overlap <= min(height, left.width()/2, right.width()/2) {
		return next
	}
	// Overlapping observations can repeat part of a line. Require an exact
	// match of at least two complete words before omitting the shared text.
	first, _, ok := strings.Cut(next, " ")
	if !ok || first == "" {
		return ""
	}
	start := strings.LastIndex(prev, " "+first+" ")
	if start < 0 {
		return ""
	}
	rest, matched := strings.CutPrefix(next, prev[start+1:]+" ")
	if !matched {
		return ""
	}
	return rest
}

func cjk(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
}

// A Markdown destination can start on the next visual line.
func linkDestination(last rune, next string) bool {
	return strings.ContainsRune("]］】", last) && (strings.HasPrefix(next, "(https://") || strings.HasPrefix(next, "(http://"))
}

func joinSeparator(a, b string) string {
	last, _ := utf8.DecodeLastRuneInString(a)
	first, _ := utf8.DecodeRuneInString(b)
	if unicode.IsSpace(last) || unicode.IsSpace(first) {
		return ""
	}
	if strings.ContainsRune("，。！？、：；）】》」』,.!?;:)]}", first) || strings.ContainsRune("（【《「『([{", last) {
		return ""
	}
	if cjk(last) || cjk(first) || linkDestination(last, b) {
		return ""
	}
	return " "
}

// ListMarker returns the bullet or ordinal without surrounding whitespace.
// Use the same boundary for OCR grouping and hanging indents in translations.
func ListMarker(text string) string {
	s := strings.TrimSpace(text)
	for _, prefix := range []string{"- ", "* ", "+ ", "•", "●", "▪", "☐", "☑"} {
		if strings.HasPrefix(s, prefix) {
			return strings.TrimSpace(prefix)
		}
	}
	// The same numbered list can contain both ASCII and full-width markers.
	rest := strings.TrimLeftFunc(s, unicode.IsDigit)
	if rest == s || rest == "" {
		return ""
	}
	marker, size := utf8.DecodeRuneInString(rest)
	next, _ := utf8.DecodeRuneInString(rest[size:])
	if strings.ContainsRune(")）、", marker) || (marker == '.' || marker == '．') && !unicode.IsDigit(next) {
		return s[:len(s)-len(rest)+size]
	}
	return ""
}

func literal(text string) bool {
	s := strings.TrimSpace(text)
	if strings.Contains(text, "\t") || strings.Contains(text, "  ") || strings.Contains(text, "|") {
		return true
	}
	if s == "return" || strings.ContainsAny(s, "{}") || strings.Contains(s, ":=") || strings.HasSuffix(s, ";") {
		return true
	}
	for _, prefix := range []string{"//", "#", "func ", "def ", "class ", "const ", "let ", "var ", "import ", "return ", "http://", "https://"} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}
