package imgtrans

import (
	"cmp"
	"image"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
)

// A snapshot's structure depends only on the source. Keep it across streamed
// responses, including rows which the service eventually leaves untranslated.
type structure struct {
	styles []blockStyle
	rows   [][]int
}

type blockStyle struct {
	size   float32
	align  s.Alignment
	fixed  bool            // A control or table cell cannot move with adjacent prose.
	lane   image.Rectangle // Clear horizontal space at the source baseline.
	bounds image.Rectangle // Safe limits for glyphs, independent of erasure.
}

func centerX(b image.Rectangle) int { return (b.Min.X + b.Max.X) / 2 }
func centerY(b image.Rectangle) int { return (b.Min.Y + b.Max.Y) / 2 }

func sameStyle(a, b Region) bool {
	return a.IsHeading == b.IsHeading && a.IsLiteral == b.IsLiteral && a.IsList == b.IsList &&
		max(a.LineHeight, b.LineHeight) <= min(a.LineHeight, b.LineHeight)*1.24 &&
		distanceSquared(a.Bg, b.Bg) <= 18*18 && distanceSquared(a.Fg, b.Fg) <= 85*85
}

// Prefer the leading edge when equal widths make the alignment ambiguous.
func alignment(a, b image.Rectangle, tolerance int) s.Alignment {
	close := func(x, y int) bool { return x-y <= tolerance && y-x <= tolerance }
	switch {
	case close(a.Min.X, b.Min.X):
		return s.Start
	case close(a.Max.X, b.Max.X):
		return s.End
	case close(centerX(a), centerX(b)):
		return s.Center
	default:
		return 0
	}
}

func analyze(src image.Image, regions []Region) *structure {
	doc := &structure{styles: make([]blockStyle, len(regions))}
	var labels []int
	heights := make([]float64, len(regions))
	obstacles := make([]image.Rectangle, len(regions))
	for i, r := range regions {
		obstacles[i] = r.Box
	}
	for i, r := range regions {
		b := r.Box
		h := max(1, int(r.LineHeight))
		tol := max(1, h/6)
		style := &doc.styles[i]
		overlaps := style.inferPeers(regions, i, h, tol, heights)
		style.bounds = image.Rectangle{Max: src.Bounds().Size()}
		if b.Empty() || !b.In(style.bounds) {
			continue
		}
		// The lines of this paragraph are stronger evidence than its neighbors.
		if g := r.geometry; g != nil && len(g.rows) > 1 {
			style.bounds = paragraphBounds(src, r)
			style.fixed = !b.In(style.bounds)
			if r.IsList {
				continue
			}
			short, long := g.rows[0], g.rows[0]
			for _, row := range g.rows[1:] {
				if row.Dx() < short.Dx() {
					short = row
				}
				if row.Dx() > long.Dx() {
					long = row
				}
			}
			style.align = alignment(short, long, tol)
			if style.align == 0 {
				style.align = s.Start
			}
		}
		if r.IsList || r.LineCount > 1 {
			continue
		}
		// A bounded strip with matching insets on either side is a centered
		// button. An arbitrary crop or two adjacent labels are not its edges.
		if style.fixed || (!r.IsLiteral && (r.IsHeading || b.Dx() <= 10*h)) {
			obstacles[i] = image.Rectangle{}
			lane := extend(src, r, b, image.Pt(-1, 0), 18*h, obstacles)
			lane = extend(src, r, lane, image.Pt(1, 0), 18*h, obstacles)
			obstacles[i] = b
			style.lane = lane
			if centered(src, r, lane, tol) {
				style.align = s.Center
				style.fixed = true
			}
		}
		if style.fixed && !overlaps {
			labels = append(labels, i)
		}
	}
	doc.groupRows(regions, labels)
	return doc
}

