// Package historyview implements the native translation history window.
package historyview

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"sotto/internal/config"
	"sotto/internal/history"
	"sotto/internal/ui/shared"
	"sotto/internal/usermessage"
)

const pageSize = 30
const searchDelay = 100 * time.Millisecond

type Actions struct {
	OpenStore          func(context.Context) error
	Run                func(func())
	Post               func(func())
	Copy               func(string) error
	Speak              func(text, lang string, waiting func(bool), onDone func(error)) func()
	Close              func()
	OpenServices       func()
	GetSettings        func() config.Settings
	DictionaryEligible func(history.Entry) bool // runs on a detail worker after source preprocessing
	Retry              func(history.Entry, history.Task) (RetryResult, error)
}

// RetryResult contains a completed translation that could not be added to the
// saved results. It is local to the current selection.
type RetryResult struct {
	Text, Notice string
	Type         history.ResultType
}

type retryState struct {
	task       history.Task
	pending    bool
	err        error
	lastErr    error
	result     RetryResult
	resultTask history.Task
}

// View owns UI state on the main thread. Jobs only retain snapshots and
// publish through Actions.Post; no widget or UI context crosses that boundary.
type View struct {
	store   *history.Store
	actions Actions
	now     func() time.Time

	life, queryCtx      context.Context
	cancel, cancelQuery context.CancelFunc
	cancelDetail        context.CancelFunc
	revision            uint64

	search                       *ui.Signal[string]
	query, requestedQuery        string
	searchDue                    time.Time
	buckets                      dayBuckets // shared by the committed page and its counts
	pageRevision, pageRemovals   uint64
	cancelSearch                 func()
	more, loading, ready, older  bool
	refreshing                   bool
	loadError, detailError       bool
	entries                      []history.Entry
	rows                         *ui.Signal[[]railRow]
	selected, detailTarget       int64
	dictionaryEligible           bool
	entry                        history.Entry
	results                      []history.Result
	status                       string
	speechStatus                 string
	copySerial                   uint64
	playback                     shared.Playback
	clearOpen, providerOpen      *ui.Signal[bool]
	deleting                     bool
	retries                      map[int64]retryState
	manualCollapse               map[string]bool
	sourceExpanded, sourceManual bool
	detailMeasure                detailMeasurement
	groupCounts                  [3]int64
	hasGroupCounts               bool
	feedback                     *ui.Signal[*copyFeedback]
	copiedKey                    *ui.Signal[string]
	rail                         *ui.ListElement[railRow, int64]
	detailScroll                 *ui.ScrollState
	searchField                  ui.Element
	activeID                     *ui.Signal[int64]
	detail                       *ui.Signal[detailContent]
	summary                      *ui.Signal[pageSummary]
	preferences                  *ui.Signal[preferences]
	session                      *ui.Signal[context.Context]
	speech                       *ui.Signal[speechState]
}

type copyFeedback struct{ key, message string }
type speechState struct {
	key     string
	waiting bool
}
type detailContent struct {
	entry              history.Entry
	results            []history.Result
	query              string
	failed, dictionary bool
	retry              retryState
}
type preferences struct {
	services config.ServiceSettings
	formats  []string
}
type pageSummary struct {
	status, query                                             string
	count, total                                              int
	ready, failed, loading, more, counted, deleting, hasEntry bool
}

func (v *View) publishSummary() {
	v.summary.Set(pageSummary{
		status: v.status, query: v.query, count: len(v.entries), total: v.totalCount(),
		ready: v.ready, failed: v.loadError, loading: v.loading, more: v.more,
		counted: v.hasGroupCounts, deleting: v.deleting, hasEntry: v.entry.ID != 0,
	})
}

func (v *View) publishDetail() {
	v.activeID.Set(v.selected)
	v.detail.Set(detailContent{
		entry: v.entry, results: v.results, query: v.query, failed: v.detailError,
		dictionary: v.dictionaryEligible, retry: v.retries[v.selected],
	})
	v.publishSummary()
}

