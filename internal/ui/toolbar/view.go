// Package toolbar renders the actions for a single text selection.
package toolbar

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/ui/shared"
)

const ButtonSize = 30

type presentation struct {
	actions []string
	click   func(string)
}

type speechState struct {
	active bool
	shared.SelectionTool
}

type View struct {
	current *ui.Signal[*presentation]
	speech  *ui.Signal[speechState]
}

func New() *View {
	return &View{current: ui.NewSignal[*presentation](nil), speech: ui.NewSignal(speechState{})}
}

func (v *View) Clear() {
	v.current.Set(nil)
	v.SetSpeech(false, false)
}

func (v *View) Show(actions []string, click func(string)) {
	v.SetSpeech(false, false)
	v.current.Set(&presentation{actions: actions, click: click})
}

func (v *View) SetSpeech(active, waiting bool) {
	tool, _ := shared.SelectionToolFor(config.SelectSpeak)
	if active {
		tool = shared.SelectionTool{Label: "停止朗读", Icon: shared.StopIcon}
		if waiting {
			tool = shared.SelectionTool{Label: "取消合成", Icon: shared.WaitingIcon}
		}
	}
	v.speech.Set(speechState{active: active, SelectionTool: tool})
}

func (v *View) Render() {
	ui.Current().Root().Style(s.Background(s.Transparent))
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		// Retire the pressed element even when the next selection has the same actions.
		ui.DynamicOn(v.current.Get, v.renderActions)
	})
}

func (v *View) renderActions(p *presentation) {
	if p == nil {
		return
	}
	single := len(p.actions) == 1
	row := ui.Row().Style(s.Align(s.Center))
	if !single {
		row.Style(s.Height(28), s.Radius(7), s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	}
	row.Children(func() {
		for _, id := range p.actions {
			click := func() {
				if p == v.current.Peek() {
					p.click(id)
				}
			}
			if id == config.SelectSpeak {
				// A press belongs to Play or Stop. Synthesis and playback share Stop.
				ui.DynamicOn(func() bool { return v.speech.Get().active }, func(bool) {
					v.renderButton(id, single, click)
				})
			} else {
				v.renderButton(id, single, click)
			}
		}
	})
}

func (v *View) renderButton(id string, single bool, click func()) {
	tool, _ := shared.SelectionToolFor(id)
	button := ui.ButtonBase().Group().OnClick(click).Style(
		s.Width(ButtonSize), s.Height(28), s.Align(s.Center), s.Justify(s.Center))
	if id == config.SelectSpeak {
		button.Label(func() string { return v.speech.Get().Label })
	} else {
		button.Label(tool.Label)
	}
	button.Children(func() {
		size := 24
		if single {
			size = 20
		}
		mark := ui.Box().Style(s.Width(size), s.Height(size), s.Align(s.Center), s.Justify(s.Center),
			s.Radius(5), s.Background(s.Palette.Surface), s.GroupHover(s.Background(s.Palette.SurfaceHover)))
		if single {
			mark.Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		}
		mark.Children(func() {
			iconStyle := s.Of(s.Width(design.ActionIconSize), s.Height(design.ActionIconSize), s.TextColor(s.Palette.Text))
			if id == config.SelectSpeak {
				ui.Icon(func() *ui.SVG { return v.speech.Get().Icon }).Style(iconStyle)
			} else {
				ui.Icon(tool.Icon).Style(iconStyle)
			}
		})
	})
}