// Estimate a local type size from repeated rows and columns. Use the lower
// median to avoid forcing a small label into a taller font due to OCR noise.
// Overlapping source boxes need individual separation before placement.
func (style *blockStyle) inferPeers(regions []Region, i, h, tol int, heights []float64) bool {
	r := regions[i]
	b := r.Box
	style.align = s.Start
	heights = append(heights[:0], r.LineHeight)
	var leading, trailing, middle int
	overlaps := false
	for j, n := range regions {
		if i == j {
			continue
		}
		overlaps = overlaps || b.Overlaps(n.Box)
		dy := int(math.Abs(float64(centerY(b) - centerY(n.Box))))
		peers := dy <= h/3 && !r.IsList && r.LineCount <= 1 && n.LineCount <= 1
		if peers {
			style.fixed = true
		}
		if dy > 12*h || !sameStyle(r, n) {
			continue
		}
		a := alignment(b, n.Box, tol)
		switch {
		case peers:
			if max(b.Min.X-n.Box.Max.X, n.Box.Min.X-b.Max.X) > 12*h {
				continue
			}
		case a != 0 && dy > h/2:
			if a == s.End {
				trailing++
			} else if a == s.Center {
				middle++
			} else {
				leading++
			}
		default:
			continue
		}
		heights = append(heights, n.LineHeight)
	}
	slices.Sort(heights)
	style.size = preferredSize(heights[(len(heights)-1)/2])
	if trailing > leading && trailing > middle {
		style.align = s.End
	}
	if middle > leading && middle > trailing {
		style.align = s.Center
	}

	if r.IsList {
		style.align = s.Start
	}
	return overlaps
}

// Artwork beside a short line can fall inside the paragraph's union. The
// common line measure stops at that artwork even when a longer source line
// extended beyond it. Leave clean sides open for longer translations.
func paragraphBounds(src image.Image, r Region) image.Rectangle {
	bounds := image.Rectangle{Max: src.Bounds().Size()}
	for _, row := range r.geometry.rows {
		left := extend(src, r, row, image.Pt(-1, 0), row.Min.X-r.Box.Min.X, nil)
		right := extend(src, r, row, image.Pt(1, 0), r.Box.Max.X-row.Max.X, nil)
		if left.Min.X > r.Box.Min.X {
			bounds.Min.X = max(bounds.Min.X, left.Min.X)
		}
		if right.Max.X < r.Box.Max.X {
			bounds.Max.X = min(bounds.Max.X, right.Max.X)
		}
	}
	return bounds
}

func (doc *structure) groupRows(regions []Region, labels []int) {
	// OCR reading order can run down one column before starting the next.
	slices.SortFunc(labels, func(i, j int) int {
		a, b := regions[i].Box, regions[j].Box
		return cmp.Or(cmp.Compare(centerY(a), centerY(b)), cmp.Compare(a.Min.X, b.Min.X))
	})
	for len(labels) > 0 {
		first := regions[labels[0]]
		k := 1
		for k < len(labels) && centerY(regions[labels[k]].Box)-centerY(first.Box) <= int(first.LineHeight/3) {
			k++
		}
		row := labels[:k]
		labels = labels[k:]
		slices.SortFunc(row, func(i, j int) int { return cmp.Compare(regions[i].Box.Min.X, regions[j].Box.Min.X) })
		for len(row) > 0 {
			k = 1
			for k < len(row) {
				left, right := row[k-1], row[k]
				if !sameStyle(regions[row[0]], regions[right]) || doc.styles[left].lane.Max.X < doc.styles[right].lane.Min.X {
					break
				}
				k++
			}
			if k > 1 {
				doc.rows = append(doc.rows, row[:k])
			}
			row = row[k:]
		}
	}
}

func centered(src image.Image, r Region, lane image.Rectangle, tol int) bool {
	left, right := r.Box.Min.X-lane.Min.X, lane.Max.X-r.Box.Max.X
	if min(left, right) < tol || max(left, right)-min(left, right) > 2*tol {
		return false
	}
	// Look for two real color edges, not just a pair of equal search limits.
	origin := src.Bounds().Min
	for _, x := range []int{lane.Min.X - 1, lane.Max.X} {
		if x < 0 || x >= src.Bounds().Dx() {
			return false
		}
		for _, y := range []int{centerY(lane) - tol, centerY(lane), centerY(lane) + tol} {
			if y < 0 || y >= src.Bounds().Dy() || distanceSquared(readPixel(src, x+origin.X, y+origin.Y), r.Bg) <= 28*28 {
				return false
			}
		}
	}
	return true
}
