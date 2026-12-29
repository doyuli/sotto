package snip

import (
	"context"
	"image"
	"image/color"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sotto/internal/imgtrans"
	"sotto/internal/usermessage"
)

type previewTester struct {
	*ui.Tester
	s         *snipScreen
	updates   chan func()
	output    *Capture
	ocr, runs atomic.Int32
}

func imageTestScreen(t *testing.T, direct bool) *previewTester {
	t.Helper()
	s, tt, _ := editScreen(t)
	r := s.round
	v := &previewTester{Tester: tt, s: s, updates: make(chan func(), 20)}
	s.manager = &Manager{task: r.task}
	s.update = func(apply func()) { v.updates <- apply }
	s.submit = func(r *snipRound, rect *Rect) {
		if rect != nil {
			v.output = &Capture{Task: r.task, Action: r.editor.action}
			r.editor.previewOutput(v.output)
		}
		s.clearRound()
	}
	if direct {
		r.editor.translation = &imagePreview{}
	}
	s.manager.Recognize = func(ctx context.Context, _ Task, img image.Image) (Recognition, error) {
		v.ocr.Add(1)
		return Recognition{Text: "Messages", Target: "zh-HANS", Regions: []imgtrans.Region{{
			Box: image.Rect(30, 30, 180, 60), LineCount: 1, LineHeight: 30, Text: "Messages", Bg: color.RGBA{255, 255, 255, 255}, Fg: color.RGBA{A: 255},
		}}}, nil
	}
	s.manager.Translate = func(ctx context.Context, rs []imgtrans.Region, source, target string, emit func([]imgtrans.Region)) error {
		v.runs.Add(1)
		line := rs[0]
		line.Translation = "消息"
		if target == "ja" {
			line.Translation = "お知らせ"
		}
		emit([]imgtrans.Region{line})
		return nil
	}
	t.Cleanup(func() { s.clearRound(); tt.Close() })
	return v
}

func (v *previewTester) next(t *testing.T) func() {
	t.Helper()
	select {
	case fn := <-v.updates:
		return fn
	case <-time.After(3 * time.Second):
		t.Fatal("missing preview update")
	}
	return nil
}

func (v *previewTester) flush(t *testing.T, n int) {
	t.Helper()
	for range n {
		v.next(t)()
		v.Frame()
	}
}

func (v *previewTester) click(t *testing.T, name string) {
	t.Helper()
	if err := v.Click(name); err != nil {
		t.Fatal(err)
	}
}

func (v *previewTester) selectCrop() {
	v.Press(ui.Point{X: 100, Y: 270}, 0)
	v.Release(ui.Point{X: 680, Y: 430})
}

func TestImagePreview(t *testing.T) {
	// Releasing a selection used to close the overlay and spawn a pin.
	v := imageTestScreen(t, true)
	v.selectCrop()
	v.Key(0, ui.KeyEnter)
	v.s.manager.PinSelection()
	if v.output != nil || v.s.round == nil {
		t.Fatal("exported during recognition")
	}
	v.flush(t, 3)
	v.click(t, "对照")
	v.KeyPress(0, ui.KeySpace)
	if !v.s.round.editor.hideTools {
		t.Fatal("Space did not reveal original")
	}
	v.KeyRelease(0, ui.KeySpace)
	if v.s.round.editor.hideTools || v.s.round.editor.translation.mode != comparison {
		t.Fatal("lost comparison after peek")
	}
	v.click(t, "原文")
	if issues := slices.Concat(v.Untracked(), v.StaticEffects(), v.OwnedWrites(), v.StoreWrites()); len(issues) > 0 {
		t.Fatal(issues)
	}
	v.click(t, "贴图")
	if v.output == nil || v.output.Action != "pin" {
		t.Fatal("pin not submitted")
	}
	img, err := v.output.Grab()
	if err != nil || img.Bounds().Size() != image.Pt(870, 240) || img.At(31, 31) != (color.RGBA{255, 255, 255, 255}) {
		t.Fatal("pin did not retain full resolution translated pixels", err)
	}
}

