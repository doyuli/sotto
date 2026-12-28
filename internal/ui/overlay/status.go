package overlay

import (
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/design"
	"sotto/internal/platform"
)

// ShowStatus presents brief feedback without taking focus from the source app.
// It runs on the main thread, like the rest of the overlay manager.
func (m *Manager) ShowStatus(message string) {
	if m.suspended {
		// Keep the status out of both the capture and the snipping UI.
		m.pendingStatus = message
		return
	}
	if m.status != nil {
		m.status.Close()
	}
	work := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	if work.Width <= 0 || work.Height <= 0 {
		return
	}
	width, height := min(300, work.Width), min(56, work.Height)
	bounds := mygo.Rectangle{
		X: work.X + (work.Width-width)/2, Y: work.Y + max(0, work.Height-height-24),
		Width: width, Height: height,
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "Sotto 状态", Content: ui.View(func() {
			renderStatus(message)
		}),
		X: bounds.X, Y: bounds.Y, Width: width, Height: height,
		Hidden: true, Frameless: true, Transparent: true, Panel: true,
		SkipTaskbar: true, AlwaysOnTop: true, DisableResize: true,
		DisableMaximize: true, DisableFullScreen: true, DisableShadow: true, DisableFocus: true, IgnoreMouseEvents: true,
	})
	platform.ConfigureOverlayWindow(w)
	if w.Bounds() != bounds {
		w.SetBounds(bounds)
	}
	w.SetVisibleOnAllWorkspaces(false)
	m.status = w
	var timer *time.Timer
	w.OnReadyToShow(func() {
		w.ShowInactive()
		timer = time.AfterFunc(2*time.Second, w.Close)
	})
	w.OnClosed(func() {
		if timer != nil {
			timer.Stop()
		}
		if m.status == w {
			m.status = nil
		}
	})
}

func renderStatus(message string) {
	c := ui.Current()
	background := s.LightDark(s.Hex(design.AppPanelLight), s.Hex(design.AppPanelDark))
	ink := s.LightDark(s.Hex(design.AppTextLight), s.Hex(design.AppTextDark))
	c.Root().Style(s.Background(s.Transparent))
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Column().Style(s.MaxWidth(s.Fill), s.Padding(8, 14), s.Radius(design.CardRadius), s.Background(background)).Children(func() {
			ui.Text(message).Style(s.FontSize(13), s.TextColor(ink), s.TextAlign(s.Center))
		})
	})
}
