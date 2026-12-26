package bubble

import (
	"cmp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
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
	panel      ui.Color
	control    ui.Color
	pill       ui.Color
	hover      ui.Color
	cardBody   ui.Color
	fg         ui.Color
	muted      ui.Color
	icon       ui.Color
	iconStrong ui.Color
	accent     ui.Color
	accentText ui.Color
	error      ui.Color
	selection  ui.Color
	theme      *ui.Theme
}

var lightBubblePalette = func() bubblePalette {
	p := bubblePalette{
		panel:      ui.Hex(design.BubblePanelLight),
		control:    ui.Hex("#f3f4f6"),
		pill:       ui.Hex("#e8eaed"),
		hover:      ui.Hex("#eef0f3"),
		cardBody:   ui.Hex(design.BubbleCardLight),
		fg:         ui.Hex("#18191b"),
		muted:      ui.Hex("#6b7280"),
		icon:       ui.Hex("#5b616e"),
		iconStrong: ui.Hex("#18191b"),
		accent:     ui.Hex(design.AccentLight),
		accentText: ui.Hex(design.AccentTextLight),
		error:      ui.Hex(design.ErrorLight),
		selection:  ui.Hex(design.SelectionLight).Alpha(0.16),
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
	t.AccentText = ui.Hex(design.OnAccentLight)
	t.Scrollbar = ui.Hex(design.ScrollbarLight)
	t.ScrollbarWidth = design.ScrollbarWidth
	t.Danger = p.error
	p.theme = t
	return p
}()

var darkBubblePalette = func() bubblePalette {
	p := bubblePalette{
		panel:      ui.Hex(design.BubblePanelDark),
		control:    ui.Hex("#2b2d31"),
		pill:       ui.Hex("#35373c"),
		hover:      ui.Hex("#323439"),
		cardBody:   ui.Hex(design.BubbleCardDark),
		fg:         ui.Hex("#f1f3f5"),
		muted:      ui.Hex("#9aa0a6"),
		icon:       ui.Hex("#aeb4bc"),
		iconStrong: ui.Hex("#f1f3f5"),
		accent:     ui.Hex(design.AccentDark),
		accentText: ui.Hex(design.AccentTextDark),
		error:      ui.Hex(design.ErrorDark),
		selection:  ui.Hex(design.SelectionDark).Alpha(0.26),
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
	t.AccentText = ui.Hex(design.OnAccentDark)
	t.Scrollbar = ui.Hex(design.ScrollbarDark)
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
	speakText          func(text, lang string, onDone func(error)) func()
	onHeightMeasured   func(bubbleHeightMeasurement)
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
	composerText   string
	lastComposer   string
	retryService   string
	refreshRuns    map[string]string // service (empty for a full run) to request ID
	runServices    map[string]bool
	serviceReqIDs  map[string]string
	cards          map[string]*bubbleCard
	collapsed      map[string]bool

	headerHandle   ui.Handle
	bodyHandle     ui.Handle
	composerHandle ui.Handle
	mdictHost      ui.Handle
	scroll         ui.ScrollState
	composerScroll ui.ScrollState
	readingScroll  shared.ScrollProgress
	bodyScrollbar  bubbleScrollbar
	inputScrollbar bubbleScrollbar

	pendingCopy       bool
	pendingFocus      bool
	pendingScrollTop  bool
	resetScrollbars   bool
	contentVersion    uint64
	animateHeight     bool
	measuredResult    bool
	paintedVersion    uint64
	measuredVersion   uint64
	lastMeasuredH     float64
	lastMeasuredLimit float64
	lastMeasuredHold  bool
	reduceMotion      bool

	playback    shared.Playback
	speechError bool

	replacementSource string

	actions bubbleViewActions
}

func newBubbleView(id int64, cfg config.Settings, actions bubbleViewActions) *bubbleView {
	return &bubbleView{
		id:            id,
		maxHeight:     bubbleMaxHeight,
		settings:      cfg,
		sourceLang:    "auto",
		targetLang:    cmp.Or(cfg.Translation.TargetLanguage, config.DefaultTargetLanguage),
		serviceReqIDs: make(map[string]string),
		cards:         make(map[string]*bubbleCard),
		collapsed:     make(map[string]bool),
		actions:       actions,
	}
}

func (v *bubbleView) applyState(st BubbleState, focus bool) {
	if v.sessionID != "" && (st.Generation < v.generation ||
		(st.SessionID == v.sessionID && (st.Revision < v.stateRevision || st.ShowID < v.showID))) {
		return
	}
	v.stopPlayback()
	samePresentation := st.SessionID == v.sessionID && st.ShowID == v.showID
	if !samePresentation {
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
	v.pendingCopy = false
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
	v.composerText = st.Text
	v.lastComposer = st.Text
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
	v.resetScrollbars = true
	v.composerScroll.X, v.composerScroll.Y = 0, 0
	v.inputScrollbar.reset(&v.composerScroll)
	v.lastMeasuredH = 0
	v.animateHeight = false
	v.measuredResult = false
	v.bumpContent()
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
	v.bumpContent()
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
	if msg.Revision >= v.revision {
		v.selectMDict("")
		if card := v.cards["dictionary"]; card != nil && len(card.MDict) > 0 {
			delete(v.cards, "dictionary")
		}
	}
	if msg.Revision > v.revision {
		v.stopRenderedRun(msg.Revision)
		v.bumpContent()
	}
}

func (v *bubbleView) stopRenderedRun(nextRevision int64) {
	v.revision = nextRevision
	v.stateRevision = nextRevision
	v.reqID = ""
	v.retryService = ""
	v.refreshRuns = nil
	v.serviceReqIDs = make(map[string]string)
	for _, card := range v.cards {
		if card.Loading || card.Streaming {
			card.Loading = false
			card.Streaming = false
			if card.Err == "" {
				card.Err = "已取消，请重试"
			}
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
		v.bumpContent()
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
	v.bumpContent()
}

func (v *bubbleView) applyResult(msg TranslationUpdateMsg) {
	expected := v.reqID
	if id, ok := v.serviceReqIDs[msg.Service]; ok {
		expected = id
	}
	if msg.ReqID != expected {
		return
	}
	v.bumpContent()
	if v.sourceLang == "auto" && msg.DetectedLang != "" &&
		msg.DetectedLang != "latin" && msg.DetectedLang != "unknown" {
		if v.detected == "" {
			v.detected = msg.DetectedLang
		}
	}
	if msg.SkippedDirection {
		v.cards[msg.Service] = &bubbleCard{skippedDirection: true}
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
		v.readingScroll.Capture(&v.scroll)
	}
	v.settings = s
	if !s.Services.IsEnabled("dictionary") {
		v.selectMDict("")
	} else if fontChanged && v.mdict.view != nil {
		v.mdict.view.Page().SetZoomFactor(v.mdictZoom())
	}
	v.bumpContent()
}

func (v *bubbleView) setMaxHeight(limit float64) {
	if limit > 0 {
		v.maxHeight = limit
		v.bumpContent()
	}
}

func (v *bubbleView) bumpContent() {
	v.contentVersion++
}

func (v *bubbleView) isRecognizing() bool {
	return v.phase == "recognizing"
}

func (v *bubbleView) isDirty() bool {
	return v.submittedText != "" && v.composerText != v.submittedText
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
		if strings.TrimSpace(v.composerText) == "" {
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
	v.bumpContent()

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
			v.bumpContent()
			return
		}
	}
}

func (v *bubbleView) submitComposer(text string) {
	// Keep capture recovery instructions until there is a draft to submit.
	if v.isScreenshot() && v.submittedText == "" && strings.TrimSpace(text) == "" {
		return
	}
	v.composerText = text
	v.lastComposer = text
	v.StartRun(text, "")
}

func (v *bubbleView) clearComposer(c *ui.Context) {
	v.composerText = ""
	v.lastComposer = ""
	v.revokeEditedSelection("")
	v.clearRun()
	v.composerHandle.Focus(c)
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
	v.bumpContent()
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
	if v.isOCRDraft() || strings.TrimSpace(v.composerText) == "" {
		v.bumpContent()
		return
	}
	v.StartRun(v.composerText, "")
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
		v.bumpContent()
	}
}

func (v *bubbleView) closeBubble() {
	if v.actions.close != nil {
		v.revision++
		v.actions.close(v.sessionID, v.showID, v.revision)
	}
}

func (v *bubbleView) copyText(c *ui.Context, text string) bool {
	if v.actions.copyText == nil {
		c.Services().WriteClipboard(text)
	} else if err := v.actions.copyText(text); err != nil {
		c.Toast(usermessage.Format("复制失败", err))
		return false
	}
	return true
}

func (v *bubbleView) copyAndToast(c *ui.Context, text string, toast string) {
	if v.copyText(c, text) {
		c.Toast(toast)
	}
}

func (v *bubbleView) stopPlayback() {
	v.playback.Stop()
	v.speechError = false
}

func (v *bubbleView) onHidden() {
	v.stopPlayback()
	v.setMDictVisible(false)
}

func (v *bubbleView) renderSpeakButton(c *ui.Context, p bubblePalette, key, label, tip, text, lang string, ready bool) {
	v.renderPlaybackButton(c, p, key, label, tip, ready, func(done func(error)) func() {
		if strings.TrimSpace(text) == "" || v.actions.speakText == nil {
			return nil
		}
		return v.actions.speakText(text, lang, done)
	})
}

func (v *bubbleView) renderPlaybackButton(c *ui.Context, p bubblePalette, key, label, tip string, ready bool, play func(func(error)) func()) {
	icon := shared.SpeakIcon
	if v.playback.Active(key) {
		icon, label, tip, ready = shared.StopIcon, "停止"+label, "停止播放", true
	}
	btn := ui.ButtonBase(c).Label(label).Tooltip(tip).Disabled(!ready).
		Cursor(ui.CursorPointer).Size(design.IconButtonSize, design.IconButtonSize).Radius(design.IconButtonRadius).Center()
	if ready && btn.Hovered() {
		btn.Background(p.hover)
	}
	btn.OnClick(func() {
		v.speechError = false
		v.playback.Toggle(key, play, func() { v.speechError = true })
	})
	btn.Children(func() {
		color := p.icon
		if !ready {
			color = p.icon.Alpha(0.45)
		} else if btn.Hovered() {
			color = p.iconStrong
		}
		ui.Icon(c, icon).Size(design.ActionIconSize, design.ActionIconSize).TextColor(color)
	})
}

func (v *bubbleView) renderResultCopyButton(c *ui.Context, p bubblePalette, label, tip, text string, ready bool) {
	renderCopyButton(c, p, label, tip, ready, func() { v.copyAndToast(c, text, "已复制") })
}

func renderCopyButton(c *ui.Context, p bubblePalette, label, tip string, ready bool, copyResult func()) {
	btn := ui.ButtonBase(c).Label(label).Tooltip(tip).Disabled(!ready).
		Cursor(ui.CursorPointer).Size(design.IconButtonSize, design.IconButtonSize).Radius(design.IconButtonRadius).Center()
	if ready && btn.Hovered() {
		btn.Background(p.hover)
	}
	if btn.Clicked() {
		copyResult()
	}
	btn.Children(func() {
		color := p.icon
		if !ready {
			color = p.icon.Alpha(0.45)
		} else if btn.Hovered() {
			color = p.iconStrong
		}
		ui.Icon(c, shared.CopyIcon).Size(design.ActionIconSize, design.ActionIconSize).TextColor(color)
	})
}

func (v *bubbleView) render(c *ui.Context) {
	shared.BodyFontShortcuts(c, v.actions.adjustBodyFontSize)
	v.reduceMotion = c.Preferences().ReduceMotion
	if v.speechError {
		v.speechError = false
		c.Toast("朗读不可用")
	}
	p := paletteForTheme(c.Theme())
	c.SetTheme(p.theme)

	if v.composerText != v.lastComposer {
		v.lastComposer = v.composerText
		v.revokeEditedSelection(v.composerText)
		if v.isScreenshot() && v.submittedText == "" {
			// A manual correction replaces the previous recognition error.
			v.phase, v.message = "", ""
		}
		if strings.TrimSpace(v.composerText) == "" {
			v.StartRun("", "")
		} else {
			v.bumpContent()
		}
	}
	if v.pendingScrollTop {
		v.pendingScrollTop = false
		v.scroll.Y = 0
		v.readingScroll = 0
		v.bodyScrollbar.reset(&v.scroll)
	}
	if c.Shortcut(0, ui.KeyEscape) {
		v.closeBubble()
	}

	hasResult := false
	c.Root().Background(p.panel).Padding(0).Children(func() {
		ui.Column(c).FillHeight().Grow(1).Children(func() {
			v.renderHeader(c, p)
			theme := v.bodyScrollbar.themed(c, &v.scroll, p.theme)
			ui.Themed(c, theme).Grow(1).Children(func() {
				ui.Scroll(c).TrackScroll(&v.scroll).KeepScrollbars(true).Grow(1).Children(func() {
					ui.Column(c).Padding(4, 14, 14, 14).Gap(6).Bind(&v.bodyHandle).Children(func() {
						// Keep retranslation visible while crossing the gap from the editor.
						composer := ui.Column(c.Key("source-area")).Margin(0, -4, 0, -5).Gap(6)
						composer.Children(func() {
							v.renderComposer(c, p)
							v.renderComposerTools(c, p, composer.Hovered())
						})
						v.renderBanners(c, p)
						hasResult = v.renderResults(c, p)
					})
				})
			})
		})
	})

	// Bounds belong to the last committed frame, not the previous build pass.
	// Paint acknowledges that this content version has actually been laid out.
	if v.paintedVersion == v.contentVersion && v.measuredVersion != v.paintedVersion {
		hdr := v.headerHandle.Bounds(c)
		body := v.bodyHandle.Bounds(c)
		if body.H > 0 {
			v.measuredVersion = v.paintedVersion
			total := float64(hdr.H + body.H)
			measurement := bubbleHeightMeasurement{
				height:      total,
				animate:     v.animateHeight,
				firstResult: hasResult && !v.measuredResult,
				holdHeight:  len(v.refreshRuns) > 0 || (v.mdict.holdHeight && v.mdict.loading),
			}
			// Consume the toggle after measuring its layout, even when a
			// stream updated another card before the measurement.
			v.animateHeight = false
			v.measuredResult = v.measuredResult || hasResult
			if total != v.lastMeasuredH || v.maxHeight != v.lastMeasuredLimit ||
				measurement.holdHeight != v.lastMeasuredHold || measurement.firstResult {
				v.lastMeasuredH, v.lastMeasuredLimit = total, v.maxHeight
				v.lastMeasuredHold = measurement.holdHeight
				if v.actions.onHeightMeasured != nil {
					v.actions.onHeightMeasured(measurement)
				}
			}
		}
	}
	version := v.contentVersion
	services := c.Services()
	c.Root().DrawOver(func(_ *ui.Painter, _ ui.Rect) {
		v.paintedVersion = version
		if v.resetScrollbars {
			// Initial caret placement is layout, not a user scroll gesture.
			v.resetScrollbars = false
			v.bodyScrollbar.reset(&v.scroll)
			v.inputScrollbar.reset(&v.composerScroll)
		}
		// Caret reveal can scroll the editor during layout, after the theme
		// was chosen. Rebuild once to reveal its scrollbar without another input.
		scrolledMDict := v.applyMDictScroll(c)
		restored := v.readingScroll.Restore(&v.scroll)
		if restored || scrolledMDict || v.measuredVersion != version ||
			v.bodyScrollbar.x != v.scroll.X || v.bodyScrollbar.y != v.scroll.Y ||
			v.inputScrollbar.x != v.composerScroll.X || v.inputScrollbar.y != v.composerScroll.Y {
			services.Invalidate()
		}
	})
}

func (v *bubbleView) renderHeader(c *ui.Context, p bubblePalette) {
	ui.Row(c).Height(30).Padding(6, 10, 2, 14).AlignItems(ui.Center).DragWindow().Bind(&v.headerHandle).Children(func() {
		ui.Box(c).Size(20, 20).Children(func() {
			ui.Icon(c, brandBubbleSVG).Size(20, 20).TextColor(p.accent)
			ui.Box(c).Absolute().Top(0).Left(0).Size(20, 20).Children(func() {
				ui.Icon(c, brandLetterSVG).Size(20, 20).TextColor(p.panel)
			})
		})
		ui.Row(c.Key("query-status")).Grow(1).MinWidth(0).Padding(0, 8).AlignItems(ui.Center).Children(func() {
			if v.editHintInHeader() {
				ui.Text(c, v.statusMessage()).FontSize(12).TextColor(p.muted).SingleLine().Ellipsis("…")
			}
		})

		ui.Row(c).AlignItems(ui.Center).Gap(2).Children(func() {
			renderHeaderAction(c, p, headerAction{
				label: "设置", tooltip: "打开设置", icon: settingsSVG, onClick: v.actions.openSettings,
			})

			pin := headerAction{
				label: "钉住", tooltip: "钉住：失焦不隐藏，之后的新翻译另开气泡",
				icon: pinOutlineSVG, onClick: v.togglePin, selected: v.pinned, disabled: v.isRecognizing(),
			}
			if v.pinned {
				pin.tooltip = "已钉住：点击取消，气泡恢复失焦隐藏"
				pin.icon = pinFilledSVG
			}
			renderHeaderAction(c, p, pin)

			renderHeaderAction(c, p, headerAction{
				label: "关闭", tooltip: "关闭 (Esc)", icon: shared.CloseIcon, onClick: v.closeBubble,
			})
		})
	})
}

type headerAction struct {
	label, tooltip     string
	icon               *ui.SVG
	onClick            func()
	disabled, selected bool
}

func renderHeaderAction(c *ui.Context, p bubblePalette, action headerAction) {
	c.Key(action.label)
	btn := ui.ButtonBase(c).Label(action.label).Tooltip(action.tooltip).
		Disabled(action.disabled).Cursor(ui.CursorPointer).Size(design.IconButtonSize, design.IconButtonSize).Radius(design.IconButtonRadius).
		OnClick(action.onClick)
	color := p.icon
	if action.disabled {
		color = p.muted.Alpha(0.45)
	} else if btn.Hovered() {
		btn.Background(p.hover)
		color = p.iconStrong
	}
	if action.selected {
		color = p.accent
		if btn.Hovered() {
			btn.Background(p.accent.Alpha(0.22))
		} else {
			btn.Background(p.accent.Alpha(0.14))
		}
	}
	btn.Children(func() {
		ui.Icon(c, action.icon).Size(15, 15).TextColor(color)
	})
}

func (v *bubbleView) renderLinkButton(c *ui.Context, p bubblePalette, label string, onClick func()) {
	btn := ui.ButtonBase(c).Label(label).Padding(2, 2).Radius(4).Cursor(ui.CursorPointer)
	if onClick != nil {
		btn.OnClick(onClick)
	}
	btn.Children(func() {
		txt := ui.Text(c, label).FontSize(12).TextColor(p.accentText).SingleLine()
		if btn.Hovered() {
			txt.Underline()
		}
	})
}

func (v *bubbleView) renderBanners(c *ui.Context, p bubblePalette) {
	status := v.statusMessage()
	if status == "" || v.editHintInHeader() {
		return
	}
	ui.Column(c.Key("status-banner")).Padding(0, 0, 2, 0).Children(func() {
		isError := (v.phase == "error" || v.phase == PhaseScreenshotRetry) && !v.isDirty()
		retryScreenshot := isError && v.phase == PhaseScreenshotRetry
		textColor := p.muted
		if isError {
			textColor = p.error
		}
		ui.Row(c).AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Grow(1).Children(func() {
				if v.isRecognizing() {
					ui.Row(c).AlignItems(ui.Center).Gap(3).Children(func() {
						for i := range 3 {
							dot := ui.Box(c).Size(4, 4).Radius(2).Background(p.muted)
							phase := float32(i) * 0.25
							loop := dot.Loop("ocr-dot", 900*time.Millisecond, ui.Bounce(ui.EaseInOut))
							alpha := 0.35 + 0.65*float32((loop+phase)-float32(int(loop+phase)))
							dot.Opacity(alpha)
						}
					})
				}
				ui.Text(c, status).FontSize(12).TextColor(textColor)
			})
			if v.isRecognizing() {
				v.renderLinkButton(c, p, "取消识别", v.closeBubble)
			} else if v.isScreenshot() && (v.phase == "" || retryScreenshot) {
				v.renderLinkButton(c, p, "重新框选", func() { v.startScreenshot(v.trigger) })
			} else if v.trigger == "selection" && retryScreenshot {
				v.renderLinkButton(c, p, "截图翻译", func() { v.startScreenshot("ocr") })
			}
		})
	})
}

func (v *bubbleView) startScreenshot(trigger string) {
	if v.actions.startOCR != nil {
		v.actions.startOCR(trigger)
	}
}

func (v *bubbleView) renderComposer(c *ui.Context, p bubblePalette) {
	placeholder := "输入要翻译的文本，回车翻译…"
	if v.isRecognizing() {
		placeholder = "识别完成后可修改原文"
	}
	box := ui.Column(c.Key("composer")).Margin(0, 4, 0, 5).Padding(2, 0, 2, 0)
	box.Children(func() {
		theme := v.inputScrollbar.themed(c, &v.composerScroll, p.theme)
		ui.Themed(c, theme).Background(ui.Transparent).Children(func() {
			editor := ui.TextAreaBase(c, &v.composerText).
				Bind(&v.composerHandle).
				TrackScroll(&v.composerScroll).
				KeepScrollbars(true).
				Label("要翻译的原文").
				Lines(1, 5).
				MaxHeight(float32(min(112, v.maxHeight*0.18))).
				Padding(2, 0, 2, 0).
				Placeholder(placeholder).
				PlaceholderColor(p.muted).
				TextColor(p.fg).
				CaretColor(p.accent).
				SelectionColor(p.selection).
				ReadOnly(v.isRecognizing()).
				FontSize(float32(config.NormalizeBodyFontSize(v.settings.Appearance.BodyFontSize))).
				LineHeight(design.BubbleComposerLineHeight).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEscape && k.Mods == 0 {
						v.closeBubble()
						return true
					}
					if k.Key == ui.KeyEnter && k.Mods == 0 {
						v.submitComposer(k.Text())
						return true
					}
					return false
				})
			if v.trigger == TriggerOCRText {
				v.ocrCopyShortcuts(c, editor)
			}
		})
		if v.pendingFocus {
			v.pendingFocus = false
			v.composerHandle.Focus(c)
		}
	})
}