// Entering translation used to retain undo and redo snapshots even though
// only the current annotations can appear in the preview and export.
func TestImagePreviewReleasesAnnotationHistory(t *testing.T) {
	v := imageTestScreen(t, false)
	v.selectCrop()
	v.click(t, "直线")
	for _, y := range []float32{350, 390} {
		v.Press(ui.Point{X: 300, Y: y}, 0)
		v.Release(ui.Point{X: 400, Y: y})
	}
	v.click(t, "撤销")
	v.click(t, "图片翻译")
	v.flush(t, 3)
	e := v.s.round.editor
	if e.undo != nil || e.redo != nil {
		t.Error("translation retained annotation history")
	}
	v.Advance(300 * time.Millisecond)
	frame := v.Image()
	if frame.At(350, 350) == frame.At(350, 330) || frame.At(350, 390) != frame.At(350, 330) {
		t.Fatal("preview lost the current line or restored the undone line")
	}
	v.click(t, "复制图片")
	if v.output == nil {
		t.Fatal("copy did not submit")
	}
	img, err := v.output.Grab()
	if err != nil {
		t.Fatal(err)
	}
	// The crop starts at (100, 270) on a 1.5x display.
	if img.At(375, 120) == img.At(375, 90) || img.At(375, 180) != img.At(375, 90) {
		t.Fatal("export lost the current line or restored the undone line")
	}
}

func TestImagePreviewRetry(t *testing.T) {
	// A streamed preview is not a finished image. Neither shortcuts nor
	// context-independent pinning may submit it after the service fails.
	v := imageTestScreen(t, false)
	run := v.s.manager.Translate
	v.s.manager.Translate = func(ctx context.Context, rs []imgtrans.Region, source, target string, emit func([]imgtrans.Region)) error {
		run(ctx, rs, source, target, emit)
		if v.runs.Load() == 1 {
			return usermessage.New("连接失败")
		}
		return nil
	}
	v.selectCrop()
	v.click(t, "图片翻译")
	v.flush(t, 3)
	v.Key(ui.Ctrl, ui.KeyS)
	v.s.manager.PinSelection()
	if v.output != nil {
		t.Fatal("saved incomplete result")
	}
	v.click(t, "重试")
	v.flush(t, 2)
	v.click(t, "复制文字")
	if v.output == nil || v.output.Text != "消息" || v.ocr.Load() != 1 || v.runs.Load() != 2 {
		t.Fatal(v.output, v.ocr.Load(), v.runs.Load())
	}
}

func TestImagePreviewLanguages(t *testing.T) {
	// Late updates from the previous language cannot replace a new translation.
	v := imageTestScreen(t, true)
	v.SetSystemMenus(true)
	v.selectCrop()
	v.flush(t, 1)
	stalePreview, staleDone := v.next(t), v.next(t)
	v.click(t, "目标语言")
	if err := v.ChooseMenuItem("日语"); err != nil {
		t.Fatal(err)
	}
	v.flush(t, 2)
	stalePreview()
	staleDone()
	if tr := v.s.round.editor.translation.layout.Regions[0].Translation; tr != "お知らせ" {
		t.Fatal(tr)
	}
	v.click(t, "源语言")
	if err := v.ChooseMenuItem("英语"); err != nil {
		t.Fatal(err)
	}
	v.flush(t, 2)
	v.click(t, "在气泡中打开")
	if v.output == nil || v.output.Action != "bubble" || v.output.Text != "Messages" || v.output.SourceLang != "en" || v.output.TargetLang != "ja" || v.ocr.Load() != 1 {
		t.Fatal(v.output, v.ocr.Load())
	}
}

