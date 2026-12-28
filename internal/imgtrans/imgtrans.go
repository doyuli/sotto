// Package imgtrans extracts positioned text regions from OCR output, translates
// them in batches, and composites the translated text back onto the screenshot.
package imgtrans

import (
	"cmp"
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
}

// ExtractRegions converts OCR output into positioned text regions ready for
// batch translation and in-place rendering.
func ExtractRegions(img image.Image, recognized ocr.Text) []Region {
	if img == nil {
		return nil
	}
	bounds := img.Bounds()
	if bounds.Empty() {
		return nil
	}

	var regions []Region
	switch {
	case len(recognized.Blocks) > 0 && len(recognized.Lines) > 0:
		regions = extractFromBlocks(img, bounds, recognized.Lines, recognized.Blocks)
	case len(recognized.Lines) > 0:
		regions = extractFromLines(img, bounds, recognized.Lines)
	}

	if len(regions) == 0 {
		if text := strings.TrimSpace(recognized.Text); text != "" {
			// Online vision engines may return plain text without boxes.
			inset := min(8, bounds.Dx()/10, bounds.Dy()/10)
			box := bounds.Inset(inset)
			if box.Empty() {
				box = bounds
			}
			bg, fg := sampleColors(img, box)
			lineCount := max(1, strings.Count(text, "\n")+1)
			regions = []Region{{
				Box:        box.Sub(bounds.Min),
				Text:       text,
				Bg:         bg,
				Fg:         fg,
				LineCount:  lineCount,
				LineHeight: float64(box.Dy()) / float64(lineCount),
			}}
		}
	}

	slices.SortStableFunc(regions, func(a, b Region) int {
		if math.Abs(float64(a.Box.Min.Y-b.Box.Min.Y)) <= max(4, min(a.LineHeight, b.LineHeight)*0.5) {
			return cmp.Compare(a.Box.Min.X, b.Box.Min.X)
		}
		return cmp.Compare(a.Box.Min.Y, b.Box.Min.Y)
	})
	return regions
}

func extractFromBlocks(img image.Image, bounds image.Rectangle, lines []pipeline.Line, blocks []pipeline.Block) []Region {
	var regions []Region
	for _, block := range blocks {
		if len(block.Rows) == 0 {
			continue
		}
		// Keep literal multi-row blocks split by row so table cells and code
		// lines stay aligned with surrounding UI elements.
		if block.Kind == "lines" && len(block.Rows) > 1 {
			for _, row := range block.Rows {
				if r, ok := regionFromIndices(img, bounds, lines, row, "", false); ok {
					regions = append(regions, r)
				}
			}
			continue
		}
		text := normalizeRegionText(block.Text)
		if text == "" {
			continue
		}
		box, lineHeight, ok := blockGeometry(bounds, lines, block.Rows)
		if !ok {
			continue
		}
		bg, fg := sampleColors(img, box)
		regions = append(regions, Region{
			Box:        box.Sub(bounds.Min),
			Text:       text,
			Bg:         bg,
			Fg:         fg,
			LineCount:  len(block.Rows),
			LineHeight: lineHeight,
			IsHeading:  block.Kind == "heading",
		})
	}
	return regions
}

func extractFromLines(img image.Image, bounds image.Rectangle, lines []pipeline.Line) []Region {
	var regions []Region
	for i := range lines {
		if r, ok := regionFromIndices(img, bounds, lines, []int{i}, "", false); ok {
			regions = append(regions, r)
		}
	}
	return regions
}

func regionFromIndices(img image.Image, bounds image.Rectangle, lines []pipeline.Line, indices []int, overrideText string, heading bool) (Region, bool) {
	var box image.Rectangle
	var parts []string
	for _, idx := range indices {
		if idx < 0 || idx >= len(lines) {
			continue
		}
		line := lines[idx]
		if t := strings.TrimSpace(line.Text); t != "" {
			parts = append(parts, t)
		}
		if r, ok := quadRect(line.Quad, bounds); ok {
			if box.Empty() {
				box = r
			} else {
				box = box.Union(r)
			}
		}
	}
	text := overrideText
	if text == "" {
		text = normalizeRegionText(strings.Join(parts, " "))
	}
	if text == "" || box.Dx() < 2 || box.Dy() < 2 {
		return Region{}, false
	}
	bg, fg := sampleColors(img, box)
	return Region{
		Box:        box.Sub(bounds.Min),
		Text:       text,
		Bg:         bg,
		Fg:         fg,
		LineCount:  1,
		LineHeight: float64(box.Dy()),
		IsHeading:  heading,
	}, true
}

func blockGeometry(bounds image.Rectangle, lines []pipeline.Line, rows [][]int) (image.Rectangle, float64, bool) {
	var union image.Rectangle
	heights := make([]float64, 0, len(rows))
	for _, row := range rows {
		var rowBox image.Rectangle
		for _, idx := range row {
			if idx < 0 || idx >= len(lines) {
				continue
			}
			if r, ok := quadRect(lines[idx].Quad, bounds); ok {
				if rowBox.Empty() {
					rowBox = r
				} else {
					rowBox = rowBox.Union(r)
				}
			}
		}
		if rowBox.Empty() {
			continue
		}
		heights = append(heights, float64(rowBox.Dy()))
		if union.Empty() {
			union = rowBox
		} else {
			union = union.Union(rowBox)
		}
	}
	if union.Dx() < 2 || union.Dy() < 2 || len(heights) == 0 {
		return image.Rectangle{}, 0, false
	}
	slices.Sort(heights)
	return union, heights[len(heights)/2], true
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
