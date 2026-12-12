package bubble

import (
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/ui/shared"
)

var executeIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M7 4.5 19 12 7 19.5Z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/></svg>`))

func (v *bubbleView) renderManualCard(c *ui.Context, p bubblePalette, svc string, mode config.PromptMode) {
	name := shared.ServiceDisplayName(v.settings.Services, svc)
	title := shared.ResultTitle(name, mode)
	// Wait for the full request to claim its revision. Never turn a click
	// on a stale card into a full submission of an edited draft.
	disabled := v.runServices == nil || v.isDirty()
	ui.Row(c).FillWidth().Padding(5, 8, 5, 12).AlignItems(ui.Center).Gap(6).
		Radius(design.BubbleCardRadius).Background(p.cardBody).Children(func() {
		label := ui.Text(c, name).MinWidth(0).SingleLine().Ellipsis("…").FontSize(13).FontWeight(500).TextColor(p.fg)
		if label.Truncated() {
			label.Tooltip(title)
		}
		if mode != config.Translate {
			ui.Text(c, "· "+shared.PromptLabel(mode)).Shrink(0).SingleLine().FontSize(12).TextColor(p.muted)
		}
		ui.Spacer(c)
		btn := ui.ButtonBase(c.Key("execute")).Label("执行 "+title).Disabled(disabled).
			Shrink(0).Height(28).Padding(0, 6).Gap(3).Radius(design.IconButtonRadius).AlignItems(ui.Center).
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
			btn.Cursor(ui.CursorPointer)
			if btn.Hovered() {
				btn.Background(p.pill)
			}
		}
		btn.Children(func() {
			ui.Icon(c, executeIcon).Size(design.ActionIconSize, design.ActionIconSize).TextColor(ink)
			ui.Text(c, "执行").FontSize(12).FontWeight(500).TextColor(ink).SingleLine()
		})
	})
}
