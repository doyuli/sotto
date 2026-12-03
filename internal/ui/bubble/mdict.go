package bubble

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/mdict"
	"sotto/internal/translate"
)

type mdictPreview struct {
	bookID      string
	view        *mygo.WebView
	loading     bool
	unsubscribe func()
	navigation  uint64
	pendingCopy *string // An empty completed copy reports that the page has no entry text.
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
	page := view.Page()
	page.SetZoomFactor(v.mdictZoom())
	v.mdict.view = view
	v.mdict.loading = true
	// A link click runs inside the WebView. Redraw the native toolbar when
	// navigation updates the browser history.
	redraw := view.Window().Invalidate
	offNavigate := page.OnDidNavigate(func(string) {
		v.mdict.navigation++
		v.mdict.pendingCopy = nil
		redraw()
	})
	finish := func() {
		v.finishMDictLoad(view)
		redraw()
	}
	offFinish := page.OnDidFinishLoad(finish)
	offFail := page.OnDidFailLoad(func(*mygo.LoadError) { finish() })
	v.mdict.unsubscribe = func() {
		offNavigate()
		offFinish()
		offFail()
	}
}

func (v *bubbleView) finishMDictLoad(view *mygo.WebView) {
	if v.mdict.view == view {
		v.mdict.loading = false
	}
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
	v.mdict.loading = false
	v.mdict.pendingCopy = nil
	if v.mdict.unsubscribe != nil {
		v.mdict.unsubscribe()
		v.mdict.unsubscribe = nil
	}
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
	if text := v.mdict.pendingCopy; text != nil {
		v.mdict.pendingCopy = nil
		if *text == "" {
			c.Toast("无法复制当前词条")
		} else {
			v.copyAndToast(c, *text, "已复制")
		}
	}
	if v.mdict.view != nil {
		height := float32(min(max(v.maxHeight-280, 200), 400))
		preview := ui.WebView(c, v.mdict.view).Height(height).Radius(8)
		if v.mdict.loading {
			// Keep the preview in place so the page can lay itself out while covered.
			preview.Children(func() {
				ui.Row(c).Absolute().Top(0).Left(0).Fill().Background(p.cardBody).Center().Gap(8).Children(func() {
					if !c.Preferences().ReduceMotion {
						ui.Spinner(c).Size(14, 14).TextColor(p.muted).Role(ui.RoleNone)
					}
					ui.Text(c, "正在加载词条…").FontSize(13).TextColor(p.muted)
				})
			})
		}
	} else if v.visible {
		ui.Text(c, hit.Text).Selectable().
			FontSize(float32(config.NormalizeBodyFontSize(v.settings.BodyFontSize))).
			LineHeight(1.65).TextColor(p.fg).SelectionColor(p.selection)
	}
}

func (v *bubbleView) copyMDict(c *ui.Context, hit *translate.MDictHit) {
	view := v.mdict.view
	var page *mygo.Page
	if view != nil {
		page = view.Page()
	}
	if page == nil || !page.CanGoBack() {
		v.copyAndToast(c, hit.Text, "已复制")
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
