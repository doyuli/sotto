package translate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"sotto/internal/langdetect"
	"sotto/internal/mdict"
	"sotto/internal/usermessage"
)

// Keep the settings list tied to the original files.
type MDictBook = mdict.Book

type MDictHit struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Word  string `json:"word"`
	Text  string `json:"text"`
}

type MDictResult struct {
	Hits []MDictHit `json:"hits"`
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
	var hits []MDictHit
	var lookupErr error
	for _, book := range d.MDict.Books() {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if !bookMatchesLanguage(book.Title, req) {
			continue
		}
		articles, err := d.MDict.Articles(ctx, book.ID, word)
		if err != nil {
			lookupErr = errors.Join(lookupErr, fmt.Errorf("lookup %s: %w", book.Title, err))
			continue
		}
		if len(articles) == 0 {
			continue
		}
		title := book.DisplayName()
		text := word + "\n\n" + title
		if content := mdict.PlainText(articles); content != "" {
			text += "\n" + content
		}
		hits = append(hits, MDictHit{ID: book.ID, Title: title, Word: word, Text: text})
	}
	if len(hits) > 0 {
		text := hits[0].Text
		if len(hits) > 1 {
			var combined strings.Builder
			combined.WriteString(text)
			for _, hit := range hits[1:] {
				combined.WriteString(strings.TrimPrefix(hit.Text, word))
			}
			text = combined.String()
		}
		return Result{Service: d.Name(), Text: text, MDict: &MDictResult{Hits: hits}}, nil
	}
	if lookupErr != nil {
		return Result{}, usermessage.Explain(lookupErr, "无法读取词典，请检查文件路径")
	}
	return Result{}, ErrSkip
}

func bookMatchesLanguage(title string, req Request) bool {
	// Known bilingual volumes can respect the source selector. Other MDX
	// titles have no dependable language metadata, so use their actual keys.
	target := ""
	switch {
	case strings.HasPrefix(title, "OALDPEX En-Cn 精装版反查"):
		target = "zh"
	case strings.HasPrefix(title, "OALDPEX En-Cn 精装版"):
		target = "en"
	case strings.Contains(title, "日汉双解学习词典"):
		target = "ja"
	case strings.Contains(title, "朗氏德汉双解大词典"):
		target = "de"
	default:
		return true
	}
	switch lang := req.SourceLang; lang {
	case "", "auto":
		switch langdetect.Detect(req.Text) {
		case "latin":
			return target == "en" || target == "de"
		case "zh":
			return target == "zh" || target == "ja"
		case "ja":
			return target == "ja"
		default:
			return true
		}
	case "zh-HANS", "zh-HANT", "zh-Hans", "zh-Hant":
		return target == "zh"
	default:
		return target == lang
	}
}