func TestImagePreviewRecrop(t *testing.T) {
	// Resize only commits on release. A stale completion must not dismiss
	// the overlay or overwrite the newly selected pixels.
	v := imageTestScreen(t, true)
	v.selectCrop()
	v.flush(t, 1)
	old := v.s.round.editor.translation.ctx
	stalePreview, staleDone := v.next(t), v.next(t)
	v.Press(ui.Point{X: 680, Y: 430}, 0)
	v.MoveTo(ui.Point{X: 700, Y: 450})
	if old.Err() == nil || v.ocr.Load() != 1 {
		t.Fatal("drag started another OCR or left old request running")
	}
	v.Release(ui.Point{X: 720, Y: 460})
	stalePreview()
	staleDone()
	if !v.s.round.editor.translation.busy {
		t.Fatal("late result completed new crop")
	}
	v.flush(t, 3)
	v.Key(0, ui.KeyRight)
	v.Key(0, ui.KeyRight)
	v.Advance(220 * time.Millisecond)
	v.flush(t, 3)
	v.click(t, "原文")
	v.click(t, "复制图片")
	if v.ocr.Load() != 3 || v.output == nil {
		t.Fatal(v.ocr.Load(), v.output)
	}
	img, err := v.output.Grab()
	if err != nil || img.Bounds().Size() != image.Pt(930, 285) || img.At(31, 31) != (color.RGBA{219, 230, 242, 255}) {
		t.Fatal("bad original copy", err)
	}
}

func TestImagePreviewOCR(t *testing.T) {
	// Failed OCR needs a fresh engine. Text-only OCR hands off once.
	v := imageTestScreen(t, true)
	v.s.manager.Recognize = func(context.Context, Task, image.Image) (Recognition, error) {
		if v.ocr.Add(1) == 1 {
			return Recognition{}, usermessage.New("未识别到文字")
		}
		return Recognition{Text: "Hello"}, nil
	}
	v.selectCrop()
	v.flush(t, 1)
	v.click(t, "重试")
	v.flush(t, 1)
	if v.output == nil || v.output.Action != "textFallback" || v.output.Text != "Hello" || v.runs.Load() != 0 {
		t.Fatal(v.output)
	}
}

func TestImagePreviewCancel(t *testing.T) {
	v := imageTestScreen(t, true)
	v.selectCrop()
	v.flush(t, 1)
	ctx := v.s.round.editor.translation.ctx
	v.Key(0, ui.KeyEscape)
	if v.s.round != nil || ctx.Err() == nil || v.output != nil {
		t.Fatal("preview survived Escape")
	}
}

func TestComparePlacement(t *testing.T) {
	// Keep the original crop stationary unless there is no room for a pair.
	for _, tc := range []struct {
		box            ui.Rect
		stacked, split bool
	}{
		{ui.Rect{X: 100, Y: 250, W: 500, H: 150}, true, false},
		{ui.Rect{X: 520, Y: 100, W: 220, H: 400}, false, false},
		{ui.Rect{X: 20, Y: 0, W: 560, H: 200}, true, false},
		{ui.Rect{W: 800, H: 600}, false, true},
	} {
		g := previewGeometry(tc.box, 800, 600, true)
		if g.split != tc.split || !tc.split && (g.source != tc.box || (g.result.X == tc.box.X) != tc.stacked) {
			t.Fatal(tc, g)
		}
		for i, b := range []ui.Rect{g.source, g.result, g.bar} {
			if b.X < 0 || b.Y < 0 || b.X+b.W > 800 || b.Y+b.H > 600 {
				t.Fatal("outside viewport", b)
			}
			for _, other := range []ui.Rect{g.source, g.result}[:i] {
				if b.X < other.X+other.W && other.X < b.X+b.W && b.Y < other.Y+other.H && other.Y < b.Y+b.H {
					t.Fatal("overlap", g)
				}
			}
		}
	}
}

func TestImagePreviewHint(t *testing.T) {
	// Only an unplaced translation should show a hint. In compare mode the
	// hit target belongs to the translated image, not to the original crop.
	v := imageTestScreen(t, true)
	const long = "This translation cannot possibly fit in a single tiny label"
	v.s.manager.Translate = func(ctx context.Context, rs []imgtrans.Region, source, target string, emit func([]imgtrans.Region)) error {
		item := rs[0]
		item.Translation = "消息"
		tiny := item
		tiny.Text, tiny.Translation = "A", long
		tiny.Box = image.Rect(30, 100, 45, 114)
		tiny.LineHeight = 14
		emit([]imgtrans.Region{item, tiny})
		return nil
	}
	v.selectCrop()
	v.flush(t, 3)
	v.click(t, "对照")
	tr := v.s.round.editor.translation
	for _, tc := range []struct {
		y    float32
		show bool
	}{{340, false}, {128, false}, {169, true}} {
		v.MoveTo(ui.Point{X: 125, Y: tc.y})
		v.Advance(280 * time.Millisecond)
		if tr.hint != tc.show {
			t.Fatalf("at %v hint=%v unplaced=%v", tc.y, tr.hint, tr.layout.Unplaced)
		}
	}
	v.click(t, "复制文字")
	if v.output == nil || v.output.Text != "消息\n"+long {
		t.Fatal("missing unplaced translation", v.output)
	}
}