func (v *View) refreshPreferences() {
	cfg := v.actions.GetSettings()
	if !slices.Equal(v.preferences.Peek().services, cfg.Services) {
		v.providerOpen.Set(false)
	}
	v.preferences.Set(preferences{cfg.Services.Clone(), slices.Clone(cfg.Translation.CopyFormats)})
}

type detailMeasurement struct {
	entryID           int64
	width             float32
	query             string
	resultCount       int
	sourceOverflow    bool
	sourceMatchHidden bool
	defaultCollapsed  map[string]bool
}

func New(store *history.Store, actions Actions, now func() time.Time) *View {
	if actions.Run == nil {
		actions.Run = func(work func()) { go work() }
	}
	v := &View{store: store, actions: actions, now: now,
		search: ui.NewSignal(""), clearOpen: ui.NewSignal(false), providerOpen: ui.NewSignal(false),
		feedback: ui.NewSignal[*copyFeedback](nil), copiedKey: ui.NewSignal(""),
		detailScroll: ui.NewScrollState(), activeID: ui.NewSignal(int64(0)), session: ui.NewSignal[context.Context](nil),
		rows: ui.NewSignalFunc([]railRow(nil), slices.Equal[[]railRow]),
		detail: ui.NewSignalFunc(detailContent{}, func(a, b detailContent) bool {
			return a.entry == b.entry && a.query == b.query && a.failed == b.failed && a.dictionary == b.dictionary && reflect.DeepEqual(a.retry, b.retry) && slices.Equal(a.results, b.results)
		}),
		preferences: ui.NewSignalFunc(preferences{}, func(a, b preferences) bool {
			return slices.Equal(a.services, b.services) && slices.Equal(a.formats, b.formats)
		}),
		summary: ui.NewSignal(pageSummary{}), speech: ui.NewSignal(speechState{}),
	}
	v.playback = shared.Playback{Post: actions.Post, Changed: func(key string, waiting bool) { v.speech.Set(speechState{key, waiting}) }}
	return v
}

func (v *View) Open() {
	if v.life == nil {
		v.life, v.cancel = context.WithCancel(context.Background())
		v.search.Set("")
		v.query, v.status = "", ""
		v.searchDue, v.buckets = time.Time{}, dayBuckets{}
		v.older, v.deleting = false, false
		v.clearOpen.Set(false)
		v.providerOpen.Set(false)
		v.retries = make(map[int64]retryState)
		v.resetDetailDisclosure()
		v.groupCounts, v.hasGroupCounts = [3]int64{}, false
		v.session.Set(v.life)
		v.feedback.Set(nil)
		v.copiedKey.Set("")
		v.ready, v.loadError = false, false
		v.entries = nil
		v.rows.Set(nil)
		v.commitDetail(0, history.Entry{}, nil, nil)
		v.reset(true)
	}
	v.refreshPreferences()
	v.searchField.Focus()
}

func (v *View) Dispose() {
	v.StopPlayback()
	if v.life != nil {
		v.cancel()
		v.life = nil
		v.feedback.Set(nil)
		v.copiedKey.Set("")
		v.session.Set(nil)
		v.stopSearch()
	}
}

// Dismiss also cancels callbacks that haven't reached the clipboard yet.
func (v *View) Dismiss() {
	if v.life == nil {
		return
	}
	v.Dispose()
	v.actions.Close()
}

func (v *View) Refresh() {
	if v.life == nil {
		return
	}
	v.refreshPreferences()
	if v.searchDue.IsZero() && (v.revision != v.store.Revision() || v.ready && !v.refreshing && groupBounds(v.now()) != v.buckets) {
		v.reset(false)
	}
}

