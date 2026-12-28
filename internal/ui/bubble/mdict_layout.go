package bubble

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Leave an evaluation waiting for a DOM change so an idle preview needs no
// polling. Body metrics let short entries shrink below the loading placeholder.
const nextMDictLayout = `((previousHeight, followFragment) => new Promise(resolve => {
  const body = document.body;
  const events = new AbortController();
  const measure = () => {
    const rect = body.getBoundingClientRect();
    const top = rect.top + window.scrollY;
    const bottomMargin = parseFloat(getComputedStyle(body).marginBottom) || 0;
    const scrollbar = Math.max(0, window.innerHeight - document.documentElement.clientHeight);
    const height = Math.max(1, Math.ceil(top + Math.max(rect.height, body.scrollHeight) + bottomMargin + scrollbar));
    let target = window.sottoEntryAnchor;
    delete window.sottoEntryAnchor;
    let linkedEntry = false;
    if (!target && followFragment) {
      let id = new URLSearchParams(location.search).get('anchor');
      linkedEntry = Boolean(id);
      if (!id && location.hash) {
        id = location.hash.slice(1);
        try { id = decodeURIComponent(id); } catch (_) {}
      }
      if (id) target = document.getElementById(id) || document.getElementsByName(id)[0];
    }
    if (!target && height === previousHeight) return;
    observer.disconnect();
    events.abort();
    const anchor = target ? target.getBoundingClientRect().top + window.scrollY : -1;
    resolve([height, anchor, linkedEntry]);
  };
  const observer = new ResizeObserver(measure);
  observer.observe(body);
  window.addEventListener('resize', measure, {signal: events.signal});
  window.addEventListener('load', measure, {capture: true, signal: events.signal});
  window.addEventListener('sotto-entry-anchor', measure, {signal: events.signal});
  measure();
}))`

// Reject implausible viewport sizes from imported HTML before laying out a
// native surface. Normal entries can extend well beyond the window height.
const maxMDictHeight = 65536

type mdictScrollTarget struct {
	offset      float32
	keepVisible bool
}

func (v *bubbleView) navigateMDict(back bool) {
	p := &v.mdict
	if p.cancelLayout != nil {
		p.cancelLayout()
		p.cancelLayout = nil
	}
	if p.navigation != 0 {
		// Both bounds describe the same committed frame, even just after a wheel event.
		offset := v.viewport.Bounds().Y - v.mdictHost.Bounds().Y
		position := min(offset, 0)
		if last := len(p.positions) - 1; back && last >= 0 {
			position = p.positions[last]
			p.positions = p.positions[:last]
		} else if !back {
			p.positions = append(p.positions, offset)
		}
		p.afterLoad = &mdictScrollTarget{offset: position}
	}
	p.navigation++

	p.scrollTo = nil
}

func (v *bubbleView) watchMDictLayout(view *mygo.WebView, followFragment bool) {
	if v.mdict.view != view || v.mdict.cancelLayout != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	v.mdict.cancelLayout = cancel
	navigation := v.mdict.navigation
	page, window := view.Page(), view.Window()
	go func() {
		defer cancel()
		measurementCtx, stop := context.WithTimeout(ctx, 2*time.Second)
		defer stop()
		var previousHeight float64
		for ctx.Err() == nil {
			result, err := page.EvalContext(measurementCtx, fmt.Sprintf("%s(%g,%t)", nextMDictLayout, previousHeight, followFragment))
			values, ok := result.([]any)
			if err != nil || !ok || len(values) != 3 {
				if ctx.Err() == nil {
					window.Update(func() {
						if v.mdict.navigation == navigation {
							v.failMDictLoad(view)
						}
					})
				}
				return
			}
			height, _ := values[0].(float64)
			anchor, validAnchor := values[1].(float64)
			if !validAnchor {
				anchor = -1
			}
			linkedEntry, _ := values[2].(bool)
			window.Update(func() {
				v.applyMDictLayout(view, navigation, height, anchor, linkedEntry)
			})
			if height <= 0 || height > maxMDictHeight {
				return
			}
			previousHeight = height
			measurementCtx, followFragment = ctx, false
		}
	}()
}

func (v *bubbleView) applyMDictLayout(view ui.NativeWebView, navigation uint64, height, anchor float64, linkedEntry bool) {
	p := &v.mdict
	if p.view != view || p.navigation != navigation {
		return
	}
	if !(height > 0 && height <= maxMDictHeight) {
		// An entry with no safe layout cannot be read in the outer scroll.
		v.releaseMDict()
		v.mdict.failed = true
		v.publishPreview()
		return
	}
	if p.loading || p.height != height {
		p.height = height
		p.loading = false
		v.bodyHandle.Repaint()
		v.publishPreview()
	}
	if p.afterLoad != nil {
		p.scrollTo, p.afterLoad = p.afterLoad, nil
	}
	if anchor >= 0 && anchor <= height {
		p.scrollTo = &mdictScrollTarget{offset: float32(anchor * v.mdictZoom()), keepVisible: linkedEntry}
	}
	if p.scrollTo != nil {
		v.mdictHost.Repaint()
	}
}

// Use the committed box so a linked entry or fragment can scroll the same
// native container even when the new page reflows the rest of the bubble.
func (v *bubbleView) applyMDictScroll() bool {
	p := &v.mdict
	if p.view == nil {
		return false
	}
	host, viewport := v.mdictHost.Bounds(), v.viewport.Bounds()
	if host.H <= 0 || viewport.H <= 0 {
		return false
	}
	top := v.scroll.Y() + host.Y - viewport.Y
	target := p.scrollTo
	if target == nil {
		return false
	}
	p.scrollTo = nil
	y := top + target.offset
	if target.keepVisible && y >= v.scroll.Y() && y < v.scroll.Y()+viewport.H {
		return false
	}
	y = min(max(0, y), v.scroll.MaxY())
	if y == v.scroll.Y() {
		return false
	}
	v.scroll.ScrollTo(0, y)
	return true
}
