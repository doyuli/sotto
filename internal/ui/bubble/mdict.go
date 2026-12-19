package bubble

import (
	"context"
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/dictionary/mdict"
	"sotto/internal/translate"
)

type mdictPreview struct {
	opening     *mdict.Entry // Kept until the selected first hit opens or is dismissed.
	view        *mygo.WebView
	loading     bool
	holdHeight  bool // Preserve the viewport through the initial preview of a refreshed entry.
	failed      bool
	close       func()
	navigation  uint64
	pendingCopy *string // An empty completed copy reports that the page has no entry text.

	height       float64 // Measured in CSS pixels, independent of the bubble's reading size.
	top          float32 // Position of the preview in the bubble's scroll content.
	cancelLayout context.CancelFunc
	back         bool
	positions    []float32
	afterLoad    *mdictScrollTarget
	scrollTo     *mdictScrollTarget
}

func (v *bubbleView) showMDict(hit translate.MDictHit) {
	if !v.visible || v.expandedMDict != hit.ID || v.mdict.view != nil || v.actions.newMDictView == nil {
		return
	}
	address := mdict.EntryURL(hit.ID, hit.Word)
	var discard func()
	if v.mdict.opening != nil {
		address, discard = v.mdict.opening.PreparePreview()
		v.mdict.opening = nil
	}
	view, err := v.actions.newMDictView(address)
	if err != nil {
		if discard != nil {
			discard()
		}
		v.mdict.failed = true
		return
	}
	page := view.Page()
	page.SetZoomFactor(v.mdictZoom())
	v.mdict.failed = false
	v.mdict.view = view
	v.mdict.loading = true
	// A link click runs inside the WebView. Redraw the native toolbar when
	// navigation updates the browser history.
	window := view.Window()
	followFragment := true
	offNavigate := page.OnDidNavigate(func(string) {
		if v.mdict.view == view {
			followFragment = !v.mdict.back
			v.navigateMDict(v.mdict.back)
			v.mdict.back = false
			window.Invalidate()
		}
	})
	offFinish := page.OnDidFinishLoad(func() {
		v.watchMDictLayout(view, followFragment)
	})
	offFail := page.OnDidFailLoad(func(*mygo.LoadError) {
		// Leave the native load callback before destroying the failed preview.
		window.Update(func() { v.failMDictLoad(view) })
	})
	v.mdict.close = func() {
		if discard != nil {
			discard()
		}
		offNavigate()
		offFinish()
		offFail()
		view.Destroy()
	}
}

func (v *bubbleView) failMDictLoad(view *mygo.WebView) {
	// Only replace a failed opening page. A later link still has Back.
	if v.mdict.view == view && v.mdict.loading {
		v.releaseMDict()
		v.mdict.failed = true
		v.bumpContent()
	}
}

func (v *bubbleView) setMDictVisible(visible bool) {
	v.visible = visible
	if !visible && (v.mdict.view != nil || v.mdict.failed) {
		v.releaseMDict()
	}
	if v.expandedMDict != "" {
		v.bumpContent()
	}
}

func (v *bubbleView) releaseMDict() {
	if v.mdict.cancelLayout != nil {
		v.mdict.cancelLayout()
	}
	closeView := v.mdict.close
	v.mdict = mdictPreview{}
	if closeView != nil {
		closeView()
	}
}

func (v *bubbleView) selectMDict(id string) {
	v.releaseMDict()
	v.expandedMDict = id
}

func (v *bubbleView) mdictZoom() float64 {
	return float64(config.NormalizeBodyFontSize(v.settings.Appearance.BodyFontSize)) / config.DefaultBodyFontSize
}

func (v *bubbleView) renderMDict(c *ui.Context, p bubblePalette, hit *translate.MDictHit) {
	if text := v.mdict.pendingCopy; text != nil {
		v.mdict.pendingCopy = nil
		if *text == "" {
			c.Toast("无法复制当前词条")
		} else {
			v.copyAndToast(c, *text, "已复制")
		}
	}
	if !v.visible {
		return
	}
	if v.mdict.failed || v.mdict.view == nil && v.actions.newMDictView == nil {
		if hit.Definition == "" {
			ui.Text(c, "此词条没有纯文本释义").FontSize(13).TextColor(p.muted)
		} else {
			ui.Text(c, hit.Definition).Selectable().
				FontSize(float32(config.NormalizeBodyFontSize(v.settings.Appearance.BodyFontSize))).
				LineHeight(design.BubbleResultLineHeight).TextColor(p.fg).SelectionColor(p.selection)
		}
		if v.mdict.failed {
			ui.Text(c, "原版加载失败，请重试").FontSize(12).TextColor(p.muted)
		}
		return
	}

	height := float32(math.Ceil(v.mdict.height * v.mdictZoom()))
	if height == 0 {
		height = 96
	}
	host := ui.Box(c.Key("mdict-preview")).Height(height).Shrink(0).Radius(8).Clip().Bind(&v.mdictHost)
	if host.InView() && v.mdict.view == nil {
		v.showMDict(*hit)
		if v.mdict.failed {
			v.bumpContent()
			c.Services().Invalidate()
			return
		}
	}
	host.Children(func() {
		if v.mdict.view == nil {
			renderMDictLoading(c, p)
			return
		}
		preview := ui.WebView(c, v.mdict.view).Fill().Radius(8)
		if v.mdict.loading {
			preview.Children(func() { renderMDictLoading(c, p) })
		}
	})
}

func renderMDictLoading(c *ui.Context, p bubblePalette) {
	ui.Row(c).Absolute().Top(0).Left(0).Fill().Background(p.cardBody).Center().Gap(8).Children(func() {
		if !c.Preferences().ReduceMotion {
			ui.Spinner(c).Size(14, 14).TextColor(p.muted).Role(ui.RoleNone)
		}
		ui.Text(c, "正在加载词条…").FontSize(13).TextColor(p.muted)
	})
}

func (v *bubbleView) renderMDictTools(c *ui.Context, p bubblePalette, hit *translate.MDictHit, ready bool) {
	ui.Row(c).Margin(0, -5, 0, -5).AlignItems(ui.Center).Gap(6).Children(func() {
		renderCopyButton(c.Key("copy"), p, "复制 "+hit.Title+" 词条", "复制词条", ready, func() {
			v.copyMDict(c, hit)
		})
		if ready && v.mdict.failed {
			ui.Spacer(c)
			v.renderLinkButton(c.Key("retry"), p, "重试原版", func() {
				v.mdict.failed = false
				v.bumpContent()
			})
		}
	})
}

func (v *bubbleView) copyMDict(c *ui.Context, hit *translate.MDictHit) {
	view := v.mdict.view
	var page *mygo.Page
	if view != nil {
		page = view.Page()
	}
	if page == nil || !page.CanGoBack() {
		v.copyAndToast(c, hit.CopyText(), "已复制")
		return
	}
	if page.IsLoading() {
		return
	}
	navigation := v.mdict.navigation
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		result, _ := page.EvalContext(ctx, `(() => {
  const word = new URLSearchParams(location.search).get('word');
  const entries = document.querySelectorAll('section[data-sotto-entry]');
  const body = Array.from(entries, entry => entry.innerText).join('\n\n').trim();
  return word && body ? word + '\n\n' + body : '';
})()`)
		text, _ := result.(string)
		view.Window().Update(func() {
			if v.mdict.view != view || v.mdict.navigation != navigation || page.IsLoading() {
				return
			}
			v.mdict.pendingCopy = &text
		})
	}()
}