func (v *View) reset(clearSelection bool) {
	query := strings.TrimSpace(v.search.Peek())
	clearSelection = clearSelection || query != v.query
	id := v.navigationID()
	if clearSelection {
		id = 0
	}
	if v.cancelQuery != nil {
		v.cancelQuery()
	}
	v.cancelDetailRead()
	ctx, cancel := context.WithCancel(v.life)
	v.queryCtx, v.cancelQuery = ctx, cancel
	v.revision = v.store.Revision()
	v.requestedQuery = query
	v.refreshing, v.loading = true, false
	v.publishSummary()
	revision, older, buckets := v.revision, v.older, groupBounds(v.now())
	removals := v.store.RemovalRevision()
	previous, since, hadMore := v.entries, v.pageRevision, v.more
	if clearSelection || len(previous) <= pageSize || v.loadError || removals != v.pageRemovals {
		previous = nil
	}
	v.actions.Run(func() {
		var page []history.Entry
		var more bool
		var err error
		if !v.store.Initialized() && v.actions.OpenStore != nil {
			err = v.actions.OpenStore(ctx)
		}
		if err == nil {
			page, more, err = v.store.RefreshPage(ctx, query, previous, since, hadMore, pageSize)
		}
		var entry history.Entry
		var results []history.Result
		var detailErr error
		if err == nil {
			entry, detailErr = v.firstPageEntry(ctx, page, id, query, older, buckets)
			// Retaining only the detail would leave arrow navigation anchored to a missing row.
			for more && entry.ID != 0 {
				tail := page[len(page)-1]
				if tail.TranslatedMS < entry.TranslatedMS || tail.TranslatedMS == entry.TranslatedMS && tail.ID <= entry.ID {
					break
				}
				next, readErr := v.store.List(ctx, query, tail.Cursor(), pageSize+1)
				if readErr != nil {
					err = readErr
					entry = history.Entry{}
					break
				}
				more = len(next) > pageSize
				page = append(page, next[:min(len(next), pageSize)]...)
			}
			if detailErr == nil && entry.ID != 0 {
				results, detailErr = v.store.Results(ctx, entry.ID)
			}
		}
		dictionaryEligible := v.canLookup(entry)
		v.actions.Post(func() {
			if !v.queryCurrent(ctx, revision) {
				return
			}
			if clearSelection {
				if v.rail != nil {
					v.rail.ScrollTo(0, s.Start)
				}
				v.resetDetailDisclosure()
			}
			// Publish the list and first detail in the same frame so retained
			// results don't pass through an empty or partially updated view.
			v.query, v.entries, v.more = query, page, more
			v.buckets, v.pageRevision, v.pageRemovals = buckets, revision, removals
			v.hasGroupCounts = false
			v.rebuildRows()
			v.dictionaryEligible = dictionaryEligible
			v.refreshing, v.ready, v.loadError = false, true, err != nil
			v.commitDetail(entry.ID, entry, results, detailErr)
			if more && err == nil {
				v.loadCounts(ctx, revision, query, buckets.today, buckets.recent)
			}
		})
	})
}

func (v *View) loadCounts(ctx context.Context, revision uint64, query string, todayMS, recentMS int64) {
	v.actions.Run(func() {
		counts, err := v.store.GroupCounts(ctx, query, todayMS, recentMS)
		if err == nil {
			v.actions.Post(func() {
				if v.queryCurrent(ctx, revision) {
					v.groupCounts, v.hasGroupCounts = counts, true
					v.rebuildRows()
				}
			})
		}
	})
}

func (v *View) searchChanged(c *ui.Context) {
	next := strings.TrimSpace(v.search.Peek())
	if next == v.requestedQuery {
		return
	}
	v.copySerial++
	v.status = ""
	v.requestedQuery = next
	v.cancelQuery()
	v.cancelDetailRead()
	v.refreshing = true
	v.stopSearch()
	v.publishSummary()
	if next == "" {
		v.reset(true)
		return
	}
	v.searchDue = c.Now().Add(searchDelay)
	v.cancelSearch = c.After(searchDelay, func() {
		v.cancelSearch = nil
		v.searchDue = time.Time{}
		v.reset(true)
	})
}

func (v *View) stopSearch() {
	if v.cancelSearch != nil {
		v.cancelSearch()
		v.cancelSearch = nil
	}
	v.searchDue = time.Time{}
}

