package bubble

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Short lines leave the scrollbar gutter clear of text in either theme.
func newBubbleScrollTester(t *testing.T, dark bool) (*bubbleView, *ui.Tester) {
	t.Helper()
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{
		ID: 1, Generation: 1, SessionID: "scroll-test", ShowID: 1,
		ReqID: "scroll-request", Trigger: "selection",
		Text: strings.Repeat("source line\n", 40), Settings: cfg,
	}, false)
	v.applyMeta(RunMetaMsg{ReqID: "scroll-request", Services: []string{"google"}})
	v.applyResult(TranslationUpdateMsg{ReqID: "scroll-request", Service: "google", Text: strings.Repeat("translated line\n", 80)})
	tt := ui.NewTester(v.render, 480, 360)
	t.Cleanup(tt.Close)
	tt.SetDark(dark)
	// TextArea initially places its caret at the end. Start interaction tests
	// at Home and let that independent reveal's indicator expire.
	r := bubbleScrollInputRect(t, tt)
	tt.ClickAt(ui.Point{X: r.X + 20, Y: r.Y + 15})
	tt.Key(ui.Ctrl, ui.KeyHome)
	tt.Advance(bubbleScrollbarDelay + bubbleScrollbarFade)
	if v.scroll.MaxY() <= 0 || v.composerMaxY() <= 0 {
		t.Fatalf("fixture must overflow both regions: body=%+v input=%+v", v.scroll, v.composerMaxY())
	}
	return v, tt
}

func bubbleScrollInputRect(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	r, ok := tt.Find("\u8981\u7ffb\u8bd1\u7684\u539f\u6587")
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatal("composer bounds not found")
	}
	return r
}

func bubbleScrollBodyRect() ui.Rect { return ui.Rect{X: 0, Y: 30, W: 480, H: 330} }

// Check the entire clear gutter rather than a thumb's font-dependent position.
// No golden image or text rasterization is involved.
func assertBubbleScrollInk(t *testing.T, tt *ui.Tester, r ui.Rect, background s.Color, visible bool) {
	t.Helper()
	im := tt.Image()
	strip := image.Rect(int(r.X+r.W)-7, int(r.Y)+5, int(r.X+r.W)-3, int(r.Y+r.H)-5).Intersect(im.Bounds())
	ink := 0
	for y := strip.Min.Y; y < strip.Max.Y; y++ {
		for x := strip.Min.X; x < strip.Max.X; x++ {
			p := im.RGBAAt(x, y)
			if p.R != background.R || p.G != background.G || p.B != background.B {
				ink++
			}
		}
	}
	if (ink > 0) != visible {
		t.Errorf("scrollbar gutter %v: ink=%d, want visible=%v", strip, ink, visible)
	}
}

func TestBubbleScrollbarFadeClock(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			v, tt := newBubbleScrollTester(t, dark)
			tt.SetFocused(false) // Exclude the independent input caret timer.
			body := bubbleScrollBodyRect()
			bg := lightBubblePalette.panel
			if dark {
				bg = darkBubblePalette.panel
			}
			move := func() {
				tt.Scroll(ui.Point{X: 470, Y: 250}, 0, 12)
				tt.Frame()
			}
			move()
			assertBubbleScrollInk(t, tt, body, bg, true)
			tt.Advance(bubbleScrollbarDelay + 20*time.Millisecond)
			if a := v.bodyScrollbar.alpha.Peek(); a <= 0 || a >= 1 {
				t.Fatalf("expected a partial fade, got %g", a)
			}
			move()
			if v.bodyScrollbar.alpha.Peek() != 1 {
				t.Fatal("scrolling failed to restore full ink")
			}
			tt.Advance(bubbleScrollbarDelay + bubbleScrollbarFade)
			assertBubbleScrollInk(t, tt, body, bg, false)
			if !v.bodyScrollbar.alpha.Settled() || tt.FrameRequested() {
				t.Fatal("completed fade kept requesting frames")
			}
			if _, ok := tt.NextTimer(); ok {
				t.Fatal("completed fade left a timer behind")
			}
			if v.scroll.Y() != 24 {
				t.Fatal("fade changed the scroll offset")
			}
			move()
			v.bodyScrollbar.reset()
			tt.Frame()
			assertBubbleScrollInk(t, tt, body, bg, false)
		})
	}
}

func TestBubbleScrollInitialLongComposerNoHoverInk(t *testing.T) {
	cfg := testBubbleConfig()
	v := newBubbleView(1, cfg, bubbleViewActions{})
	v.applyState(BubbleState{
		ID: 1, Generation: 1, SessionID: "initial-scroll", ShowID: 1,
		Trigger: "selection", Text: strings.Repeat("source line\n", 40), Settings: cfg,
	}, false)
	tt := ui.NewTester(v.render, 480, 360)
	r := bubbleScrollInputRect(t, tt)
	assertBubbleScrollInk(t, tt, r, lightBubblePalette.panel, false)
	before := v.composerLines.Get().ScrollY
	tt.MoveTo(ui.Point{X: r.X + r.W - 5, Y: r.Y + 20})
	if v.composerLines.Get().ScrollY != before {
		t.Fatal("hover changed initial scroll offset")
	}
	assertBubbleScrollInk(t, tt, r, lightBubblePalette.panel, false)
}

