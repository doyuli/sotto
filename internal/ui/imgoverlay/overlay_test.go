package imgoverlay

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/imgtrans"
)

type fakeWindow struct {
	mu           sync.Mutex
	bounds       mygo.Rectangle
	inputRegions []mygo.Rectangle
	hidden       bool
	closed       bool
	invalidates  int
}

func (w *fakeWindow) Bounds() mygo.Rectangle               { w.mu.Lock(); defer w.mu.Unlock(); return w.bounds }
func (w *fakeWindow) SetBounds(r mygo.Rectangle)           { w.mu.Lock(); defer w.mu.Unlock(); w.bounds = r }
func (w *fakeWindow) SetPosition(x, y int)                 { w.mu.Lock(); defer w.mu.Unlock(); w.bounds.X, w.bounds.Y = x, y }
func (w *fakeWindow) SetInputRegion(rects []mygo.Rectangle) { w.mu.Lock(); defer w.mu.Unlock(); w.inputRegions = rects }
func (w *fakeWindow) ShowInactive()                        { w.mu.Lock(); defer w.mu.Unlock(); w.hidden = false }
func (w *fakeWindow) Hide()                                { w.mu.Lock(); defer w.mu.Unlock(); w.hidden = true }
func (w *fakeWindow) Close()                               { w.mu.Lock(); defer w.mu.Unlock(); w.closed = true }
func (w *fakeWindow) Invalidate()                          { w.mu.Lock(); defer w.mu.Unlock(); w.invalidates++ }
func (w *fakeWindow) Update(fn func())                     { fn() }
func (w *fakeWindow) IsDestroyed() bool                    { w.mu.Lock(); defer w.mu.Unlock(); return w.closed }

func solidImage(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)
	return img
}

func TestLayoutToolbarPlacementAndCompare(t *testing.T) {
	work := mygo.Rectangle{X: 0, Y: 0, Width: 1200, Height: 800}

	// Normal placement puts toolbar below the image.
	normal := computeLayout(mygo.Rectangle{X: 100, Y: 100, Width: 300, Height: 200}, false, work)
	if normal.toolbarAbove || normal.bar.Y <= normal.content.Y {
		t.Fatalf("expected toolbar below image: %+v", normal)
	}
	if len(normal.inputRegions()) != 2 {
		t.Fatalf("expected separate image and toolbar input regions: %+v", normal.inputRegions())
	}

	// Near bottom edge moves toolbar above the image.
	bottom := computeLayout(mygo.Rectangle{X: 100, Y: 580, Width: 300, Height: 200}, false, work)
	if !bottom.toolbarAbove || bottom.bar.Y >= bottom.content.Y {
		t.Fatalf("expected toolbar above image near bottom edge: %+v", bottom)
	}

	// Side-by-side comparison doubles the image width (plus gap) and stays inside work area.
	cmpLayout := computeLayout(mygo.Rectangle{X: 750, Y: 100, Width: 300, Height: 200}, true, work)
	if cmpLayout.content.Width != 300*2+compareGap {
		t.Fatalf("compare content width = %d, want %d", cmpLayout.content.Width, 300*2+compareGap)
	}
	if cmpLayout.frame.X+cmpLayout.content.X+cmpLayout.content.Width > work.X+work.Width {
		t.Fatalf("compare panel overflowed work area right edge: %+v", cmpLayout)
	}
}