func (v *View) firstPageEntry(ctx context.Context, page []history.Entry, id int64, query string, older bool, buckets dayBuckets) (history.Entry, error) {
	visible := func(e history.Entry) bool { return older || query != "" || buckets.group(e) != 2 }
	if id != 0 {
		if i := slices.IndexFunc(page, func(e history.Entry) bool { return e.ID == id }); i >= 0 {
			if visible(page[i]) {
				return page[i], nil
			}
		} else {
			entry, err := v.store.Find(ctx, id, query)
			if err != nil && !errors.Is(err, history.ErrMissing) {
				return history.Entry{}, err
			}
			if err == nil && visible(entry) {
				return entry, nil
			}
		}
	}
	for _, entry := range page {
		if visible(entry) {
			return entry, nil
		}
	}
	return history.Entry{}, nil
}

// queryCurrent rejects late results before they can change the committed view.
func (v *View) queryCurrent(ctx context.Context, revision uint64) bool {
	if ctx.Err() != nil {
		return false
	}
	if v.store.Revision() != revision {
		v.reset(false)
		return false
	}
	return true
}

func (v *View) pageUsable() bool {
	return v.life != nil && !v.refreshing && strings.TrimSpace(v.search.Peek()) == v.query
}

func (v *View) detailUsable() bool {
	return v.pageUsable() && v.detailTarget == 0
}

func (v *View) navigationID() int64 {
	if v.detailTarget != 0 {
		return v.detailTarget
	}
	return v.selected
}

// loadPage is called by keyboard navigation and the virtual list's post-layout
// near-end callback. Neither layout nor painting performs database work.
func (v *View) loadPage() {
	if !v.pageUsable() || v.loading || !v.more || v.loadError || len(v.entries) == 0 {
		return
	}
	after := v.entries[len(v.entries)-1].Cursor()
	v.loading = true
	v.publishSummary()
	ctx, query, revision := v.queryCtx, v.query, v.revision
	v.actions.Run(func() {
		entries, err := v.store.List(ctx, query, after, pageSize+1)
		v.actions.Post(func() {
			if !v.queryCurrent(ctx, revision) {
				return
			}
			v.loading, v.ready = false, true
			if err != nil {
				v.loadError = true
				v.publishSummary()
				return
			}
			v.more = len(entries) > pageSize
			v.entries = append(v.entries, entries[:min(len(entries), pageSize)]...)
			v.rebuildRows()
			if v.navigationID() == 0 {
				v.selectFirst()
			}
		})
	})
}

func (v *View) selectFirst() {
	for _, e := range v.entries {
		if v.visible(e) {
			v.selectEntry(e.ID)
			return
		}
	}
}

func (v *View) selectEntry(id int64) {
	if !v.pageUsable() || v.navigationID() == id {
		return
	}
	v.StopPlayback()
	if id == v.selected {
		v.cancelDetailRead()
	} else if id == 0 {
		v.cancelDetailRead()
		v.commitDetail(0, history.Entry{}, nil, nil)
	} else {
		v.loadDetail(id)
	}
}

func (v *View) cancelDetailRead() {
	if v.cancelDetail != nil {
		v.cancelDetail()
		v.cancelDetail = nil
	}
	v.detailTarget = 0
}

func (v *View) resetDetailDisclosure() {
	v.manualCollapse = make(map[string]bool)
	v.sourceExpanded, v.sourceManual = false, false
}

func (v *View) commitDetail(id int64, entry history.Entry, results []history.Result, err error) {
	if v.selected != id {
		v.StopPlayback()
		v.providerOpen.Set(false)
		v.status = ""
		v.resetDetailDisclosure()
		v.feedback.Set(nil)
		v.copiedKey.Set("")
		v.detailScroll.ScrollTo(0, 0, ui.Animation{})
	}
	v.detailMeasure = detailMeasurement{}
	if err != nil || !slices.Equal(results, v.results) {
		v.providerOpen.Set(false)
	}
	v.selected, v.entry, v.results, v.detailError = id, entry, results, err != nil
	v.publishDetail()
}

