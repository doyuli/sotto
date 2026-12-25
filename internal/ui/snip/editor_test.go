package snip

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"github.com/egoist/mygo"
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
	tt.Press(80, 100)
	tt.Move(460, 350)
	tt.Release(460, 350)
	if len(*out) != 0 || e.box != image.Rect(120, 150, 690, 525) {
		t.Fatal(e.box, *out)
	}
	tt.Press(460, 350)
	tt.Move(500, 400)
	tt.Release(500, 400)
	tt.Press(200, 200)
	tt.Move(220, 210)
	tt.Release(220, 210)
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
	tt.Press(80, 100)
	tt.Move(600, 400)
	tt.Release(600, 400)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("箭头")
	tt.Press(120, 120)
	tt.Move(230, 230)
	tt.Release(230, 230)
	if len(e.marks) != 1 || e.marks[0].kind != arrow {
		t.Fatal(e.marks)
	}
	click("选择")
	tt.Press(170, 170)
	tt.Move(190, 190)
	tt.Release(190, 190)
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
	tt.Press(260, 200)
	tt.Release(260, 200)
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
	tt.Move(100, 120)
	tt.Press(100, 120)
	tt.Release(100, 120)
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
	for _, kind := range []tool{rectangle, ellipse, line, pen, arrow, textTool, mosaic, blur} {
		m := mark{kind: kind, points: []image.Point{{60, 60}, {110, 100}}, width: 4, ink: ui.Hex("#ff0000"), text: "Hello"}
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
			tt.Press(45, 55)
			tt.Move(400, 280)
			tt.Release(400, 280)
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
	tt.Press(25, 40)
	tt.Move(400, 270)
	tt.Release(400, 270)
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
	tt.Move(10, 100)
	tt.Press(10, 100)
	tt.Release(11, 101)
	if got := s.round.editor.box; got != image.Rect(0, 75, 600, 600) {
		t.Fatal(got)
	}
}

// A failed manual crop must not snap to the entire underlying window.
func TestEditorThinDragDoesNotSnap(t *testing.T) {
	s, tt, _ := editScreen(t)
	s.round.frame.windows = []image.Rectangle{image.Rect(-800, 0, 0, 600)}
	tt.Press(100, 100)
	tt.Move(400, 300)
	tt.Release(400, 300)
	for _, end := range []float32{760, 601} {
		tt.Press(600, 100)
		tt.Move(760, 101)
		tt.Release(end, 101)
		if got := s.round.editor.box; got != image.Rect(150, 150, 600, 450) {
			t.Fatal(got)
		}
	}
}

// The outline used to cover the first row of the crop. At the display
// boundary it must still be visible even though there is no outside margin.
func TestEditorBorderOutsideCrop(t *testing.T) {
	s, tt, _ := editScreen(t)
	tt.Press(100, 100)
	tt.Move(500, 400)
	tt.Release(500, 400)
	for _, scale := range []float32{1, 1.5, 2} {
		tt.SetScale(scale)
		img := tt.Image()
		x, y := int(200*scale), int(100*scale)
		if img.RGBAAt(x, y) != img.RGBAAt(x, y+10) || img.RGBAAt(x, y-1) == img.RGBAAt(x, y-10) {
			t.Fatalf("scale %v: border must end before the first crop pixel", scale)
		}
	}
	s.round.editor.selectDisplay()
	tt.Frame()
	img := tt.Image()
	if img.RGBAAt(400, 0) == img.RGBAAt(400, 10) {
		t.Fatal("full-screen outline disappeared")
	}
}

// The global shortcut used to bypass the editor and pin clipboard contents.
func TestPinSelectionShortcut(t *testing.T) {
	s, tt, out := editScreen(t)
	m := Manager{task: s.round.task, screens: map[int64]*snipScreen{1: s}}
	m.PinSelection()
	tt.Press(80, 100)
	tt.Move(500, 350)
	m.PinSelection()
	if len(*out) != 0 {
		t.Fatal("pinned an incomplete selection")
	}
	tt.Release(500, 350)
	if err := tt.Click("文字"); err != nil {
		t.Fatal(err)
	}
	tt.Press(150, 180)
	tt.Release(150, 180)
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
	m := Manager{task: s.round.task, screens: map[int64]*snipScreen{1: s}}
	tt.Press(80, 100)
	tt.Move(500, 350)
	tt.Release(500, 350)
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
		tt.Move(x, y)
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
	for _, kind := range []tool{mosaic, blur} {
		m := mark{kind: kind, points: []image.Point{{20, 40}, {80, 40}}, width: 24}
		shot := Capture{Action: "copy", pixels: box, image: img, marks: []mark{m}}
		got, err := shot.Crop(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if pixel := got.At(1, 20); pixel != img.At(46, 40) {
			t.Errorf("filter %d sampled white outside the black crop: %v", kind, pixel)
		}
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
	tt.Press(100, 100)
	tt.Move(240, 200)
	tt.Release(350, 300)
	old := nextUpdate()
	if err := tt.Click("选择"); err != nil {
		t.Fatal(err)
	}
	tt.Press(0, 200)
	tt.Move(200, 200)
	tt.Release(200, 200)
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
	tt.Press(0, 100)
	tt.Release(300, 100)
	if err := tt.Click("选择"); err != nil {
		t.Fatal(err)
	}
	tt.ClickAt(120, 100)
	if s.round.editor.selected != 0 {
		t.Fatal("line was not selected")
	}
	tt.Key(0, ui.KeyLeft)
	tt.Command("undo")
	if len(s.round.editor.marks) != 0 {
		t.Fatal("blocked nudge added a redundant undo step")
	}
}
