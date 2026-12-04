//go:build darwin

package selection

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"

	"github.com/ebitengine/purego/objc"

	"sotto/internal/macnative"
)

func TestMacCompatibilityPasteboardOwnership(t *testing.T) {
	if os.Getenv("SOTTO_MACOS_NATIVE") != "1" {
		t.Skip("set SOTTO_MACOS_NATIVE=1 for isolated pasteboard round trip")
	}
	if _, err := macnative.Framework("AppKit"); err != nil {
		t.Fatal(err)
	}
	macnative.Pool(func() {
		board := macnative.Class("NSPasteboard").Send(macnative.Sel("pasteboardWithUniqueName"))
		defer board.Send(macnative.Sel("releaseGlobally"))
		change := func() int64 { return objc.Send[int64](board, macnative.Sel("changeCount")) }
		write := func(s string) {
			board.Send(macnative.Sel("clearContents"))
			if !objc.Send[bool](board, macnative.Sel("setString:forType:"), macnative.String(s), macnative.String("public.utf8-plain-text")) {
				t.Fatal("write isolated clipboard")
			}
		}
		read := func() string {
			return macnative.GoString(board.Send(macnative.Sel("stringForType:"), macnative.String("public.utf8-plain-text")))
		}
		write("original")
		backup, err := snapshotMacPasteboard(t.Context(), func() objc.ID { return board }, macnative.Pool)
		if err != nil {
			t.Fatal(err)
		}
		defer backup.Send(macnative.Sel("release"))

		// Rechecking an AX-less selection writes a copy before staging the
		// translation. Restoration must use the snapshot from before both.
		write("selected text")
		owned, staged, err := stageMacPaste(board, change(), "早上好")
		if err != nil || !staged || change() != owned || read() != "早上好" {
			t.Fatalf("temporary clipboard: staged=%t owns=%t text=%q error=%v", staged, change() == owned, read(), err)
		}
		if err := restorePasteboard(board, backup, owned, func() bool { return true }); err != nil || read() != "original" {
			t.Fatalf("restore original: text=%q error=%v", read(), err)
		}
		owned, _, err = stageMacPaste(board, change(), "second paste")
		if err != nil {
			t.Fatal(err)
		}
		write("newer copy")
		if err := restorePasteboard(board, backup, owned, func() bool { return true }); !errors.Is(err, ErrSourceChanged) || read() != "newer copy" {
			t.Fatalf("preserve newer copy: text=%q error=%v", read(), err)
		}
		if _, staged, err := stageMacPaste(board, owned, "stale paste"); !errors.Is(err, ErrSourceChanged) || staged || read() != "newer copy" {
			t.Fatalf("reject staging over newer copy: staged=%t text=%q error=%v", staged, read(), err)
		}
	})
}