func (v *View) loadDetail(id int64) {
	if !v.pageUsable() || id == 0 {
		return
	}
	v.cancelDetailRead()
	ctx, cancel := context.WithCancel(v.queryCtx)
	v.cancelDetail = cancel
	v.detailTarget = id
	query, revision := v.query, v.revision
	v.actions.Run(func() {
		entry, err := v.store.Find(ctx, id, query)
		var results []history.Result
		if err == nil {
			results, err = v.store.Results(ctx, id)
		}
		dictionaryEligible := v.canLookup(entry)
		v.actions.Post(func() {
			if !v.queryCurrent(ctx, revision) {
				return
			}
			v.cancelDetailRead()
			v.dictionaryEligible = dictionaryEligible
			v.commitDetail(id, entry, results, err)
		})
	})
}

func (v *View) StopPlayback() {
	v.playback.Stop()
	if v.status == v.speechStatus {
		v.status = ""
		v.publishSummary()
	}
}

func (v *View) speak(id int64, key, text, lang string) {
	text = strings.TrimSpace(text)
	// Refresh can temporarily disable starting speech while a stop button is visible.
	if id != v.selected || (!v.playback.Active(key) && (!v.detailUsable() || text == "")) {
		return
	}
	if v.status == v.speechStatus {
		v.status = ""
		v.publishSummary()
	}
	v.playback.Toggle(key, func(waiting func(bool), done func(error)) func() {
		return v.actions.Speak(text, lang, waiting, done)
	}, func(err error) {
		if v.detailUsable() {
			v.speechStatus = usermessage.Explicit(err, "朗读不可用")
			v.status = v.speechStatus
			v.publishSummary()
		}
	})
}

func (v *View) delete(id int64) {
	if v.deleting || id != 0 && !v.detailUsable() {
		return
	}
	v.deleting, v.status = true, ""
	v.publishSummary()
	ctx := v.life
	v.actions.Run(func() {
		// An explicitly confirmed mutation keeps running after the window closes.
		writeCtx := context.WithoutCancel(ctx)
		var err error
		if id == 0 {
			err = v.store.Clear(writeCtx)
		} else {
			err = v.store.Delete(writeCtx, id)
		}
		v.actions.Post(func() {
			if ctx.Err() != nil {
				return
			}
			v.deleting = false
			defer v.publishSummary()
			switch {
			case err == nil || errors.Is(err, history.ErrMissing):
				if id == 0 {
					clear(v.retries)
				} else {
					delete(v.retries, id)
				}
				v.Refresh()
			default:
				v.status = "无法删除翻译历史，请重试"
			}
		})
	})
}

func (v *View) hasResult(entryID int64, task history.Task) bool {
	retry := v.retries[entryID]
	return retry.result.Text != "" && retry.resultTask == task ||
		v.entry.ID == entryID && slices.ContainsFunc(v.results, func(result history.Result) bool {
			return result.Task == task
		})
}

func (v *View) canLookup(entry history.Entry) bool {
	return entry.ID != 0 && v.actions.DictionaryEligible != nil && v.actions.DictionaryEligible(entry)
}

func (v *View) providerEligible(services config.ServiceSettings, provider string) bool {
	return services.IsEnabled(provider) && services.KnowsService(provider) && (provider != "dictionary" || v.dictionaryEligible)
}

