// Package pin owns independent, nonactivating screenshot panels.
package pin

import (
	"fmt"
	"image"
	"math"
	"runtime"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/platform"
)

type Manager struct {
	panels    []*panel
	suspended bool
	Changed   func()
	Export    func(image.Image, bool)
}

type panelWindow interface {
	Bounds() mygo.Rectangle
	SetBounds(mygo.Rectangle)
	SetPosition(int, int)
	SetOpacity(float64)
	SetIgnoreMouseEvents(bool)
	ShowInactive()
	Hide()
	Close()
	Update(func())
}

// Keep drag and zoom in image coordinates. Only the native window includes
// the transparent margin needed to paint the shadow.
const (
	shadowMargin = 16
	minZoomSide  = 72
	maxZoomSide  = 8192
	zoomStep     = 1.2
)

type pinWindow struct{ *mygo.Window }

func shadowBounds(b mygo.Rectangle, margin int) mygo.Rectangle {
	return mygo.Rectangle{X: b.X - margin, Y: b.Y - margin, Width: b.Width + 2*margin, Height: b.Height + 2*margin}
}

func (w pinWindow) Bounds() mygo.Rectangle {
	return shadowBounds(w.Window.Bounds(), -shadowMargin)
}

func (w pinWindow) SetPosition(x, y int) {
	w.Window.SetPosition(x-shadowMargin, y-shadowMargin)
}

func (w pinWindow) SetBounds(b mygo.Rectangle) {
	w.Window.SetBounds(shadowBounds(b, shadowMargin))
	w.SetInputRegion([]mygo.Rectangle{{X: shadowMargin, Y: shadowMargin, Width: b.Width, Height: b.Height}})
}

type panel struct {
	cursor         func() mygo.Point
	popup          func()
	owner          *Manager
	win            panelWindow
	img            image.Image
	bitmap         *ui.Bitmap
	ready, pass    bool
	origin, down   mygo.Point
	opacity        float64
	initial        image.Point
	scaleRemainder float64
	feedback       func(string)
}

func (m *Manager) Show(img image.Image, bitmap *ui.Bitmap, b mygo.Rectangle) {
	p := &panel{owner: m, img: img, bitmap: bitmap, opacity: 1, initial: image.Pt(b.Width, b.Height)}
	frame := shadowBounds(b, shadowMargin)
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "Sotto 贴图", Content: ui.View(p.view), Hidden: true, Frameless: true,
		Transparent: true, Panel: true, SkipTaskbar: true, AlwaysOnTop: true, DisableResize: true,
		DisableMaximize: true, DisableFullScreen: true, DisableShadow: true,
		X: frame.X, Y: frame.Y, Width: frame.Width, Height: frame.Height,
	})
	p.win = pinWindow{w}
	p.cursor = mygo.Screen.CursorScreenPoint
	p.popup = func() {
		if p.img != nil {
			p.contextMenu().Popup(w)
		}
	}
	platform.ConfigureOverlayWindow(w)
	w.SetVisibleOnAllWorkspaces(false)
	p.win.SetBounds(b)
	m.panels = append(m.panels, p)
	w.OnReadyToShow(func() {
		p.ready = true
		if !m.suspended {
			w.ShowInactive()
		}
	})
	w.OnClosed(p.closed)
}

func (p *panel) closed() {
	m := p.owner
	m.panels = slices.DeleteFunc(m.panels, func(other *panel) bool { return other == p })
	p.img = nil
	p.bitmap = nil
	if p.pass {
		m.Changed()
	}
}

func (m *Manager) RestoreMenuItem() *mygo.MenuItem {
	for _, p := range m.panels {
		if p.pass {
			return &mygo.MenuItem{Label: "关闭鼠标穿透", Click: func(*mygo.MenuItem, *mygo.Window) { m.restore() }}
		}
	}
	return nil
}

func (p *panel) passThrough() {
	p.pass = true
	p.win.SetIgnoreMouseEvents(true)
	p.owner.Changed()
}

func (m *Manager) restore() {
	for _, p := range m.panels {
		if p.pass {
			p.pass = false
			p.win.SetIgnoreMouseEvents(false)
		}
	}
	m.Changed()
}

func (m *Manager) Suspend() func() {
	m.suspended = true
	for _, p := range m.panels {
		p.win.Hide()
	}
	return func() {
		m.suspended = false
		for _, p := range m.panels {
			if p.ready {
				p.win.ShowInactive()
			}
		}
	}
}

