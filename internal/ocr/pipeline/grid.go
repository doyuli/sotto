package pipeline

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Detect aligned cell starts before column cutting hides their horizontal
// neighbors. Three repeated rows and extra leading distinguish grids from
// tightly spaced newspaper columns or a single line split into words.
func markGridStarts(grid []bool, rows []layoutRow, boxes []bounds, lines []Line) {
	if len(rows) < 3 {
		return
	}
	starts := make([][]int, len(rows))
	for i, r := range rows {
		if len(r.indices) < 2 {
			continue
		}
		for j, index := range r.indices {
			b := boxes[index]
			if j > 0 {
				prev := boxes[r.indices[j-1]]
				// A leading icon and its label share one cell.
				if b.x0-prev.x1 < r.box.height() || (prev.width() <= r.box.height() && b.x0-prev.x1 <= 1.5*r.box.height()) {
					continue
				}
			}
			if b.width() <= 14*b.height() && !strings.ContainsAny(lines[index].Text, "。！？.!?,，") {
				starts[i] = append(starts[i], index)
			}
		}
	}
	for i := 1; i+1 < len(rows); i++ {
		above, row, below := starts[i-1], starts[i], starts[i+1]
		if len(above) < 2 || len(row) < 2 || len(below) < 2 {
			continue
		}
		h := rows[i].box.height()
		before := rows[i].box.y0 - rows[i-1].box.y1
		after := rows[i+1].box.y0 - rows[i].box.y1
		if min(before, after) < .35*h || max(before, after) > h {
			continue
		}
		// All three rows are ordered by X. Advance each neighbor once and
		// never count a single cell as evidence for two different columns.
		var aligned [][3]int
		for _, index := range row {
			x := boxes[index].x0
			for len(above) > 0 && boxes[above[0]].x0 < x-.5*h {
				above = above[1:]
			}
			for len(below) > 0 && boxes[below[0]].x0 < x-.5*h {
				below = below[1:]
			}
			if len(above) == 0 || len(below) == 0 {
				break
			}
			if max(boxes[above[0]].x0, boxes[below[0]].x0) <= x+.5*h {
				aligned = append(aligned, [3]int{above[0], index, below[0]})
				above, below = above[1:], below[1:]
			}
		}
		if len(aligned) >= 2 {
			for _, column := range aligned {
				for _, index := range column {
					grid[index] = true
				}
			}
		}
	}
}

// Reconsider vertical boundaries only after splitting columns and joining
// fragments. Lowercase labels on the same baseline must stay separate.
func restoreProseColumns(rows []layoutRow) {
	for i := 0; i < len(rows); {
		if !rows[i].cell {
			i++
			continue
		}
		end := i + 1
		for end < len(rows) && rows[end].cell && continuesProse(rows[end-1], rows[end]) {
			end++
		}
		if end-i >= 3 {
			for j := i; j < end; j++ {
				rows[j].cell = false
			}
		}
		i = end
	}
}

func continuesProse(prev, next layoutRow) bool {
	if next.box.y0 < prev.box.y1 {
		return false
	}
	first, _ := utf8.DecodeRuneInString(next.text)
	if cjk(first) {
		return utf8.RuneCountInString(prev.text) >= 8
	}
	return unicode.IsLower(first) && (utf8.RuneCountInString(prev.text) >= 20 || len(strings.Fields(prev.text)) >= 3)
}