func (v *View) retry(entry history.Entry, task history.Task) {
	provider := task.Provider
	state := v.retries[entry.ID]
	services := v.actions.GetSettings().Services
	if !v.detailUsable() || v.entry.ID != entry.ID || state.pending ||
		v.actions.Retry == nil || !v.providerEligible(services, provider) {
		return
	}
	if state.task == task && state.err != nil {
		state.lastErr = state.err
	} else {
		state.lastErr = nil
	}
	state.task, state.pending, state.err = task, true, nil
	v.retries[entry.ID] = state
	v.publishDetail()
	life := v.life
	v.actions.Run(func() {
		result, err := v.actions.Retry(entry, task)
		v.actions.Post(func() {
			if life.Err() != nil || !v.retries[entry.ID].pending {
				return
			}
			if errors.Is(err, history.ErrMissing) {
				delete(v.retries, entry.ID)
			} else {
				state.pending, state.err, state.lastErr = false, err, nil
				if err == nil {
					state.result, state.resultTask = result, task
				}
				v.retries[entry.ID] = state
			}
			v.publishDetail()
			v.Refresh()
		})
	})
}

type dayBuckets struct{ today, recent int64 }

func groupBounds(now time.Time) dayBuckets {
	year, month, day := now.Date()
	today := time.Date(year, month, day, 0, 0, 0, 0, now.Location())
	return dayBuckets{today.UnixMilli(), today.AddDate(0, 0, -2).UnixMilli()}
}

func (b dayBuckets) group(e history.Entry) int {
	switch {
	case e.TranslatedMS >= b.today:
		return 0
	case e.TranslatedMS >= b.recent:
		return 1
	default:
		return 2
	}
}

func (v *View) visible(e history.Entry) bool {
	return v.older || v.query != "" || v.buckets.group(e) != 2
}

type railRow struct {
	group               int
	count               int
	expanded, searching bool
	entry               *history.Entry // nil for a group header
}

func (r railRow) key() int64 {
	if r.entry == nil {
		return -int64(r.group) - 1
	}
	return r.entry.ID
}

func (v *View) rebuildRows() {
	previous := -1
	rows := make([]railRow, 0, len(v.entries)+3)
	header := 0
	for i := range v.entries {
		e := &v.entries[i]
		group := v.buckets.group(*e)
		if group != previous {
			header = len(rows)
			rows = append(rows, railRow{group: group, expanded: v.older, searching: v.query != ""})
			previous = group
		}
		if v.hasGroupCounts {
			rows[header].count = int(v.groupCounts[group])
		} else {
			rows[header].count++
		}
		if group != 2 || v.older || v.query != "" {
			rows = append(rows, railRow{entry: e})
		}
	}
	if v.more && !v.hasGroupCounts && len(rows) != 0 {
		rows[header].count = 0
	}
	v.rows.Set(rows)
	v.publishSummary()
}

func (v *View) totalCount() int {
	if v.hasGroupCounts {
		return int(v.groupCounts[0] + v.groupCounts[1] + v.groupCounts[2])
	}
	return len(v.entries)
}

func (v *View) move(delta int) {
	if !v.pageUsable() {
		return
	}
	rows := v.rows.Peek()
	id := v.navigationID()
	i := slices.IndexFunc(rows, func(r railRow) bool { return r.entry != nil && r.entry.ID == id })
	if i < 0 && delta < 0 {
		i = len(rows)
	}
	for i += delta; i >= 0 && i < len(rows); i += delta {
		if rows[i].entry != nil {
			v.selectEntry(rows[i].entry.ID)
			if v.rail != nil {
				v.rail.ScrollTo(i, 0)
			}
			if delta > 0 && i >= len(rows)-3 && v.canExtend() {
				v.loadPage()
			}
			return
		}
	}
	if delta > 0 && v.canExtend() {
		v.loadPage()
	}
}

func (v *View) canExtend() bool {
	// Once the loaded tail is in a collapsed section, more pages in the
	// same section would not expose any new rows.
	return len(v.entries) != 0 && v.visible(v.entries[len(v.entries)-1])
}

func (v *View) toggleOlder() {
	if !v.pageUsable() {
		return
	}
	v.cancelDetailRead()
	v.older = !v.older
	v.rebuildRows()
	if v.older && v.selected == 0 {
		v.selectFirst()
	}
	if !v.older && v.entry.ID != 0 && !v.visible(v.entry) {
		v.selectFirst()
		if v.detailTarget == 0 {
			v.selectEntry(0)
		}
	}
}
