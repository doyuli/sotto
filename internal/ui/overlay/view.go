package overlay

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo"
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

type resultView struct {
	text          string
	failure       string
	pending       bool
	animate       bool
	measuring     bool
	limit         size
	measured      size
	bounds        mygo.Rectangle
	inset         mygo.Point
	alignRight    bool
	alignBottom   bool
	card          ui.Handle
	copyButton    ui.Handle
	scroll        ui.ScrollState
	scrolledBack  bool
	measure       func()
	boundsChanged func()
	dismiss       func()
	dismissAfter  time.Duration
	dismissAt     time.Time
	focus         func()
	cursor        func() mygo.Point
	position      func() mygo.Point
	move          func(mygo.Point)
	press         mygo.Point
	origin        mygo.Point
	dragging      bool
	pressed       bool

	bodyFontSize       int
	adjustBodyFontSize func(int)
	readingScroll      shared.ScrollProgress
}

func (v *resultView) render(c *ui.Context) {
	if !v.measuring {
		shared.BodyFontShortcuts(c, v.adjustBodyFontSize)
	}
	background, ink := ui.Hex("#e0ded8"), ui.Hex("#252522")
	if c.Theme().Dark {
		background, ink = ui.Hex("#41413e"), ui.Hex("#f0efe9")
	}
	if !c.Preferences().ReduceTransparency {
		background = background.Alpha(0.87)
	}
	if v.measuring {
		background, ink = ui.Transparent, ui.Transparent
	}
	cursor := ui.CursorGrab
	if v.dragging {
		cursor = ui.CursorGrabbing
	}
	root := c.Root().Background(ui.Transparent)
	loading := v.pending && v.text == ""
	fontSize := float32(config.NormalizeBodyFontSize(v.bodyFontSize))
	resultLineHeight := float32(math.Round(float64(lineHeight * shared.BodyFontScale(v.bodyFontSize))))
	boxWidth := v.limit.width
	text := v.text
	switch {
	case v.failure != "":
		text = v.failure
		measure := func(label string) int {
			width, _ := c.MeasureText(0, ui.Span{Text: label, Size: fontSize})
			return int(math.Ceil(float64(width)))
		}
		// Break a long instruction at its clause boundary instead of leaving
		// the last one or two characters alone next to the copy button.
		w := measure(text)
		if w+failureFixedWidth > boxWidth {
			if first, second, ok := strings.Cut(text, "，"); ok {
				text = first + "，\n" + second
				w = max(measure(first+"，"), measure(second))
			}
		}
		boxWidth = min(boxWidth, w+failureFixedWidth)
	case loading:
		width, _ := c.MeasureText(0, ui.Span{Text: loadingLabel, Size: loadingFontSize})
		boxWidth = min(boxWidth, int(math.Ceil(float64(width)))+loadingDotWidth+loadingDotGap+2*paddingX)
		v.reportSize(boxWidth, lineHeight+2*paddingY)
	case !v.pending:
		width, _ := c.MeasureText(0, ui.Span{Text: text, Size: fontSize})
		boxWidth = min(boxWidth, int(math.Ceil(float64(width)))+2*paddingX)
	}
	height := v.measured.height
	if height == 0 {
		height = lineHeight + 2*paddingY
		if v.failure != "" {
			height = copyHeight + 2*failureInset
		}
	}
	width, viewHeight := c.Size()
	bounds := mygo.Rectangle{
		X:      v.inset.X,
		Y:      v.inset.Y,
		Width:  min(int(width), int(math.Round(float64(root.Animate("result-width", float32(boxWidth), resultResizeDuration))))),
		Height: min(int(viewHeight), int(math.Round(float64(root.Animate("result-height", float32(min(height, v.limit.height)), resultResizeDuration))))),
	}
	if v.alignRight {
		bounds.X = int(width) - bounds.Width - bounds.X
	}
	if v.alignBottom {
		bounds.Y = int(viewHeight) - bounds.Height - bounds.Y
	}
	bounds.X = min(max(0, bounds.X), int(width)-bounds.Width)
	bounds.Y = min(max(0, bounds.Y), int(viewHeight)-bounds.Height)
	if bounds != v.bounds {
		v.bounds = bounds
		if v.boundsChanged != nil {
			v.boundsChanged()
		}
	}
	card := ui.Column(c).Absolute().Left(float32(bounds.X)).Top(float32(bounds.Y)).
		Size(float32(bounds.Width), float32(bounds.Height)).Clip().Cursor(cursor).Focusable().Bind(&v.card).
		HandleInput(func(ev ui.InputEvent) bool { return v.input(c, ev) })
	if !v.measuring && v.dismissAfter > 0 {
		v.scheduleDismiss(c, card.Hovered() || v.pressed)
	}
	if v.failure != "" {
		v.renderFailure(c, card, text, boxWidth, fontSize, resultLineHeight)
		return
	}
	card.Radius(6).Background(background).Padding(paddingY, paddingX).Children(func() {
		if loading {
			v.renderLoading(c, ink)
			return
		}
		// The animated clip reveals the text without reflowing it or changing its scroll range.
		textWidth := float32(max(1, boxWidth-2*paddingX))
		scrollHeight := max(1, min(viewHeight, float32(v.limit.height))-2*paddingY)
		ui.Scroll(c).Size(textWidth, scrollHeight).Shrink(0).Scrollbars(false).TrackScroll(&v.scroll).Children(func() {
			ui.Text(c, text).Width(textWidth).Shrink(0).
				FontSize(fontSize).FixedLineHeight(resultLineHeight).TextColor(ink).Draw(func(_ *ui.Painter, r ui.Rect) {
				if r.H > 0 {
					v.reportTextSize(boxWidth, r.H, paddingY, 0)
				}
			})
		})
	})
}

var failureIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="9.5"/><path d="M12 7.5v5.5M12 16.5h.01"/></svg>`))

func (v *resultView) renderFailure(c *ui.Context, card ui.Element, text string, width int, fontSize, line float32) {
	panel, ink, alert := ui.Hex(design.AppPanelLight), ui.Hex(design.AppTextLight), ui.Hex(design.ErrorLight)
	if c.Theme().Dark {
		panel, ink, alert = ui.Hex(design.AppPanelDark), ui.Hex(design.AppTextDark), ui.Hex(design.ErrorDark)
	}
	if v.measuring {
		panel, ink, alert = ui.Transparent, ui.Transparent, ui.Transparent
	}
	textWidth := float32(max(1, width-failureFixedWidth))
	height := max(1, float32(v.bounds.Height-2*failureInset))
	card.Row().AlignItems(ui.Center).Gap(failureGap).Padding(failureInset).Radius(design.CardRadius).
		Background(panel).Border(1, ink.Alpha(.16)).Children(func() {
		ui.Icon(c, failureIcon).Size(failureIconSize, failureIconSize).Shrink(0).TextColor(alert)
		// Center single-line errors against the button; longer messages scroll independently.
		if height == copyHeight && line < height {
			height = line
		}
		ui.Scroll(c).Size(textWidth, height).Shrink(0).Scrollbars(false).TrackScroll(&v.scroll).Children(func() {
			ui.Text(c, text).Width(textWidth).Shrink(0).FontSize(fontSize).FixedLineHeight(line).TextColor(ink).
				Draw(func(_ *ui.Painter, r ui.Rect) {
					if r.H > 0 {
						v.reportTextSize(width, r.H, failureInset, copyHeight)
					}
				})
		})
		if !v.measuring {
			v.renderCopy(c, ink)
		}
	})
}

func (v *resultView) renderCopy(c *ui.Context, ink ui.Color) {
	services := c.Services()
	button := ui.ButtonBase(c).Label(copyLabel).Bind(&v.copyButton).Size(copyWidth, copyHeight).Shrink(0).
		Row().Center().Gap(5).Radius(design.IconButtonRadius).FocusRing(true).Cursor(ui.CursorPointer).OnClick(func() {
		services.WriteClipboard(v.text)
		v.dismiss()
	})
	fill := float32(.08)
	switch {
	case button.Pressed():
		fill = .19
	case button.Hovered():
		fill = .13
	}
	button.Background(ink.Alpha(fill)).Children(func() {
		ui.Icon(c, shared.CopyIcon).Size(design.ActionIconSize, design.ActionIconSize).TextColor(ink)
		ui.Text(c, copyLabel).FontSize(13).FontWeight(500).SingleLine().TextColor(ink)
	})
}

func (v *resultView) setBodyFontSize(size int) {
	v.readingScroll.Capture(&v.scroll)
	v.bodyFontSize = size
}

func (v *resultView) setText(text string, pending bool) {
	// Follow new lines only for readers who are already at the end.
	if (v.pending || pending) && v.text != text && !v.scrolledBack && v.scroll.Y >= v.scroll.MaxY {
		v.scroll.Y = math.MaxFloat32
	}
	v.text, v.pending, v.animate = text, pending, false
}

func (v *resultView) complete(text, message string) {
	v.setText(resultText(text, message), false)
	if message != "" {
		// The error starts above the partial translation, even during a zoom.
		v.scroll.Y, v.readingScroll = 0, 0
	}
}

func (v *resultView) scheduleDismiss(c *ui.Context, interacting bool) {
	// Give the user a full interval after leaving the card, including the
	// copy action. Hover changes rebuild the view without a polling timer.
	if interacting || v.pending || c.WindowHidden() {
		v.dismissAt = time.Time{}
		return
	}
	if v.dismissAt.IsZero() {
		v.dismissAt = c.Now().Add(v.dismissAfter)
	}
	if remaining := v.dismissAt.Sub(c.Now()); remaining > 0 {
		c.After(remaining)
		return
	}
	v.dismissAfter = 0
	v.dismiss()
}

func (v *resultView) renderLoading(c *ui.Context, ink ui.Color) {
	animate := v.animate && !c.Preferences().ReduceMotion
	ui.Row(c).Height(lineHeight).Gap(loadingDotGap).AlignItems(ui.Center).Children(func() {
		ui.Text(c, loadingLabel).FontSize(loadingFontSize).TextColor(ink).SingleLine()
		ui.Box(c).Size(loadingDotWidth, 4).Draw(func(p *ui.Painter, r ui.Rect) {
			phase := 0.0
			if animate {
				phase = float64(p.Now().UnixNano()%int64(time.Second)) / float64(time.Second)
				p.After(time.Second / 24)
			}
			for i := range 3 {
				alpha := float32(0.62)
				if animate {
					wave := math.Cos(2 * math.Pi * (phase - float64(i)/5))
					alpha = 0.58 + 0.24*float32(wave)
				}
				p.Fill(ui.Rect{X: r.X + float32(i*7), Y: r.Y, W: 4, H: 4}, ink.Alpha(alpha), 2)
			}
		})
	})
}

func (v *resultView) reportTextSize(width int, height float32, inset, minimum int) {
	v.reportSize(width, max(minimum, int(math.Ceil(float64(height))))+2*inset)
	if v.readingScroll.Restore(&v.scroll) {
		v.measure()
	}
}

func (v *resultView) reportSize(width, height int) {
	measured := size{min(v.limit.width, width), min(v.limit.height, height)}
	if v.measured != measured {
		v.measured = measured
		v.measure()
	}
}

func (v *resultView) input(c *ui.Context, ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputScroll:
		if v.pending && ev.DY != 0 && (ev.Mods&ui.Shift == 0 || ev.DX != 0) && v.scroll.MaxY > 0 {
			card := v.card.Bounds(c)
			if v.scroll.Bounds(c).Contains(card.X+ev.X, card.Y+ev.Y) {
				// A mouse notch schedules motion before it updates the scroll offset.
				v.scrolledBack = ev.DY < 0
			}
		}
	case ui.InputPointerDown:
		switch ev.Button {
		case 0:
			if v.failure != "" {
				card := v.card.Bounds(c)
				if v.copyButton.Bounds(c).Contains(card.X+ev.X, card.Y+ev.Y) {
					return false
				}
			}
			v.focus()
			v.press, v.origin = v.cursor(), v.position()
			v.pressed, v.dragging = true, false
			return true
		case 1:
			return true
		}
	case ui.InputPointerMove:
		if v.pressed {
			cursor := v.cursor()
			dx, dy := cursor.X-v.press.X, cursor.Y-v.press.Y
			v.dragging = v.dragging || abs(dx)+abs(dy) >= 4
			if v.dragging {
				v.move(mygo.Point{X: v.origin.X + dx, Y: v.origin.Y + dy})
			}
			return true
		}
	case ui.InputPointerUp:
		if ev.Button == 0 {
			v.pressed, v.dragging = false, false
			return true
		}
		if ev.Button == 1 && !ev.Canceled {
			v.dismiss()
			return true
		}
	case ui.InputKeyDown:
		if ev.Key == ui.KeyEscape && ev.Mods == 0 && !ev.Repeat {
			v.dismiss()
			return true
		}
	}
	return false
}

func abs(n int) int { return max(n, -n) }
