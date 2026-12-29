package snip

import (
	"cmp"
	"context"
	"image"
	"time"

	"github.com/egoist/mygo/ui"

	"sotto/internal/capture"
	"sotto/internal/imgtrans"
	"sotto/internal/usermessage"
)

// Recognition is immutable and reusable across language changes and retries.
type Recognition struct {
	Regions      []imgtrans.Region
	Text, Target string
}

type previewMode int

const (
	translated previewMode = iota
	original
	comparison
)

type imagePreview struct {
	Recognition
	box            image.Rectangle
	img            image.Image
	bitmap         *ui.Bitmap
	layout         *imgtrans.Layout
	source, target string
	mode           previewMode
	busy           bool
	failure        string
	ctx            context.Context
	cancel         context.CancelFunc
	delay          func()
	hover          imgtrans.Region
	hint           bool
	cancelHint     func()
}

func (t *imagePreview) stop() {
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	if t.delay != nil {
		t.delay()
		t.delay = nil
	}
	t.clearHint()
}

func (t *imagePreview) ready() bool {
	return t.layout != nil && t.delay == nil && !t.busy && t.failure == ""
}

// All paths including double click, native edit commands and the pin hotkey
// must validate the current crop before handing pixels to the output worker.
func (t *imagePreview) canSubmit(action string, box image.Rectangle) bool {
	if t.box != box || t.delay != nil {
		return false
	}
	switch action {
	case "textFallback", "bubble":
		return t.Text != ""
	case "pin", "copy", "save", "copyText":
		return t.ready()
	}
	return false
}

func (e *editor) previewOutput(c *Capture) {
	t := e.translation
	showSource := t.mode == original || e.hideTools
	c.image, c.marks = nil, nil
	switch c.Action {
	case "bubble", "textFallback":
		c.Text, c.SourceLang, c.TargetLang = t.Text, t.source, t.targetLanguage()
	case "copyText":
		c.Text = t.Text
		if !showSource {
			c.Text = imgtrans.JoinedTranslation(t.layout.Regions)
		}
	case "copy", "save", "pin":
		c.image, c.prepared = t.img, true
		if c.Action != "copy" || !showSource {
			c.layout = t.layout
		}
	}
}

func (t *imagePreview) targetLanguage() string { return cmp.Or(t.target, t.Target) }

// Coalesce arrow-key nudges before sending the adjusted region to OCR.
func (s *snipScreen) deferPreview(r *snipRound) {
	t := r.editor.translation
	t.stop()
	// Keep the last crop until the gesture commits. Reversing a nudge
	// restores it without another OCR request.
	if t.box == r.editor.box {
		return
	}
	t.delay = ui.Current().After(200*time.Millisecond, func() {
		t.delay = nil
		if s.live(r) {
			s.finishInput(r)
		}
	})
}

func (s *snipScreen) syncPreview(r *snipRound) {
	e := r.editor
	t := e.translation
	if e.drag != idle {
		t.clearHint()
		if t.delay != nil || e.box != t.box && t.busy {
			t.stop()
		}
		return
	}
	if e.box.Empty() || t.delay != nil {
		return
	}
	if t.box == e.box && (!t.busy || t.cancel != nil) {
		return
	}
	if t.box != e.box {
		t.stop()
		*t = imagePreview{box: e.box, mode: t.mode, source: t.source, target: t.target}
	}
	s.startPreview(r)
}

// Workers never read mutable editor state. Each posted update belongs to
// one display, selection and language request, including streaming previews.
func (s *snipScreen) startPreview(r *snipRound) {
	t := r.editor.translation
	t.stop()
	ctx, cancel := context.WithCancel(r.task.Context())
	t.ctx, t.cancel = ctx, cancel
	t.busy, t.failure, t.layout = true, "", nil
	if t.mode == original {
		t.mode = translated
	}
	post := func(apply func()) {
		s.update(func() {
			if s.live(r) && t.ctx == ctx && ctx.Err() == nil {
				apply()
				s.publish(r)
			}
		})
	}
	manager, task := s.manager, r.task
	found, img, source, target := t.Recognition, t.img, t.source, t.target
	fail := func(err error) {
		// Keep the annotated crop for retries, including OCR failures.
		post(func() {
			t.img, t.busy, t.failure = img, false, usermessage.Text(err)
		})
	}
	var shot Capture
	if img == nil {
		shot = Capture{image: r.frame.image, pixels: t.box, marks: r.editor.marks, Action: "imageTranslate"}
	}
	go func() {
		if img == nil {
			crop, err := shot.Crop(ctx)
			if err != nil {
				fail(usermessage.New(capture.UserMessage(err)))
				return
			}
			img = crop
		}
		if len(found.Regions) == 0 {
			if ctx.Err() != nil {
				return
			}
			rec, err := manager.Recognize(ctx, task, img)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				fail(err)
				return
			}
			if len(rec.Regions) == 0 {
				post(func() { t.Recognition = rec; s.complete(r, "textFallback") })
				return
			}
			bitmap := ui.NewBitmap(img)
			post(func() { t.img, t.bitmap, t.Recognition = img, bitmap, rec })
			found = rec
		}
		if ctx.Err() != nil {
			return
		}
		var layout *imgtrans.Layout
		err := manager.Translate(ctx, found.Regions, source, cmp.Or(target, found.Target), func(next []imgtrans.Region) {
			if ctx.Err() != nil {
				return
			}
			snapshot := imgtrans.Prepare(img, next, layout)
			if snapshot != layout {
				layout = snapshot
				post(func() { t.layout = snapshot })
			}
		})
		if err != nil {
			fail(err)
			return
		}
		if layout == nil {
			fail(usermessage.New("翻译服务未返回译文，请重试"))
			return
		}
		post(func() { t.busy = false })
	}()
}
