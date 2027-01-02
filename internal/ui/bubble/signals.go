package bubble

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/translate"
	"sotto/internal/ui/shared"
)

type headerState struct {
	hint                string
	pinned, recognizing bool
}
type bannerState struct {
	status, phase, trigger string
	dirty, header          bool
}
type languageState struct {
	source, target, detected, resolved string
	recognizing                        bool
}
type composerActions struct {
	hasText, canClear, draft bool
}
type previewState struct {
	view                     ui.NativeWebView
	visible, loading, failed bool
	height                   float32
}
type textCardKey struct {
	plain   bool
	request string
}
type cardLayout struct {
	textKey textCardKey
	// A running text stream keeps the same structure across all chunks.
	// Completed results carry their immutable payload for copy and speech.
	result                                               *bubbleCard
	streaming, collapsed, manualDisabled, replace, dirty bool
	name, target, expanded                               string
	mode                                                 config.PromptMode
	fontSize                                             int
	formats                                              string
}
type serviceView struct {
	layout *ui.Signal[cardLayout]
	text   *ui.Signal[string]
}

type bubbleSignals struct {
	session     *ui.Signal[string]
	header      *ui.Signal[headerState]
	banner      *ui.Signal[bannerState]
	languages   *ui.Signal[languageState]
	actions     *ui.Signal[composerActions]
	fontSize    *ui.Signal[float32]
	maxHeight   *ui.Signal[float64]
	speechError *ui.Signal[*string]
	services    *ui.Signal[[]string]
	service     map[string]*serviceView
	empty       *ui.Signal[string]
	preview     *ui.Signal[previewState]
	back        *ui.Signal[bool]
}

func newBubbleSignals(cfg config.Settings) bubbleSignals {
	return bubbleSignals{
		session: ui.NewSignal(""),
		header:  ui.NewSignal(headerState{}), banner: ui.NewSignal(bannerState{}),
		languages: ui.NewSignal(languageState{}), actions: ui.NewSignal(composerActions{}),
		fontSize: ui.NewSignal(float32(config.NormalizeBodyFontSize(cfg.Appearance.BodyFontSize))), maxHeight: ui.NewSignal(float64(bubbleMaxHeight)),
		speechError: ui.NewSignal[*string](nil),
		services:    ui.NewSignalFunc([]string(nil), slices.Equal[[]string]), service: make(map[string]*serviceView),
		empty: ui.NewSignal(""), preview: ui.NewSignal(previewState{}), back: ui.NewSignal(false),
	}
}

func (v *bubbleView) publishComposer() {
	u := &v.ui
	text := v.composerText.Peek()
	status := v.statusMessage()
	hint := ""
	if v.editHintInHeader() {
		hint = status
	}
	u.header.Set(headerState{hint, v.pinned, v.isRecognizing()})
	u.banner.Set(bannerState{status, v.phase, v.trigger, v.isDirty(), hint != ""})
	u.actions.Set(composerActions{
		hasText:  strings.TrimSpace(text) != "",
		canClear: text != "" && !v.isRecognizing(),
		draft:    text != v.submittedText,
	})
}

func (v *bubbleView) publish() {
	u := &v.ui
	u.session.Set(v.sessionID)
	v.publishComposer()
	u.languages.Set(languageState{v.sourceLang, v.targetLang, v.detected, v.autoTargetLang, v.isRecognizing()})
	u.fontSize.Set(float32(config.NormalizeBodyFontSize(v.settings.Appearance.BodyFontSize)))
	u.maxHeight.Set(v.maxHeight)
	if v.pendingScrollTop {
		v.pendingScrollTop = false
		v.scroll.ScrollTo(0, 0)
		v.readingScroll = 0
		v.bodyScrollbar.reset()
	}
	if v.pendingFocus && v.context != nil {
		v.pendingFocus = false
		v.composerHandle.Focus()
	}
	v.publishServices()
	v.publishPreview()
}

