package overlay

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/ui/shared"
)

const (
	resultResizeDuration = 150 * time.Millisecond
	loadingLabel         = "正在翻译"
	loadingFontSize      = 13
	loadingDotWidth      = 18
	loadingDotGap        = 7
	copyLabel            = "复制译文"
	copyWidth            = 88
	copyHeight           = 28
	failureIconSize      = 16
	failureGap           = 9
	failureInset         = 8
	failureFixedWidth    = 2*failureInset + 2*failureGap + failureIconSize + copyWidth
)

var failureIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="9.5"/><path d="M12 7.5v5.5M12 16.5h.01"/></svg>`))

type translation struct {
	text    string
	pending bool
}

type anchor struct {
	inset         mygo.Point
	right, bottom bool
}

type resultView struct {
	content       *ui.Signal[translation]
	font          *ui.Signal[int]
	limit         *ui.Signal[size]
	placement     *ui.Signal[anchor]
	measuring     *ui.Signal[bool]
	failure       string
	measured      size
	bounds        mygo.Rectangle
	scroll        *ui.ScrollState
	readingScroll shared.ScrollProgress

	boundsChanged      func()
	dismiss            func()
	dismissAfter       time.Duration
	focus              func()
	cursor, position   func() mygo.Point
	move               func(mygo.Point)
	adjustBodyFontSize func(int)
}

func newResultView(text string, pending bool, limit size) resultView {
	return resultView{
		content: ui.NewSignal(translation{text, pending}), font: ui.NewSignal(config.DefaultBodyFontSize),
		limit: ui.NewSignal(limit), placement: ui.NewSignal(anchor{}), measuring: ui.NewSignal(false),
		scroll: ui.NewScrollState(),
	}
}

func (v *resultView) setBodyFontSize(n int) {
	v.readingScroll.Capture(v.scroll)
	v.font.Set(n)
}

func (v *resultView) setText(text string, pending bool) {
	v.content.Set(translation{text, pending})
}

func (v *resultView) complete(text, message string) {
	v.setText(resultText(text, message), false)
	if message != "" {
		// Errors precede partial text, even when a zoom is still being laid out.
		v.readingScroll = 0
		v.scroll.ScrollTo(0, 0)
	}
}

type resultLayout struct {
	text       string
	width      int
	font, line float32
	loading    bool
}

func measuredWidth(text string, font float32) int {
	return int(math.Ceil(float64(ui.ShapeText(text, s.FontSize(font), 0).Width)))
}

func (v *resultView) layout() resultLayout {
	value := v.content.Get()
	font := v.font.Get()
	r := resultLayout{text: value.text, width: v.limit.Get().width, font: float32(config.NormalizeBodyFontSize(font)),
		line: float32(math.Round(float64(lineHeight * shared.BodyFontScale(font))))}
	switch {
	case v.failure != "":
		r.text = v.failure
		w := measuredWidth(r.text, r.font)
		// Break a long instruction at its clause boundary instead of orphaning a character.
		if w+failureFixedWidth > r.width {
			if first, second, ok := strings.Cut(r.text, "，"); ok {
				r.text = first + "，\n" + second
				w = max(measuredWidth(first+"，", r.font), measuredWidth(second, r.font))
			}
		}
		r.width = min(r.width, w+failureFixedWidth)
	case value.pending && value.text == "":
		r.loading = true
		r.width = min(r.width, measuredWidth(loadingLabel, loadingFontSize)+loadingDotWidth+loadingDotGap+2*paddingX)
	case !value.pending:
		r.width = min(r.width, measuredWidth(value.text, r.font)+2*paddingX)
	}
	return r
}

func (v *resultView) render() {
	c := ui.Current()
	c.Root().Style(s.Background(s.Transparent))
	shared.BodyFontShortcuts(v.adjustBodyFontSize)
	layout := ui.NewMemo(v.layout)
	window := c.Size()
	initial := lineHeight + 2*paddingY
	if v.failure != "" {
		initial = copyHeight + 2*failureInset
	}
	height := ui.NewSignal(initial)
	motion := ui.Animation{Duration: resultResizeDuration}
	widthAnim := ui.AnimateTo(func() float32 { return float32(layout.Get().width) }, motion)
	heightAnim := ui.AnimateTo(func() float32 {
		if layout.Get().loading {
			return lineHeight + 2*paddingY
		}
		return float32(min(height.Get(), v.limit.Get().height))
	}, motion)
	bounds := ui.NewMemo(func() mygo.Rectangle {
		area, a := window.Get(), v.placement.Get()
		w, h := int(area.Width), int(area.Height)
		b := mygo.Rectangle{X: a.inset.X, Y: a.inset.Y, Width: min(w, int(math.Round(float64(widthAnim.Get())))), Height: min(h, int(math.Round(float64(heightAnim.Get()))))}
		if a.right {
			b.X = w - b.Width - b.X
		}
		if a.bottom {
			b.Y = h - b.Height - b.Y
		}
		b.X = min(max(0, b.X), w-b.Width)
		b.Y = min(max(0, b.Y), h-b.Height)
		return b
	})
	card := ui.Column().Focusable().Style(s.Position(s.Absolute), s.Overflow(s.Clip),
		s.Left(func() float32 { return float32(bounds.Get().X) }), s.Top(func() float32 { return float32(bounds.Get().Y) }),
		s.Width(func() float32 { return float32(bounds.Get().Width) }), s.Height(func() float32 { return float32(bounds.Get().Height) }),
		s.Opacity(func() float32 {
			if v.measuring.Get() {
				return 0
			}
			return 1
		}))
	v.bindActions(card)
	// Only a presented frame can determine the native input region. In particular,
	// the first transparent measurement must not intercept clicks.
	ui.AfterFrame(func() {
		r := layout.Peek()
		h := height.Peek()
		if r.loading {
			h = initial
		}
		v.measured = size{r.width, min(h, v.limit.Peek().height)}
		if b := bounds.Peek(); v.bounds != b {
			v.bounds = b
			if v.boundsChanged != nil {
				v.boundsChanged()
			}
		}
		// TrackScroll publishes the new scroll range after AfterFrame. Apply
		// the reader's relative position with that range before the next layout.
		if v.readingScroll != 0 {
			c.Post(func() { v.readingScroll.Restore(v.scroll) })
		}
	})
	if v.failure != "" {
		v.renderFailure(card, layout, height, bounds)
		return
	}
	ink := s.LightDark(s.Hex("#252522"), s.Hex("#f0efe9"))
	card.Style(s.Radius(6), s.Padding(paddingY, paddingX), s.Background(func() s.Color {
		bg := s.Hex("#e0ded8")
		if c.Theme().Dark {
			bg = s.Hex("#41413e")
		}
		if !c.Preferences().ReduceTransparency {
			return bg.Alpha(.87)
		}
		return bg
	})).Children(func() {
		ui.Show(func() bool { return layout.Get().loading }, func() {
			v.renderLoading(ink)
		}, func() {
			// Keep layout stable while the animated outer clip reveals the next lines.
			width := func() float32 { return float32(max(1, layout.Get().width-2*paddingX)) }
			scroll := ui.ScrollView().Style(s.Width(width), s.Height(func() float32 {
				return max(1, min(window.Get().Height, float32(v.limit.Get().height))-2*paddingY)
			}), s.NoShrink(true)).Scrollbars(false).TrackScroll(v.scroll)
			// Static results open at the top. A live stream keeps its scroll container
			// through completion so a reader who scrolled back stays in place.
			if v.content.Peek().pending {
				scroll.FollowEnd()
			}
			scroll.Children(func() { resultTextBlock(layout, width, height, paddingY, 0, ink) })
		})
	})
}

func resultTextBlock(layout *ui.Memo[resultLayout], width func() float32, height *ui.Signal[int], inset, minimum int, ink s.Color) {
	label := ui.Text(func() string { return layout.Get().text }).Style(s.Width(width), s.NoShrink(true),
		s.FontSize(func() float32 { return layout.Get().font }), s.FixedLineHeight(func() float32 { return layout.Get().line }), s.TextColor(ink))
	ui.Watch(label.Size().Get, func(box, _ ui.Size) {
		if box.Height > 0 {
			height.Set(max(minimum, int(math.Ceil(float64(box.Height)))) + 2*inset)
		}
	})
}

func (v *resultView) renderFailure(card ui.Element, layout *ui.Memo[resultLayout], height *ui.Signal[int], bounds *ui.Memo[mygo.Rectangle]) {
	c := ui.Current()
	panel := s.LightDark(s.Hex(design.AppPanelLight), s.Hex(design.AppPanelDark))
	ink := s.LightDark(s.Hex(design.AppTextLight), s.Hex(design.AppTextDark))
	alert := s.LightDark(s.Hex(design.ErrorLight), s.Hex(design.ErrorDark))
	width := func() float32 { return float32(max(1, layout.Get().width-failureFixedWidth)) }
	card.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(failureGap), s.Padding(failureInset), s.Radius(design.CardRadius), s.Background(panel), s.BorderWidth(1), s.BorderColor(ink.Alpha(.16))).Children(func() {
		ui.Icon(failureIcon).Style(s.Width(failureIconSize), s.Height(failureIconSize), s.NoShrink(true), s.TextColor(alert))
		ui.ScrollView().Style(s.Width(width), s.Height(func() float32 {
			h := float32(max(1, bounds.Get().Height-2*failureInset))
			if h == copyHeight {
				return min(h, layout.Get().line)
			}
			return h
		}), s.NoShrink(true)).Scrollbars(false).TrackScroll(v.scroll).Children(func() {
			resultTextBlock(layout, width, height, failureInset, copyHeight, ink)
		})
		ui.Show(func() bool { return !v.measuring.Get() }, func() {
			ui.ButtonBase().Label(copyLabel).FocusRing(true).Style(s.Width(copyWidth), s.Height(copyHeight), s.NoShrink(true), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(5), s.Radius(design.IconButtonRadius), s.Cursor(s.CursorPointer),
				s.Background(ink.Alpha(.08)), s.Hover(s.Background(ink.Alpha(.13))), s.Pressed(s.Background(ink.Alpha(.19)))).OnClick(func() {
				c.WriteClipboard(v.content.Peek().text)
				v.dismiss()
			}).Children(func() {
				ui.Icon(shared.CopyIcon).Style(s.Width(design.ActionIconSize), s.Height(design.ActionIconSize), s.TextColor(ink))
				ui.Text(copyLabel).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true), s.TextColor(ink))
			})
		})
	})
}

func (v *resultView) bindActions(card ui.Element) {
	c := ui.Current()
	pressed, dragging := ui.NewSignal(false), ui.NewSignal(false)
	var press, origin mygo.Point
	card.Style(s.Cursor(func() s.CursorShape {
		if dragging.Get() {
			return s.CursorGrabbing
		}
		return s.CursorGrab
	})).
		OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button == 0 {
					v.focus()
					press, origin = v.cursor(), v.position()
					pressed.Set(true)
				}
			case ui.PointerMove:
				if pressed.Peek() {
					pos := v.cursor()
					dx, dy := pos.X-press.X, pos.Y-press.Y
					if dragging.Peek() || abs(dx)+abs(dy) >= 4 {
						dragging.Set(true)
						v.move(mygo.Point{X: origin.X + dx, Y: origin.Y + dy})
					}
				}
			case ui.PointerRelease, ui.PointerCancel:
				pressed.Set(false)
				dragging.Set(false)
				if ev.Button == 1 && ev.Kind == ui.PointerRelease {
					v.dismiss()
				}
			}
		}).OnKey(func(ev ui.KeyEvent) bool {
		if ev.Key == ui.KeyEscape && ev.Mods == 0 && !ev.Repeat {
			v.dismiss()
			return true
		}
		return false
	})
	if v.dismissAfter > 0 {
		hover := ui.NewSignal(false)
		card.OnHover(hover.Set)
		ui.Watch(func() bool {
			return !v.measuring.Get() && !v.content.Get().pending && !c.WindowHidden().Get() && !hover.Get() && !pressed.Get()
		}, func(run, _ bool) {
			// Each departure starts a full interval. The watch cancels its last timer
			// on hover, hide or disposal, including while over the copy button.
			if run {
				ui.OnCleanup(c.After(v.dismissAfter, v.dismiss))
			}
		})
	}
}

func (v *resultView) renderLoading(ink s.Color) {
	c := ui.Current()
	animate := ui.NewMemo(func() bool { return !v.measuring.Get() && !c.WindowHidden().Get() && !c.Preferences().ReduceMotion })
	ui.Row().Style(s.Height(lineHeight), s.Gap(loadingDotGap), s.Align(s.Center)).Children(func() {
		ui.Text(loadingLabel).Style(s.FontSize(loadingFontSize), s.TextColor(ink), s.SingleLine(true))
		dots := ui.Box().Style(s.Width(loadingDotWidth), s.Height(4)).Draw(func(p *ui.Painter, r ui.Rect) {
			moving := animate.Peek()
			phase := 0.
			if moving {
				phase = float64(p.Now().UnixNano()%int64(time.Second)) / float64(time.Second)
				p.RepaintAfter(time.Second / 24)
			}
			for i := range 3 {
				alpha := float32(.62)
				if moving {
					alpha = .58 + .24*float32(math.Cos(2*math.Pi*(phase-float64(i)/5)))
				}
				p.Fill(ui.Rect{X: r.X + float32(i*7), Y: r.Y, W: 4, H: 4}, ink.Alpha(alpha), 2)
			}
		})
		ui.Watch(animate.Get, func(bool, bool) { dots.Repaint() })
	})
}

func abs(n int) int { return max(n, -n) }
