package selection

import "fmt"

type pasteboardRestoreOps struct {
	allowed func() bool
	change  func() int64
	clear   func() int64
	write   func() error
}

func restorePasteboardContents(expected int64, ops pasteboardRestoreOps) error {
	if !ops.allowed() || ops.change() != expected {
		return ErrSourceChanged
	}
	cleared := ops.clear()
	if ops.change() != cleared {
		return ErrSourceChanged
	}
	return ops.write()
}

// Eagerly materialize every representation before copying; a file promise or
// unreadable private type must never cause a lossy text-only restoration.
func copyPasteboardFormats(types [][]string, copyFormat func(int, string, int) (int, error)) error {
	if len(types) > 1024 {
		return fmt.Errorf("too many pasteboard items")
	}
	var total, other int
	for i, names := range types {
		if len(names) == 0 || len(names) > 256 {
			return fmt.Errorf("invalid pasteboard representations")
		}
		for _, name := range names {
			remaining := clipboardSnapshotLimit - total
			image := name == "public.png" || name == "public.tiff"
			if !image {
				remaining = min(remaining, clipboardOtherLimit-other)
			}
			size, err := copyFormat(i, name, remaining)
			if err != nil {
				return fmt.Errorf("materialize pasteboard item %d type %s: %w", i, name, err)
			}
			if size > remaining {
				return fmt.Errorf("pasteboard snapshot exceeds budget")
			}
			total += size
			if !image {
				other += size
			}
		}
	}
	return nil
}
