// Package imgoverlay presents frameless floating windows that render
// translated text directly over captured screenshots, with a compact
// translation toolbar below or above the image.
package imgoverlay

import (
	"cmp"
	"context"
	"fmt"
	"image"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/imgtrans"
	"sotto/internal/platform"
)

// Result holds the rendered translated image and resolved language metadata.
type Result struct {
	Image        image.Image
	Bitmap       *ui.Bitmap
	Regions      []imgtrans.Region
	DetectedLang string
	TargetLang   string
}

// Actions bridges background translation and image export from the app layer.
type Actions struct {
	Translate func(ctx context.Context, original image.Image, regions []imgtrans.Region, sourceLang, targetLang string, progress func(Result)) (Result, error)
	Export    func(img image.Image, save bool)
	Workspace func() uint64
}

// Manager owns active in-place screenshot translation panels on the main thread.
type Manager struct {
	Actions   Actions
	panels    []*panel
	suspended bool
}

type panelWindow interface {
	Bounds() mygo.Rectangle
	SetBounds(mygo.Rectangle)
	SetPosition(int, int)
	SetInputRegion([]mygo.Rectangle)
	ShowInactive()
	Hide()
	Close()
	Invalidate()
	Update(func())
	IsDestroyed() bool
}

type nativeWindow struct{ *mygo.Window }

func (w nativeWindow) Bounds() mygo.Rectangle               { return w.Window.Bounds() }
func (w nativeWindow) SetBounds(r mygo.Rectangle)           { w.Window.SetBounds(r) }
func (w nativeWindow) SetPosition(x, y int)                 { w.Window.SetPosition(x, y) }
func (w nativeWindow) SetInputRegion(rects []mygo.Rectangle) { w.Window.SetInputRegion(rects) }
func (w nativeWindow) ShowInactive()                        { w.Window.ShowInactive() }
func (w nativeWindow) Hide()                                { w.Window.Hide() }
func (w nativeWindow) Close()                               { w.Window.Close() }
func (w nativeWindow) Invalidate()                          { w.Window.Invalidate() }
func (w nativeWindow) Update(fn func())                     { w.Window.Update(fn) }
func (w nativeWindow) IsDestroyed() bool                    { return w.Window.IsDestroyed() }

// Session lets the background OCR/translation pipeline update a live panel
// without touching UI state directly.
type Session struct {
	panel  *panel
	ctx    context.Context
	cancel context.CancelFunc
}

func (s *Session) Context() context.Context {
	if s == nil {
		return context.Background()
	}
	return s.ctx
}

func (s *Session) SetRecognized(regions []imgtrans.Region) {
	if s == nil || s.panel == nil {
		return
	}
	p := s.panel
	p.runOnUI(func() {
		if p.closed || s.ctx.Err() != nil {
			return
		}
		p.regions = slices.Clone(regions)
		p.phase = phaseTranslating
		p.errMsg = ""
		p.win.Invalidate()
	})
}

func (s *Session) UpdateProgress(res Result) {
	if s == nil || s.panel == nil {
		return
	}
	p := s.panel
	p.runOnUI(func() {
		if p.closed || s.ctx.Err() != nil {
			return
		}
		p.applyProgress(p.jobSeq, res)
	})
}

func (s *Session) Complete(res Result, errMsg string) {
	if s == nil || s.panel == nil {
		return
	}
	p := s.panel
	p.runOnUI(func() {
		if p.closed || s.ctx.Err() != nil {
			return
		}
		p.applyResult(p.jobSeq, res, errMsg)
	})
}

func (s *Session) Fail(errMsg string) {
	if s == nil || s.panel == nil {
		return
	}
	p := s.panel
	p.runOnUI(func() {
		if p.closed || s.ctx.Err() != nil {
			return
		}
		p.phase = phaseError
		p.errMsg = errMsg
		p.win.Invalidate()
	})
}

func (s *Session) Close() {
	if s == nil || s.panel == nil {
		return
	}
	s.cancel()
	p := s.panel
	p.runOnUI(func() {
		if !p.closed && !p.win.IsDestroyed() {
			p.win.Close()
		}
	})
}

type panelPhase int

const (
	phaseReady panelPhase = iota
	phaseRecognizing
	phaseTranslating
	phaseError
)

