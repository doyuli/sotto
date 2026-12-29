// Region extraction and color sampling adapted from tellmevx-cell’s Sotto PR #202.

// Package imgtrans extracts positioned text regions from OCR output, translates
// them in batches, and composites the translated text back onto the screenshot.
package imgtrans

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strings"

	"sotto/internal/ocr"
	"sotto/internal/ocr/pipeline"
)

// Region is one visual text unit in image pixel coordinates (origin at the
// source image's Min).
type Region struct {
	Box         image.Rectangle
	Text        string
	Translation string
	Bg          color.RGBA
	Fg          color.RGBA
	LineCount   int
	LineHeight  float64
	IsHeading   bool
	IsList      bool
	IsLiteral   bool
	geometry    *sourceGeometry
}

func (r Region) needsText() bool {
	return r.Translation != "" && r.Translation != r.Text
}

// Geometry stays immutable across translation snapshots. A paragraph can
// be one translation unit without losing the location of each source run.
type sourceGeometry struct {
	rows      []image.Rectangle
	fragments []image.Rectangle
}

// Fragments visits the OCR boxes in crop pixels without exposing mutable
// slices to the preview. Gaps between them can contain unrelated artwork.
func (r Region) Fragments(yield func(image.Rectangle) bool) {
	if r.geometry == nil {
		yield(r.Box)
		return
	}
	for _, b := range r.geometry.fragments {
		if !yield(b) {
			return
		}
	}
}

// ExtractRegions preserves OCR reading order, including column gutters.
func ExtractRegions(img image.Image, recognized ocr.Text) []Region {
	lines := recognized.Lines
	if img == nil || img.Bounds().Empty() || len(lines) == 0 {
		return nil
	}
	bounds := img.Bounds()
	var regions []Region
	add := func(text, kind string, rows [][]int) {
		text = normalizeRegionText(text)
		if text == "" {
			return
		}
		r := Region{Text: text, IsHeading: kind == "heading", IsList: kind == "list", IsLiteral: kind == "lines"}
		if r.locate(img, bounds, lines, rows) {
			regions = append(regions, r)
		}
	}
	if len(recognized.Blocks) == 0 {
		for i, line := range lines {
			add(line.Text, "", [][]int{{i}})
		}
		return regions
	}
	for _, block := range recognized.Blocks {
		if block.Kind != "lines" || len(block.Rows) <= 1 {
			add(block.Text, block.Kind, block.Rows)
			continue
		}
		// A code line or table row must keep its own baseline.
		for _, row := range block.Rows {
			var parts []string
			for _, idx := range row {
				if idx >= 0 && idx < len(lines) {
					if text := strings.TrimSpace(lines[idx].Text); text != "" {
						parts = append(parts, text)
					}
				}
			}
			add(strings.Join(parts, " "), block.Kind, [][]int{row})
		}
	}
	return regions
}

func (r *Region) locate(img image.Image, bounds image.Rectangle, lines []pipeline.Line, rows [][]int) bool {
	// Most controls are a single box. The region itself stores all of its
	// geometry, so it needs no extra slices in every streamed screenshot.
	if len(rows) == 1 && len(rows[0]) == 1 {
		idx := rows[0][0]
		if idx < 0 || idx >= len(lines) {
			return false
		}
		b, ok := quadRect(lines[idx].Quad, bounds)
		if !ok {
			return false
		}
		r.Box, r.LineCount, r.LineHeight = b.Sub(bounds.Min), 1, float64(b.Dy())
		r.Bg, r.Fg = sampleColors(img, b)
		return true
	}
	g := &sourceGeometry{}
	heights := make([]int, 0, len(rows))
	var box image.Rectangle
	for _, row := range rows {
		var line image.Rectangle
		for _, idx := range row {
			if idx < 0 || idx >= len(lines) {
				continue
			}
			if b, ok := quadRect(lines[idx].Quad, bounds); ok {
				line = line.Union(b)
				g.fragments = append(g.fragments, b)
			}
		}
		if !line.Empty() {
			g.rows = append(g.rows, line.Sub(bounds.Min))
			heights = append(heights, line.Dy())
			box = box.Union(line)
		}
	}
	if box.Empty() {
		return false
	}
	slices.Sort(heights)
	r.Box, r.LineCount, r.LineHeight = box.Sub(bounds.Min), len(heights), float64(heights[len(heights)/2])
	r.Bg, r.Fg = sampleColors(img, box, g.fragments...)
	for i, b := range g.fragments {
		g.fragments[i] = b.Sub(bounds.Min)
	}
	r.geometry = g
	return true
}

func quadRect(q pipeline.Quad, bounds image.Rectangle) (image.Rectangle, bool) {
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, pt := range q {
		if math.IsNaN(pt.X) || math.IsNaN(pt.Y) || math.IsInf(pt.X, 0) || math.IsInf(pt.Y, 0) {
			return image.Rectangle{}, false
		}
		minX = min(minX, pt.X)
		minY = min(minY, pt.Y)
		maxX = max(maxX, pt.X)
		maxY = max(maxY, pt.Y)
	}
	r := image.Rect(
		int(math.Floor(minX)),
		int(math.Floor(minY)),
		int(math.Ceil(maxX)),
		int(math.Ceil(maxY)),
	).Add(bounds.Min).Intersect(bounds)
	if r.Dx() < 2 || r.Dy() < 2 {
		return image.Rectangle{}, false
	}
	return r, true
}

func normalizeRegionText(text string) string {
	if !strings.ContainsAny(text, "\r\n") {
		return strings.TrimSpace(text)
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return strings.Join(out, " ")
}

// JoinedSource returns the combined source text of all regions, suitable for
// language detection and history recording.
func JoinedSource(regions []Region) string {
	parts := make([]string, 0, len(regions))
	for _, r := range regions {
		if t := strings.TrimSpace(r.Text); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n")
}

// JoinedTranslation returns the combined translated text of all regions.
func JoinedTranslation(regions []Region) string {
	parts := make([]string, 0, len(regions))
	for _, r := range regions {
		t := strings.TrimSpace(r.Translation)
		if t == "" {
			t = strings.TrimSpace(r.Text)
		}
		if t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n")
}
