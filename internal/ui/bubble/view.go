package bubble

import (
	"cmp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/design"
	"sotto/internal/languages"
	"sotto/internal/naming"
	"sotto/internal/translate"
	"sotto/internal/ui/shared"
	"sotto/internal/usermessage"
	"sotto/resources"
)

var (
	settingsSVG    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.38a2 2 0 0 0-.73-2.73l-.15-.09a2 2 0 0 1-1-1.74v-.51a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/></svg>`))
	brandBubbleSVG = ui.MustParseSVG(resources.BubbleMarkShape)
	brandLetterSVG = ui.MustParseSVG(resources.BubbleMarkLetter)
	pinOutlineSVG  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M12 17v5M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V6h1a2 2 0 0 0 0-4H8a2 2 0 0 0 0 4h1z" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	pinFilledSVG   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M12 17v5M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V6h1a2 2 0 0 0 0-4H8a2 2 0 0 0 0 4h1z" fill="currentColor" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	retranslateSVG = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M21 11a9 9 0 1 0-2.7 7.5M21 4v7h-7" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="2"/></svg>`))
	submitSVG      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M12 20V4m-7 7 7-7 7 7" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	swapSVG        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="m16 3 4 4-4 4M20 7H4M8 21l-4-4 4-4M4 17h16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	directionSVG   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M5 12h14m-7-7 7 7-7 7" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	chevronLeftSVG = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="m15 18-6-6 6-6" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	entryBackSVG   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="m10 5-5 5 5 5M5 10h9a5 5 0 0 1 0 10h-3" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
)

// bubblePalette mirrors the Sotto bubble tokens in DESIGN.md so the
// native bubble preserves the neutral surface ladder and blue accent across themes.
type bubblePalette struct {
	panel      s.Color
	control    s.Color
	pill       s.Color
	hover      s.Color
	cardBody   s.Color
	fg         s.Color
	muted      s.Color
	icon       s.Color
	iconStrong s.Color
	accent     s.Color
	accentText s.Color
	error      s.Color
	selection  s.Color
	theme      *ui.Theme
}

var lightBubblePalette = func() bubblePalette {
	p := bubblePalette{
		panel:      s.Hex(design.BubblePanelLight),
		control:    s.Hex("#f3f4f6"),
		pill:       s.Hex("#e8eaed"),
		hover:      s.Hex("#eef0f3"),
		cardBody:   s.Hex(design.BubbleCardLight),
		fg:         s.Hex("#18191b"),
		muted:      s.Hex("#6b7280"),
		icon:       s.Hex("#5b616e"),
		iconStrong: s.Hex("#18191b"),
		accent:     s.Hex(design.AccentLight),
		accentText: s.Hex(design.AccentTextLight),
		error:      s.Hex(design.ErrorLight),
		selection:  s.Hex(design.SelectionLight).Alpha(0.16),
	}
	t := ui.LightTheme()
	t.Background = p.panel
	t.Surface = p.control
	t.SurfaceHover = p.hover
	t.SurfacePressed = p.pill
	t.Border = p.pill
	t.Text = p.fg
	t.TextMuted = p.muted
	t.Accent = p.accent
	t.AccentText = s.Hex(design.OnAccentLight)
	t.Scrollbar = s.Hex(design.ScrollbarLight)
	t.ScrollbarWidth = design.ScrollbarWidth
	t.Danger = p.error
	p.theme = t
	return p
}()

var darkBubblePalette = func() bubblePalette {
	p := bubblePalette{
		panel:      s.Hex(design.BubblePanelDark),
		control:    s.Hex("#2b2d31"),
		pill:       s.Hex("#35373c"),
		hover:      s.Hex("#323439"),
		cardBody:   s.Hex(design.BubbleCardDark),
		fg:         s.Hex("#f1f3f5"),
		muted:      s.Hex("#9aa0a6"),
		icon:       s.Hex("#aeb4bc"),
		iconStrong: s.Hex("#f1f3f5"),
		accent:     s.Hex(design.AccentDark),
		accentText: s.Hex(design.AccentTextDark),
		error:      s.Hex(design.ErrorDark),
		selection:  s.Hex(design.SelectionDark).Alpha(0.26),
	}
	t := ui.DarkTheme()
	t.Background = p.panel
	t.Surface = p.control
	t.SurfaceHover = p.hover
	t.SurfacePressed = p.pill
	t.Border = p.pill
	t.Text = p.fg
	t.TextMuted = p.muted
	t.Accent = p.accent
	t.AccentText = s.Hex(design.OnAccentDark)
	t.Scrollbar = s.Hex(design.ScrollbarDark)
	t.ScrollbarWidth = design.ScrollbarWidth
	t.Danger = p.error
	p.theme = t
	return p
}()

func paletteForTheme(t *ui.Theme) bubblePalette {
	if t != nil && t.Dark {
		return darkBubblePalette
	}
	return lightBubblePalette
}

func bubbleDetectedName(code string) string {
	switch code {
	case "", "auto", "latin", "unknown":
		return "自动检测"
	case "zh":
		return shared.LanguageName("zh-HANS")
	default:
		return shared.LanguageName(code)
	}
}

// bubbleViewActions wires native bubble UI events back into the manager and OS
// integration hooks. Keeping callbacks explicit allows headless ui.NewTester tests.
type bubbleViewActions struct {
	run                 func(req RunReq)
	cancel              func(sessionID string, revision int64)
	setPinned           func(sessionID string, showID int64, pinned bool) bool
	close               func(sessionID string, showID, revision int64) bool
	startOCR            func(trigger string)
	openSettings        func()
	openServiceSettings func()
	adjustBodyFontSize  func(int)
	newMDictView        func(url string) (*mygo.WebView, error)
	// Completion callbacks run on the UI thread after background work.
	replaceText        func(sessionID string, showID int64, text string)
	discardReplacement func(sessionID string, showID int64)
	copyText           func(text string) error
	playAudio          func(url string, onDone func(error)) func()
	speakText          func(text, lang string, waiting func(bool), onDone func(error)) func()
	onHeightMeasured   func(bubbleHeightMeasurement)
	heightFrame        func(ui.Frame) bool
}

type bubbleHeightMeasurement struct {
	height      float64
	animate     bool
	firstResult bool
	holdHeight  bool
}

type bubbleCard struct {
	deniedOrigin     string
	skippedDirection bool
	speechLang       string
	Mode             config.PromptMode
	Dictionary       *translate.DictionaryEntry
	MDict            []translate.MDictHit
	Waiting          bool // manual service without a request
	Loading          bool
	Streaming        bool
	Text             string
	Err              string
}

// bubbleView owns the native UI state for one bubble window on the UI thread.
type bubbleView struct {
	visible       bool
	expandedMDict string
	mdict         mdictPreview
	id            int64
	generation    int64
	sessionID     string
	showID        int64
	stateRevision int64
	revision      int64
	reqID         string
	trigger       string
	phase         string
	message       string
	pinned        bool
	maxHeight     float64

	settings       config.Settings
	sourceLang     string
	targetLang     string
	autoTargetLang string // resolved target of the current automatic translation
	detected       string
	submittedText  string
	composerText   *ui.Signal[string]
	ui             bubbleSignals
	context        *ui.Context
	heightLoop     *ui.FrameLoop
	retryService   string
	refreshRuns    map[string]string // service (empty for a full run) to request ID
	runServices    map[string]bool
	serviceReqIDs  map[string]string
	cards          map[string]*bubbleCard
	collapsed      map[string]bool

	viewport       ui.Element
	headerHandle   ui.Element
	bodyHandle     ui.Element
	composerHandle ui.Element
	mdictHost      ui.Element
	scroll         *ui.ScrollState
	composerLines  ui.Reader[ui.TextLines]
	readingScroll  shared.ScrollProgress
	bodyScrollbar  bubbleScrollbar
	inputScrollbar bubbleScrollbar

	pendingFocus     bool
	pendingScrollTop bool

	animateHeight  bool
	measuredResult bool

	lastMeasuredH     float64
	lastMeasuredLimit float64
	lastMeasuredHold  bool
	reduceMotion      bool

	playback shared.Playback

	replacementSource string

	actions bubbleViewActions
}

