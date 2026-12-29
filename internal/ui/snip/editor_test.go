package snip

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func editScreen(t *testing.T) (*snipScreen, *ui.Tester, *[]*Rect) {
	t.Helper()
	s, _, out := snipTestScreen(t)
	img := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{219, 230, 242, 255}), image.Point{}, draw.Src)
	r := s.round
	r.content = mygo.Rectangle{X: -800, Width: 800, Height: 600}
	r.frame = &snapshotFrame{image: img, bitmap: ui.NewBitmap(img), display: r.content}
	r.editor = &editor{selected: -1}
	return s, ui.NewTester(s.view, 800, 600), out
}

func TestEditorSelection(t *testing.T) {
	// The OCR gesture used to submit at the first release, before any editing.
	s, tt, out := editScreen(t)
	e := s.round.editor
	tt.Press(ui.Point{X: 80, Y: 100}, 0)
	tt.MoveTo(ui.Point{X: 460, Y: 350})
	tt.Release(ui.Point{X: 460, Y: 350})
	if len(*out) != 0 || e.box != image.Rect(120, 150, 690, 525) {
		t.Fatal(e.box, *out)
	}
	tt.Press(ui.Point{X: 460, Y: 350}, 0)
	tt.MoveTo(ui.Point{X: 500, Y: 400})
	tt.Release(ui.Point{X: 500, Y: 400})
	tt.Press(ui.Point{X: 200, Y: 200}, 0)
	tt.MoveTo(ui.Point{X: 220, Y: 210})
	tt.Release(ui.Point{X: 220, Y: 210})
	tt.Key(0, ui.KeyRight)
	tt.Key(ui.Shift, ui.KeyDown)
	if e.box != image.Rect(151, 165, 781, 616) {
		t.Fatal(e.box)
	}
	tt.Key(0, ui.KeyEnter)
	if len(*out) != 1 || e.action != "copy" || (*out)[0] == nil {
		t.Fatal(*out, e.action)
	}
}

func TestEditorAnnotations(t *testing.T) {
	s, tt, out := editScreen(t)
	e := s.round.editor
	tt.Press(ui.Point{X: 80, Y: 100}, 0)
	tt.MoveTo(ui.Point{X: 600, Y: 400})
	tt.Release(ui.Point{X: 600, Y: 400})
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("箭头")
	tt.Press(ui.Point{X: 120, Y: 120}, 0)
	tt.MoveTo(ui.Point{X: 230, Y: 230})
	tt.Release(ui.Point{X: 230, Y: 230})
	if len(e.marks) != 1 || e.marks[0].kind != arrow {
		t.Fatal(e.marks)
	}
	click("箭头")
	tt.Press(ui.Point{X: 170, Y: 170}, 0)
	tt.MoveTo(ui.Point{X: 190, Y: 190})
	tt.Release(ui.Point{X: 190, Y: 190})
	if e.marks[0].points[0] != image.Pt(210, 210) {
		t.Fatal(e.marks)
	}
	tt.Key(0, ui.KeyDelete)
	if len(e.marks) != 0 {
		t.Fatal(e.marks)
	}
	tt.Key(ui.Ctrl, ui.KeyZ)
	click("撤销")
	if len(e.marks) != 1 || e.marks[0].points[0] != image.Pt(180, 180) {
		t.Fatal(e.marks)
	}
	click("重做")
	click("文字")
	tt.Press(ui.Point{X: 260, Y: 200}, 0)
	tt.Release(ui.Point{X: 260, Y: 200})
	tt.Type("你好")
	tt.Key(0, ui.KeyEnter)
	if len(e.marks) != 2 || e.marks[1].text != "你好" {
		t.Fatal(e.marks, e.draft)
	}
	click("贴图")
	if len(*out) != 1 || e.action != "pin" {
		t.Fatal(*out, e.action)
	}
}