type panel struct {
	owner      *Manager
	win        panelWindow
	cursor     func() mygo.Point
	workArea   func(mygo.Rectangle) mygo.Rectangle
	popup      func()
	workspace  uint64
	ready      bool
	closed     bool

	original    image.Image
	origBitmap  *ui.Bitmap
	translated  image.Image
	transBitmap *ui.Bitmap
	regions     []imgtrans.Region

	sourceLang     string
	targetLang     string
	detectedLang   string
	resolvedTarget string

	phase        panelPhase
	errMsg       string
	compare      bool
	showOriginal bool

	// imgRect tracks the single-view image bounds in global logical coordinates.
	imgRect        mygo.Rectangle
	initial        image.Point
	layout         panelLayout
	scaleRemainder float64

	drag       bool
	dragOrigin mygo.Rectangle
	dragDown   mygo.Point

	resizing    resizeCorner
	resizeStart mygo.Rectangle
	resizeDown  mygo.Point
	hoverCorner resizeCorner

	feedback      string
	feedbackUntil time.Time

	mu        sync.Mutex
	lifeCtx   context.Context
	lifeStop  context.CancelFunc
	jobCancel context.CancelFunc
	jobSeq    uint64
}

// Show opens a new floating in-place translation window anchored over region.
func (m *Manager) Show(original image.Image, origBitmap *ui.Bitmap, region mygo.Rectangle, defaultTarget string, workspace uint64) *Session {
	lifeCtx, lifeStop := context.WithCancel(context.Background())
	if region.Width < 1 {
		region.Width = max(1, original.Bounds().Dx())
	}
	if region.Height < 1 {
		region.Height = max(1, original.Bounds().Dy())
	}

	p := &panel{
		owner:      m,
		workspace:  workspace,
		original:   original,
		origBitmap: origBitmap,
		sourceLang: "auto",
		targetLang: cmp.Or(defaultTarget, config.DefaultTargetLanguage),
		phase:      phaseRecognizing,
		imgRect:    region,
		initial:    image.Pt(region.Width, region.Height),
		cursor:     mygo.Screen.CursorScreenPoint,
		workArea: func(r mygo.Rectangle) mygo.Rectangle {
			pt := mygo.Point{X: r.X + r.Width/2, Y: r.Y + r.Height/2}
			return mygo.Screen.DisplayNearestPoint(pt).WorkArea
		},
		lifeCtx:  lifeCtx,
		lifeStop: lifeStop,
	}
	p.layout = computeLayout(p.imgRect, p.compare, p.workArea(p.imgRect))
	frame := p.layout.frame

	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "Sotto 截图翻译", Content: ui.View(p.view), Hidden: true, Frameless: true,
		Transparent: true, Panel: true, SkipTaskbar: true, AlwaysOnTop: true, DisableResize: true,
		DisableMaximize: true, DisableFullScreen: true, DisableShadow: true,
		X: frame.X, Y: frame.Y, Width: frame.Width, Height: frame.Height,
	})
	p.win = nativeWindow{w}
	p.popup = func() {
		if !p.closed {
			p.contextMenu().Popup(w)
		}
	}
	platform.ConfigureOverlayWindow(w)
	w.SetVisibleOnAllWorkspaces(false)
	p.applyLayout()

	m.panels = append(m.panels, p)
	w.OnReadyToShow(func() {
		p.ready = true
		if !m.suspended && !p.closed {
			w.ShowInactive()
		}
	})
	w.OnClosed(p.onClosed)

	return &Session{panel: p, ctx: lifeCtx, cancel: lifeStop}
}

func (p *panel) runOnUI(fn func()) {
	if p.win == nil {
		return
	}
	p.win.Update(fn)
}

func (p *panel) onClosed() {
	p.closed = true
	p.cancelJobs()
	p.owner.panels = slices.DeleteFunc(p.owner.panels, func(other *panel) bool { return other == p })
	p.original = nil
	p.origBitmap = nil
	p.translated = nil
	p.transBitmap = nil
	p.regions = nil
}

func (p *panel) cancelJobs() {
	p.mu.Lock()
	cancelJob := p.jobCancel
	p.jobCancel = nil
	stopLife := p.lifeStop
	p.mu.Unlock()
	if cancelJob != nil {
		cancelJob()
	}
	if stopLife != nil {
		stopLife()
	}
}

func (p *panel) applyLayout() {
	work := mygo.Rectangle{}
	if p.workArea != nil {
		work = p.workArea(p.imgRect)
	}
	p.layout = computeLayout(p.imgRect, p.compare, work)
	if p.win != nil && !p.win.IsDestroyed() {
		p.win.SetBounds(p.layout.frame)
		p.win.SetInputRegion(p.layout.inputRegions())
		p.win.Invalidate()
	}
}

func (p *panel) applyProgress(seq uint64, res Result) {
	if seq != p.jobSeq || p.closed || p.phase != phaseTranslating {
		return
	}
	if res.Image != nil {
		p.translated = res.Image
	}
	if res.Bitmap != nil {
		p.transBitmap = res.Bitmap
	}
	if res.DetectedLang != "" {
		p.detectedLang = res.DetectedLang
	}
	if res.TargetLang != "" {
		p.resolvedTarget = res.TargetLang
	}
	p.win.Invalidate()
}