func (v *bubbleView) ocrCopyShortcuts(c *ui.Context, editor ui.Element) {
	copyRequested := v.pendingCopy
	v.pendingCopy = false
	// A native copy command can commit marked text. Don't arm the fallback
	// while composing, even if the composition is gone by the next frame.
	if v.isRecognizing() || editor.Composing() {
		return
	}
	// The editor handles selected text itself, including Edit menu commands.
	editor.ObserveInput(func(ev ui.InputEvent) {
		if (ev.Kind == ui.InputKeyDown && ev.Mods == ui.Cmd && ev.Key == ui.KeyC) ||
			(ev.Kind == ui.InputCommand && ev.Text == "copy") {
			v.pendingCopy = true
		}
	})
	closeAfter := editor.Shortcut(ui.Cmd, ui.KeyEnter)
	if (!copyRequested && !closeAfter) || strings.TrimSpace(v.composerText) == "" {
		return
	}
	if closeAfter {
		if v.copyText(c, v.composerText) {
			v.closeBubble()
		}
	} else if start, end := editor.TextSelection(); start == end {
		v.copyAndToast(c, v.composerText, "已复制原文")
	}
}

func (v *bubbleView) renderComposerTools(c *ui.Context, p bubblePalette, hovered bool) {
	ui.Row(c).MinHeight(26).AlignItems(ui.Center).Gap(2).Children(func() {
		v.renderLanguageMenu(c.Key("source"), p, true)
		v.renderSwapButton(c, p)
		// Reveal before Tab leaves the last language control, but not on mouse focus.
		target := v.renderLanguageMenu(c.Key("target"), p, false)
		reveal := !c.Preferences().Hover() || target.FocusVisible()
		ui.Spacer(c.Key("actions-spacer"))
		hasText := strings.TrimSpace(v.composerText) != ""
		hasClear := v.composerText != "" && !v.isRecognizing()
		if !hasText && !hasClear {
			return
		}
		actions := ui.Row(c.Key("composer-actions")).AlignItems(ui.Center).Gap(2).KeepFocus()
		reveal = actions.Hovered() || reveal || actions.FocusWithin()
		actions.Children(func() {
			aux := ui.Row(c.Key("auxiliary")).AlignItems(ui.Center).Gap(2)
			aux.Background(p.control).Radius(design.IconButtonSize/2).Padding(0, 3)
			fadeComposerActions(aux, reveal)
			aux.Children(func() {
				v.renderSourceActions(c, p, hasText, hasClear)
			})
			if hasText && hasClear {
				v.renderTranslateButton(c.Key("translate"), p, hovered || reveal)
			}
		})
	})
}