func (v *bubbleView) publishServices() {
	u := &v.ui
	showing := v.showingServices()
	message := ""
	if len(showing) == 0 && v.phase == "" && v.submittedText != "" {
		enabled := v.enabledServices()
		if len(enabled) == 0 {
			message = "没有可用的翻译服务"
		} else if slices.ContainsFunc(enabled, func(id string) bool { card := v.cards[id]; return card != nil && card.skippedDirection }) {
			message = translate.NoSupportedDirection
		}
	}
	u.empty.Set(message)
	if previous := u.services.Peek(); !slices.Equal(previous, showing) {
		for _, id := range previous {
			if !slices.Contains(showing, id) {
				row := u.service[id]
				row.text.Set("")
				row.layout.Set(cardLayout{})
			}
		}
	}
	var formats string
	if len(showing) > 0 && v.resultTargetLang() == "en" {
		formats = strings.Join(v.settings.Translation.CopyFormats, "\x00")
	}
	for _, id := range showing {
		v.publishCard(id, formats)
	}
	u.services.Set(showing)
}

// Text has its own binding. A chunk neither remounts the selectable text
// nor changes the list's item identity or the other services' callbacks.
func (v *bubbleView) publishCard(id, formats string) {
	c := v.cards[id]
	row := v.ui.service[id]
	if row == nil {
		row = &serviceView{ui.NewSignal(cardLayout{}), ui.NewSignal("")}
		v.ui.service[id] = row
	}
	row.text.Set(c.Text)
	l := cardLayout{result: c, collapsed: v.collapsed[id], name: shared.ServiceDisplayName(v.settings.Services, id), mode: c.Mode}
	if c.Dictionary == nil && len(c.MDict) == 0 && c.Text != "" {
		l.textKey = textCardKey{plain: true, request: cmp.Or(v.serviceReqIDs[id], v.reqID)}
		if c.Streaming {
			l.streaming = true
			l.result = nil
		}
	}
	if c.Waiting {
		l.mode = v.settings.Services.PromptFor(id).Mode
		l.manualDisabled = v.runServices == nil || v.isDirty()
	}
	if c.deniedOrigin != "" || c.Waiting {
		l.dirty = v.isDirty()
	}
	if len(c.MDict) > 0 {
		l.expanded = v.expandedMDict
	}
	if c.Dictionary != nil {
		l.fontSize = v.settings.Appearance.BodyFontSize
	}
	if !c.Streaming && !c.Loading && !c.Waiting {
		l.replace = v.canReplaceOriginal()
		l.target = v.resultTargetLang()
		l.formats = formats
	}
	row.layout.Set(l)
}

func (v *bubbleView) publishPreview() {
	p := &v.mdict
	height := float32(math.Ceil(p.height * v.mdictZoom()))
	if height == 0 {
		height = 96
	}
	v.ui.preview.Set(previewState{p.view, v.visible, p.loading, p.failed, height})
	if p.view == nil {
		v.ui.back.Set(false)
	}
}

func (v *bubbleView) measure() {
	hdr, body := v.headerHandle.Bounds(), v.bodyHandle.Bounds()
	if body.H <= 0 {
		return
	}
	total := float64(hdr.H + body.H)
	hasResult := false
	if !v.measuredResult {
		for _, id := range v.ui.services.Peek() {
			card := v.cards[id]
			if len(card.MDict) > 0 {
				hasResult = v.visible && v.expandedMDict != ""
			} else {
				hasResult = card.Text != "" && !v.collapsed[id]
			}
			if hasResult {
				break
			}
		}
	}
	hold := len(v.refreshRuns) > 0 || v.mdict.holdHeight && v.mdict.loading
	animate := v.animateHeight
	v.animateHeight = false
	if total == v.lastMeasuredH && v.maxHeight == v.lastMeasuredLimit && hold == v.lastMeasuredHold && !hasResult {
		return
	}
	v.measuredResult = v.measuredResult || hasResult
	v.lastMeasuredH, v.lastMeasuredLimit, v.lastMeasuredHold = total, v.maxHeight, hold
	if v.actions.onHeightMeasured != nil {
		v.actions.onHeightMeasured(bubbleHeightMeasurement{height: total, animate: animate, firstResult: hasResult, holdHeight: hold})
	}
}
