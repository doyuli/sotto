package dictionary

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"sotto/internal/dictionary/mdict"
	"sotto/internal/service"
	"sotto/internal/usermessage"
)

func AllowsMDictLookup(req service.Request, library *mdict.Library) bool {
	text := strings.TrimSpace(req.Text)
	return !req.TranslationOnly && text != "" && !strings.ContainsAny(text, "\r\n") &&
		utf8.RuneCountInString(text) <= 100 && library.HasBooks()
}

func (d Provider) lookupMDict(ctx context.Context, req service.Request) (service.Result, error) {
	if !AllowsMDictLookup(req, d.MDict) {
		return service.Result{}, service.ErrSkip
	}
	word := strings.TrimSpace(req.Text)
	var result service.MDictResult
	textBytes := len(word)
	var lookupErr error
	for _, book := range d.MDict.Books() {
		if err := ctx.Err(); err != nil {
			return service.Result{}, err
		}
		entry, err := d.MDict.Lookup(ctx, book.ID, word)
		if err != nil {
			lookupErr = errors.Join(lookupErr, fmt.Errorf("lookup %s: %w", book.Title, err))
			continue
		}
		if len(entry.Articles) == 0 {
			continue
		}
		hit := service.MDictHit{ID: book.ID, Title: book.DisplayName(), Word: word}
		// Charge the shared headword once and each book's copyable text without
		// allocating a combined definition that no caller displays.
		textBytes += len("\n\n") + len(hit.Title)
		if req.PreviewMDict {
			if len(result.Hits) == 0 {
				result.Opening = &entry
			}
			hit.Definition = mdict.PlainText(entry.Articles)
			if hit.Definition != "" {
				textBytes += len("\n") + len(hit.Definition)
			}
		}
		if textBytes > service.MaxResultBytes {
			return service.Result{}, service.ErrResultLimit
		}
		result.Hits = append(result.Hits, hit)
	}
	if len(result.Hits) > 0 {
		return service.Result{Service: d.Definition().ID, MDict: &result}, nil
	}
	if lookupErr != nil {
		return service.Result{}, usermessage.Explain(lookupErr, "无法读取词典，请检查文件路径")
	}
	return service.Result{}, service.ErrSkip
}