func (v *bubbleView) renderSourceActions(c *ui.Context, p bubblePalette, hasText, hasClear bool) {
	if hasText {
		lang := v.detected
		if lang == "" {
			lang = v.sourceLang
		}
		v.renderSpeakButton(c.Key("speak"), p, "source", "朗读输入", "朗读输入", strings.TrimSpace(v.composerText), lang, true)
		renderCopyButton(c.Key("copy"), p, "复制原文", "复制原文", true, func() {
			v.copyAndToast(c, v.composerText, "已复制原文")
		})
	}
	if !hasClear {
		return
	}
	clearBtn := ui.ButtonBase(c.Key("clear")).Label("清空").Tooltip("清空").
		Cursor(ui.CursorPointer).Size(design.IconButtonSize, design.IconButtonSize).Radius(design.IconButtonRadius).Center().
		OnClick(func() { v.clearComposer(c) })
	color := p.icon
	if clearBtn.Hovered() {
		clearBtn.Background(p.hover)
		color = p.iconStrong
	}
	clearBtn.Children(func() {
		ui.Icon(c, shared.CloseIcon).Size(design.ActionIconSize, design.ActionIconSize).TextColor(color)
	})
}

// Keep the space reserved, but remove fading controls from input immediately.
func fadeComposerActions(group ui.Element, visible bool) {
	var target float32
	if visible {
		target = 1
	}
	alpha := group.Animate("visibility", target, design.StateTransition)
	if !visible && alpha == 0 {
		group.Invisible()
	} else if alpha < 1 {
		group.Opacity(alpha)
	}
	group.Disabled(!visible).DimDisabled(false)
}

