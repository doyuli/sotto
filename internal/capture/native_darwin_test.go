//go:build darwin

package capture

import (
	"context"
	"image"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"sotto/internal/macnative"
)

func TestMacCaptureSymbols(t *testing.T) {
	if err := loadWindowInfo(); err != nil {
		t.Fatal(err)
	}
	if err := loadCapture(); err != nil {
		t.Fatal(err)
	}
}

func TestMacCaptureNative(t *testing.T) {
	if os.Getenv("SOTTO_MACOS_NATIVE") != "1" {
		t.Skip("set SOTTO_MACOS_NATIVE=1 with screen recording permission")
	}
	if err := loadCapture(); err != nil {
		t.Fatal(err)
	}
	if err := macnative.RequireScreenRecording(false); err != nil {
		t.Fatal(err)
	}
	var mainDisplay func() uint32
	if err := macnative.Bind("CoreGraphics", macnative.Symbol{Target: &mainDisplay, Name: "CGMainDisplayID"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	frames, err := SnapshotDisplays(ctx, []int64{int64(mainDisplay())})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 {
		t.Fatalf("expected one snapshot, got %d", len(frames))
	}
	img := frames[0].Image
	if img.Bounds().Dx() < 80 || img.Bounds().Dy() < 40 {
		t.Fatalf("dimensions=%v", img.Bounds())
	}
}

// The capture list can differ from Window Server order and include invisible surfaces.
func TestVisibleWindowRects(t *testing.T) {
	if err := loadCapture(); err != nil {
		t.Fatal(err)
	}
	macnative.Pool(func() {
		item := func(id uint32, alpha float64) objc.ID {
			d := macnative.Class("NSMutableDictionary").Send(macnative.Sel("dictionary"))
			num := macnative.Class("NSNumber")
			set := macnative.Sel("setObject:forKey:")
			d.Send(set, num.Send(macnative.Sel("numberWithUnsignedInt:"), id), macnative.String("kCGWindowNumber"))
			d.Send(set, num.Send(macnative.Sel("numberWithDouble:"), alpha), macnative.String("kCGWindowAlpha"))
			return d
		}
		w := map[uint32]image.Rectangle{1: image.Rect(0, 0, 500, 500), 2: image.Rect(0, 0, 200, 200), 3: image.Rect(0, 0, 300, 300)}
		got := visibleWindowRects([]objc.ID{item(4, 1), item(2, 0), item(3, 0.8), item(1, 1)}, w)
		if !slices.Equal(got, []image.Rectangle{w[3], w[1]}) {
			t.Errorf("visible windows = %v", got)
		}
	})
}