func TestBubbleScrollVisibilityAndIndependentTimers(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			v, tt := newBubbleScrollTester(t, dark)
			p := lightBubblePalette
			if dark {
				p = darkBubblePalette
			}
			check := func(body, input bool) {
				t.Helper()
				assertBubbleScrollInk(t, tt, bubbleScrollBodyRect(), p.panel, body)
				assertBubbleScrollInk(t, tt, bubbleScrollInputRect(t, tt), p.panel, input)
			}
			check(false, false)
			tt.MoveTo(ui.Point{X: 475, Y: 100})
			check(false, false)
			r := bubbleScrollInputRect(t, tt)
			tt.MoveTo(ui.Point{X: r.X + r.W - 5, Y: r.Y + 20})
			tt.Advance(bubbleScrollbarDelay + bubbleScrollbarFade)
			check(false, false)

			tt.Scroll(ui.Point{X: 470, Y: 250}, 0, 12)
			if v.scroll.Y() != 12 || v.composerLines.Get().ScrollY != 0 {
				t.Fatalf("body scroll changed wrong offsets: body=%g input=%g", v.scroll.Y(), v.composerLines.Get().ScrollY)
			}
			if !tt.FrameRequested() {
				t.Fatal("scroll scheduled no indicator frame")
			}
			tt.Advance(0)
			check(true, false)
			tt.Advance(400 * time.Millisecond)
			r = bubbleScrollInputRect(t, tt)
			tt.Scroll(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, 24)
			if v.scroll.Y() != 12 || v.composerLines.Get().ScrollY != 24 {
				t.Fatalf("input scroll changed wrong offsets: body=%g input=%g", v.scroll.Y(), v.composerLines.Get().ScrollY)
			}
			tt.Advance(0)
			check(true, true)
			// Each input and Advance ends with a 16 ms presentation.
			tt.Advance((499 - 5*16) * time.Millisecond)
			check(true, true)
			tt.Advance(time.Millisecond)
			check(true, true) // 900 ms starts the fade rather than hiding abruptly.
			tt.Advance(bubbleScrollbarFade / 2)
			check(true, true)
			// The last scheduled refresh may precede this clock instant by one
			// frame; verify partial ink without forcing an extra build.
			if got := v.bodyScrollbar.alpha.Peek(); got == 0 || got >= 1 {
				t.Errorf("body did not partially fade: alpha=%g", got)
			}
			if got := v.inputScrollbar.alpha.Peek(); got != 1 {
				t.Errorf("body fade changed input color: %+v", got)
			}
			tt.Advance(bubbleScrollbarFade / 2)
			check(false, true)
			tt.Advance(250 * time.Millisecond)
			check(false, true) // The input's own idle delay has just expired.
			tt.Advance(bubbleScrollbarFade)
			check(false, false)
			if v.scroll.Y() != 12 || v.composerLines.Get().ScrollY != 24 {
				t.Fatal("hiding indicators changed scroll offsets")
			}
		})
	}
}

func TestBubbleScrollWheelPreservesOffsets(t *testing.T) {
	for _, input := range []bool{false, true} {
		t.Run(fmt.Sprintf("input=%t", input), func(t *testing.T) {
			v, tt := newBubbleScrollTester(t, false)
			scroll, indicator, bg, r := v.scroll.Y, &v.bodyScrollbar, lightBubblePalette.panel, bubbleScrollBodyRect()
			x, y := float32(470), float32(250)
			if input {
				scroll, indicator, bg = func() float32 { return v.composerLines.Get().ScrollY }, &v.inputScrollbar, lightBubblePalette.panel
				r = bubbleScrollInputRect(t, tt)
				x, y = r.X+r.W/2, r.Y+r.H/2
			}
			tt.Wheel(ui.Point{X: x, Y: y}, 0, 96.0/40, false, 0)
			tt.Advance(400 * time.Millisecond)
			before := scroll()
			if before <= 0 {
				t.Fatal("wheel did not scroll")
			}
			assertBubbleScrollInk(t, tt, r, bg, true)
			if indicator.alpha.Peek() == 0 {
				t.Error("wheel offset was not observed")
			}
			tt.Advance(bubbleScrollbarDelay + bubbleScrollbarFade)
			assertBubbleScrollInk(t, tt, r, bg, false)
			if scroll() != before {
				t.Fatalf("idle offset=%g, want %g", scroll(), before)
			}
			tt.Wheel(ui.Point{X: x, Y: y}, 0, -48.0/40, false, 0)
			tt.Advance(400 * time.Millisecond)
			if scroll() >= before {
				t.Fatalf("reverse wheel offset=%g, was %g", scroll(), before)
			}
			assertBubbleScrollInk(t, tt, r, bg, true)
		})
	}
}