func (v *bubbleView) renderTranslateButton(c *ui.Context, p bubblePalette, reveal bool) {
	const size = design.IconButtonSize
	draft := v.composerText != v.submittedText
	label := "翻译"
	if !draft {
		label = "重新翻译"
	}
	btn := ui.ButtonBase(c).Label(label).Tooltip(label+" (Enter)").Cursor(ui.CursorPointer).
		Size(size, size).Radius(size/2).Margin(0, 0, 0, 5).Center().
		OnClick(func() { v.submitComposer(v.composerText) })
	fadeComposerActions(btn, draft || reveal)
	if !draft {
		ink := p.muted
		if btn.Hovered() {
			btn.Background(p.hover)
			ink = p.iconStrong
		}
		btn.Children(func() {
			ui.Icon(c, retranslateSVG).Size(15, 15).TextColor(ink)
		})
		return
	}
	bg := p.accent
	if btn.Pressed() {
		bg = bg.Alpha(0.72)
	} else if btn.Hovered() {
		bg = bg.Alpha(0.86)
	}
	btn.Background(bg).Children(func() {
		ui.Icon(c, submitSVG).Size(16, 16).TextColor(p.theme.AccentText)
	})
}

func (v *bubbleView) renderSwapButton(c *ui.Context, p bubblePalette) {
	disabled := v.isRecognizing() || !v.canSwapLanguages()
	btn := ui.ButtonBase(c.Key("swap")).Label("交换语言").Tooltip("交换语言").
		Disabled(disabled).Cursor(ui.CursorPointer).Size(design.IconButtonSize, design.IconButtonSize).Radius(design.IconButtonRadius).Center().
		OnClick(v.swapLanguages)
	icon := swapSVG
	var iconSize float32 = 13
	color := p.icon
	if disabled {
		icon = directionSVG
		iconSize = 12
		color = p.muted.Alpha(0.45)
	} else if btn.Hovered() {
		btn.Background(p.hover)
		color = p.iconStrong
	}
	btn.Children(func() {
		ui.Icon(c, icon).Size(iconSize, iconSize).TextColor(color)
	})
}

