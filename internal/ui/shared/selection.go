package shared

import (
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/resources"
)

type SelectionTool struct {
	Label string
	Icon  *ui.SVG
}

// Fill the same icon box as Copy so both toolbar and settings keep aligned hit targets.
func selectionGlyph(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="` + path + `" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
}

var selectionTools = map[string]SelectionTool{
	config.SelectTranslate: {"翻译", ui.MustParseSVG(resources.SelectionButtonMark)},
	config.SelectReplace:   {"翻译并替换", selectionGlyph("M2 13 7 2l5 11M4 9h6M15 6h1a6 6 0 0 1 0 12H4m4-4-4 4 4 4")},
	config.SelectSpeak:     {"朗读", selectionGlyph("M11 3 5.5 8H2v8h3.5l5.5 5zM15 8a6 6 0 0 1 0 8M18.5 4.5a11 11 0 0 1 0 15")},
	config.SelectCopy:      {"复制", CopyIcon},
	config.SelectPaste:     {"粘贴", selectionGlyph("M8 5H5a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-3M10 2h4a2 2 0 0 1 0 4h-4a2 2 0 0 1 0-4z")},
}

func SelectionToolFor(id string) (SelectionTool, bool) {
	tool, ok := selectionTools[id]
	return tool, ok
}
