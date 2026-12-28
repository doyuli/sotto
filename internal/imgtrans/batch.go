package imgtrans

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	defaultBatchRunes  = 900
	defaultBatchLines  = 10
	defaultConcurrency = 4
)

// TranslateResult carries the translated text and resolved language metadata.
type TranslateResult struct {
	Text         string
	DetectedLang string
	TargetLang   string
}

// TranslateOptions tunes batching, concurrency, and line-alignment strategy
// for the active translation provider.
type TranslateOptions struct {
	// Indexed wraps multi-line batches in [1]..[N] markers so chat/LLM models
	// preserve exact 1-to-1 line alignment without triggering per-line retries.
	Indexed bool
	// MaxConcurrency caps in-flight batch requests (<= 0 uses defaultConcurrency).
	MaxConcurrency int
	// MaxBatchLines caps items per batch (<= 0 uses defaultBatchLines).
	MaxBatchLines int
	// MaxBatchRunes caps approximate runes per batch (<= 0 uses defaultBatchRunes).
	MaxBatchRunes int
	// OnProgress is called incrementally whenever one or more regions receive
	// a completed translation (from a finished batch or streamed lines).
	OnProgress func(partial []Region, detected, target string)
}

// TranslateFunc translates a batch and may invoke emit with cumulative
// streaming snapshots while tokens arrive.
type TranslateFunc func(ctx context.Context, text string, emit func(partial string)) (TranslateResult, error)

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

// TranslateRegions deduplicates identical strings, translates unique regions in
// concurrent batches, and emits progressive updates as lines/batches complete.
func TranslateRegions(ctx context.Context, regions []Region, opts TranslateOptions, translate TranslateFunc) (out []Region, detected, target string, err error) {
	out = slices.Clone(regions)
	if len(out) == 0 {
		return out, "", "", nil
	}

	// Deduplicate identical texts so repeated labels/timestamps translate once.
	var uniqueTexts []string
	groups := make(map[string][]int, len(out))
	for i := range out {
		if !ShouldTranslate(out[i].Text) {
			out[i].Translation = out[i].Text
			continue
		}
		key := out[i].Text
		if _, exists := groups[key]; !exists {
			uniqueTexts = append(uniqueTexts, key)
		}
		groups[key] = append(groups[key], i)
	}
	if len(uniqueTexts) == 0 {
		return out, "", "", nil
	}

	maxLines := opts.MaxBatchLines
	if maxLines <= 0 {
		maxLines = defaultBatchLines
	}
	maxRunes := opts.MaxBatchRunes
	if maxRunes <= 0 {
		maxRunes = defaultBatchRunes
	}
	concurrency := opts.MaxConcurrency
	if concurrency <= 0 {
		concurrency = defaultConcurrency
	}

	chunks := splitUniqueBatches(uniqueTexts, maxLines, maxRunes)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var mu sync.Mutex
	var firstErr error
	sem := make(chan struct{}, concurrency)

	applyTranslation := func(textKey, translated string) bool {
		translated = strings.TrimSpace(translated)
		if translated == "" {
			return false
		}
		changed := false
		for _, idx := range groups[textKey] {
			if out[idx].Translation != translated {
				out[idx].Translation = translated
				changed = true
			}
		}
		return changed
	}

	emitProgressLocked := func() {
		if opts.OnProgress == nil || ctx.Err() != nil {
			return
		}
		snapshot := slices.Clone(out)
		det, tgt := detected, target
		mu.Unlock()
		opts.OnProgress(snapshot, det, tgt)
		mu.Lock()
	}

	var wg sync.WaitGroup
	for _, chunk := range chunks {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			useIndexed := opts.Indexed && len(chunk) > 1
			input := formatBatchInput(chunk, useIndexed)

			var lastStreamed int
			res, batchErr := translate(ctx, input, func(partial string) {
				if !useIndexed || opts.OnProgress == nil || ctx.Err() != nil {
					return
				}
				parsed := parseCompletedIndexedLines(partial, len(chunk))
				if len(parsed) <= lastStreamed {
					return
				}
				mu.Lock()
				changed := false
				for i, line := range parsed {
					if applyTranslation(chunk[i], line) {
						changed = true
					}
				}
				if changed {
					lastStreamed = len(parsed)
					emitProgressLocked()
				}
				mu.Unlock()
			})
			if batchErr != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = batchErr
					cancel()
				}
				mu.Unlock()
				return
			}

			var mapped map[int]string
			if useIndexed {
				mapped = parseIndexedLines(res.Text, len(chunk))
			} else if lines, ok := matchTranslatedLines(res.Text, len(chunk)); ok {
				mapped = make(map[int]string, len(lines))
				for i, line := range lines {
					mapped[i] = line
				}
			}

			var missing []int
			mu.Lock()
			if detected == "" && res.DetectedLang != "" {
				detected = res.DetectedLang
			}
			if target == "" && res.TargetLang != "" {
				target = res.TargetLang
			}
			changed := false
			for i, key := range chunk {
				if tr, ok := mapped[i]; ok && strings.TrimSpace(tr) != "" {
					if applyTranslation(key, tr) {
						changed = true
					}
				} else {
					missing = append(missing, i)
				}
			}
			if changed && len(chunks) > 1 {
				emitProgressLocked()
			}
			mu.Unlock()

			if len(missing) == 0 {
				return
			}

			// Retry only the specific items whose alignment was lost, rather
			// than re-translating items that already succeeded.
			for _, pos := range missing {
				if ctx.Err() != nil {
					return
				}
				itemRes, itemErr := translate(ctx, chunk[pos], nil)
				mu.Lock()
				if itemErr != nil {
					if firstErr == nil {
						firstErr = itemErr
						cancel()
					}
					mu.Unlock()
					return
				}
				if detected == "" && itemRes.DetectedLang != "" {
					detected = itemRes.DetectedLang
				}
				if target == "" && itemRes.TargetLang != "" {
					target = itemRes.TargetLang
				}
				if applyTranslation(chunk[pos], itemRes.Text) {
					emitProgressLocked()
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if firstErr != nil {
		return nil, detected, target, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, detected, target, err
	}
	return out, detected, target, nil
}

func splitUniqueBatches(texts []string, maxLines, maxRunes int) [][]string {
	var chunks [][]string
	var current []string
	runes := 0
	for _, text := range texts {
		n := utf8.RuneCountInString(text) + 6
		if len(current) > 0 && (len(current) >= maxLines || runes+n > maxRunes) {
			chunks = append(chunks, current)
			current = nil
			runes = 0
		}
		current = append(current, text)
		runes += n
	}
	if len(current) > 0 {
		chunks = append(chunks, current)
	}
	return chunks
}

func formatBatchInput(lines []string, indexed bool) string {
	if !indexed {
		return strings.Join(lines, "\n")
	}
	var b strings.Builder
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "[%d] %s", i+1, line)
	}
	return b.String()
}

