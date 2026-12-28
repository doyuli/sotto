package imgtrans

import (
	"context"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	maxBatchRunes = 2400
	maxBatchLines = 36
	fallbackLimit = 3
)

// TranslateResult carries the translated text and resolved language metadata.
type TranslateResult struct {
	Text         string
	DetectedLang string
	TargetLang   string
}

// TranslateFunc translates a single block or newline-delimited batch.
type TranslateFunc func(ctx context.Context, text string) (TranslateResult, error)

// ShouldTranslate reports whether text contains any letter worth translating.
// Pure numbers, version strings without letters, and punctuation pass through.
func ShouldTranslate(text string) bool {
	for _, r := range text {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// TranslateRegions translates all translatable regions in newline-delimited
// batches, falling back to per-region requests if a provider merges or splits
// lines. It returns a copy of regions with Translation populated.
func TranslateRegions(ctx context.Context, regions []Region, translate TranslateFunc) (out []Region, detected, target string, err error) {
	out = slices.Clone(regions)
	if len(out) == 0 {
		return out, "", "", nil
	}

	var indices []int
	for i := range out {
		if !ShouldTranslate(out[i].Text) {
			out[i].Translation = out[i].Text
			continue
		}
		indices = append(indices, i)
	}
	if len(indices) == 0 {
		return out, "", "", nil
	}

	chunks := splitBatches(out, indices)
	for _, chunk := range chunks {
		if err := ctx.Err(); err != nil {
			return nil, detected, target, err
		}
		lines := make([]string, len(chunk))
		for i, idx := range chunk {
			lines[i] = out[idx].Text
		}
		res, err := translate(ctx, strings.Join(lines, "\n"))
		if err != nil {
			return nil, detected, target, err
		}
		if detected == "" && res.DetectedLang != "" {
			detected = res.DetectedLang
		}
		if target == "" && res.TargetLang != "" {
			target = res.TargetLang
		}

		if mapped, ok := matchTranslatedLines(res.Text, len(chunk)); ok {
			for i, idx := range chunk {
				out[idx].Translation = mapped[i]
			}
			continue
		}

		// A provider changed the line count (common with some chat models).
		// Translate the affected items individually with bounded concurrency.
		if err := translateIndividually(ctx, out, chunk, translate, &detected, &target); err != nil {
			return nil, detected, target, err
		}
	}
	return out, detected, target, nil
}

func splitBatches(regions []Region, indices []int) [][]int {
	var chunks [][]int
	var current []int
	runes := 0
	for _, idx := range indices {
		n := utf8.RuneCountInString(regions[idx].Text) + 1
		if len(current) > 0 && (len(current) >= maxBatchLines || runes+n > maxBatchRunes) {
			chunks = append(chunks, current)
			current = nil
			runes = 0
		}
		current = append(current, idx)
		runes += n
	}
	if len(current) > 0 {
		chunks = append(chunks, current)
	}
	return chunks
}

func matchTranslatedLines(text string, want int) ([]string, bool) {
	if want == 1 {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			return nil, false
		}
		return []string{trimmed}, true
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	raw := strings.Split(strings.Trim(text, "\n"), "\n")
	if len(raw) == want {
		out := make([]string, want)
		for i, line := range raw {
			out[i] = strings.TrimSpace(line)
		}
		return out, true
	}
	nonEmpty := make([]string, 0, len(raw))
	for _, line := range raw {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			nonEmpty = append(nonEmpty, trimmed)
		}
	}
	if len(nonEmpty) == want {
		return nonEmpty, true
	}
	return nil, false
}

func translateIndividually(ctx context.Context, regions []Region, chunk []int, translate TranslateFunc, detected, target *string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	sem := make(chan struct{}, fallbackLimit)
	var mu sync.Mutex
	var firstErr error
	var wg sync.WaitGroup

	for _, idx := range chunk {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			res, err := translate(ctx, regions[idx].Text)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
					cancel()
				}
				return
			}
			if *detected == "" && res.DetectedLang != "" {
				*detected = res.DetectedLang
			}
			if *target == "" && res.TargetLang != "" {
				*target = res.TargetLang
			}
			regions[idx].Translation = strings.TrimSpace(res.Text)
		})
	}
	wg.Wait()
	return firstErr
}