func (v *bubbleView) renderLanguageMenu(c *ui.Context, p bubblePalette, source bool) ui.Element {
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
	trigger := ui.ButtonBase(c).Label(label).Value(displayValue).Disabled(disabled).
		Cursor(ui.CursorPointer).Height(24).Shrink(0).Radius(design.IconButtonRadius).Padding(0, 5).Center()
	textColor := p.muted
	if disabled {
		textColor = p.muted.Alpha(0.5)
	} else if trigger.Hovered() {
		trigger.Background(p.hover)
		textColor = p.fg
	}
	trigger.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
			switch {
			case source && detected != "":
				prefixColor, detectedColor := p.muted, p.accentText
				if disabled {
					prefixColor, detectedColor = textColor, textColor
				}
				ui.RichText(c,
					ui.Span{Text: "自动 · ", Color: prefixColor},
					ui.Span{Text: detected, Color: detectedColor, Weight: 500},
				).FontSize(12).SingleLine()
			case !source && selected == "auto" && v.autoTargetLang != "":
				prefixColor, resolvedColor := p.muted, p.fg
				if disabled {
					prefixColor, resolvedColor = textColor, textColor
				}
				ui.RichText(c,
					ui.Span{Text: "自动 · ", Color: prefixColor},
					ui.Span{Text: shared.LanguageName(v.autoTargetLang), Color: resolvedColor, Weight: 500},
				).FontSize(12).SingleLine()
			case selected != "auto":
				fg := p.fg
				if disabled {
					fg = textColor
				}
				ui.Text(c, displayValue).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
			default:
				ui.Text(c, displayValue).FontSize(12).TextColor(textColor).SingleLine()
			}
			ui.Icon(c, shared.ChevronDown).Size(11, 11).TextColor(p.muted)
		})
	})
	trigger.Menu(func(m *ui.Menu) {
		codes := append([]string{"auto"}, languages.List...)
		for _, code := range codes {
			name := languageName(code)
			if m.Item(name).ID(code).Radio(code == selected).Chosen() {
				selectLanguage(code)
			}
		}
	})
	return trigger
}