func newBubbleView(id int64, cfg config.Settings, actions bubbleViewActions) *bubbleView {
	v := &bubbleView{
		ui: newBubbleSignals(cfg), composerText: ui.NewSignal(""), scroll: ui.NewScrollState(),
		id:            id,
		maxHeight:     bubbleMaxHeight,
		settings:      cfg,
		sourceLang:    "auto",
		targetLang:    cmp.Or(cfg.Translation.TargetLanguage, config.DefaultTargetLanguage),
		serviceReqIDs: make(map[string]string),
		cards:         make(map[string]*bubbleCard),
		collapsed:     make(map[string]bool),
		actions:       actions,
		playback:      shared.NewPlayback(nil),
	}
	return v
}

func (v *bubbleView) applyState(st BubbleState, focus bool) {
	if v.sessionID != "" && (st.Generation < v.generation ||
		(st.SessionID == v.sessionID && (st.Revision < v.stateRevision || st.ShowID < v.showID))) {
		return
	}
	v.stopPlayback()
	samePresentation := st.SessionID == v.sessionID && st.ShowID == v.showID
	if !samePresentation {
		// A hidden window can retain the last draft's editor focus. Clear it
		// before loading new text so stray keystrokes cannot edit a result.
		if !focus && v.context != nil {
			v.context.Blur()
		}
		v.collapsed = make(map[string]bool)
	}
	v.selectMDict("")
	v.generation = st.Generation
	v.sessionID = st.SessionID
	v.showID = st.ShowID
	v.stateRevision = st.Revision
	if st.MaxHeight > 0 {
		v.maxHeight = st.MaxHeight
	}

	v.trigger = st.Trigger
	v.phase = st.Phase
	v.message = st.Message
	v.pinned = st.Pinned
	// Translation work may finish with a settings snapshot from before a zoom.
	st.Settings.Appearance.BodyFontSize = v.settings.Appearance.BodyFontSize
	v.settings = st.Settings

	v.reqID = st.ReqID
	v.runServices = nil
	v.detected = ""
	v.revision = max(0, st.Revision)
	v.submittedText = st.Text
	if st.Trigger == TriggerOCRText {
		v.submittedText = ""
	}
	v.composerText.Set(st.Text)
	v.replacementSource = ""
	if st.CanReplace {
		v.replacementSource = st.Text
	}
	v.retryService = ""
	v.refreshRuns = nil
	v.autoTargetLang = ""
	v.sourceLang = cmp.Or(st.SourceLang, "auto")
	v.targetLang = cmp.Or(st.TargetLang, st.Settings.Translation.TargetLanguage, config.DefaultTargetLanguage)

	v.cards = make(map[string]*bubbleCard)
	v.serviceReqIDs = make(map[string]string)
	if st.ReqID != "" && v.submittedText != "" {
		// The app may flip the saved target after inspecting the selection.
		v.prepareCards(st.ReqID, "")
	}

	// OCR can finish before the first frame consumes the initial focus request.
	v.pendingFocus = focus || st.Trigger == "input" || (samePresentation && v.pendingFocus)
	v.pendingScrollTop = true

	v.composerHandle.ScrollTo(0, 0)
	v.inputScrollbar.reset()
	v.lastMeasuredH = 0
	v.animateHeight = false
	v.measuredResult = false
	v.publish()
}

func (v *bubbleView) onPresented(msg BubblePresentedMsg) {
	if msg.SessionID != v.sessionID || msg.ShowID < v.showID {
		return
	}
	if msg.ShowID != v.showID {
		v.collapsed = make(map[string]bool)
		v.animateHeight = false
	}
	v.showID = msg.ShowID
	if msg.Revision > v.revision {
		v.stopRenderedRun(msg.Revision)
	}
	if msg.Focus {
		v.pendingFocus = true
	}
	v.publish()
}

func (v *bubbleView) onStopped(msg RunStoppedMsg) {
	if msg.SessionID != v.sessionID || msg.ShowID < v.showID {
		return
	}
	v.stopPlayback()
	if msg.ShowID > v.showID {
		v.showID = msg.ShowID
	}
	v.replacementSource = ""
	v.selectMDict("")
	if card := v.cards["dictionary"]; card != nil && len(card.MDict) > 0 {
		delete(v.cards, "dictionary")
	}
	// Dismissal ends this entire presentation. A submission can still be
	// waiting for its worker to register the editor's revision, and a
	// queued capture can still carry the initial revision of -1.
	v.stopRenderedRun(max(v.revision, msg.Revision))
	v.publish()
}

func (v *bubbleView) stopRenderedRun(nextRevision int64) {
	v.revision = nextRevision
	v.stateRevision = nextRevision
	v.reqID = ""
	v.retryService = ""
	v.refreshRuns = nil
	v.serviceReqIDs = make(map[string]string)
	for service, old := range v.cards {
		if old.Loading || old.Streaming {
			card := *old
			card.Loading = false
			card.Streaming = false
			if card.Err == "" {
				card.Err = "已取消，请重试"
			}
			v.cards[service] = &card
		}
	}
}

func (v *bubbleView) applyMeta(meta RunMetaMsg) {
	if meta.ReqID != v.reqID {
		for svc, reqID := range v.serviceReqIDs {
			if reqID != meta.ReqID || slices.Contains(meta.Services, svc) {
				continue
			}
			if slices.Contains(meta.Skipped, svc) {
				v.cards[svc] = &bubbleCard{skippedDirection: true}
			} else {
				v.cards[svc] = &bubbleCard{Err: "该服务当前不可用，请检查设置"}
			}
		}
		v.publish()
		return
	}
	if meta.SourceLang != "" {
		v.sourceLang = meta.SourceLang
	}
	if meta.TargetLang != "" {
		if v.targetLang == "auto" {
			v.autoTargetLang = meta.TargetLang
		} else {
			v.targetLang = meta.TargetLang
		}
	}
	if meta.InputError != "" {
		v.phase, v.message = "error", meta.InputError
	}
	if v.retryService == "" {
		v.runServices = make(map[string]bool, len(meta.Services)+len(meta.Manual))
		for _, svc := range meta.Services {
			v.runServices[svc] = true
			v.serviceReqIDs[svc] = meta.ReqID
			if card := v.cards[svc]; card == nil || card.Waiting {
				v.setPendingCard(svc)
			}
		}
		for _, svc := range meta.Skipped {
			v.runServices[svc] = true
			v.cards[svc] = &bubbleCard{skippedDirection: true}
		}
		for _, svc := range meta.Manual {
			v.runServices[svc] = true
			v.setManualCard(svc)
		}
		for svc := range v.cards {
			if !v.runServices[svc] {
				delete(v.cards, svc)
			}
		}
	} else if !slices.Contains(meta.Services, v.retryService) {
		v.cards[v.retryService] = &bubbleCard{Err: "该服务当前不可用，请检查设置"}
	}
	v.publish()
}

