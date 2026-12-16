package selection

import (
	"context"
	"crypto/sha256"
	"unicode/utf16"
)

type editSelection struct {
	start, end uint32
	text       string
	digest     [sha256.Size]byte
}

// EM_GETSEL and WM_GETTEXT are separate calls. Only use a nonempty range
// that still refers to the same UTF-16 offsets after reading the field.
func readEditRange(ctx context.Context, offsets func() (uint32, uint32, bool), read func() []uint16) (editSelection, []uint16, error) {
	start, end, ok := offsets()
	if !ok || start >= end {
		return editSelection{}, nil, nil
	}
	if err := ctx.Err(); err != nil {
		return editSelection{}, nil, err
	}
	content := read()
	if err := ctx.Err(); err != nil {
		return editSelection{}, nil, err
	}
	// A shorter read can itself be the result of an edit. Check for a
	// moved selection before allowing clipboard fallback on incomplete text.
	from, to, ok := offsets()
	if !ok {
		return editSelection{}, nil, nil
	}
	if from != start || to != end {
		return editSelection{}, nil, ErrSourceChanged
	}
	if end > uint32(len(content)) {
		return editSelection{}, nil, nil
	}
	// A partial surrogate pair would silently turn into a replacement rune.
	if content[start] >= 0xdc00 && content[start] <= 0xdfff ||
		content[end-1] >= 0xd800 && content[end-1] <= 0xdbff {
		return editSelection{}, nil, nil
	}
	return editSelection{start: start, end: end, text: string(utf16.Decode(content[start:end]))}, content, nil
}