func (v *bubbleView) renderResults(c *ui.Context, p bubblePalette) bool {
	showing := v.showingServices()
	if len(showing) == 0 {
		enabled := v.enabledServices()
		skipped := slices.ContainsFunc(enabled, func(id string) bool {
			card := v.cards[id]
			return card != nil && card.skippedDirection
		})
		if v.phase == "" && v.submittedText != "" && (skipped || len(enabled) == 0) {
			message := "没有可用的翻译服务"
			if skipped {
				message = translate.NoSupportedDirection
			}
			ui.Box(c.Key("results-divider")).Height(1).Background(p.pill.Alpha(0.75))
			ui.Row(c).Padding(12, 0).Gap(12).Wrap().Center().Children(func() {
				ui.Text(c, message).FontSize(12).TextColor(p.muted)
				v.renderLinkButton(c, p, "配置翻译服务", v.actions.openServiceSettings)
			})
		}
		return false
	}

	ui.Box(c.Key("results-divider")).Height(1).Background(p.pill.Alpha(0.75))
	hasResult := false
	ui.Column(c).Gap(8).Children(func() {
		for _, svc := range showing {
			card := v.cards[svc]
			if card == nil {
				continue
			}
			if card.Waiting {
				v.renderManualCard(c.Key("manual:"+svc), p, svc, v.settings.Services.PromptFor(svc).Mode)
				continue
			}
			if len(card.MDict) > 0 {
				for i := range card.MDict {
					hit := &card.MDict[i]
					hasResult = v.renderCard(c.Key("card:"+svc+":"+hit.ID), p, svc, card, hit) || hasResult
				}
				continue
			}
			hasResult = v.renderCard(c.Key("card:"+svc), p, svc, card, nil) || hasResult
		}
	})
	return hasResult
}