func (v *bubbleView) applyResult(msg TranslationUpdateMsg) {
	expected := v.reqID
	if id, ok := v.serviceReqIDs[msg.Service]; ok {
		expected = id
	}
	if msg.ReqID != expected {
		return
	}
	detected := v.detected
	if v.sourceLang == "auto" && msg.DetectedLang != "" &&
		msg.DetectedLang != "latin" && msg.DetectedLang != "unknown" {
		if v.detected == "" {
			v.detected = msg.DetectedLang
		}
	}
	if msg.SkippedDirection {
		v.cards[msg.Service] = &bubbleCard{skippedDirection: true}
		v.publish()
		return
	}
	prev := v.cards[msg.Service]
	card := &bubbleCard{Mode: msg.Mode, Text: msg.Text, Streaming: msg.Streaming, Dictionary: msg.Dictionary}
	if msg.MDict != nil {
		card.MDict = msg.MDict.Hits
	}
	if !msg.Streaming && msg.Err != "" {
		card.Err = msg.Err
		card.deniedOrigin = msg.DeniedOrigin
		if card.Text == "" && len(card.MDict) == 0 && prev != nil {
			card.Text = prev.Text
			card.Dictionary = prev.Dictionary
			card.MDict = prev.MDict
		}
	}
	if !msg.Streaming && msg.Err == "" {
		card.speechLang = shared.ResultLanguage(card.Mode, v.sourceLang, v.resultTargetLang(), card.Text)
	}
	v.cards[msg.Service] = card
	// Most chunks change only the text of one mounted service.
	if row := v.ui.service[msg.Service]; row != nil && detected == v.detected && card.Streaming && card.Dictionary == nil && msg.MDict == nil && card.Text != "" {
		if layout := row.layout.Peek(); layout.streaming && layout.mode == card.Mode {
			row.text.Set(card.Text)
			return
		}
	}
	defer v.publish()
	if msg.MDict != nil && len(card.MDict) > 0 && slices.Contains(v.enabledServices(), "dictionary") {
		v.selectMDict(card.MDict[0].ID)
		v.mdict.opening = msg.MDict.Opening
		v.mdict.holdHeight = msg.ReqID != "" &&
			(v.refreshRuns[""] == msg.ReqID || v.refreshRuns[msg.Service] == msg.ReqID)
	}
}

func (v *bubbleView) ApplySettings(s config.Settings) {
	fontChanged := v.settings.Appearance.BodyFontSize != s.Appearance.BodyFontSize
	if fontChanged {
		v.readingScroll.Capture(v.scroll)
	}
	v.settings = s
	if !s.Services.IsEnabled("dictionary") {
		v.selectMDict("")
	} else if fontChanged && v.mdict.page != nil {
		v.mdict.page.SetZoomFactor(v.mdictZoom())
	}
	v.publish()
}

func (v *bubbleView) setMaxHeight(limit float64) {
	if limit > 0 {
		v.maxHeight = limit
		v.publish()
	}
}

func (v *bubbleView) isRecognizing() bool {
	return v.phase == "recognizing"
}

func (v *bubbleView) isDirty() bool {
	return v.submittedText != "" && v.composerText.Peek() != v.submittedText
}

func (v *bubbleView) isScreenshot() bool {
	return v.trigger == "ocr" || v.trigger == TriggerOCRText
}

func (v *bubbleView) isOCRDraft() bool {
	return v.trigger == TriggerOCRText && v.submittedText == ""
}

func (v *bubbleView) editHintInHeader() bool {
	return v.isDirty() && !v.isRecognizing() && v.message == "" && !v.isScreenshot()
}

func (v *bubbleView) statusMessage() string {
	if v.isRecognizing() {
		return "正在识别文字…"
	}
	if v.isDirty() {
		return "原文已修改，按 Enter 重新翻译"
	}
	if v.message != "" {
		return v.message
	}
	if v.isOCRDraft() {
		if strings.TrimSpace(v.composerText.Peek()) == "" {
			return "可重新框选或输入文字"
		}
		if runtime.GOOS == "darwin" {
			return "Enter 翻译 · ⌘Enter 复制并关闭"
		}
		return "Enter 翻译 · Ctrl+Enter 复制并关闭"
	}
	if v.isScreenshot() {
		return "识别文字可直接修改，按 Enter 重新翻译"
	}
	return ""
}

func (v *bubbleView) detectedDisplay() string {
	if v.sourceLang == "auto" && v.detected != "" && v.detected != "auto" {
		return bubbleDetectedName(v.detected)
	}
	return ""
}

func (v *bubbleView) enabledServices() []string {
	all := v.settings.Services.ActiveIDs()
	if v.runServices == nil {
		return all
	}
	out := make([]string, 0, len(all))
	for _, name := range all {
		if v.runServices[name] {
			out = append(out, name)
		}
	}
	return out
}

func (v *bubbleView) showingServices() []string {
	enabled := v.enabledServices()
	out := make([]string, 0, len(enabled))
	nonEnglishSource := v.sourceLang == "auto" && v.detected != "" && v.detected != "en"
	for _, name := range enabled {
		card := v.cards[name]
		if card == nil || card.skippedDirection || (card.Dictionary != nil && nonEnglishSource && !v.settings.Services.IsManual(name)) {
			continue
		}
		out = append(out, name)
	}
	return out
}

func (v *bubbleView) resultTargetLang() string {
	if v.targetLang == "auto" && v.autoTargetLang != "" {
		return v.autoTargetLang
	}
	return v.targetLang
}

func (v *bubbleView) canSwapLanguages() bool {
	return v.resultTargetLang() != "auto" && (v.sourceLang != "auto" || v.detected != "")
}

func (v *bubbleView) prepareCards(reqID, target string) {
	// While the target is unresolved, only show a skeleton if every possible
	// target is allowed. The plan adds any remaining cards after resolution.
	targets := languages.List
	if target != "" && target != "auto" {
		targets = []string{target}
	}
	running, waiting := v.settings.Services.RunIDs("")
	for _, svc := range running {
		v.serviceReqIDs[svc] = reqID
		def := config.TranslationDefinition(svc)
		if def.Languages != nil && v.settings.Services.PromptFor(svc).Mode == config.Translate {
			if slices.ContainsFunc(targets, func(to string) bool { return !def.CanTranslate(v.sourceLang, to) }) {
				continue
			}
		}
		v.setPendingCard(svc)
	}
	for _, svc := range waiting {
		v.setManualCard(svc)
	}
}

func (v *bubbleView) setManualCard(service string) {
	delete(v.serviceReqIDs, service)
	v.cards[service] = &bubbleCard{Waiting: true}
}

func (v *bubbleView) setPendingCard(service string) {
	if service == "dictionary" {
		v.selectMDict("")
		// Keep automatic lookups hidden until they yield an entry.
		if v.retryService != service || !v.settings.Services.IsManual(service) {
			delete(v.cards, service)
			return
		}
	}
	v.cards[service] = &bubbleCard{Loading: true, Mode: v.settings.Services.PromptFor(service).Mode}
}

func (v *bubbleView) StartRun(text string, service string) {
	v.startRun(text, service, "")
}