func (p *panel) applyResult(seq uint64, res Result, errMsg string) {
	if seq != p.jobSeq || p.closed {
		return
	}
	if errMsg != "" {
		p.phase = phaseError
		p.errMsg = errMsg
		p.win.Invalidate()
		return
	}
	if res.Image != nil {
		p.translated = res.Image
	}
	if res.Bitmap != nil {
		p.transBitmap = res.Bitmap
	}
	if len(res.Regions) > 0 {
		p.regions = slices.Clone(res.Regions)
	}
	if res.DetectedLang != "" {
		p.detectedLang = res.DetectedLang
	}
	if res.TargetLang != "" {
		p.resolvedTarget = res.TargetLang
	}
	p.phase = phaseReady
	p.errMsg = ""
	p.showOriginal = false
	p.win.Invalidate()
}

func (p *panel) retranslate() {
	if p.closed || p.phase == phaseRecognizing || len(p.regions) == 0 || p.owner == nil || p.owner.Actions.Translate == nil {
		return
	}
	p.mu.Lock()
	if p.jobCancel != nil {
		p.jobCancel()
	}
	ctx, cancel := context.WithCancel(p.lifeCtx)
	p.jobCancel = cancel
	p.jobSeq++
	seq := p.jobSeq
	p.mu.Unlock()

	p.phase = phaseTranslating
	p.errMsg = ""
	p.win.Invalidate()

	original := p.original
	regions := slices.Clone(p.regions)
	sourceLang, targetLang := p.sourceLang, p.targetLang
	translate := p.owner.Actions.Translate
	go func() {
		defer cancel()
		res, err := translate(ctx, original, regions, sourceLang, targetLang, func(partial Result) {
			if ctx.Err() != nil {
				return
			}
			p.runOnUI(func() {
				p.applyProgress(seq, partial)
			})
		})
		if ctx.Err() != nil {
			return
		}
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		}
		p.runOnUI(func() {
			p.applyResult(seq, res, errMsg)
		})
	}()
}

func (p *panel) setSourceLang(code string) {
	if p.sourceLang == code {
		return
	}
	p.sourceLang = code
	if code != "auto" {
		p.detectedLang = ""
	}
	p.retranslate()
}

func (p *panel) setTargetLang(code string) {
	if p.targetLang == code {
		return
	}
	p.targetLang = code
	if code != "auto" {
		p.resolvedTarget = ""
	}
	p.retranslate()
}

func (p *panel) effectiveSourceLang() string {
	if p.sourceLang != "auto" {
		return p.sourceLang
	}
	return p.detectedLang
}

func (p *panel) effectiveTargetLang() string {
	if p.targetLang != "auto" {
		return p.targetLang
	}
	return p.resolvedTarget
}

func (p *panel) canSwapLanguages() bool {
	if p.phase == phaseRecognizing || p.phase == phaseTranslating {
		return false
	}
	src := p.effectiveSourceLang()
	dst := p.effectiveTargetLang()
	return src != "" && dst != "" && src != dst
}

func (p *panel) swapLanguages() {
	if !p.canSwapLanguages() {
		return
	}
	nextSource := p.effectiveTargetLang()
	nextTarget := p.effectiveSourceLang()
	p.sourceLang = nextSource
	p.targetLang = nextTarget
	p.detectedLang = ""
	p.resolvedTarget = ""
	p.retranslate()
}

func (p *panel) toggleCompare() {
	p.compare = !p.compare
	if p.compare {
		p.showOriginal = false
	}
	p.applyLayout()
}

func (p *panel) exportImage(save bool, now time.Time) {
	img := p.translated
	if img == nil {
		img = p.original
	}
	if img == nil || p.owner == nil || p.owner.Actions.Export == nil {
		return
	}
	p.owner.Actions.Export(img, save)
	if !save {
		p.showFeedback("已复制译图", now)
	}
}

func (p *panel) showFeedback(msg string, at time.Time) {
	p.feedback = msg
	p.feedbackUntil = at.Add(1100 * time.Millisecond)
	if p.win != nil {
		p.win.Invalidate()
	}
}

