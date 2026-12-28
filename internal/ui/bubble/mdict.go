package bubble

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/dictionary/mdict"
	"sotto/internal/translate"
)

type mdictPreview struct {
	opening    *mdict.Entry // Kept until the selected first hit opens or is dismissed.
	view       ui.NativeWebView
	page       *mygo.Page
	loading    bool
	holdHeight bool // Preserve the viewport through the initial preview of a refreshed entry.
	failed     bool
	close      func()
	navigation uint64

	height       float64 // Measured in CSS pixels, independent of the bubble's reading size.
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
	v.mdict.view, v.mdict.page = view, page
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
			v.ui.back.Set(page.CanGoBack())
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

func (v *bubbleView) failMDictLoad(view ui.NativeWebView) {
	// Only replace a failed opening page. A later link still has Back.
	if v.mdict.view == view && v.mdict.loading {
		v.releaseMDict()
		v.mdict.failed = true
		v.publishPreview()
	}
}

func (v *bubbleView) setMDictVisible(visible bool) {
	v.visible = visible
	if !visible && (v.mdict.view != nil || v.mdict.failed) {
		v.releaseMDict()
	}
	v.publishPreview()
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

func (v *bubbleView) renderMDict(p bubblePalette, hit *translate.MDictHit) {
	c := ui.Current()
	preview := v.ui.preview
	ui.Show(func() bool { return preview.Get().visible }, func() {
		ui.Show(func() bool { return preview.Get().failed || preview.Get().view == nil && v.actions.newMDictView == nil }, func() {
			if hit.Definition == "" {
				ui.Text("此词条没有纯文本释义").Style(s.FontSize(13), s.TextColor(p.muted))
			} else {
				ui.Text(hit.Definition).Selectable().Style(s.FontSize(v.ui.fontSize), s.LineHeight(design.BubbleResultLineHeight), s.TextColor(p.fg), s.SelectionColor(p.selection))
			}
			ui.Show(func() bool { return preview.Get().failed }, func() { ui.Text("原版加载失败，请重试").Style(s.FontSize(12), s.TextColor(p.muted)) })
		}, func() {
			host := ui.Box().Style(s.Height(func() float32 { return preview.Get().height }), s.NoShrink(true), s.Radius(8), s.Overflow(s.Clip)).Ref(&v.mdictHost)
			inView := host.InView(ui.InViewOptions{})
			ui.Watch(inView.Get, func(shown, _ bool) {
				if shown && v.mdict.view == nil && !v.mdict.failed && v.expandedMDict == hit.ID {
					v.showMDict(*hit)
					v.publishPreview()
				}
			})
			host.Children(func() {
				ui.DynamicOn(func() ui.NativeWebView {
					if preview.Get().loading {
						return nil
					}
					return preview.Get().view
				}, func(view ui.NativeWebView) {
					if view == nil {
						renderMDictLoading(p)
						return
					}
					ui.WebView(view).Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(8))
				})
			})
			ui.AfterFrame(func() {
				if v.mdict.scrollTo != nil {
					// TrackScroll publishes the new range after AfterFrame.
					view, navigation := v.mdict.view, v.mdict.navigation
					c.Post(func() {
						if v.mdict.view == view && v.mdict.navigation == navigation {
							v.applyMDictScroll()
						}
					})

				}
			})
		})
	})
}

func renderMDictLoading(p bubblePalette) {
	c := ui.Current()
	ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill), s.Background(p.cardBody), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
		ui.Show(func() bool { return !c.Preferences().ReduceMotion }, func() {
			ui.Spinner().Style(s.Width(14), s.Height(14), s.TextColor(p.muted)).Role(ui.RoleNone)
		})
		ui.Text("正在加载词条…").Style(s.FontSize(13), s.TextColor(p.muted))
	})
}

func (v *bubbleView) renderMDictTools(p bubblePalette, hit *translate.MDictHit, ready bool) {
	ui.Row().Style(s.Margin(0, -5, 0, -5), s.Align(s.Center), s.Gap(6)).Children(func() {
		renderCopyButton(p, "复制 "+hit.Title+" 词条", "复制词条", ready, func() {
			v.copyMDict(hit)
		})
		ui.Show(func() bool { return ready && v.ui.preview.Get().failed }, func() {
			ui.Spacer()
			v.renderLinkButton(p, "重试原版", func() {
				v.mdict.failed = false
				v.publishPreview()
			})
		})
	})
}

func (v *bubbleView) copyMDict(hit *translate.MDictHit) {
	view := v.mdict.view
	page := v.mdict.page
	if page == nil || !page.CanGoBack() {
		v.copyAndToast(hit.CopyText(), "已复制")
		return
	}
	if page.IsLoading() {
		return
	}
	navigation := v.mdict.navigation
	c := ui.Current()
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
		c.Post(func() {
			if v.mdict.view != view || v.mdict.navigation != navigation || page.IsLoading() {
				return
			}
			if text == "" {
				c.Toast("无法复制当前词条")
			} else {
				v.copyAndToast(text, "已复制")
			}
		})
	}()
}