func (v *bubbleView) startRun(text, service, retryOrigin string) {
	v.revokeEditedSelection(text)
	if v.sessionID == "" || v.isRecognizing() {
		return
	}
	if strings.TrimSpace(text) == "" {
		v.clearRun()
		return
	}
	if err := translate.ValidateInput(text); err != nil {
		v.clearRun()
		v.phase, v.message = "error", translate.UserMessage(err)
		v.publish()
		return
	}
	// A retry after editing is a new full run; every card must match the draft.
	if service != "" && text != v.submittedText {
		service, retryOrigin = "", ""
	}

	v.revision++
	v.stateRevision = v.revision
	nextReqID := NewRequestID()
	v.reqID = nextReqID
	v.phase = ""
	v.message = ""

	if service == "" {
		clear(v.refreshRuns)
	}
	if v.submittedText != "" {
		if v.refreshRuns == nil {
			v.refreshRuns = make(map[string]string)
		}
		v.refreshRuns[service] = nextReqID
	}

	target := v.targetLang
	if service == "" {
		v.selectMDict("")
		v.autoTargetLang = ""
		v.retryService = ""
		v.submittedText = text
		v.pendingScrollTop = true
		v.runServices = nil
		v.detected = ""
		v.cards = make(map[string]*bubbleCard)
		v.serviceReqIDs = make(map[string]string)
		v.prepareCards(nextReqID, target)
	} else {
		target = v.resultTargetLang()
		v.retryService = service
		v.setPendingCard(service)
		v.serviceReqIDs[service] = nextReqID
	}
	v.publish()

	if v.actions.run != nil {
		v.actions.run(RunReq{
			RetryOrigin: retryOrigin,
			ReqID:       nextReqID,
			SessionID:   v.sessionID,
			Revision:    v.revision,
			Service:     service,
			Text:        text,
			SourceLang:  v.sourceLang,
			TargetLang:  target,
		})
	}
}

func (v *bubbleView) finishRun(reqID string) {
	for service, active := range v.refreshRuns {
		if active == reqID {
			delete(v.refreshRuns, service)
			v.bodyHandle.Repaint()
			return
		}
	}
}

func (v *bubbleView) submitComposer(text string) {
	// Keep capture recovery instructions until there is a draft to submit.
	if v.isScreenshot() && v.submittedText == "" && strings.TrimSpace(text) == "" {
		return
	}
	v.composerText.Set(text)
	v.StartRun(text, "")
}

func (v *bubbleView) clearComposer() {
	v.composerText.Set("")
	v.revokeEditedSelection("")
	v.clearRun()
	v.composerHandle.Focus()
}

func (v *bubbleView) clearRun() {
	v.stopPlayback()
	v.selectMDict("")
	if v.sessionID != "" {
		v.revision++
		v.stateRevision = v.revision
		if v.actions.cancel != nil {
			v.actions.cancel(v.sessionID, v.revision)
		}
	}
	v.reqID = ""
	v.retryService = ""
	v.refreshRuns = nil
	v.runServices = nil
	v.cards = make(map[string]*bubbleCard)
	v.serviceReqIDs = make(map[string]string)
	v.submittedText = ""
	v.autoTargetLang = ""
	v.detected = ""
	v.phase = ""
	v.message = ""
	v.pendingScrollTop = true
	v.publish()
}

func (v *bubbleView) setSourceLang(code string) {
	if v.sourceLang == code || v.isRecognizing() {
		return
	}
	v.sourceLang = code
	v.detected = ""
	v.onLanguageChanged()
}

func (v *bubbleView) setTargetLang(code string) {
	if v.targetLang == code || v.isRecognizing() {
		return
	}
	v.targetLang = code
	v.onLanguageChanged()
}

func (v *bubbleView) swapLanguages() {
	if v.isRecognizing() || !v.canSwapLanguages() {
		return
	}
	nextTarget := v.sourceLang
	if nextTarget == "auto" {
		if v.detected == "" || v.detected == "latin" || v.detected == "unknown" {
			return
		}
		nextTarget = v.detected
		if nextTarget == "zh" {
			nextTarget = "zh-HANS"
		}
	}
	if !languages.Valid(nextTarget) {
		return
	}
	v.sourceLang = v.resultTargetLang()
	v.targetLang = nextTarget
	v.detected = ""
	v.onLanguageChanged()
}

func (v *bubbleView) onLanguageChanged() {
	if v.isOCRDraft() || strings.TrimSpace(v.composerText.Peek()) == "" {
		v.publish()
		return
	}
	v.StartRun(v.composerText.Peek(), "")
}

func (v *bubbleView) togglePin() {
	if v.isRecognizing() || v.sessionID == "" {
		return
	}
	next := !v.pinned
	if v.actions.setPinned == nil || v.actions.setPinned(v.sessionID, v.showID, next) {
		v.pinned = next
		if next {
			v.replacementSource = ""
		}
		v.publish()
	}
}

func (v *bubbleView) closeBubble() {
	if v.actions.close != nil {
		v.revision++
		v.actions.close(v.sessionID, v.showID, v.revision)
	}
}

func (v *bubbleView) copyText(text string) bool {
	c := ui.Current()
	if v.actions.copyText == nil {
		c.WriteClipboard(text)
	} else if err := v.actions.copyText(text); err != nil {
		c.Toast(usermessage.Format("复制失败", err))
		return false
	}
	return true
}

// Use the same order as the mounted rows, including live settings changes.
func (v *bubbleView) firstTranslation() string {
	for _, id := range v.ui.services.Peek() {
		card := v.cards[id]
		if card == nil || !card.ready() || card.Mode != config.Translate || !card.hasPlainText() {
			continue
		}
		if strings.TrimSpace(card.Text) != "" {
			return card.Text
		}
	}
	return ""
}

func (v *bubbleView) copyAndClose() {
	var text string
	switch {
	case v.isRecognizing():
		return
	case v.isDirty():
		ui.Current().Toast(v.statusMessage())
		return
	case v.isOCRDraft():
		text = v.composerText.Peek()
		if strings.TrimSpace(text) == "" {
			return
		}
	default:
		text = v.firstTranslation()
		if text == "" {
			ui.Current().Toast("暂无可复制的译文")
			return
		}
	}

	// A native clipboard write can dispatch another presentation or request.
	session, show, revision := v.sessionID, v.showID, v.revision
	if v.copyText(text) && session == v.sessionID && show == v.showID && revision == v.revision {
		v.closeBubble()
	}
}

func (v *bubbleView) copyAndToast(text string, toast string) {
	c := ui.Current()
	if v.copyText(text) {
		c.Toast(toast)
	}
}

func (v *bubbleView) stopPlayback() {
	v.playback.Stop()
	v.ui.speechError.Set(nil)
}

func (v *bubbleView) onHidden() {
	v.stopPlayback()
	v.setMDictVisible(false)
}

var (
	bubbleIcon            = s.LightDark(lightBubblePalette.icon, darkBubblePalette.icon)
	bubbleIconStrong      = s.LightDark(lightBubblePalette.iconStrong, darkBubblePalette.iconStrong)
	bubbleActionIconStyle = s.Of(shared.ActionIconStyle, s.TextColor(bubbleIcon),
		s.GroupHover(s.TextColor(bubbleIconStrong)), s.Disabled(s.TextColor(bubbleIcon.Alpha(.45))))
)

func (v *bubbleView) renderSpeakButton(key, label, tip, text, lang string, ready bool) {
	v.renderPlaybackButton(key, label, tip, ready, func(waiting func(bool), done func(error)) func() {
		if strings.TrimSpace(text) == "" || v.actions.speakText == nil {
			return nil
		}
		return v.actions.speakText(text, lang, waiting, done)
	})
}

func (v *bubbleView) renderPlaybackButton(key, label, tip string, ready bool, play func(func(bool), func(error)) func()) {
	v.playback.Button(key, label, tip, ready, bubbleActionIconStyle, func() {
		v.ui.speechError.Set(nil)
		v.playback.Toggle(key, play, func(err error) {
			msg := usermessage.Explicit(err, "朗读不可用")
			v.ui.speechError.Set(&msg)
		})
	})
}