func TestOverlayInteractionsAndRetranslation(t *testing.T) {
	work := mygo.Rectangle{X: 0, Y: 0, Width: 1600, Height: 900}
	cursor := mygo.Point{X: 300, Y: 200}
	origImg := solidImage(400, 200, color.RGBA{255, 255, 255, 255})
	transImg := solidImage(400, 200, color.RGBA{240, 248, 255, 255})
	retransImg := solidImage(400, 200, color.RGBA{230, 245, 230, 255})

	var exported image.Image
	var exportSaved bool
	retransCalled := make(chan [2]string, 2)
	releaseRetrans := make(chan struct{})

	m := &Manager{
		Actions: Actions{
			Translate: func(ctx context.Context, _ image.Image, regions []imgtrans.Region, src, dst string, _ func(Result)) (Result, error) {
				retransCalled <- [2]string{src, dst}
				<-releaseRetrans
				return Result{
					Image:        retransImg,
					Bitmap:       ui.NewBitmap(retransImg),
					Regions:      regions,
					DetectedLang: src,
					TargetLang:   dst,
				}, nil
			},
			Export: func(img image.Image, save bool) {
				exported = img
				exportSaved = save
			},
		},
	}

	lifeCtx, lifeStop := context.WithCancel(context.Background())
	defer lifeStop()

	win := &fakeWindow{}
	p := &panel{
		owner:          m,
		win:            win,
		workspace:      1,
		ready:          true,
		original:       origImg,
		origBitmap:     ui.NewBitmap(origImg),
		translated:     transImg,
		transBitmap:    ui.NewBitmap(transImg),
		regions:        []imgtrans.Region{{Box: image.Rect(10, 10, 100, 30), Text: "Hello", Translation: "你好"}},
		sourceLang:     "auto",
		targetLang:     "auto",
		detectedLang:   "en",
		resolvedTarget: "zh-HANS",
		phase:          phaseReady,
		imgRect:        mygo.Rectangle{X: 200, Y: 100, Width: 300, Height: 150},
		initial:        image.Pt(300, 150),
		cursor:         func() mygo.Point { return cursor },
		workArea:       func(mygo.Rectangle) mygo.Rectangle { return work },
		lifeCtx:        lifeCtx,
		lifeStop:       lifeStop,
	}
	p.applyLayout()
	m.panels = []*panel{p}

	tt := ui.NewTester(p.view, p.layout.frame.Width, p.layout.frame.Height)

	// Verify resolved language labels appear in the toolbar.
	if !tt.HasText("自动 · 英语") || !tt.HasText("自动 · 中文（简体）") {
		t.Fatalf("missing resolved language labels: %v", tt.Texts())
	}

	// Dragging the image surface moves imgRect.
	imgCenterX := float32(p.layout.content.X + p.layout.content.Width/2)
	imgCenterY := float32(p.layout.content.Y + p.layout.content.Height/2)
	tt.Press(imgCenterX, imgCenterY)
	cursor.X += 35
	cursor.Y += 25
	tt.Move(imgCenterX+35, imgCenterY+25)
	tt.Release(imgCenterX+35, imgCenterY+25)
	if p.imgRect.X != 235 || p.imgRect.Y != 125 {
		t.Fatalf("after drag imgRect = %+v, want X=235 Y=125", p.imgRect)
	}

	// Toggling 对照 switches into side-by-side comparison mode and widens the panel.
	beforeWidth := p.layout.content.Width
	if err := tt.Click("对照"); err != nil {
		t.Fatal(err)
	}
	if !p.compare || p.layout.content.Width <= beforeWidth {
		t.Fatalf("compare toggle failed: compare=%v width=%d before=%d", p.compare, p.layout.content.Width, beforeWidth)
	}
	// Toggle back off.
	tt = ui.NewTester(p.view, p.layout.frame.Width, p.layout.frame.Height)
	if err := tt.Click("对照"); err != nil {
		t.Fatal(err)
	}
	if p.compare || p.layout.content.Width != beforeWidth {
		t.Fatalf("compare off failed: compare=%v width=%d want=%d", p.compare, p.layout.content.Width, beforeWidth)
	}

	// Rebuild tester for restored single-pane frame.
	tt = ui.NewTester(p.view, p.layout.frame.Width, p.layout.frame.Height)

	// Scroll wheel zooms the image.
	tt.Scroll(float32(p.layout.content.X+40), float32(p.layout.content.Y+40), 0, -100)
	if p.imgRect.Width <= 300 {
		t.Fatalf("scroll did not zoom image: %+v", p.imgRect)
	}
	// Reset zoom with key 0.
	tt = ui.NewTester(p.view, p.layout.frame.Width, p.layout.frame.Height)
	tt.Key(0, ui.Key0)
	if p.imgRect.Width != 300 || p.imgRect.Height != 150 {
		t.Fatalf("key 0 did not reset size: %+v", p.imgRect)
	}

	// Copy and Save toolbar buttons export the translated image.
	tt = ui.NewTester(p.view, p.layout.frame.Width, p.layout.frame.Height)
	if err := tt.Click("复制译图"); err != nil {
		t.Fatal(err)
	}
	if exported != transImg || exportSaved {
		t.Fatalf("copy exported wrong image or saved=%v", exportSaved)
	}
	if err := tt.Click("保存图片"); err != nil {
		t.Fatal(err)
	}
	if exported != transImg || !exportSaved {
		t.Fatalf("save exported wrong image or saved=%v", exportSaved)
	}

	// Swap languages triggers asynchronous retranslation with swapped pair.
	if err := tt.Click("交换语言"); err != nil {
		t.Fatal(err)
	}
	select {
	case pair := <-retransCalled:
		if pair != [2]string{"zh-HANS", "en"} {
			t.Fatalf("swapped pair = %v, want [zh-HANS en]", pair)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for swap retranslation")
	}
	close(releaseRetrans)
	deadline := time.Now().Add(2 * time.Second)
	for p.phase != phaseReady && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if p.translated != retransImg {
		t.Fatal("retranslation result was not applied")
	}

	// Suspend hides and restores panels; CloseStale only closes other workspaces.
	resume := m.Suspend()
	if !win.hidden {
		t.Fatal("Suspend did not hide panel")
	}
	resume()
	if win.hidden {
		t.Fatal("resume did not restore panel")
	}
	m.CloseStale(1)
	if win.closed {
		t.Fatal("CloseStale closed active workspace panel")
	}

	// Escape closes the overlay window.
	tt = ui.NewTester(p.view, p.layout.frame.Width, p.layout.frame.Height)
	tt.Key(0, ui.KeyEscape)
	if !win.closed {
		t.Fatal("Escape did not close panel")
	}
}