func (p *panel) view() {
	c := ui.Current()
	c.Root().Style(s.Background(s.Transparent))
	drag := ui.NewSignal(false)
	hint := ui.NewSignal("")
	var cancel func()
	p.feedback = func(text string) {
		if cancel != nil {
			cancel()
		}
		hint.Set(text)
		cancel = c.After(850*time.Millisecond, func() { hint.Set("") })
	}
	ui.OnCleanup(func() {
		p.feedback = nil
		if cancel != nil {
			cancel()
		}
	})
	surface := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Cursor(func() s.CursorShape {
		if drag.Get() {
			return s.CursorGrabbing
		}
		return s.CursorGrab
	})).Focusable().AutoFocus().Label("贴图")
	surface.OnPointer(func(ev ui.PointerEvent) {
		if p.img == nil {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			if ev.Clicks == 2 {
				p.adjustZoom(ev.X-shadowMargin, ev.Y-shadowMargin, 0)
				return
			}
			b := p.win.Bounds()
			p.origin = mygo.Point{X: b.X, Y: b.Y}
			p.down = p.cursor()
			drag.Set(true)
		case ui.PointerMove:
			if drag.Peek() {
				q := p.cursor()
				p.win.SetPosition(p.origin.X+q.X-p.down.X, p.origin.Y+q.Y-p.down.Y)
			}
		case ui.PointerRelease, ui.PointerCancel:
			drag.Set(false)
			if ev.Kind == ui.PointerRelease && ev.Button == 1 {
				p.win.Update(p.popup)
			}
		}
	}).OnScroll(func(ev ui.ScrollEvent) bool {
		if p.img == nil {
			return false
		}
		if ev.Mods&(ui.Ctrl|ui.Super) != 0 {
			p.setOpacity(p.opacity - float64(ev.DY)*.003)
		} else {
			p.adjustZoom(ev.X-shadowMargin, ev.Y-shadowMargin, math.Exp(-float64(ev.DY)*.004))
		}
		return true
	}).OnPinch(func(ev ui.Pinch) {
		if p.img != nil && ev.Scale > 0 {
			p.adjustZoom(ev.X-shadowMargin, ev.Y-shadowMargin, float64(ev.Scale))
		}
	}).OnKey(p.key).ObserveInput(func(ev ui.InputEvent) {
		// macOS already delivers the menu command as Cmd+C to OnKey.
		if runtime.GOOS != "darwin" && ev.Kind == ui.InputCommand && ev.Text == "copy" && p.img != nil {
			p.owner.Export(p.img, false)
		}
	}).
		Draw(func(painter *ui.Painter, r ui.Rect) {
			r.X += shadowMargin
			r.Y += shadowMargin
			r.W -= 2 * shadowMargin
			r.H -= 2 * shadowMargin
			painter.Shadow(r, 0, 0, 2, 9, 0, s.Hex("#10182832"))
			painter.Shadow(r, 0, 0, 1, 3, 0, s.Hex("#1018281f"))
			painter.ImageRegion(p.bitmap, ui.Rect{}, r, ui.ImageOptions{})
		})
	size := c.Size()
	ui.Show(func() bool {
		box := size.Get()
		return hint.Get() != "" && box.Width >= 58+2*shadowMargin && box.Height >= 26+2*shadowMargin
	}, func() {
		ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).IgnoreInput(true).Children(func() {
			ui.Text(hint).Style(s.SingleLine(true), s.FontSize(12), s.TextColor(s.Hex("#ffffff")), s.Background(s.Hex("#142134df")), s.Padding(4, 7), s.Radius(6))
		})
	})
}

// Anchor the zoom at the pointer and preserve the source aspect ratio even
// after many small trackpad deltas.
func zoom(b mygo.Rectangle, size image.Point, x, y float32, factor float64) mygo.Rectangle {
	// Use the longer axis throughout. A rounded short side on a portrait
	// image can be off by several percent before the first wheel event.
	current := float64(max(b.Width, b.Height))
	length := max(min(current, minZoomSide), min(maxZoomSide, current*factor))
	scale := length / float64(max(size.X, size.Y))
	w, h := max(1, int(math.Round(float64(size.X)*scale))), max(1, int(math.Round(float64(size.Y)*scale)))
	return anchoredSize(b, x, y, w, h)
}

func anchoredSize(b mygo.Rectangle, x, y float32, w, h int) mygo.Rectangle {
	b.X += int(math.Round(float64(x) * (1 - float64(w)/float64(b.Width))))
	b.Y += int(math.Round(float64(y) * (1 - float64(h)/float64(b.Height))))
	b.Width, b.Height = w, h
	return b
}

