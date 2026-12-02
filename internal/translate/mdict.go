package translate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"sotto/internal/config"
	"sotto/internal/mdict"
	"sotto/internal/usermessage"
)

// MDictEntry identifies a word whose page the bubble renders with a WebView.
// The dictionary HTML stays out of IPC and translation history.
type MDictEntry struct {
	Word string `json:"word"`
}

// MDict looks up single English words in the user's imported MDX dictionary.
type MDict struct{}

func (MDict) Name() string { return "mdict" }

func (MDict) Available(_ KeyStore, cfg config.Settings) bool {
	path := strings.TrimSpace(cfg.Services.MDict.Path)
	if path == "" || !strings.EqualFold(filepath.Ext(path), ".mdx") {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func (d MDict) Translate(ctx context.Context, req Request, _ KeyStore, cfg config.Settings) (Result, error) {
	if !req.allowsEnglishLookup() {
		return Result{}, ErrSkip
	}
	path := strings.TrimSpace(cfg.Services.MDict.Path)
	if path == "" {
		return Result{}, ErrNotConfigured
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	dict, err := mdict.Open(path)
	if err != nil {
		return Result{}, usermessage.Explain(err, "无法读取离线词典")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	entry, err := dict.Lookup(req.Text)
	if errors.Is(err, mdict.ErrNotFound) {
		return Result{}, ErrSkip
	}
	if err != nil {
		return Result{}, usermessage.Explain(err, "无法读取离线词典")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return Result{MDict: &MDictEntry{Word: entry.Key}, Service: d.Name()}, nil
}

// Validate opens the configured dictionary so the settings view can report a
// corrupt or unsupported file before the service is enabled.
func (MDict) Validate(ctx context.Context, cfg config.Settings) error {
	path := strings.TrimSpace(cfg.Services.MDict.Path)
	if path == "" {
		return ErrNotConfigured
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := mdict.Validate(path); err != nil {
		return usermessage.Explain(err, "无法读取该 MDict 词典")
	}
	return ctx.Err()
}