func renderCardHeader(c *ui.Context, p bubblePalette, title string, collapsed, streaming bool, goBack, toggle func()) {
	label := "折叠 " + title
	if collapsed {
		label = "展开 " + title
	}
	ui.Box(c.Key("header-row")).Children(func() {
		header := ui.ButtonBase(c.Key("header")).Label(label).Expanded(!collapsed).
			Cursor(ui.CursorPointer).OnClick(toggle)
		content := header
		if goBack != nil {
			// The Back button is a separate target above the full-width toggle.
			header.Absolute().Top(0).Right(0).Bottom(0).Left(0)
			content = ui.Row(c.Key("header-content")).FillWidth().ZIndex(1).PassThrough()
		}
		topPad, bottomPad := float32(6), float32(2)
		if collapsed {
			bottomPad = 6
		}
		content.Padding(topPad, 8, bottomPad, 12).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, title).FontSize(12).FontWeight(500).TextColor(p.muted).
				SingleLine().Ellipsis("…").MinWidth(0).PassThrough()
			if goBack != nil {
				const label = "返回上一词条"
				renderHeaderAction(c, p, headerAction{
					label: label, tooltip: label, icon: entryBackSVG, onClick: goBack,
				})
			}
			ui.Spacer(c).PassThrough()
			if streaming {
				ui.Text(c, "生成中").FontSize(11.5).TextColor(p.accentText).SingleLine().PassThrough()
			}
			ui.Box(c).Size(24, 24).Shrink(0).Center().IgnoreInput(true).Children(func() {
				color := p.muted.Alpha(0.75)
				if header.Hovered() {
					color = p.fg
				}
				icon := shared.ChevronDown
				if collapsed {
					icon = chevronLeftSVG
				}
				ui.Icon(c, icon).Size(14, 14).TextColor(color)
			})
		})
	})
}

func (v *bubbleView) renderCardError(c *ui.Context, p bubblePalette, svc string, card *bubbleCard, hasContent bool) {
	message := card.Err
	if hasContent {
		message = "生成未完成：" + message
	}
	ui.Text(c, message).FontSize(12).TextColor(p.error)

	// An edited draft would dispatch to all services, outside this permission request.
	if card.deniedOrigin != "" && v.isDirty() {
		return
	}
	ui.Row(c).Gap(12).Wrap().Children(func() {
		if origin := card.deniedOrigin; origin != "" {
			v.renderLinkButton(c.Key("retry-network"), p, "重新授权", func() {
				v.startRun(v.composerText, svc, origin)
			})
			return
		}
		v.renderLinkButton(c, p, "重试", func() {
			v.StartRun(v.composerText, svc)
		})
		if svc == "google" || svc == "index-translate" || strings.Contains(card.Err, "配置") {
			v.renderLinkButton(c, p, "配置翻译服务", v.actions.openServiceSettings)
		}
	})
}

