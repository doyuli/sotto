package bubble

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/mdict"
	"sotto/internal/translate"
)

type mdictPreview struct {
	bookID string
	view   *mygo.WebView
}

func (v *bubbleView) showMDict(hit translate.MDictHit) {
	// Navigating one WebView between books keeps old documents in browser history.
	v.releaseMDict()
	v.mdict.bookID = hit.ID
	if !v.visible || v.actions.newMDictView == nil {
		return
	}
	view, err := v.actions.newMDictView(mdict.EntryURL(hit.ID, hit.Word))
	if err != nil {
		return
	}
	view.Page().SetZoomFactor(v.mdictZoom())
	v.mdict.view = view
}

func (v *bubbleView) setMDictVisible(visible bool) {
	v.visible = visible
	if !visible {
		v.releaseMDict()
		return
	}
	if v.mdict.bookID == "" || v.mdict.view != nil {
		return
	}
	if card := v.cards["dictionary"]; card != nil {
		for _, hit := range card.MDict {
			if hit.ID == v.mdict.bookID {
				v.showMDict(hit)
				return
			}
		}
	}
}

func (v *bubbleView) releaseMDict() {
	if v.mdict.view != nil {
		v.mdict.view.Destroy()
		v.mdict.view = nil
	}
}

func (v *bubbleView) resetMDict() {
	v.releaseMDict()
	v.mdict = mdictPreview{}
}

func (v *bubbleView) mdictZoom() float64 {
	return float64(config.NormalizeBodyFontSize(v.settings.BodyFontSize)) / config.DefaultBodyFontSize
}

func (v *bubbleView) renderMDict(c *ui.Context, p bubblePalette, hit *translate.MDictHit) {
	if v.mdict.view != nil {
		height := float32(min(max(v.maxHeight-280, 200), 400))
		ui.WebView(c, v.mdict.view).Height(height).Radius(8)
	} else if v.visible {
		ui.Text(c, hit.Text).Selectable().
			FontSize(float32(config.NormalizeBodyFontSize(v.settings.BodyFontSize))).
			LineHeight(1.65).TextColor(p.fg).SelectionColor(p.selection)
	}
}