// parseIndexedLines extracts [1]..[want] entries from LLM output. If the model
// dropped markers but preserved exact line count, falls back to line order.
func parseIndexedLines(text string, want int) map[int]string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	out := make(map[int]string, want)

	current := -1
	for _, rawLine := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		if idx, rest, ok := parseIndexPrefix(trimmed, want); ok {
			current = idx
			out[current] = rest
			continue
		}
		if current >= 0 {
			if out[current] != "" {
				out[current] += " "
			}
			out[current] += trimmed
		}
	}
	if len(out) > 0 {
		return out
	}

	if lines, ok := matchTranslatedLines(text, want); ok {
		for i, line := range lines {
			out[i] = line
		}
	}
	return out
}

// parseCompletedIndexedLines returns only entries that are followed by a
// subsequent newline so half-streamed lines are never rendered mid-word.
func parseCompletedIndexedLines(partial string, want int) map[int]string {
	lastNL := strings.LastIndexByte(partial, '\n')
	if lastNL < 0 {
		return nil
	}
	return parseIndexedLines(partial[:lastNL], want)
}

func parseIndexPrefix(line string, want int) (idx int, rest string, ok bool) {
	if len(line) < 3 || line[0] != '[' {
		return 0, "", false
	}
	end := strings.IndexByte(line, ']')
	if end <= 1 || end > 5 {
		return 0, "", false
	}
	n, err := strconv.Atoi(line[1:end])
	if err != nil || n < 1 || n > want {
		return 0, "", false
	}
	rest = strings.TrimSpace(line[end+1:])
	rest = strings.TrimLeft(rest, ":：-—.、 ")
	return n - 1, strings.TrimSpace(rest), true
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
