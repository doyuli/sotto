package imgtrans

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"sotto/internal/usermessage"
)

// Batch translates one request. Streaming updates contain cumulative text.
type Batch func(text string, stream func(string)) (string, error)

// Translate emits immutable snapshots, in reading order. Keep a single
// provider in flight, including retries, to respect its own rate limiter.
func Translate(ctx context.Context, regions []Region, indexed bool, run Batch, publish func([]Region)) ([]Region, error) {
	out := slices.Clone(regions)
	groups := make(map[string][]int)
	var keys []string
	for i, r := range regions {
		if strings.IndexFunc(r.Text, unicode.IsLetter) < 0 {
			continue
		}
		if len(groups[r.Text]) == 0 {
			keys = append(keys, r.Text)
		}
		groups[r.Text] = append(groups[r.Text], i)
	}
	if len(keys) == 0 {
		return nil, usermessage.New("未识别到可翻译的文字")
	}
	assign := func(dst []Region, key, text string) {
		for _, i := range groups[key] {
			dst[i].Translation = text
		}
	}
	// Limit extra calls across the entire image. A service that folds every
	// newline must never turn a single screenshot into hundreds of requests.
	retries, missing := 2, 0
	for len(keys) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n := batchSize(keys)
		chunk := keys[:n]
		keys = keys[n:]
		parts, err := translateBatch(ctx, chunk, indexed, run, func(preview map[int]string) {
			snapshot := slices.Clone(out)
			for i, line := range preview {
				assign(snapshot, chunk[i], line)
			}
			publish(snapshot)
		})
		if err != nil {
			return nil, err
		}
		for i, text := range parts {
			assign(out, chunk[i], text)
		}
		gaps := n - len(parts)
		if gaps > 2 || retries == 0 {
			missing += gaps
		} else if gaps > 0 {
			if len(parts) > 0 {
				publish(slices.Clone(out))
			}
			for i, key := range chunk {
				if parts[i] != "" {
					continue
				}
				if retries == 0 {
					missing++
					continue
				}
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				retries--
				text, err := run(key, func(string) {})
				if err != nil {
					return nil, err
				}
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if text = strings.TrimSpace(text); text != "" {
					assign(out, key, text)
				} else {
					missing++
				}
			}
		}
		publish(slices.Clone(out))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if missing != 0 {
		return out, usermessage.New("部分译文无法对应原文，请重试或更换翻译服务")
	}
	return out, nil
}

func batchSize(keys []string) int {
	total := 0
	for i, key := range keys {
		size := utf8.RuneCountInString(key) + 6
		if i == 18 || (i > 0 && total+size > 900) {
			return i
		}
		total += size
	}
	return len(keys)
}

func translateBatch(ctx context.Context, keys []string, indexed bool, run Batch, preview func(map[int]string)) (map[int]string, error) {
	n := len(keys)
	numbered := indexed && n > 1
	rows := keys
	if numbered {
		rows = make([]string, n)
		for i, key := range keys {
			rows[i] = fmt.Sprintf("[%d] %s", i+1, key)
		}
	}
	// Streams are cumulative. Parse only when a new complete line arrives.
	var complete string
	var seen map[int]string
	result, err := run(strings.Join(rows, "\n"), func(text string) {
		if !numbered || ctx.Err() != nil {
			return
		}
		next := strings.LastIndexByte(text, '\n')
		if next < 0 || text[:next] == complete {
			return
		}
		complete = text[:next]
		parts := aligned(complete, n, true)
		// A continuation can retract one label while completing another.
		if !maps.Equal(seen, parts) {
			seen = parts
			preview(parts)
		}
	})
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	parts := aligned(result, n, numbered)
	// Some services remove all markers but preserve the line breaks.
	if numbered && len(parts) == 0 && !strings.Contains(result, "[") {
		parts = aligned(result, n, false)
	}
	return parts, nil
}

// Numeric references are valid content. Only suspect a merged line if
// another row's marker appears inside it and that row is missing.
func mergedRow(line string, parts map[int]string, n int) bool {
	_, tail, ok := strings.Cut(line, "[")
	if !ok {
		return false
	}
	for part := range strings.SplitSeq(tail, "[") {
		if digits, _, closed := strings.Cut(part, "]"); closed {
			if index, err := strconv.Atoi(digits); err == nil && index >= 1 && index <= n && parts[index-1] == "" {
				return true
			}
		}
	}
	return false
}

// Reject ambiguous output. Never shift subsequent labels into a missing row.
func aligned(text string, n int, numbered bool) map[int]string {
	parts := make(map[int]string, n)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if n == 1 {
		if line := strings.TrimSpace(text); line != "" {
			parts[0] = line
		}
		return parts
	}
	if !numbered {
		// A blank first or last line can be a missing label. Only strip
		// surrounding whitespace if the raw line count cannot match.
		if strings.Count(text, "\n") != n-1 {
			text = strings.TrimSpace(text)
			if strings.Count(text, "\n") != n-1 {
				return parts
			}
		}
		for i, line := range strings.Split(text, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				parts[i] = line
			}
		}
		return parts
	}
	last := -1
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		prefix, rest, ok := strings.Cut(line, "]")
		if !ok || !strings.HasPrefix(prefix, "[") {
			// A continuation may also be a missing marker. Let the bounded
			// retry handle it rather than accepting a truncated translation.
			delete(parts, last)
			continue
		}
		index, err := strconv.Atoi(prefix[1:])
		if err != nil || index < 1 || index > n {
			continue
		}
		last = index - 1
		if _, dup := parts[last]; dup {
			return nil
		}
		if line = strings.TrimSpace(rest); line != "" {
			parts[last] = line
		}
	}
	if len(parts) < n {
		// Check against the original set of row numbers before deleting any.
		var merged []int
		for i, line := range parts {
			if mergedRow(line, parts, n) {
				merged = append(merged, i)
			}
		}
		for _, i := range merged {
			delete(parts, i)
		}
	}
	return parts
}
