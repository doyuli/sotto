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
	failed bool
}

func (v *bubbleView) showMDict(hit translate.MDictHit) {
	v.mdict.bookID = hit.ID
	v.mdict.failed = false
	url := mdict.EntryURL(hit.ID, hit.Word)
	if v.mdict.view != nil {
		v.mdict.failed = v.mdict.view.Page().LoadURL(url) != nil
		return
	}
	if v.actions.newMDictView == nil {
		v.mdict.failed = true
		return
	}
	view, err := v.actions.newMDictView(url)
	if err != nil {
		v.mdict.failed = true
		return
	}
	view.Page().SetZoomFactor(v.mdictZoom())
	v.mdict.view = view
}

func (v *bubbleView) restoreMDict() {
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

func (v *bubbleView) renderMDict(c *ui.Context, p bubblePalette) {
	if v.mdict.failed {
		ui.Text(c, "无法显示词典网页，请检查系统 WebView").FontSize(12).TextColor(p.error)
		return
	}
	if v.mdict.view != nil {
		height := float32(min(max(v.maxHeight-280, 200), 400))
		ui.WebView(c, v.mdict.view).Height(height).Radius(8)
	}
}