func (v *bubbleView) renderResultCopyButton(label, tip, text string, ready bool) {
	renderCopyButton(label, tip, ready, func() { v.copyAndToast(text, "已复制") })
}

func renderCopyButton(label, tip string, ready bool, copyResult func()) {
	actionButton(shared.CopyIcon, label, tip, ready).OnClick(copyResult)
}

func actionButton(icon *ui.SVG, label, tip string, ready bool) ui.Element {
	return ui.ButtonBase().Group().Label(label).Tooltip(tip).Disabled(!ready).
		Style(shared.ActionButtonStyle).
		Children(func() { ui.Icon(icon).Style(bubbleActionIconStyle) })
}

func (v *bubbleView) render() {
	c := ui.Current()
	v.context = c
	ui.OnCleanup(func() { v.context = nil; v.releaseMDict() })
	shared.BodyFontShortcuts(v.actions.adjustBodyFontSize)
	ui.Shortcut(0, ui.KeyEscape, v.closeBubble)
	ui.Watch(v.ui.speechError.Get, func(msg, _ *string) {
		if msg != nil {
			c.Toast(*msg)
		}
	})
	ui.Watch(func() bool { return c.Preferences().ReduceMotion }, func(reduce, _ bool) { v.reduceMotion = reduce })
	if v.actions.heightFrame != nil {
		v.heightLoop = ui.OnFrame(v.actions.heightFrame)
		v.heightLoop.Stop()
	}
	palette := ui.NewMemo(func() *bubblePalette {
		if c.Theme().Dark {
			return &darkBubblePalette
		}
		return &lightBubblePalette
	})
	bodyTheme := v.bodyScrollbar.themed(palette)
	v.bodyScrollbar.track(v.scroll.Y)
	inputTheme := v.inputScrollbar.themed(palette)
	c.Root().Style(s.Background(func() s.Color { return palette.Get().panel }), s.Padding(0)).Children(func() {
		ui.Column().Style(s.Height(s.Fill), s.Grow(1)).Children(func() {
			// A reused window can hide without losing focus. End pending presses
			// on the previous session's controls without replacing the editor.
			ui.DynamicOn(v.ui.session.Get, func(string) { v.renderHeader() })
			ui.Themed(bodyTheme).Style(s.Grow(1)).Children(func() {
				ui.ScrollView().Ref(&v.viewport).TrackScroll(v.scroll).KeepScrollbars(true).Style(s.Grow(1)).Children(func() {
					ui.Column().Style(s.Padding(4, 14, 14, 14), s.Gap(6)).Ref(&v.bodyHandle).Children(func() {
						ui.Column().Style(s.Margin(0, -4, 0, -5), s.Gap(6)).Children(func() {
							v.renderComposer(palette, inputTheme)
							ui.DynamicOn(v.ui.session.Get, func(string) { v.renderComposerTools(palette) })
						})
						ui.Dynamic(func() { v.ui.banner.Get(); v.renderBanners(*palette.Get()) })
						v.renderResults(palette)
					})
				})
			})
		})
	})
	// A first result or the end of a refresh can change placement without
	// changing size. Measure once the frame has committed both boxes.
	ui.AfterFrame(func() {
		v.measure()
		if v.readingScroll != 0 {
			c.Post(func() { v.readingScroll.Restore(v.scroll) })
		}
	})
}

// The draggable header sits outside the body’s scrollbar theme.
var (
	headerAccent      = s.LightDark(lightBubblePalette.accent, darkBubblePalette.accent)
	headerMuted       = s.LightDark(lightBubblePalette.muted, darkBubblePalette.muted)
	headerPanel       = s.LightDark(lightBubblePalette.panel, darkBubblePalette.panel)
	headerButtonStyle = s.Of(shared.IconButtonStyle,
		s.Hover(s.Background(s.LightDark(lightBubblePalette.hover, darkBubblePalette.hover))))
	headerIconStyle = s.Of(s.Width(15), s.Height(15), s.TextColor(bubbleIcon), s.GroupHover(s.TextColor(bubbleIconStrong)))
)

func (v *bubbleView) renderHeader() {
	ui.Row().Style(s.Height(30), s.Padding(6, 10, 2, 14), s.Align(s.Center)).DragWindow().Ref(&v.headerHandle).Children(func() {
		ui.Box().Style(s.Width(20), s.Height(20)).Children(func() {
			ui.Icon(brandBubbleSVG).Style(s.Width(20), s.Height(20), s.TextColor(headerAccent))
			ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(20), s.Height(20)).Children(func() {
				ui.Icon(brandLetterSVG).Style(s.Width(20), s.Height(20), s.TextColor(headerPanel))
			})
		})
		ui.Row().Key("query-status").Style(s.Grow(1), s.MinWidth(0), s.Padding(0, 8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { return v.ui.header.Get().hint }).
				Style(s.FontSize(12), s.TextColor(headerMuted), s.SingleLine(true), s.Ellipsis("…"))
		})

		ui.Row().Style(s.Align(s.Center), s.Gap(2)).Children(func() {
			renderHeaderAction("设置", "打开设置", settingsSVG, v.actions.openSettings)
			v.renderPinButton()
			renderHeaderAction("关闭", "关闭 (Esc)", shared.CloseIcon, v.closeBubble)
		})
	})
}

func renderHeaderAction(label, tip string, icon *ui.SVG, onClick func()) {
	ui.ButtonBase().Key(label).Label(label).Tooltip(tip).Group().Style(headerButtonStyle).
		OnClick(onClick).Children(func() {
		ui.Icon(icon).Style(headerIconStyle)
	})
}

func (v *bubbleView) renderPinButton() {
	pinned := func() bool { return v.ui.header.Get().pinned }
	tip := func() string {
		if pinned() {
			return "已钉住：点击取消，气泡恢复失焦隐藏"
		}
		return "钉住：失焦不隐藏，之后的新翻译另开气泡"
	}
	ui.ButtonBase().Key("钉住").Label("钉住").Tooltip(tip).Group().
		Disabled(func() bool { return v.ui.header.Get().recognizing }).
		Style(headerButtonStyle, s.When(pinned, s.Background(headerAccent.Alpha(.14)), s.Hover(s.Background(headerAccent.Alpha(.22))))).
		OnClick(v.togglePin).Children(func() {
		ui.Icon(func() *ui.SVG {
			if pinned() {
				return pinFilledSVG
			}
			return pinOutlineSVG
		}).Style(headerIconStyle, s.Disabled(s.TextColor(headerMuted.Alpha(.45))),
			s.When(pinned, s.TextColor(headerAccent), s.Disabled(s.TextColor(headerAccent))))
	})
}

func (v *bubbleView) renderLinkButton(p bubblePalette, label string, onClick func()) {
	btn := ui.ButtonBase().Label(label).Style(s.Padding(2, 2), s.Radius(4), s.Cursor(s.CursorPointer))
	if onClick != nil {
		btn.OnClick(onClick)
	}
	btn.Group().Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(p.accentText), s.SingleLine(true), s.GroupHover(s.Underline(true)))
	})
}