func TestEditorSnapAndColor(t *testing.T) {
	s, tt, out := editScreen(t)
	s.round.frame.windows = []image.Rectangle{image.Rect(-760, 80, -300, 380)}
	tt.MoveTo(ui.Point{X: 100, Y: 120})
	tt.Press(ui.Point{X: 100, Y: 120}, 0)
	tt.Release(ui.Point{X: 100, Y: 120})
	e := s.round.editor
	if e.box != image.Rect(60, 120, 750, 570) {
		t.Fatal(e.box)
	}
	tt.Key(0, ui.KeyC)
	if len(*out) != 1 || e.action != "color" || e.colorAt(s.round.frame) != "#DBE6F2" {
		t.Fatal(*out, e.action)
	}
}

func TestEditorOutput(t *testing.T) {
	// Rendering editor chrome into a copy could leak pixels outside the crop.
	img := image.NewRGBA(image.Rect(0, 0, 200, 180))
	for y := range 180 {
		for x := range 200 {
			img.SetRGBA(x, y, color.RGBA{G: uint8(x % 2 * 255), A: 255})
		}
	}
	for _, kind := range []tool{rectangle, ellipse, line, pen, arrow, textTool, mosaic} {
		m := mark{kind: kind, points: []image.Point{{60, 60}, {110, 100}}, width: 4, ink: style.Hex("#ff0000"), text: "Hello"}
		shot := Capture{Action: "save", pixels: image.Rect(50, 50, 140, 130), image: img, marks: []mark{m}}
		if kind == textTool {
			e := editor{box: shot.pixels, view: projection{sx: 1, sy: 1}}
			e.layoutText(&shot.marks[0], m.points[0], ui.Rect{})
		}
		got, err := shot.Crop(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got.Bounds() != image.Rect(0, 0, 90, 80) || got.At(1, 1) != img.At(51, 51) {
			t.Fatalf("%d: %v %v", kind, got.Bounds(), got.At(1, 1))
		}
		changed := false
		for y := range 60 {
			for x := range 70 {
				if got.At(x, y) != img.At(x+50, y+50) {
					changed = true
				}
			}
		}
		if !changed {
			t.Errorf("tool %d missing from output", kind)
		}
	}
}

func TestEditorOutputsAndCancellation(t *testing.T) {
	for _, tc := range []struct{ button, action string }{{"复制", "copy"}, {"保存", "save"}, {"识字", "ocrText"}, {"翻译", "ocr"}, {"取消", ""}} {
		t.Run(tc.button, func(t *testing.T) {
			s, tt, out := editScreen(t)
			s.dragReady = func(Task) { t.Fatal("ordinary selection prepared OCR") }
			tt.Press(ui.Point{X: 45, Y: 55}, 0)
			tt.MoveTo(ui.Point{X: 400, Y: 280})
			tt.Release(ui.Point{X: 400, Y: 280})
			if err := tt.Click(tc.button); err != nil {
				t.Fatal(err)
			}
			if len(*out) != 1 || s.round.editor.action != tc.action || ((*out)[0] == nil) != (tc.action == "") {
				t.Fatal(*out, s.round.editor.action)
			}
		})
	}
}

func TestEditorDiscardsStaleInput(t *testing.T) {
	s, tt, out := editScreen(t)
	tt.Press(ui.Point{X: 25, Y: 40}, 0)
	tt.MoveTo(ui.Point{X: 400, Y: 270})
	tt.Release(ui.Point{X: 400, Y: 270})
	s.round.task.Cancel()
	tt.Key(0, ui.KeyEnter)
	if len(*out) != 0 {
		t.Fatal("copied an obsolete capture")
	}
}

// Small helper windows and slivers from a neighboring screen used to win hit testing.
func TestEditorSnapVisibleWindow(t *testing.T) {
	s, tt, _ := editScreen(t)
	s.round.frame.windows = []image.Rectangle{
		image.Rect(-1000, 0, -780, 600), image.Rect(-800, 90, -400, 110),
		image.Rect(-850, 50, -400, 400), image.Rect(-800, 0, 0, 600),
	}
	tt.MoveTo(ui.Point{X: 10, Y: 100})
	tt.Press(ui.Point{X: 10, Y: 100}, 0)
	tt.Release(ui.Point{X: 11, Y: 101})
	if got := s.round.editor.box; got != image.Rect(0, 75, 600, 600) {
		t.Fatal(got)
	}
}

// A failed manual crop must not snap to the entire underlying window.
func TestEditorThinDragDoesNotSnap(t *testing.T) {
	s, tt, _ := editScreen(t)
	s.round.frame.windows = []image.Rectangle{image.Rect(-800, 0, 0, 600)}
	tt.Press(ui.Point{X: 100, Y: 100}, 0)
	tt.MoveTo(ui.Point{X: 400, Y: 300})
	tt.Release(ui.Point{X: 400, Y: 300})
	for _, end := range []float32{760, 601} {
		tt.Press(ui.Point{X: 600, Y: 100}, 0)
		tt.MoveTo(ui.Point{X: 760, Y: 101})
		tt.Release(ui.Point{X: end, Y: 101})
		if got := s.round.editor.box; got != image.Rect(150, 150, 600, 450) {
			t.Fatal(got)
		}
	}
}

// The outline used to cover the first row of the crop. At the display
// boundary it must still be visible even though there is no outside margin.
func TestEditorBorderOutsideCrop(t *testing.T) {
	_, tt, _ := editScreen(t)
	tt.Press(ui.Point{X: 100, Y: 100}, 0)
	tt.MoveTo(ui.Point{X: 500, Y: 400})
	tt.Release(ui.Point{X: 500, Y: 400})
	for _, scale := range []float32{1, 1.5, 2} {
		tt.SetScale(scale)
		img := tt.Image()
		x, y := int(200*scale), int(100*scale)
		if img.RGBAAt(x, y) != img.RGBAAt(x, y+10) || img.RGBAAt(x, y-1) == img.RGBAAt(x, y-10) {
			t.Fatalf("scale %v: border must end before the first crop pixel", scale)
		}
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	img := tt.Image()
	if img.RGBAAt(400, 0) == img.RGBAAt(400, 10) {
		t.Fatal("full-screen outline disappeared")
	}
}

// The global shortcut used to bypass the editor and pin clipboard contents.
func TestPinSelectionShortcut(t *testing.T) {
	s, tt, out := editScreen(t)
	m := joinEditScreens(s)
	m.PinSelection()
	tt.Press(ui.Point{X: 80, Y: 100}, 0)
	tt.MoveTo(ui.Point{X: 500, Y: 350})
	m.PinSelection()
	if len(*out) != 0 {
		t.Fatal("pinned an incomplete selection")
	}
	tt.Release(ui.Point{X: 500, Y: 350})
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	tt.Press(ui.Point{X: 150, Y: 180}, 0)
	tt.Release(ui.Point{X: 150, Y: 180})
	tt.Type("标注")
	m.PinSelection()
	m.PinSelection()
	e := s.round.editor
	if len(*out) != 1 || (*out)[0] == nil || *(*out)[0] != (Rect{80, 100, 420, 250}) || e.action != "pin" || len(e.marks) != 1 || e.marks[0].text != "标注" {
		t.Fatal(*out, e.action, e.marks)
	}
}

// A quick selection can finish before the display snapshot arrives.
func TestPinPendingSelection(t *testing.T) {
	s, tt, frame, out := waitingScreen(t, true)
	m := joinEditScreens(s)
	tt.Press(ui.Point{X: 80, Y: 100}, 0)
	tt.MoveTo(ui.Point{X: 500, Y: 350})
	tt.Release(ui.Point{X: 500, Y: 350})
	m.PinSelection()
	if len(*out) != 0 {
		t.Fatal("submitted without snapshot pixels")
	}
	s.attachFrame(frame)
	if len(*out) != 1 || (*out)[0] == nil || *(*out)[0] != (Rect{80, 100, 420, 250}) || s.round.editor.action != "pin" {
		t.Fatal(*out, s.round.editor.action)
	}
}

// Flipping the loupe near a screen corner must not shift its sampled pixel.
func TestLoupeCornerSample(t *testing.T) {
	s, tt, _ := editScreen(t)
	img := image.NewRGBA(s.round.frame.image.Bounds())
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	want := color.RGBA{67, 136, 255, 255}
	s.round.frame.image = img
	for _, q := range []image.Point{{1, 1}, {799, 1}, {1, 599}, {799, 599}} {
		x, y := float32(q.X), float32(q.Y)
		e := s.round.editor
		img.SetRGBA(q.X*3/2, q.Y*3/2, want)
		tt.MoveTo(ui.Point{X: x, Y: y})
		cx, cy := e.view.point(e.cursor)
		left, top := loupePosition(cx, loupeWidth, 800), loupePosition(cy, loupeHeight, 600)
		if left < 0 || left+loupeWidth > 800 || top < 0 || top+loupeHeight > 600 || x >= left && x < left+loupeWidth && y >= top && y < top+loupeHeight {
			t.Fatalf("loupe obscures corner %v or leaves display", q)
		}
		for _, scale := range []float32{1, 1.5, 2} {
			tt.SetScale(scale)
			frame := tt.Image()
			for _, pt := range []image.Point{{loupeWidth / 2, loupeInset + loupeRows*loupeCell/2}, {17, loupeHeight - 17}} {
				got := frame.RGBAAt(int((left+float32(pt.X))*scale), int((top+float32(pt.Y))*scale))
				if got != want {
					t.Fatalf("corner %v scale %v sample at %v = %v", q, scale, pt, got)
				}
			}
		}
	}
}

// A filter left across a resized crop used to average in pixels outside the export.
func TestEffectsSampleOnlySelectedPixels(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	box := image.Rect(45, 20, 90, 80)
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(img, box, image.Black, image.Point{}, draw.Src)
	m := mark{kind: mosaic, points: []image.Point{{20, 40}, {80, 40}}, width: 24}
	shot := Capture{Action: "copy", pixels: box, image: img, marks: []mark{m}}
	got, err := shot.Crop(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if pixel := got.At(1, 20); pixel != img.At(46, 40) {
		t.Errorf("mosaic sampled white outside the black crop: %v", pixel)
	}
}

func watchFilterUpdates(t *testing.T, s *snipScreen) func() func() {
	t.Helper()
	updates := make(chan func(), 2)
	s.update = func(fn func()) { updates <- fn }
	t.Cleanup(s.clearRound)
	return func() func() {
		t.Helper()
		select {
		case fn := <-updates:
			return fn
		case <-time.After(5 * time.Second):
			t.Fatal("missing preview update")
			return nil
		}
	}
}

// Releasing an old filter job after a recrop must not replace the new preview.
func TestRecropEffectPreview(t *testing.T) {
	s, tt, _ := editScreen(t)
	nextUpdate := watchFilterUpdates(t, s)
	tt.Key(ui.Super, ui.KeyA)
	if err := tt.Click("马赛克"); err != nil {
		t.Fatal(err)
	}
	tt.Press(ui.Point{X: 100, Y: 100}, 0)
	tt.MoveTo(ui.Point{X: 240, Y: 200})
	tt.Release(ui.Point{X: 350, Y: 300})
	old := nextUpdate()
	if err := tt.Click("马赛克"); err != nil {
		t.Fatal(err)
	}
	tt.Press(ui.Point{X: 0, Y: 200}, 0)
	tt.MoveTo(ui.Point{X: 200, Y: 200})
	tt.Release(ui.Point{X: 200, Y: 200})
	nextUpdate()()
	old()
	tt.Frame()
	got := tt.Image().RGBAAt(240, 200)
	e := s.round.editor
	shot := Capture{Action: "copy", pixels: e.box, image: s.round.frame.image, marks: e.marks}
	export, err := shot.Crop(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got != export.At(60, 300) || got != s.round.frame.image.At(360, 300) {
		t.Fatalf("preview %v, exported %v", got, export.At(60, 300))
	}
}

// Nudging a mark against the crop edge used to consume the next undo.
func TestBlockedNudgePreservesUndo(t *testing.T) {
	s, tt, _ := editScreen(t)
	tt.Command("selectAll")
	if err := tt.Click("直线"); err != nil {
		t.Fatal(err)
	}
	tt.Press(ui.Point{X: 0, Y: 100}, 0)
	tt.Release(ui.Point{X: 300, Y: 100})
	if err := tt.Click("直线"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(ui.Point{X: 120, Y: 100})
	if s.round.editor.selected != 0 {
		t.Fatal("line was not selected")
	}
	tt.Key(0, ui.KeyLeft)
	tt.Command("undo")
	if len(s.round.editor.marks) != 0 {
		t.Fatal("blocked nudge added a redundant undo step")
	}
}

// The opaque RenderDraw backdrop must never replace unmarked source pixels.
// Both the crop and the affected region start away from the source origin.
func TestWorkerCompositePixels(t *testing.T) {
	for _, alpha := range []uint8{255, 124} {
		img := image.NewRGBA(image.Rect(0, 0, 1220, 96))
		for y := range 96 {
			for x := range 1220 {
				img.SetRGBA(x, y, color.RGBA{uint8(x % 119), uint8(y), uint8(x % 71), alpha})
			}
		}
		box := image.Rect(9, 11, 1210, 87)
		shape := image.Rect(24, 30, 1190, 70)
		m := mark{kind: rectangle, points: []image.Point{shape.Min, shape.Max}, ink: style.Hex("#ff0000"), width: 4}
		shot := Capture{image: img, pixels: box, Action: "copy", marks: []mark{m}}
		type result struct {
			image image.Image
			err   error
		}
		done := make(chan result, 1)
		go func() { out, err := shot.Crop(t.Context()); done <- result{out, err} }()
		got := <-done
		if got.err != nil {
			t.Fatal(got.err)
		}
		for y := box.Min.Y; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Max.X; x++ {
				q := image.Pt(x, y)
				want := img.RGBAAt(x, y)
				if q.In(shape) && !q.In(shape.Inset(4)) {
					want = color.RGBA{255, 0, 0, 255}
				}
				if c := got.image.At(x-box.Min.X, y-box.Min.Y); c != want {
					t.Fatalf("alpha %d at %v: got %v want %v", alpha, q, c, want)
				}
			}
		}
	}
}

// Moving the crop edge moves the export tile seam through the same glyphs
// and diagonal. Keep the preview's wrapping and physical pixel coordinates.
func TestWorkerAnnotationSeams(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1350, 240))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{18, 32, 64, 255}), image.Point{}, draw.Src)
	box := image.Rect(13, 8, 1333, 232)
	e := editor{box: box, view: projection{sx: 0.8, sy: 0.8}}
	label := mark{kind: textTool, width: 32, ink: style.Hex("#ed4422"), text: "跨块文字 ABC\n第二行文字"}
	tt := ui.NewTester(func() {
		e.layoutText(&label, image.Pt(959, 36), ui.Rect{})
	}, 500, 250)
	tt.Close()
	stroke := mark{kind: line, width: 5, ink: style.Hex("#fb8134"), points: []image.Point{{918, 145}, {1184, 216}}}
	export := func(area image.Rectangle) image.Image {
		t.Helper()
		shot := Capture{image: img, pixels: area, Action: "copy", marks: []mark{label, stroke}}
		done := make(chan struct{})
		var out image.Image
		var err error
		go func() {
			defer close(done)
			out, err = shot.Crop(t.Context())
		}()
		<-done
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	full := export(box)
	small := box
	small.Min.X += 768
	reference := export(small)
	for _, area := range []image.Rectangle{image.Rect(959, 36, 1037, 128), image.Rect(1037, 36, 1184, 128), image.Rect(1025, 145, 1050, 216)} {
		if !hasRedText(full, area.Sub(box.Min)) {
			t.Fatalf("missing annotation at %v", area)
		}
		for y := area.Min.Y; y < area.Max.Y; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				got := full.At(x-box.Min.X, y-box.Min.Y)
				want := reference.At(x-small.Min.X, y-small.Min.Y)
				if got != want {
					t.Fatalf("at %d,%d across seam: got %v, want %v", x, y, got, want)
				}
			}
		}
	}
}