func TestMacIsolatedPasteboardItems(t *testing.T) {
	if os.Getenv("SOTTO_MACOS_NATIVE") != "1" {
		t.Skip("set SOTTO_MACOS_NATIVE=1 for isolated pasteboard round trip")
	}
	if _, err := macnative.Framework("AppKit"); err != nil {
		t.Fatal(err)
	}
	macnative.Pool(func() {
		board := macnative.Class("NSPasteboard").Send(macnative.Sel("pasteboardWithUniqueName"))
		defer board.Send(macnative.Sel("releaseGlobally"))
		objects := macnative.Array()
		expected := [][]byte{[]byte("selected text"), []byte{0, 1, 255}, {}}
		for _, payload := range expected {
			item := macnative.Class("NSPasteboardItem").Send(macnative.Sel("alloc")).Send(macnative.Sel("init"))
			item.Send(macnative.Sel("autorelease"))
			if !objc.Send[bool](item, macnative.Sel("setData:forType:"), macnative.Data(payload), macnative.String("app.sotto.test")) {
				t.Fatal("prepare item")
			}
			if !objc.Send[bool](item, macnative.Sel("setData:forType:"), macnative.Data([]byte("alternate")), macnative.String("app.sotto.alternate")) {
				t.Fatal("prepare alternate format")
			}
			objects.Send(macnative.Sel("addObject:"), item)
		}
		board.Send(macnative.Sel("clearContents"))
		if !objc.Send[bool](board, macnative.Sel("writeObjects:"), objects) {
			t.Fatal("write items")
		}
		// Snapshotting used to monopolize one AppKit turn and ignore cancellation.
		turns := 0
		dispatch := func(fn func()) { turns++; macnative.Pool(fn) }
		saved, err := snapshotMacPasteboard(context.Background(), func() objc.ID { return board }, dispatch)
		if err != nil || saved == 0 {
			t.Fatalf("snapshot: %v, %v", saved, err)
		}
		defer saved.Send(macnative.Sel("release"))
		if turns < 2*len(expected)+2 {
			t.Fatal("did not yield between representations")
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		turns = 0
		_, err = snapshotMacPasteboard(ctx, func() objc.ID { return board }, func(fn func()) {
			turns++
			if turns == 2 {
				cancel()
			}
			macnative.Pool(fn)
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation: %v", err)
		}

		// Replace the original items before verifying the production write-back.
		board.Send(macnative.Sel("clearContents"))
		if !objc.Send[bool](board, macnative.Sel("setString:forType:"), macnative.String("temporary selection"), macnative.String("public.utf8-plain-text")) {
			t.Fatal("write temporary selection")
		}
		seq := objc.Send[int64](board, macnative.Sel("changeCount"))
		if err := restorePasteboard(board, saved, seq, func() bool { return true }); err != nil {
			t.Fatalf("restore: %v", err)
		}
		items := macnative.Items(board.Send(macnative.Sel("pasteboardItems")))
		if len(items) != len(expected) {
			t.Fatal("lost item boundary")
		}
		for i, item := range items {
			got, err := macnative.Bytes(item.Send(macnative.Sel("dataForType:"), macnative.String("app.sotto.test")), 1024)
			if err != nil || !bytes.Equal(got, expected[i]) {
				t.Fatalf("item %d: %v", i, err)
			}
			other, err := macnative.Bytes(item.Send(macnative.Sel("dataForType:"), macnative.String("app.sotto.alternate")), 1024)
			if err != nil || string(other) != "alternate" {
				t.Fatalf("item %d lost alternate format: %v", i, err)
			}
		}
		turns = 0
		_, err = snapshotMacPasteboard(context.Background(), func() objc.ID { return board }, func(fn func()) {
			turns++
			if turns == 2 {
				board.Send(macnative.Sel("clearContents"))
			}
			macnative.Pool(fn)
		})
		if !errors.Is(err, ErrSourceChanged) {
			t.Fatalf("changed clipboard: %v", err)
		}
		// An empty pasteboard is a complete backup and must be restored by clearing.
		board.Send(macnative.Sel("clearContents"))
		empty, err := snapshotMacPasteboard(t.Context(), func() objc.ID { return board }, dispatch)
		if err != nil || empty == 0 {
			t.Fatalf("empty snapshot: %v, %v", empty, err)
		}
		defer empty.Send(macnative.Sel("release"))
		if !objc.Send[bool](board, macnative.Sel("setString:forType:"), macnative.String("temporary"), macnative.String("public.utf8-plain-text")) {
			t.Fatal("write temporary text")
		}
		seq = objc.Send[int64](board, macnative.Sel("changeCount"))
		if err := restorePasteboard(board, empty, seq, func() bool { return true }); err != nil {
			t.Fatal(err)
		}
		if len(macnative.Items(board.Send(macnative.Sel("pasteboardItems")))) != 0 {
			t.Fatal("empty pasteboard was not restored")
		}
		_, err = snapshotMacPasteboard(context.Background(), func() objc.ID { t.Fatal("dispatch dropped"); return 0 }, func(func()) {})
		if !errors.Is(err, ErrSourceChanged) {
			t.Fatalf("shutdown: %v", err)
		}
	})
}
