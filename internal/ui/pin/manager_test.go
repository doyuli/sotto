package pin

import (
	"image"
	"image/draw"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestZoomKeepsPointerAnchor(t *testing.T) {
	b := mygo.Rectangle{X: -620, Y: 70, Width: 400, Height: 200}
	got := zoom(b, image.Pt(800, 400), 100, 150, 1.5)
	if got != (mygo.Rectangle{X: -670, Y: -5, Width: 600, Height: 300}) {
		t.Fatal(got)
	}
}

type testPanel struct {
	bounds                  mygo.Rectangle
	ignored, hidden, closed bool
	opacity                 float64
}

func (p *testPanel) Bounds() mygo.Rectangle { return p.bounds }

func (p *testPanel) SetBounds(r mygo.Rectangle) { p.bounds = r }

func (p *testPanel) SetPosition(x, y int) { p.bounds.X = x; p.bounds.Y = y }

func (p *testPanel) SetOpacity(v float64) { p.opacity = v }

func (p *testPanel) SetIgnoreMouseEvents(v bool) { p.ignored = v }

func (p *testPanel) ShowInactive() { p.hidden = false }

func (p *testPanel) Hide() { p.hidden = true }

func (p *testPanel) Close() { p.closed = true }

func (p *testPanel) Update(f func()) { f() }

func TestPinControls(t *testing.T) {
	cursor := mygo.Point{X: 240, Y: 120}
	w := &testPanel{bounds: mygo.Rectangle{X: 200, Y: 100, Width: 200, Height: 100}}
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	var copied image.Image
	copies := 0
	m := &Manager{Changed: func() {}, Export: func(i image.Image, save bool) {
		if !save {
			copies++
			copied = i
		}
	}}
	p := &panel{owner: m, win: w, img: img, bitmap: ui.NewBitmap(img), ready: true, opacity: 1, cursor: func() mygo.Point { return cursor }}
	m.panels = []*panel{p}
	tt := ui.NewTester(p.view, 200+2*shadowMargin, 100+2*shadowMargin)
	t.Cleanup(tt.Close)
	tt.PressButton(ui.Point{X: 40, Y: 20}, 0, 1)
	cursor.X += 15
	cursor.Y += 10
	tt.MoveTo(ui.Point{X: 55, Y: 30})
	tt.Release(ui.Point{X: 55, Y: 30})
	if w.bounds.X != 215 || w.bounds.Y != 110 {
		t.Fatal(w.bounds)
	}
	tt.Scroll(ui.Point{X: 50, Y: 30}, 0, -80)
	if w.bounds.Width <= 200 {
		t.Fatal(w.bounds)
	}
	tt.Key(ui.Ctrl, ui.KeyC)
	if copied != img || copies != 1 {
		t.Fatal("zoom changed the exported source")
	}
	copied = nil
	copies = 0
	tt.Command("copy")
	if copied != img || copies != 1 {
		t.Fatal("menu Copy lost the original image")
	}
	p.passThrough()
	resume := m.Suspend()
	if !w.ignored || !w.hidden || m.RestoreMenuItem() == nil {
		t.Fatal("pin was still interactive during capture")
	}
	resume()
	item := m.RestoreMenuItem()
	item.Click(item, nil)
	if w.hidden || w.ignored || m.RestoreMenuItem() != nil {
		t.Fatal("click-through cannot be reversed")
	}
	tt.Key(0, ui.KeyEscape)
	if !w.closed {
		t.Fatal("pin did not close")
	}
}

// The pin menu used to offer only half and full opacity, without reflecting
// wheel changes. Reopening it should show the state of this particular pin.
func TestPinContextMenu(t *testing.T) {
	original := mygo.Rectangle{X: -240, Y: 120, Width: 200, Height: 100}
	w := &testPanel{bounds: original}
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	var copied, saved image.Image
	m := &Manager{Changed: func() {}, Export: func(i image.Image, save bool) {
		if save {
			saved = i
		} else {
			copied = i
		}
	}}
	p := &panel{owner: m, win: w, img: img, bitmap: ui.NewBitmap(img), initial: image.Pt(200, 100), opacity: 1}
	m.panels = []*panel{p}
	var menu *mygo.Menu
	p.popup = func() { menu = p.contextMenu() }
	tt := ui.NewTester(p.view, 200+2*shadowMargin, 100+2*shadowMargin)
	t.Cleanup(tt.Close)
	open := func() {
		t.Helper()
		menu = nil
		tt.RightClickAt(ui.Point{X: 80, Y: 60})
		if menu == nil {
			t.Fatal("right click did not open the pin menu")
		}
	}
	choose := func(id string) {
		t.Helper()
		item := menu.ItemByID(id)
		if item == nil || !item.IsEnabled() {
			t.Fatal("unavailable pin action", id)
		}
		item.Click(item, nil)
	}
	open()
	if menu.ItemByID("resetZoom").IsEnabled() {
		t.Fatal("unmodified size offered a redundant reset")
	}
	choose("zoomIn")
	if w.bounds != (mygo.Rectangle{X: -260, Y: 110, Width: 240, Height: 120}) {
		t.Fatal("menu zoom moved the center", w.bounds)
	}
	tt.HoldModifiers(ui.Ctrl)
	tt.Scroll(ui.Point{X: 80, Y: 60}, 0, 100)
	tt.HoldModifiers(0)
	open()
	if !strings.Contains(menu.ItemByID("opacity").Label, "70%") || menu.ItemByID("opacity100").IsChecked() {
		t.Fatal("opacity did not follow the wheel")
	}
	choose("opacity50")
	open()
	if w.opacity != .5 || !menu.ItemByID("opacity50").IsChecked() {
		t.Fatal("opacity preset not applied", w.opacity)
	}
	choose("copy")
	choose("save")
	if copied != img || saved != img {
		t.Fatal("display settings changed the exported image")
	}
	choose("resetZoom")
	if w.bounds != original || w.opacity != .5 {
		t.Fatal("reset changed more than zoom", w.bounds, w.opacity)
	}
	choose("passThrough")
	if !w.ignored || m.RestoreMenuItem() == nil {
		t.Fatal("click-through did not provide a tray recovery action")
	}
	p.closed()
	choose("opacity100")
	if w.opacity != .5 {
		t.Fatal("stale menu changed a closed pin")
	}
}

func TestPinZoomReset(t *testing.T) {
	// Trackpad deltas below a DIP used to have no effect on small pins.
	w := &testPanel{bounds: mygo.Rectangle{X: 100, Y: 200, Width: 120, Height: 80}}
	img := image.NewRGBA(image.Rect(0, 0, 360, 240))
	p := &panel{win: w, img: img, bitmap: ui.NewBitmap(img), ready: true, opacity: 1}
	tt := ui.NewTester(p.view, 120+2*shadowMargin, 80+2*shadowMargin)
	t.Cleanup(tt.Close)
	for range 6 {
		tt.Scroll(ui.Point{X: 60, Y: 40}, 0, -.5)
	}
	if w.bounds.Width <= 120 {
		t.Fatal(w.bounds)
	}
	tt.Scroll(ui.Point{X: 60, Y: 40}, 0, 3000)
	if w.bounds.Width < 72 {
		t.Fatal("lost pin", w.bounds)
	}
	tt.Key(0, ui.Key0)
	if w.bounds.Width != 120 || w.bounds.Height != 80 || !tt.HasText("100%") {
		t.Fatal(w.bounds, tt.Texts())
	}
	// A previous deadline must not dismiss a more recent hint.
	tt.Advance(600 * time.Millisecond)
	tt.Key(0, ui.KeyEqual)
	tt.Advance(350 * time.Millisecond)
	if !tt.HasText("120%") {
		t.Fatal("new feedback was dismissed early")
	}
	tt.Advance(time.Second)
	if tt.HasText("120%") {
		t.Fatal("zoom hint still covers the pin")
	}
	tt.HoldModifiers(ui.Ctrl)
	tt.Scroll(ui.Point{X: 60, Y: 40}, 0, 100)
	if w.opacity != .7 || !tt.HasText("70%") {
		t.Fatal(w.opacity, tt.Texts())
	}
}

// Closing one click-through pin must leave a way to recover the others.
func TestClickThroughTrayVisibility(t *testing.T) {
	m := &Manager{}
	var item *mygo.MenuItem
	m.Changed = func() { item = m.RestoreMenuItem() }
	a, b, c := &testPanel{}, &testPanel{}, &testPanel{}
	first, second := &panel{owner: m, win: a}, &panel{owner: m, win: b}
	m.panels = []*panel{first, second, {owner: m, win: c}}
	m.Changed()
	if item != nil {
		t.Fatal("unexpected restore action for interactive pins")
	}
	first.passThrough()
	second.passThrough()
	if item == nil {
		t.Fatal("no way to restore click-through pins")
	}
	item.Click(item, nil)
	if item != nil || a.ignored || b.ignored {
		t.Fatal("restore did not reset all pins and hide the command")
	}
	first.passThrough()
	second.passThrough()
	first.closed()
	if item == nil {
		t.Fatal("remaining pin cannot be restored")
	}
	second.closed()
	if item != nil {
		t.Fatal("command still visible after closing the last click-through pin")
	}
}

// A decorative stroke used to tint the outermost pixels of every pin.
func TestPinPreservesImageEdges(t *testing.T) {
	for _, fill := range []*image.Uniform{image.White, image.Transparent} {
		img := image.NewRGBA(image.Rect(0, 0, 224, 136))
		draw.Draw(img, img.Bounds(), fill, image.Point{}, draw.Src)
		p := &panel{img: img, bitmap: ui.NewBitmap(img)}
		tt := ui.NewTester(p.view, 224+2*shadowMargin, 136+2*shadowMargin)
		t.Cleanup(tt.Close)
		for _, scale := range []float32{1, 1.5, 2} {
			tt.SetScale(scale)
			got := tt.Image()
			w, h := got.Bounds().Dx(), got.Bounds().Dy()
			margin := int(shadowMargin * scale)
			near, far := got.RGBAAt(margin-1, h/2).A, got.RGBAAt(0, h/2).A
			if near <= far || near >= 128 || far > 2 {
				t.Fatalf("scale %v: shadow should fade outside image, got %d to %d", scale, near, far)
			}
			for _, q := range []image.Point{{margin, h / 2}, {w - margin - 1, h / 2}, {w / 2, margin}, {w / 2, h - margin - 1}} {
				if pixel := got.RGBAAt(q.X, q.Y); pixel != img.RGBAAt(0, 0) {
					t.Fatalf("scale %v, edge %v: got %v, want %v", scale, q, pixel, img.RGBAAt(0, 0))
				}
			}
		}
	}
}

// Shadow padding must not shift the image pixel under the pointer on zoom.
func TestPinZoomWithShadow(t *testing.T) {
	b := mygo.Rectangle{X: -300, Y: 80, Width: 200, Height: 100}
	w := &testPanel{bounds: b}
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	p := &panel{win: w, img: img, bitmap: ui.NewBitmap(img)}
	frame := shadowBounds(b, shadowMargin)
	tt := ui.NewTester(p.view, float32(frame.Width), float32(frame.Height))
	t.Cleanup(tt.Close)
	tt.Scroll(ui.Point{X: shadowMargin, Y: shadowMargin}, 0, -100)
	if w.bounds.Width <= b.Width || w.bounds.X != b.X || w.bounds.Y != b.Y {
		t.Fatalf("zoom at image origin moved the pin: %v", w.bounds)
	}
}

// Basing each zoom on a rounded width made narrow portrait pins jump in height.
func TestPortraitPinZoom(t *testing.T) {
	w := &testPanel{bounds: mygo.Rectangle{X: -80, Y: 35, Width: 9, Height: 500}}
	img := image.NewRGBA(image.Rect(0, 0, 17, 1000))
	p := &panel{win: w, img: img, bitmap: ui.NewBitmap(img)}
	tt := ui.NewTester(p.view, 9+2*shadowMargin, 500+2*shadowMargin)
	t.Cleanup(tt.Close)
	tt.Key(0, ui.KeyEqual)
	// A narrow image cannot fit the label. Reveal the pending hint after widening.
	if tt.HasText("120%") {
		t.Fatal("feedback covers the narrow image")
	}
	tt.Resize(180, 532)
	if w.bounds.Height != 600 || w.bounds.Width != 10 || w.bounds.Y != -15 || !tt.HasText("120%") {
		t.Fatalf("zoom in: %v, %v", w.bounds, tt.Texts())
	}
	tt.Key(0, ui.KeyMinus)
	if w.bounds.Height != 500 || w.bounds.Width != 9 || w.bounds.Y != 35 {
		t.Fatalf("zoom out: %v", w.bounds)
	}
}