func (p *panel) showValue(n float64) {
	if p.feedback != nil {
		p.feedback(fmt.Sprintf("%.0f%%", n*100))
	}
}

func (p *panel) adjustZoom(x, y float32, factor float64) {
	b := p.win.Bounds()
	if b.Width < 1 || b.Height < 1 {
		return
	}
	if p.initial.X == 0 {
		p.initial = image.Pt(b.Width, b.Height)
	}
	var next mygo.Rectangle
	if factor == 0 {
		next = anchoredSize(b, x, y, p.initial.X, p.initial.Y)
		p.scaleRemainder = 0
	} else {
		// Preserve subpixel trackpad movement until the panel can move by a DIP.
		current := float64(max(b.Width, b.Height))
		desired := current*factor + p.scaleRemainder
		next = zoom(b, p.img.Bounds().Size(), x, y, desired/current)
		p.scaleRemainder = desired - float64(max(next.Width, next.Height))
		if math.Abs(p.scaleRemainder) > .5 {
			p.scaleRemainder = 0
		}
	}
	if b != next {
		p.win.SetBounds(next)
	}
	p.showValue(float64(max(next.Width, next.Height)) / float64(max(p.initial.X, p.initial.Y)))
}

func (p *panel) zoomCentered(factor float64) {
	b := p.win.Bounds()
	p.adjustZoom(float32(b.Width)/2, float32(b.Height)/2, factor)
}

func (p *panel) setOpacity(value float64) {
	p.opacity = max(.15, min(1, value))
	p.win.SetOpacity(p.opacity)
	p.showValue(p.opacity)
}

func (p *panel) key(ev ui.KeyEvent) bool {
	if p.img == nil {
		return false
	}
	if ev.Key == ui.Key0 || ev.Key == ui.KeyMinus || ev.Key == ui.KeyEqual {
		factor := 0.
		if ev.Key == ui.KeyMinus {
			factor = 1 / zoomStep
		} else if ev.Key == ui.KeyEqual {
			factor = zoomStep
		}
		p.zoomCentered(factor)
		return true
	}
	if ev.Key == ui.KeyEscape {
		p.win.Update(p.win.Close)
		return true
	}
	if ev.Mods&(ui.Super|ui.Ctrl) != 0 && (ev.Key == ui.KeyC || ev.Key == ui.KeyS) {
		p.owner.Export(p.img, ev.Key == ui.KeyS)
		return true
	}
	return false
}

// Rebuild on each popup so wheel and keyboard changes are reflected too.
func (p *panel) contextMenu() *mygo.Menu {
	item := func(id, label, key string, run func()) *mygo.MenuItem {
		return &mygo.MenuItem{ID: id, Label: label, Accelerator: key, Click: func(*mygo.MenuItem, *mygo.Window) {
			if p.img != nil {
				run()
			}
		}}
	}

	b := p.win.Bounds()
	side := max(b.Width, b.Height)
	larger := item("zoomIn", "放大", "Plus", func() { p.zoomCentered(zoomStep) })
	larger.Disabled = side >= maxZoomSide
	smaller := item("zoomOut", "缩小", "-", func() { p.zoomCentered(1 / zoomStep) })
	smaller.Disabled = side <= minZoomSide
	reset := item("resetZoom", "恢复初始大小", "0", func() { p.zoomCentered(0) })
	reset.Disabled = image.Pt(b.Width, b.Height) == p.initial

	percent := int(math.RoundToEven(p.opacity * 100))
	opacity := &mygo.MenuItem{ID: "opacity", Label: fmt.Sprintf("不透明度（%d%%）", percent)}
	for _, n := range []int{100, 75, 50, 25, 15} {
		option := item(fmt.Sprintf("opacity%d", n), fmt.Sprintf("%d%%", n), "", func() {
			p.setOpacity(float64(n) / 100)
		})
		option.Type, option.Checked = mygo.MenuItemRadio, n == percent
		opacity.Submenu = append(opacity.Submenu, option)
	}
	pass := item("passThrough", "开启鼠标穿透", "", p.passThrough)
	pass.Subtitle = "可在托盘菜单中关闭"

	return mygo.NewMenu([]*mygo.MenuItem{
		item("copy", "复制图片", "CmdOrCtrl+C", func() { p.owner.Export(p.img, false) }),
		item("save", "保存图片…", "CmdOrCtrl+S", func() { p.owner.Export(p.img, true) }),
		mygo.Separator(),
		larger, smaller, reset, opacity,
		mygo.Separator(),
		pass,
		mygo.Separator(),
		item("close", "关闭贴图", "", p.win.Close),
	})
}
