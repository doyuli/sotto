package bubble

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/ui/shared"
)

var executeIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M7 4.5 19 12 7 19.5Z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/></svg>`))

func (v *bubbleView) renderManualCard(p bubblePalette, svc string, mode config.PromptMode) {
	name := shared.ServiceDisplayName(v.settings.Services, svc)
	title := shared.ResultTitle(name, mode)
	// Wait for the full request to claim its revision. Never turn a click
	// on a stale card into a full submission of an edited draft.
	disabled := v.runServices == nil || v.isDirty()
	ui.Row().Style(s.Width(s.Fill), s.Padding(5, 8, 5, 12), s.Align(s.Center), s.Gap(6), s.Radius(design.BubbleCardRadius), s.Background(p.cardBody)).Children(func() {
		label := ui.Text(name).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(13), s.FontWeight(500), s.TextColor(p.fg))
		truncated := label.Truncated()
		label.Tooltip(func() string {
			if truncated.Get() {
				return title
			}
			return ""
		})
		if mode != config.Translate {
			ui.Text("· "+shared.PromptLabel(mode)).Style(s.NoShrink(true), s.SingleLine(true), s.FontSize(12), s.TextColor(p.muted))
		}
		ui.Spacer()
		btn := ui.ButtonBase().Key("execute").Label("执行 "+title).Disabled(disabled).
			Style(s.NoShrink(true), s.Height(28), s.Padding(0, 6), s.Gap(3), s.Radius(design.IconButtonRadius), s.Align(s.Center)).
			OnClick(func() {
				delete(v.collapsed, svc)
				v.StartRun(v.submittedText, svc)
			})
		ink := p.accentText
		if disabled {
			ink = p.muted
			if v.isDirty() {
				btn.Tooltip("按 Enter 提交修改后的原文")
			}
		} else {
			btn.Style(s.Cursor(s.CursorPointer), s.Hover(s.Background(p.pill)))
		}
		btn.Children(func() {
			ui.Icon(executeIcon).Style(s.Width(design.ActionIconSize), s.Height(design.ActionIconSize), s.TextColor(ink))
			ui.Text("执行").Style(s.FontSize(12), s.FontWeight(500), s.TextColor(ink), s.SingleLine(true))
		})
	})
}
