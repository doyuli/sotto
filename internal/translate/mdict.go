package translate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"sotto/internal/mdict"
	"sotto/internal/usermessage"
)

type MDictHit struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Word       string `json:"word"`
	Definition string `json:"definition"`
}

type MDictResult struct {
	Opening *mdict.Entry `json:"-"`
	Hits    []MDictHit   `json:"hits"`
}

func AllowsMDictLookup(req Request, library *mdict.Library) bool {
	text := strings.TrimSpace(req.Text)
	return !req.TranslationOnly && text != "" && !strings.ContainsAny(text, "\r\n") &&
		utf8.RuneCountInString(text) <= 100 && library.HasBooks()
}

func (d Dictionary) lookupMDict(ctx context.Context, req Request) (Result, error) {
	if !AllowsMDictLookup(req, d.MDict) {
		return Result{}, ErrSkip
	}
	word := strings.TrimSpace(req.Text)
	var result MDictResult
	textBytes := len(word)
	var lookupErr error
	for _, book := range d.MDict.Books() {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		entry, err := d.MDict.Lookup(ctx, book.ID, word)
		if err != nil {
			lookupErr = errors.Join(lookupErr, fmt.Errorf("lookup %s: %w", book.Title, err))
			continue
		}
		if len(entry.Articles) == 0 {
			continue
		}
		hit := MDictHit{ID: book.ID, Title: book.DisplayName(), Word: word}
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
		if textBytes > maxResultBytes {
			return Result{}, ErrResultLimit
		}
		result.Hits = append(result.Hits, hit)
	}
	if len(result.Hits) > 0 {
		return Result{Service: d.Name(), MDict: &result}, nil
	}
	if lookupErr != nil {
		return Result{}, usermessage.Explain(lookupErr, "无法读取词典，请检查文件路径")
	}
	return Result{}, ErrSkip
}

func (h MDictHit) CopyText() string {
	text := h.Word + "\n\n" + h.Title
	if h.Definition != "" {
		text += "\n" + h.Definition
	}
	return text
}