func (v *bubbleView) renderCard(c *ui.Context, p bubblePalette, svc string, card *bubbleCard, hit *translate.MDictHit) bool {
	hasContent := hit != nil || card.Text != ""
	collapsed := v.collapsed[svc]
	title := shared.ResultTitle(shared.ServiceDisplayName(v.settings.Services, svc), card.Mode)
	var goBack func()
	if hit != nil {
		collapsed = v.expandedMDict != hit.ID
		title = hit.Title
		if !collapsed && v.mdict.view != nil {
			page := v.mdict.view.Page()
			if page.CanGoBack() {
				goBack = func() {
					v.mdict.back = true
					page.GoBack()
				}
			}
		}
	}
	ui.Column(c).Radius(design.BubbleCardRadius).Clip().Background(p.cardBody).Children(func() {
		renderCardHeader(c, p, title, collapsed, card.Streaming, goBack, func() {
			switch {
			case hit == nil:
				v.collapsed[svc] = !v.collapsed[svc]
			case collapsed:
				v.selectMDict(hit.ID)
			default:
				v.selectMDict("")
			}
			v.bumpContent()
			v.animateHeight = true
		})

		if collapsed {
			return
		}

		ready := !card.Loading && !card.Streaming && card.Err == ""
		ui.Column(c).Padding(2, 12, 8, 12).Gap(6).Children(func() {
			switch {
			case hit != nil:
				v.renderMDict(c, p, hit)
			case card.Dictionary != nil:
				v.renderDictionary(c, p, svc, card.Dictionary, ready)
			case card.Loading && card.Text == "":
				shimmer := p.pill
				pulse := func(el ui.Element) float32 {
					return 0.45 + 0.5*el.Loop("skel", 1200*time.Millisecond, ui.Bounce(ui.EaseInOut))
				}
				ui.Column(c).Padding(3, 0).Gap(7).Children(func() {
					b1 := ui.Box(c).Height(12).WidthPercent(100).Radius(6).Background(shimmer)
					b1.Opacity(pulse(b1))
					b2 := ui.Box(c).Height(12).WidthPercent(55).Radius(6).Background(shimmer)
					b2.Opacity(pulse(b2))
				})
			case card.Text != "":
				ui.Text(c, card.Text).
					Selectable().
					FontSize(float32(config.NormalizeBodyFontSize(v.settings.Appearance.BodyFontSize))).
					LineHeight(design.BubbleResultLineHeight).
					TextColor(p.fg).
					SelectionColor(p.selection)
			}

			if card.Err != "" {
				v.renderCardError(c, p, svc, card, hasContent)
			}

			if hit != nil {
				v.renderMDictTools(c, p, hit, ready)
			} else if card.Text != "" {
				ui.Row(c).Margin(0, -5, 0, -5).AlignItems(ui.Center).Gap(4).Children(func() {
					if card.Dictionary != nil {
						v.renderResultCopyButton(c.Key("copy"), p, "复制词条", "复制词条", card.Text, ready)
						return
					}

					ui.Row(c).AlignItems(ui.Center).Gap(2).Shrink(0).Children(func() {
						speakTip := "生成完成后可朗读"
						if ready {
							speakTip = "朗读"
						}
						v.renderSpeakButton(c.Key("speak"), p, "result:"+svc, "朗读 "+title, speakTip, card.Text, card.speechLang, ready)

						copyTip := "生成完成后可复制"
						if ready {
							copyTip = "复制"
						}
						v.renderResultCopyButton(c.Key("copy"), p, "复制 "+title, copyTip, card.Text, ready)
						if ready && card.Mode != config.Summarize && v.canReplaceOriginal() && strings.TrimSpace(card.Text) != "" {
							v.renderReplaceButton(c.Key("replace"), p, title, card.Text)
						}
					})

					if ready && card.Mode == config.Translate && v.resultTargetLang() == "en" && len(v.settings.Translation.CopyFormats) > 0 {
						words := naming.SplitWords(card.Text)
						if len(words) > 0 {
							ui.Box(c.Key("formats-sep")).Size(1, 12).Margin(0, 2).Background(p.pill)
							ui.Row(c).AlignItems(ui.Center).Wrap().Gap(2).Shrink(1).Children(func() {
								for _, style := range v.settings.Translation.CopyFormats {
									val := naming.Format(words, style)
									if val == "" {
										continue
									}
									label := naming.Labels[style]
									tag := naming.ChipTag(style)
									chip := ui.ButtonBase(c).
										Tooltip(label+"："+val).
										Cursor(ui.CursorPointer).
										MinWidth(22).
										Height(22).
										Padding(0, 5).
										Radius(5).
										Center()
									if chip.Hovered() {
										chip.Background(p.hover)
									}
									if chip.Clicked() {
										v.copyAndToast(c, val, "已复制 "+label)
									}
									chip.Children(func() {
										color := p.muted
										if chip.Hovered() {
											color = p.iconStrong
										}
										ui.Text(c, tag).
											Font("monospace").
											FontSize(10.5).
											LetterSpacing(-0.2).
											TextColor(color).
											SingleLine()
									})
								}
							})
						}
					}
				})
			}
		})
	})
	return hasContent && !collapsed && (hit == nil || v.visible)
}