func TestBubbleScrollKeyboardRevealWithoutExtraFrame(t *testing.T) {
	v, tt := newBubbleScrollTester(t, false)
	r := bubbleScrollInputRect(t, tt)
	tt.ClickAt(ui.Point{X: r.X + 20, Y: r.Y + 15})
	tt.Key(ui.Ctrl, ui.KeyHome)
	tt.Advance(bubbleScrollbarDelay + bubbleScrollbarFade)
	assertBubbleScrollInk(t, tt, r, lightBubblePalette.panel, false)
	tt.Key(ui.Ctrl, ui.KeyEnd)
	if v.composerLines.Get().ScrollY <= 0 {
		t.Fatal("Ctrl+End did not reveal the last line")
	}
	// Do not call Frame: caret reveal changes the offset during layout, after
	// themed ran. A forced build would conceal a missing follow-up frame.
	if v.inputScrollbar.alpha.Peek() == 0 || !tt.FrameRequested() {
		t.Fatal("caret reveal scheduled no indicator frame")
	}
	tt.Advance(0)
	assertBubbleScrollInk(t, tt, r, lightBubblePalette.panel, true)
	before := v.composerLines.Get().ScrollY
	tt.Advance(899 * time.Millisecond)
	assertBubbleScrollInk(t, tt, r, lightBubblePalette.panel, true)
	tt.Advance(time.Millisecond)
	assertBubbleScrollInk(t, tt, r, lightBubblePalette.panel, true)
	tt.Advance(bubbleScrollbarFade)
	assertBubbleScrollInk(t, tt, r, lightBubblePalette.panel, false)
	if v.composerLines.Get().ScrollY != before {
		t.Fatal("hiding changed keyboard scroll offset")
	}
	tt.Key(ui.Ctrl, ui.KeyHome)
	if v.composerLines.Get().ScrollY != 0 {
		t.Fatalf("Ctrl+Home offset=%g, want 0", v.composerLines.Get().ScrollY)
	}
}

func TestBubbleScrollDragSurvivesStationaryHold(t *testing.T) {
	for _, input := range []bool{false, true} {
		t.Run(fmt.Sprintf("input=%t", input), func(t *testing.T) {
			v, tt := newBubbleScrollTester(t, false)
			r, scroll, bg := bubbleScrollBodyRect(), v.scroll.Y, lightBubblePalette.panel
			x, y := float32(470), float32(250)
			if input {
				r, scroll, bg = bubbleScrollInputRect(t, tt), func() float32 { return v.composerLines.Get().ScrollY }, lightBubblePalette.panel
				x, y = r.X+r.W/2, r.Y+r.H/2
			}
			tt.Scroll(ui.Point{X: x, Y: y}, 0, 24)
			limit := v.scroll.MaxY()
			if input {
				limit = v.composerMaxY()
			}
			bar := ui.Scrollbar{Box: r, View: r.H, Content: r.H + limit, Offset: scroll()}
			start, length := bar.Thumb()
			x, y = r.X+r.W-5, start+length/2
			tt.Press(ui.Point{X: x, Y: y}, 0)
			tt.MoveTo(ui.Point{X: x, Y: y + 8})
			before := scroll()
			if before <= 24 {
				t.Fatal("fixture did not start a thumb drag")
			}
			tt.Advance(2 * time.Second)
			// Ink may disappear while the thumb is held still; capture must
			// survive so the next movement continues the same drag.
			assertBubbleScrollInk(t, tt, r, bg, false)
			if scroll() != before {
				t.Fatal("stationary hold changed offset")
			}
			tt.MoveTo(ui.Point{X: x, Y: y + 16})
			if scroll() <= before {
				t.Fatalf("drag lost capture after pause: before=%g after=%g", before, scroll())
			}
			if !tt.FrameRequested() {
				t.Fatal("drag scheduled no indicator frame")
			}
			tt.Advance(0)
			assertBubbleScrollInk(t, tt, r, bg, true)
			tt.Release(ui.Point{X: x, Y: y + 16})
			before = scroll()
			tt.Advance(bubbleScrollbarDelay + bubbleScrollbarFade)
			assertBubbleScrollInk(t, tt, r, bg, false)
			if scroll() != before {
				t.Fatal("release/hide changed drag offset")
			}
		})
	}
}

func (v *bubbleView) composerMaxY() float32 {
	l := v.composerLines.Get()
	return max(0, l.Height()+2*l.Origin.Y-v.composerHandle.Bounds().H)
}