// Returning to the same crop during the key debounce should leave the
// result usable without uploading an identical screenshot again.
func TestImagePreviewUndoNudge(t *testing.T) {
	v := imageTestScreen(t, true)
	v.selectCrop()
	v.flush(t, 3)
	v.Key(0, ui.KeyRight)
	v.Key(0, ui.KeyEnter)
	if v.output != nil {
		t.Fatal("exported an outdated crop")
	}
	v.Key(0, ui.KeyLeft)
	v.Advance(230 * time.Millisecond)
	v.click(t, "复制文字")
	if v.output == nil || v.output.Text != "消息" || v.ocr.Load() != 1 || v.runs.Load() != 1 {
		t.Fatal("lost the previous result after undoing the nudge")
	}
}

// Keyboard copy should follow the original currently visible under Space.
// Pin and Save still export the translation.
func TestImagePreviewCopyDuringPeek(t *testing.T) {
	v := imageTestScreen(t, true)
	v.selectCrop()
	v.flush(t, 3)
	v.KeyPress(0, ui.KeySpace)
	v.Key(0, ui.KeyEnter)
	if v.output == nil {
		t.Fatal("copy did not submit")
	}
	img, err := v.output.Grab()
	if err != nil || img.At(31, 31) != (color.RGBA{219, 230, 242, 255}) {
		t.Fatal("copied translated pixels during original peek", err)
	}
}

// When both images are scaled down, the old selection must not leave a
// brighter rectangle behind the comparison.
func TestImagePreviewSplitVeil(t *testing.T) {
	v := imageTestScreen(t, true)
	v.Press(ui.Point{X: 50, Y: 50}, 0)
	v.Release(ui.Point{X: 750, Y: 550})
	v.flush(t, 3)
	v.click(t, "对照")
	v.Advance(300 * time.Millisecond)
	frame := v.Image()
	if d, ok := v.NextTimer(); ok || v.FrameRequested() {
		t.Fatalf("idle comparison requested frame=%t timer=%v", v.FrameRequested(), d)
	}
	if inside, outside := frame.RGBAAt(60, 64), frame.RGBAAt(18, 64); inside != outside {
		t.Fatalf("uneven background behind comparison: %v vs %v", inside, outside)
	}
}

// An empty successful response used to leave all preview controls disabled.
func TestImagePreviewEmptyResult(t *testing.T) {
	v := imageTestScreen(t, true)
	run := v.s.manager.Translate
	v.s.manager.Translate = func(context.Context, []imgtrans.Region, string, string, func([]imgtrans.Region)) error {
		return nil
	}
	v.selectCrop()
	v.flush(t, 2)
	v.s.manager.Translate = run
	v.click(t, "重试")
	v.flush(t, 2)
	v.click(t, "复制文字")
	if v.output == nil || v.output.Text != "消息" || v.ocr.Load() != 1 {
		t.Fatal("empty translation did not recover with existing OCR")
	}
}

// On narrow screens the language controls, view switch and output actions
// have to stay clickable when they no longer fit on the same row.
func TestImagePreviewCompactToolbar(t *testing.T) {
	for _, width := range []float32{460, 290} {
		v := imageTestScreen(t, true)
		v.SetScale(1.25)
		v.SetSystemMenus(true)
		v.selectCrop()
		v.flush(t, 3)
		v.Resize(width, 600)
		v.Frame()
		v.click(t, "目标语言")
		if err := v.ChooseMenuItem("日语"); err != nil {
			t.Fatal(err)
		}
		v.flush(t, 2)
		v.click(t, "对照")
		if v.s.round.editor.translation.mode != comparison {
			t.Fatal("unreachable comparison", width)
		}
		v.click(t, "复制文字")
		if v.output == nil || v.output.Text != "お知らせ" {
			t.Fatal("failed to copy translation", width)
		}
	}
}