func (v *bubbleView) renderBanners(p bubblePalette) {
	status := v.statusMessage()
	if status == "" || v.editHintInHeader() {
		return
	}
	ui.Column().Key("status-banner").Style(s.Padding(0, 0, 2, 0)).Children(func() {
		isError := (v.phase == "error" || v.phase == PhaseScreenshotRetry) && !v.isDirty()
		retryScreenshot := isError && v.phase == PhaseScreenshotRetry
		textColor := p.muted
		if isError {
			textColor = p.error
		}
		ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Grow(1)).Children(func() {
				if v.isRecognizing() {
					ui.Row().Style(s.Align(s.Center), s.Gap(3)).Children(func() {
						loop := ui.Loop(900*time.Millisecond, ui.Bounce(ui.EaseInOut))
						for i := range 3 {
							dot := ui.Box().Style(s.Width(4), s.Height(4), s.Radius(2), s.Background(p.muted))
							phase := float32(i) * 0.25
							alpha := func() float32 { x := loop.Get() + phase; return .35 + .65*(x-float32(int(x))) }
							dot.Style(ui.LiveOpacity(alpha))
						}
					})
				}
				ui.Text(status).Style(s.FontSize(12), s.TextColor(textColor))
			})
			if v.isRecognizing() {
				v.renderLinkButton(p, "取消识别", v.closeBubble)
			} else if v.isScreenshot() && (v.phase == "" || retryScreenshot) {
				v.renderLinkButton(p, "重新框选", func() { v.startScreenshot(v.trigger) })
			} else if v.trigger == "selection" && retryScreenshot {
				v.renderLinkButton(p, "截图翻译", func() { v.startScreenshot("ocr") })
			}
		})
	})
}

func (v *bubbleView) startScreenshot(trigger string) {
	if v.actions.startOCR != nil {
		v.actions.startOCR(trigger)
	}
}

func (v *bubbleView) renderComposer(palette *ui.Memo[*bubblePalette], theme *ui.Memo[*ui.Theme]) {
	ui.Column().Style(s.Margin(0, 4, 0, 5), s.Padding(2, 0)).Children(func() {
		ui.Themed(theme).Style(s.Background(s.Transparent)).Children(func() {
			editor := ui.TextAreaBase(v.composerText).Lines(1, 5).
				Placeholder(func() string {
					if v.ui.header.Get().recognizing {
						return "识别完成后可修改原文"
					}
					return "输入要翻译的文本，回车翻译…"
				}).
				ReadOnly(func() bool { return v.ui.header.Get().recognizing }).
				OnTextKey(func(k ui.TextKey) bool {
					switch {
					case k.Key == ui.KeyEscape && k.Mods == 0:
						v.closeBubble()
					case k.Key == ui.KeyEnter && k.Mods == 0:
						v.submitComposer(k.Text())
					default:
						return false
					}
					return true
				})
			// The window shortcut also works when a result has keyboard focus.
			ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
				if !ui.Current().ShortcutRepeated() && !editor.Composing() {
					v.copyAndClose()
				}
			})
			v.composerLines = editor.TrackLines()
			v.inputScrollbar.track(func() float32 { return v.composerLines.Get().ScrollY })
			editor.Ref(&v.composerHandle).KeepScrollbars(true).Label("要翻译的原文").
				Style(s.MaxHeight(func() float32 { return float32(min(112, v.ui.maxHeight.Get()*.18)) }), s.Padding(2, 0), s.LineHeight(design.BubbleComposerLineHeight),
					s.FontSize(v.ui.fontSize), s.Dynamic(func() s.Attr {
						p := palette.Get()
						return s.Of(s.PlaceholderColor(p.muted), s.TextColor(p.fg), s.CaretColor(p.accent), s.SelectionColor(p.selection))
					})).OnChange(v.edited)
			// Inspect selection before a native Edit menu command can commit IME text.
			editor.ObserveInput(func(ev ui.InputEvent) {
				if v.trigger != TriggerOCRText || v.isRecognizing() || editor.Composing() {
					return
				}
				if ev.Kind == ui.InputKeyDown && ev.Mods == ui.Cmd && ev.Key == ui.KeyC || ev.Kind == ui.InputCommand && ev.Text == "copy" {
					text := v.composerText.Peek()
					if start, end := editor.TextSelection(); start == end && strings.TrimSpace(text) != "" {
						v.copyAndToast(text, "已复制原文")
					}
				}
			})
			if v.pendingFocus {
				v.pendingFocus = false
				editor.AutoFocus()
			}
		})
	})
}

func (v *bubbleView) edited() {
	text := v.composerText.Peek()
	v.revokeEditedSelection(text)
	if v.isScreenshot() && v.submittedText == "" {
		v.phase, v.message = "", ""
	}
	if strings.TrimSpace(text) == "" {
		v.StartRun("", "")
		return
	}
	// Cards depend on whether the draft still matches the submitted text,
	// not on each subsequent keystroke.
	wasDirty := v.ui.banner.Peek().dirty
	v.publishComposer()
	if wasDirty != v.isDirty() {
		v.publishServices()
	}
}

func (v *bubbleView) renderComposerTools(palette *ui.Memo[*bubblePalette]) {
	ui.Row().Style(s.MinHeight(26), s.Align(s.Center), s.Gap(2)).Children(func() {
		ui.Dynamic(func() {
			v.ui.languages.Get()
			p := *palette.Get()
			v.renderLanguageMenu(p, true)
			v.renderSwapButton(p)
			v.renderLanguageMenu(p, false)
		})
		ui.Spacer()
		v.renderSourceActions()
	})
}

func (v *bubbleView) speakSource(waiting func(bool), done func(error)) func() {
	text := strings.TrimSpace(v.composerText.Peek())
	if text == "" || v.actions.speakText == nil {
		return nil
	}
	return v.actions.speakText(text, cmp.Or(v.detected, v.sourceLang), waiting, done)
}

func (v *bubbleView) renderSourceActions() {
	actions := v.ui.actions
	ui.Show(func() bool { a := actions.Get(); return a.hasText || a.canClear }, func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(2)).KeepFocus().Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(2), s.Background(s.Palette.Surface), s.Radius(design.IconButtonSize/2), s.Padding(0, 3)).Children(func() {
				ui.Show(func() bool { return actions.Get().hasText }, func() {
					v.renderPlaybackButton("source", "朗读输入", "朗读输入", true, v.speakSource)
					renderCopyButton("复制原文", "复制原文", true, func() {
						v.copyAndToast(v.composerText.Peek(), "已复制原文")
					})
				})
				ui.Show(func() bool { return actions.Get().canClear }, func() {
					actionButton(shared.CloseIcon, "清空", "清空", true).OnClick(v.clearComposer)
				})
			})
			ui.Show(func() bool { a := actions.Get(); return a.hasText && a.canClear }, v.renderTranslateButton)
		})
	})
}

func (v *bubbleView) renderTranslateButton() {
	draft := func() bool { return v.ui.actions.Get().draft }
	label := func() string {
		if draft() {
			return "翻译"
		}
		return "重新翻译"
	}
	accent := s.Palette.Accent
	ui.ButtonBase().Group().Label(label).Tooltip(func() string { return label() + " (Enter)" }).
		Style(shared.IconButtonStyle, s.Radius(design.IconButtonSize/2), s.Margin(0, 0, 0, 5),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.When(draft, s.Background(accent), s.Hover(s.Background(accent.Alpha(.86))), s.Pressed(s.Background(accent.Alpha(.72))))).
		OnClick(func() { v.submitComposer(v.composerText.Peek()) }).
		Children(func() {
			ui.Icon(func() *ui.SVG {
				if draft() {
					return submitSVG
				}
				return retranslateSVG
			}).Style(shared.ActionIconStyle, s.TextColor(s.Palette.TextMuted), s.GroupHover(s.TextColor(bubbleIconStrong)),
				s.When(draft, s.TextColor(s.Palette.AccentText), s.GroupHover()))
		})
}

