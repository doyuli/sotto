package selection

import (
	"crypto/sha256"
	"unicode/utf16"
	"unsafe"
)

type editSelection struct {
	start, end uint32
	text       string
	digest     [sha256.Size]byte
}

// EM_GETSEL and WM_GETTEXT are separate calls. Only use a nonempty range
// that still refers to the same UTF-16 offsets after reading the field.
func readEditRange(offsets func() (uint32, uint32, bool), read func() []uint16) (editSelection, []uint16, error) {
	start, end, ok := offsets()
	if !ok || start >= end {
		return editSelection{}, nil, nil
	}
	content := read()
	if end > uint32(len(content)) {
		return editSelection{}, nil, nil
	}
	from, to, ok := offsets()
	if !ok {
		return editSelection{}, nil, nil
	}
	if from != start || to != end {
		return editSelection{}, nil, ErrSourceChanged
	}
	// Keep just the selected text and a fingerprint while the card is open.
	bytes := unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(content))), 2*len(content))
	return editSelection{
		start: start, end: end,
		text:   string(utf16.Decode(content[start:end])),
		digest: sha256.Sum256(bytes),
	}, content, nil
}
