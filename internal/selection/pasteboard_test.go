package selection

import (
	"errors"
	"reflect"
	"testing"
)

func TestPasteboardPreservesItemsAndEmptyFormats(t *testing.T) {
	types := [][]string{{"public.utf8-plain-text", "public.rtf"}, {"public.file-url", "app.custom-empty"}}
	copied := make([][]string, len(types))
	err := copyPasteboardFormats(types, func(i int, name string, limit int) (int, error) {
		copied[i] = append(copied[i], name)
		if name == "app.custom-empty" {
			return 0, nil
		}
		return len(name), nil
	})
	if err != nil || !reflect.DeepEqual(copied, types) {
		t.Fatalf("copied=%v err=%v", copied, err)
	}
}

func TestPasteboardAbortsForUnreadableRepresentations(t *testing.T) {
	want := errors.New("owner cannot provide data")
	err := copyPasteboardFormats([][]string{{"public.utf8-plain-text", "promise"}}, func(int, string, int) (int, error) { return 0, want })
	if !errors.Is(err, want) {
		t.Fatal(err)
	}
	if err := copyPasteboardFormats([][]string{{"huge"}}, func(int, string, int) (int, error) { return clipboardOtherLimit + 1, nil }); err == nil {
		t.Fatal("accepted oversized private format")
	}
}

func TestPasteboardRestoreRejectsNewerCopy(t *testing.T) {
	version := int64(11)
	ops := pasteboardRestoreOps{
		allowed: func() bool { return true },
		change:  func() int64 { return version },
		clear:   func() int64 { t.Fatal("cleared newer contents"); return 0 },
	}
	if err := restorePasteboardContents(10, ops); !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("concurrent write: %v", err)
	}
}

func TestPasteboardRestoreReportsWriteFailure(t *testing.T) {
	failure := errors.New("cannot write items")
	version := int64(30)
	ops := pasteboardRestoreOps{
		allowed: func() bool { return true },
		change:  func() int64 { return version },
		clear:   func() int64 { version++; return version },
		write:   func() error { return failure },
	}
	if err := restorePasteboardContents(30, ops); !errors.Is(err, failure) {
		t.Fatalf("write failure: %v", err)
	}
}

func TestPasteboardRestoreRejectsChangeAfterClear(t *testing.T) {
	version := int64(40)
	ops := pasteboardRestoreOps{
		allowed: func() bool { return true },
		change:  func() int64 { return version },
		clear: func() int64 {
			version = 42 // Another app writes immediately after our clear (41).
			return 41
		},
		write: func() error { t.Fatal("overwrote concurrent copy"); return nil },
	}
	err := restorePasteboardContents(40, ops)
	if !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("ownership change: %v", err)
	}
}

func TestPasteboardRestoreRejectsCanceledGuard(t *testing.T) {
	ops := pasteboardRestoreOps{
		allowed: func() bool { return false },
		clear:   func() int64 { t.Fatal("cleared after cancellation"); return 0 },
		write:   func() error { t.Fatal("wrote after cancellation"); return nil },
	}
	if err := restorePasteboardContents(50, ops); !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("canceled guard: %v", err)
	}
}
