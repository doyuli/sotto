package bubble

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"sotto/internal/mdict"
	"sotto/internal/translate"
)

// renderMDict shows the imported dictionary record in an untrusted WebView.
// The view is created only after a lookup hits, so bubbles without a
// dictionary result never start WebView2 or WKWebView.
func (v *bubbleView) renderMDict(c *ui.Context, p bubblePalette, entry *translate.MDictEntry) {
	word := strings.TrimSpace(entry.Word)
	if word == "" {
		return
	}
	if word != v.mdictAttempt {
		v.mdictAttempt = word
		v.mdictWord = ""
		v.mdictErr = ""
		if v.mdictView == nil {
			if v.actions.newMDictView == nil {
				v.mdictErr = "当前环境不支持显示离线词典"
			} else if view, err := v.actions.newMDictView(); err != nil {
				v.mdictErr = "无法显示离线词典内容"
			} else {
				v.mdictView = view
			}
		}
		if v.mdictView != nil {
			if err := v.mdictView.Page().LoadURL(mdict.EntryURL(word)); err != nil {
				v.mdictErr = "无法加载词典页面"
			} else {
				v.mdictWord = word
			}
		}
	}
	if v.mdictView != nil && v.mdictWord == word && v.mdictErr == "" {
		height := float32(min(max(v.maxHeight-280, 220), 420))
		ui.WebView(c, v.mdictView).Height(height).Radius(8)
		return
	}
	message := v.mdictErr
	if message == "" {
		message = "正在加载词典…"
	}
	ui.Text(c, message).FontSize(12).TextColor(p.muted)
}