func (p *panel) adjustZoom(x, y float32, factor float64, at time.Time) {
	if p.imgRect.Width < 1 || p.imgRect.Height < 1 || p.original == nil {
		return
	}
	if p.initial.X == 0 {
		p.initial = image.Pt(p.imgRect.Width, p.imgRect.Height)
	}
	var next mygo.Rectangle
	if factor == 0 {
		next = anchoredImageRect(p.imgRect, x, y, p.initial.X, p.initial.Y)
		p.scaleRemainder = 0
	} else {
		current := float64(max(p.imgRect.Width, p.imgRect.Height))
		desired := current*factor + p.scaleRemainder
		next = zoomImageRect(p.imgRect, p.original.Bounds().Size(), x, y, desired/current)
		p.scaleRemainder = desired - float64(max(next.Width, next.Height))
		if math.Abs(p.scaleRemainder) > 0.5 {
			p.scaleRemainder = 0
		}
	}
	if next != p.imgRect {
		p.imgRect = next
		p.applyLayout()
	}
	pct := float64(max(next.Width, next.Height)) / float64(max(p.initial.X, p.initial.Y))
	p.showFeedback(fmt.Sprintf("%.0f%%", pct*100), at)
}

func (p *panel) zoomCentered(factor float64, at time.Time) {
	p.adjustZoom(float32(p.imgRect.Width)/2, float32(p.imgRect.Height)/2, factor, at)
}

func (p *panel) contextMenu() *mygo.Menu {
	item := func(id, label, key string, run func()) *mygo.MenuItem {
		return &mygo.MenuItem{ID: id, Label: label, Accelerator: key, Click: func(*mygo.MenuItem, *mygo.Window) {
			if !p.closed {
				run()
			}
		}}
	}

	side := max(p.imgRect.Width, p.imgRect.Height)
	larger := item("zoomIn", "放大", "Plus", func() { p.zoomCentered(zoomStep, time.Now()) })
	larger.Disabled = side >= maxZoomSide
	smaller := item("zoomOut", "缩小", "-", func() { p.zoomCentered(1/zoomStep, time.Now()) })
	smaller.Disabled = side <= minZoomSide
	reset := item("resetZoom", "恢复初始大小", "0", func() { p.zoomCentered(0, time.Now()) })
	reset.Disabled = image.Pt(p.imgRect.Width, p.imgRect.Height) == p.initial

	peekLabel := "查看原图"
	if p.showOriginal {
		peekLabel = "查看译图"
	}
	peek := item("peekOriginal", peekLabel, "Space", func() {
		if !p.compare {
			p.showOriginal = !p.showOriginal
			p.win.Invalidate()
		}
	})
	peek.Disabled = p.compare || p.transBitmap == nil

	compareItem := item("compare", "左右并排对照", "", p.toggleCompare)
	compareItem.Type = mygo.MenuItemCheckbox
	compareItem.Checked = p.compare
	compareItem.Disabled = p.transBitmap == nil

	retrans := item("retranslate", "重新翻译", "", p.retranslate)
	retrans.Disabled = p.phase == phaseRecognizing || p.phase == phaseTranslating || len(p.regions) == 0

	hasResult := p.transBitmap != nil
	copyImg := item("copy", "复制译图", "CmdOrCtrl+C", func() { p.exportImage(false, time.Now()) })
	copyImg.Disabled = !hasResult
	saveImg := item("save", "保存译图…", "CmdOrCtrl+S", func() { p.exportImage(true, time.Now()) })
	saveImg.Disabled = !hasResult

	return mygo.NewMenu([]*mygo.MenuItem{
		peek,
		compareItem,
		mygo.Separator(),
		copyImg,
		saveImg,
		mygo.Separator(),
		larger, smaller, reset,
		mygo.Separator(),
		retrans,
		mygo.Separator(),
		item("close", "关闭", "Escape", p.win.Close),
	})
}

// Suspend hides active overlays during screen capture and restores them afterward.
func (m *Manager) Suspend() func() {
	m.suspended = true
	for _, p := range m.panels {
		p.win.Hide()
	}
	return func() {
		m.suspended = false
		for _, p := range slices.Clone(m.panels) {
			if p.ready && !p.closed {
				p.win.ShowInactive()
			}
		}
	}
}

// Close closes every open screenshot translation overlay and cancels active work.
func (m *Manager) Close() {
	for _, p := range slices.Clone(m.panels) {
		p.cancelJobs()
		if !p.win.IsDestroyed() {
			p.win.Close()
		}
	}
}

// CloseStale closes overlays created in another workspace (macOS Space switches).
func (m *Manager) CloseStale(workspace uint64) {
	for _, p := range slices.Clone(m.panels) {
		if p.workspace != workspace {
			p.cancelJobs()
			if !p.win.IsDestroyed() {
				p.win.Close()
			}
		}
	}
}

// RefreshDisplays recomputes layouts after display topology changes.
func (m *Manager) RefreshDisplays() {
	for _, p := range slices.Clone(m.panels) {
		if !p.closed {
			p.applyLayout()
		}
	}
}

func (m *Manager) currentWorkspace() uint64 {
	if m.Actions.Workspace != nil {
		return m.Actions.Workspace()
	}
	return platform.WorkspaceGeneration()
}