func (v *bubbleView) renderSwapButton(p bubblePalette) {
	disabled := v.isRecognizing() || !v.canSwapLanguages()
	btn := ui.ButtonBase().Key("swap").Label("交换语言").Tooltip("交换语言").
		Disabled(disabled).Style(shared.IconButtonStyle).
		OnClick(v.swapLanguages)
	icon := swapSVG
	var iconSize float32 = 13
	color := p.icon
	if disabled {
		icon = directionSVG
		iconSize = 12
		color = p.muted.Alpha(0.45)
	} else {
		btn.Group().Style(s.Hover(s.Background(p.hover)))
	}
	btn.Children(func() {
		ui.Icon(icon).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(color), s.GroupHover(s.TextColor(p.iconStrong)))
	})
}

func (v *bubbleView) renderLanguageMenu(p bubblePalette, source bool) {
	selected, current, label, automatic := v.targetLang, v.resultTargetLang(), "目标语言", "自动互译"
	selectLanguage := v.setTargetLang
	if source {
		selected, current, label, automatic = v.sourceLang, v.sourceLang, "源语言", "自动检测"
		selectLanguage = v.setSourceLang
	}
	languageName := func(code string) string {
		if code == "auto" {
			return automatic
		}
		return shared.LanguageName(code)
	}
	detected := ""
	if source {
		detected = v.detectedDisplay()
	}
	displayValue := languageName(current)
	if source && detected != "" {
		displayValue = "自动 · " + detected
	} else if !source && selected == "auto" && v.autoTargetLang != "" {
		displayValue = "自动 · " + shared.LanguageName(v.autoTargetLang)
	}
	disabled := v.isRecognizing()
	trigger := ui.ButtonBase().Label(label).Value(displayValue).Disabled(disabled).
		Style(s.Cursor(s.CursorPointer), s.Height(24), s.NoShrink(true), s.Radius(design.IconButtonRadius), s.Padding(0, 5), s.Align(s.Center), s.Justify(s.Center))
	textColor := p.muted
	if disabled {
		textColor = p.muted.Alpha(0.5)
	} else {
		trigger.Group().Style(s.Hover(s.Background(p.hover)))
	}
	trigger.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
			switch {
			case source && detected != "":
				prefixColor, detectedColor := p.muted, p.accentText
				if disabled {
					prefixColor, detectedColor = textColor, textColor
				}
				ui.RichText(func() {
					ui.Text("自动 · ").Style(s.TextColor(prefixColor))
					ui.Text(detected).Style(s.TextColor(detectedColor), s.FontWeight(500))
				}).Style(s.FontSize(12), s.SingleLine(true))
			case !source && selected == "auto" && v.autoTargetLang != "":
				prefixColor, resolvedColor := p.muted, p.fg
				if disabled {
					prefixColor, resolvedColor = textColor, textColor
				}
				ui.RichText(func() {
					ui.Text("自动 · ").Style(s.TextColor(prefixColor))
					ui.Text(shared.LanguageName(v.autoTargetLang)).Style(s.TextColor(resolvedColor), s.FontWeight(500))
				}).Style(s.FontSize(12), s.SingleLine(true))
			case selected != "auto":
				fg := p.fg
				if disabled {
					fg = textColor
				}
				ui.Text(displayValue).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(fg), s.SingleLine(true))
			default:
				ui.Text(displayValue).Style(s.FontSize(12), s.TextColor(textColor), s.SingleLine(true))
			}
			ui.Icon(shared.ChevronDown).Style(s.Width(11), s.Height(11), s.TextColor(p.muted))
		})
	})
	trigger.Menu(func(m *ui.Menu) {
		codes := append([]string{"auto"}, languages.List...)
		for _, code := range codes {
			name := languageName(code)
			m.Item(name).ID(code).Radio(code == selected).OnClick(func() {
				selectLanguage(code)
			})
		}
	})
}

func (v *bubbleView) renderResults(palette *ui.Memo[*bubblePalette]) {
	u := &v.ui
	ui.Show(func() bool { return len(u.services.Get()) > 0 || u.empty.Get() != "" }, func() {
		ui.Box().Style(s.Height(1), s.Background(func() s.Color { return palette.Get().pill.Alpha(.75) }))
	})
	ui.Show(func() bool { return u.empty.Get() != "" }, func() {
		ui.DynamicOn(palette.Get, func(p *bubblePalette) {
			ui.Row().Style(s.Padding(12, 0), s.Gap(12), s.Wrap(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(u.empty).Style(s.FontSize(12), s.TextColor(p.muted))
				v.renderLinkButton(*p, "配置翻译服务", v.actions.openServiceSettings)
			})
		})
	})
	ui.Show(func() bool { return len(u.services.Get()) > 0 }, func() {
		ui.Column().Style(s.Gap(8)).Children(func() {
			ui.For(u.services, func(id string) string { return id }, func(id string) {
				v.renderService(palette, id, u.service[id])
			})
		})
	})
}

func (v *bubbleView) renderService(palette *ui.Memo[*bubblePalette], id string, row *serviceView) {
	ui.DynamicOn(func() textCardKey { return row.layout.Get().textKey }, func(key textCardKey) {
		if key.plain {
			v.renderTextCard(palette, id, row)
			return
		}
		ui.Dynamic(func() {
			layout := row.layout.Get()
			p := *palette.Get()
			card := layout.result
			if card == nil {
				return
			}
			switch {
			case card.Waiting:
				v.renderManualCard(p, id, layout)
			case len(card.MDict) > 0:
				for i := range card.MDict {
					v.renderCard(p, id, card, &card.MDict[i])
				}
			default:
				v.renderCard(p, id, card, nil)
			}
		})
	})
}

func renderCardHeader[B ui.BoolValue](p bubblePalette, title string, collapsed bool, streaming B, goBack, toggle func()) {
	label := "折叠 " + title
	if collapsed {
		label = "展开 " + title
	}
	ui.Box().Key("header-row").Group().Children(func() {
		header := ui.ButtonBase().Key("header").Label(label).Expanded(!collapsed).
			Style(s.Cursor(s.CursorPointer)).OnClick(toggle)
		content := header
		if goBack != nil {
			// The Back button is a separate target above the full-width toggle.
			header.Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0))
			content = ui.Row().Key("header-content").Style(s.Width(s.Fill), s.ZIndex(1)).PassThrough(true)
		}
		topPad, bottomPad := float32(6), float32(2)
		if collapsed {
			bottomPad = 6
		}
		content.Style(s.Padding(topPad, 8, bottomPad, 12), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(title).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.muted), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0)).PassThrough(true)
			if goBack != nil {
				const label = "返回上一词条"
				renderHeaderAction(label, label, entryBackSVG, goBack)
			}
			ui.Spacer().PassThrough(true)
			ui.Show(streaming, func() {
				ui.Text("生成中").Style(s.FontSize(11.5), s.TextColor(p.accentText), s.SingleLine(true)).PassThrough(true)
			})
			ui.Box().Style(s.Width(24), s.Height(24), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).IgnoreInput(true).Children(func() {
				icon := shared.ChevronDown
				if collapsed {
					icon = chevronLeftSVG
				}
				ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(p.muted.Alpha(.75)), s.GroupHover(s.TextColor(p.fg)))
			})
		})
	})
}

func (v *bubbleView) renderCardError(p bubblePalette, svc string, card *bubbleCard, hasContent bool) {
	message := card.Err
	if hasContent {
		message = "生成未完成：" + message
	}
	ui.Text(message).Style(s.FontSize(12), s.TextColor(p.error))

	// An edited draft would dispatch to all services, outside this permission request.
	if card.deniedOrigin != "" && v.isDirty() {
		return
	}
	ui.Row().Style(s.Gap(12), s.Wrap(true)).Children(func() {
		if origin := card.deniedOrigin; origin != "" {
			v.renderLinkButton(p, "重新授权", func() {
				v.startRun(v.composerText.Peek(), svc, origin)
			})
			return
		}
		v.renderLinkButton(p, "重试", func() {
			v.StartRun(v.composerText.Peek(), svc)
		})
		if svc == "google" || svc == "index-translate" || strings.Contains(card.Err, "配置") {
			v.renderLinkButton(p, "配置翻译服务", v.actions.openServiceSettings)
		}
	})
}

func (c *bubbleCard) ready() bool {
	return !c.Waiting && !c.Loading && !c.Streaming && c.Err == ""
}

func (c *bubbleCard) hasPlainText() bool {
	return c.Text != "" && c.Dictionary == nil && len(c.MDict) == 0
}

func (v *bubbleView) renderCard(p bubblePalette, svc string, card *bubbleCard, hit *translate.MDictHit) {
	collapsed := v.collapsed[svc]
	title := shared.ResultTitle(shared.ServiceDisplayName(v.settings.Services, svc), card.Mode)
	if hit != nil {
		collapsed = v.expandedMDict != hit.ID
		title = hit.Title
	}
	ui.Column().Style(s.Radius(design.BubbleCardRadius), s.Overflow(s.Clip), s.Background(p.cardBody)).Children(func() {
		ui.Dynamic(func() {
			var goBack func()
			if hit != nil && !collapsed && v.ui.back.Get() {
				goBack = func() {
					if page := v.mdict.page; page != nil {
						v.mdict.back = true
						page.GoBack()
					}
				}
			}
			renderCardHeader(p, title, collapsed, card.Streaming, goBack, func() {
				switch {
				case hit == nil:
					v.collapsed[svc] = !v.collapsed[svc]
				case collapsed:
					v.selectMDict(hit.ID)
				default:
					v.selectMDict("")
				}
				v.animateHeight = true
				v.publish()
			})
		})

		if collapsed {
			return
		}

		ready := card.ready()
		ui.Column().Style(s.Padding(2, 12, 8, 12), s.Gap(6)).Children(func() {
			switch {
			case hit != nil:
				v.renderMDict(p, hit)
			case card.Dictionary != nil:
				v.renderDictionary(p, svc, card.Dictionary, ready)
			case card.Loading && card.Text == "":
				shimmer := p.pill
				loop := ui.Loop(1200*time.Millisecond, ui.Bounce(ui.EaseInOut))
				pulse := func() float32 { return .45 + .5*loop.Get() }
				ui.Column().Style(s.Padding(3, 0), s.Gap(7)).Children(func() {
					b1 := ui.Box().Style(s.Height(12), s.Width(s.Percent(100)), s.Radius(6), s.Background(shimmer))
					b1.Style(ui.LiveOpacity(pulse))
					b2 := ui.Box().Style(s.Height(12), s.Width(s.Percent(55)), s.Radius(6), s.Background(shimmer))
					b2.Style(ui.LiveOpacity(pulse))
				})
			}
			v.renderCardFooter(p, svc, title, card, hit, ready)
		})
	})
}

// A stream and its final result share one selectable element. Only a new
// request should discard a selection as the header and actions change.
func (v *bubbleView) renderTextCard(palette *ui.Memo[*bubblePalette], svc string, row *serviceView) {
	ui.Column().Style(s.Radius(design.BubbleCardRadius), s.Overflow(s.Clip),
		s.Background(func() s.Color { return palette.Get().cardBody })).Children(func() {
		// Completing a stream changes the badge and footer, not the toggle target.
		type heading struct {
			title     string
			collapsed bool
			palette   *bubblePalette
		}
		ui.DynamicOn(func() heading {
			l := row.layout.Get()
			return heading{shared.ResultTitle(l.name, l.mode), l.collapsed, palette.Get()}
		}, func(h heading) {
			streaming := func() bool { return row.layout.Get().streaming }
			renderCardHeader(*h.palette, h.title, h.collapsed, streaming, nil, func() {
				v.collapsed[svc] = !v.collapsed[svc]
				v.animateHeight = true
				v.publish()
			})
		})
		ui.Show(func() bool { return !row.layout.Get().collapsed }, func() {
			ui.Column().Style(s.Padding(2, 12, 8, 12), s.Gap(6)).Children(func() {
				ui.Text(row.text).
					Selectable().
					Style(s.FontSize(v.ui.fontSize), s.LineHeight(design.BubbleResultLineHeight),
						s.TextColor(func() s.Color { return palette.Get().fg }),
						s.SelectionColor(func() s.Color { return palette.Get().selection }))
				ui.Dynamic(func() {
					l := row.layout.Get()
					card := l.result
					if l.streaming {
						card = v.cards[svc]
					}
					if card != nil {
						v.renderCardFooter(*palette.Get(), svc, shared.ResultTitle(l.name, l.mode), card, nil, card.ready())
					}
				})
			})
		})
	})
}

func (v *bubbleView) renderCardFooter(p bubblePalette, svc, title string, card *bubbleCard, hit *translate.MDictHit, ready bool) {
	if card.Err != "" {
		v.renderCardError(p, svc, card, hit != nil || card.Text != "")
	}

	if hit != nil {
		v.renderMDictTools(p, hit, ready)
	} else if card.Text != "" {
		ui.Row().Style(s.Margin(0, -5, 0, -5), s.Align(s.Center), s.Gap(4)).Children(func() {
			if card.Dictionary != nil {
				v.renderResultCopyButton("复制词条", "复制词条", card.Text, ready)
				return
			}

			ui.Row().Style(s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(func() {
				speakTip := "生成完成后可朗读"
				if ready {
					speakTip = "朗读"
				}
				v.renderSpeakButton("result:"+svc, "朗读 "+title, speakTip, card.Text, card.speechLang, ready)

				copyTip := "生成完成后可复制"
				if ready {
					copyTip = "复制"
				}
				v.renderResultCopyButton("复制 "+title, copyTip, card.Text, ready)
				if ready && card.Mode != config.Summarize && v.canReplaceOriginal() && strings.TrimSpace(card.Text) != "" {
					v.renderReplaceButton(title, card.Text)
				}
			})

			if ready && card.Mode == config.Translate && v.resultTargetLang() == "en" && len(v.settings.Translation.CopyFormats) > 0 {
				words := naming.SplitWords(card.Text)
				if len(words) > 0 {
					ui.Box().Key("formats-sep").Style(s.Width(1), s.Height(12), s.Margin(0, 2), s.Background(p.pill))
					ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(2), s.Shrink(1)).Children(func() {
						for _, style := range v.settings.Translation.CopyFormats {
							val := naming.Format(words, style)
							if val == "" {
								continue
							}
							label := naming.Labels[style]
							tag := naming.ChipTag(style)
							chip := ui.ButtonBase().
								Tooltip(label+"："+val).
								Style(s.Cursor(s.CursorPointer), s.MinWidth(22), s.Height(22), s.Padding(0, 5), s.Radius(5), s.Align(s.Center), s.Justify(s.Center))
							chip.Group().Style(s.Hover(s.Background(p.hover)))
							chip.OnClick(func() {
								v.copyAndToast(val, "已复制 "+label)
							})
							chip.Children(func() {
								color := p.muted

								ui.Text(tag).
									Style(s.Font("monospace"), s.FontSize(10.5), s.LetterSpacing(-0.2), s.TextColor(color), s.SingleLine(true))
							})
						}
					})
				}
			}
		})
	}
}
