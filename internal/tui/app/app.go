// Package app hosts Statline's root Bubble Tea model: routing, global keys,
// the sync-event bridge, mouse zones, and layout composition.
package app

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/cli/go-gh/v2/pkg/browser"
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/byte2pixel/gh-statline/internal/config"
	"github.com/byte2pixel/gh-statline/internal/db"
	"github.com/byte2pixel/gh-statline/internal/doctor"
	"github.com/byte2pixel/gh-statline/internal/export"
	"github.com/byte2pixel/gh-statline/internal/gh"
	"github.com/byte2pixel/gh-statline/internal/metrics"
	"github.com/byte2pixel/gh-statline/internal/syncer"
	"github.com/byte2pixel/gh-statline/internal/text"
	"github.com/byte2pixel/gh-statline/internal/tui/keys"
	"github.com/byte2pixel/gh-statline/internal/tui/overlays"
	"github.com/byte2pixel/gh-statline/internal/tui/pages"
	"github.com/byte2pixel/gh-statline/internal/tui/theme"
	"github.com/byte2pixel/gh-statline/internal/tui/wizard"
)

// Deps is everything the TUI needs from the outside world, prepared by the
// root command before the program starts.
type Deps struct {
	DB      *sql.DB
	Store   *db.Store
	Cfg     config.Config
	Team    config.Team
	TeamID  int64
	Targets []syncer.Target
	Doer    gh.Doer
	// Now is the clock behind the time windows and open-PR aging; nil
	// means the wall clock. Tests pin it.
	Now func() time.Time
	// Clipboard receives an export; nil means the system clipboard
	// (export.ToClipboard). Tests capture the text instead.
	Clipboard func(text string) (native bool, err error)
	// Browser opens a URL; nil means gh's own launcher resolution, which
	// reads GH_BROWSER, then gh's browser setting, then BROWSER, then asks
	// the OS. Tests capture the URL instead.
	Browser func(url string) error
}

// openInBrowser is the production Browser. The launcher's own output is
// discarded: a chatty one would write over the frame.
func openInBrowser(url string) error {
	return browser.New("", io.Discard, io.Discard).Browse(url)
}

var windowPresets = []int{7, 14, 30, 90}

type route int

const (
	routeTeam route = iota
	routeCharts
	routeTrends
	routePerson
	routeSyncStatus
	numRoutes
)

type activeOverlay int

const (
	overlayNone activeOverlay = iota
	overlayRange
	overlayTeam
	overlayRepos
	overlayMembers
	// overlayWizard hosts the setup wizard over the page. Unlike the
	// modals it takes every key and the content area's size, and it ends
	// with wizard.DoneMsg.
	overlayWizard
)

type Model struct {
	deps  Deps
	theme theme.Theme
	keys  keys.KeyMap
	help  help.Model
	spin  spinner.Model
	z     *zone.Manager

	nav     router
	overlay activeOverlay
	// The concrete pages carry the typed data wiring; the registry below
	// serves every uniform concern (theme, size, keys, update, view).
	teamStats *pages.TeamStats
	charts    *pages.Charts
	trends    *pages.Trends
	person    *pages.Person
	// syncHealth is both the sync-status page and the source of the
	// warning badge's count, so the report has exactly one owner.
	syncHealth *pages.SyncStatus
	pages      [numRoutes]Page // every routed page, indexed by route
	ranger     overlays.RangePicker
	switcher   overlays.TeamSwitcher
	picker     overlays.RepoPicker
	members    overlays.MemberPicker
	wiz        wizard.Model

	winIdx int
	window metrics.Window
	custom bool
	// repoIDs narrows every number to these repos; nil means all of the
	// team's. One-shot per session, like a custom range: the ids are
	// cache-local and belong to the active team, so a team switch drops
	// them and nothing writes them to config.
	repoIDs []int64
	// loads numbers the loads of each source. Only the newest of a source
	// counts: an older one may land after it, with the numbers of a window,
	// repo filter, team or cache state that is gone. It is a pointer because
	// Init starts loads on a copy of the model that is then discarded.
	loads *[numLoadSrcs]int

	width, height int
	// themeLocked records that ui.theme named a palette, so a terminal
	// that answers the background query cannot overrule the file.
	themeLocked bool
	syncing     bool
	syncCancel  context.CancelFunc  // stops the running sync; nil when idle
	syncCh      <-chan syncer.Event // identifies the current run's event stream
	cancelling  bool                // s pressed mid-sync; the run is winding down
	quitting    bool                // quit requested; leave once the sync winds down
	syncStatus  string
	active      map[string]int // repo → PRs stored so far, while syncing
	flash       string
	// hint is the sort column's definition, shown for a few seconds after
	// the sort changes (#121). It takes the flash's slot and the flash's
	// timer, but not its tick mark: it is a fact about a column, not a
	// confirmation of something done.
	hint         string
	lastSyncDone time.Time
	err          error              // sync/export/app-level errors
	loadErrs     [numLoadSrcs]error // per-loader errors; each success clears only its own
}

func New(deps Deps) Model {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Clipboard == nil {
		deps.Clipboard = export.ToClipboard
	}
	if deps.Browser == nil {
		deps.Browser = openInBrowser
	}
	// ui.theme pins the palette. Without it, the app asks the terminal for
	// its background and assumes dark until the answer lands.
	dark, themeLocked := deps.Cfg.UI.ThemeMode()
	th := theme.New(dark)
	km := keys.Default()

	m := Model{
		deps:        deps,
		theme:       th,
		themeLocked: themeLocked,
		keys:        km,
		nav:         newRouter(km),
		help:        help.New(),
		spin:        spinner.New(spinner.WithSpinner(spinner.MiniDot)),
		z:           zone.New(),
		winIdx:      presetIndex(deps.Cfg.UI.Window),
		active:      map[string]int{},
		loads:       new([numLoadSrcs]int),
	}
	m.window = metrics.LastDays(windowPresets[m.winIdx], m.deps.Now())
	m.teamStats = pages.NewTeamStats(&m.theme, km, deps.Cfg.UI.Sort)
	m.teamStats.Zones = m.z
	m.charts = pages.NewCharts(&m.theme, km)
	m.charts.Zones = m.z
	m.trends = pages.NewTrends(&m.theme, km)
	m.trends.Zones = m.z
	m.person = pages.NewPerson(&m.theme)
	m.syncHealth = pages.NewSyncStatus(&m.theme, km)
	m.pages = [numRoutes]Page{
		routeTeam:       m.teamStats,
		routeCharts:     m.charts,
		routeTrends:     m.trends,
		routePerson:     m.person,
		routeSyncStatus: m.syncHealth,
	}
	m.setNoSync(deps.Team.NoSync)
	m.ranger = overlays.NewRangePicker(&m.theme, m.deps.Now())
	m.spin.Style = lipgloss.NewStyle().Foreground(th.Accent)
	return m
}

func presetIndex(w string) int {
	n, _ := strconv.Atoi(strings.TrimSuffix(w, "d"))
	for i, p := range windowPresets {
		if p == n {
			return i
		}
	}
	return 2 // 30d
}

// Messages internal to the app.
type dataMsg struct {
	load int // its number in Model.loads
	d    metrics.Dashboard
}

// loadSrc identifies which loader an error came from, so a success from one
// loader never masks a concurrent failure from another (loadData and
// loadTrends race on startup and sync completion).
type loadSrc int

const (
	srcData loadSrc = iota
	srcTrends
	srcPerson
	srcSyncHealth
	numLoadSrcs
)

type dataErrMsg struct {
	src  loadSrc
	load int
	err  error
}
type trendsMsg struct {
	load int
	data metrics.TrendData
}
type syncHealthMsg struct {
	load int
	rep  doctor.Report
}
type personMsg struct {
	load  int
	login string
	data  metrics.PersonData
	err   error
}
type syncEvMsg struct {
	ev syncer.Event
	ch <-chan syncer.Event
}
type syncClosedMsg struct{ ch <-chan syncer.Event }
type startSyncMsg struct{}
type quitTimeoutMsg struct{}
type exportedMsg struct {
	native bool
	text   string
	err    error
}
type openedMsg struct {
	label string // repo#number, for the flash or the error
	err   error
}
type clearFlashMsg struct{}

func (m Model) Init() tea.Cmd {
	cmds := make([]tea.Cmd, 0, 4)
	if !m.themeLocked {
		// A pinned theme has nothing to learn from the answer, and the
		// terminals that never send one are exactly who pinned it.
		cmds = append(cmds, tea.RequestBackgroundColor)
	}
	cmds = append(cmds,
		m.loadData(),
		m.loadTrends(),
		m.loadSyncHealth(),
		// Init has a value receiver, so calling startSync here would flip
		// m.syncing on a discarded copy and leave a window where the s key
		// launches a second engine. Route through Update instead, which runs
		// on the live model.
		func() tea.Msg { return startSyncMsg{} },
	)
	return tea.Batch(cmds...)
}

// nextLoad numbers a load of src that is about to start, which makes every
// earlier one stale.
func (m Model) nextLoad(src loadSrc) int {
	m.loads[src]++
	return m.loads[src]
}

func (m Model) loadData() tea.Cmd {
	dbh, filter, w, now := m.deps.DB, m.filter(), m.window, m.deps.Now()
	load := m.nextLoad(srcData)
	return func() tea.Msg {
		d, err := metrics.LoadDashboard(dbh, filter, w, now)
		if err != nil {
			return dataErrMsg{src: srcData, load: load, err: err}
		}
		return dataMsg{load: load, d: d}
	}
}

// loadTrends recomputes the weekly trajectory series. Unlike loadData it is
// window-independent (always the trailing trend weeks), so it runs on
// startup, sync completion, and team switches — but never on window changes.
func (m Model) loadTrends() tea.Cmd {
	dbh, filter, now := m.deps.DB, m.filter(), m.deps.Now()
	load := m.nextLoad(srcTrends)
	return func() tea.Msg {
		fail := func(err error) tea.Msg { return dataErrMsg{src: srcTrends, load: load, err: err} }
		d, err := metrics.TrendSeries(dbh, filter, metrics.TrendWeeks, now)
		if err != nil {
			return fail(err)
		}
		return trendsMsg{load: load, data: d}
	}
}

// openPerson loads a member's page to go to once the load lands, unless the
// user has moved on by then.
func (m *Model) openPerson(login string) tea.Cmd {
	m.nav.opening = login
	return m.loadPerson(login)
}

// loadPerson reads the numbers of a member's page. By itself it refreshes
// the page and never opens it.
func (m *Model) loadPerson(login string) tea.Cmd {
	dbh, filter, w := m.deps.DB, m.filter(), m.window
	load := m.nextLoad(srcPerson)
	return func() tea.Msg {
		d, err := metrics.LoadPerson(dbh, filter, w, login)
		return personMsg{load: load, login: login, data: d, err: err}
	}
}

// loadSyncHealth re-reads the per-repo sync bookkeeping. It runs on
// startup and after every sync, not on window changes: the cache's health
// has nothing to do with which period is on screen. Reading it from the
// database rather than from this session's sync events is the point — a
// repo that has been failing since yesterday is a warning the moment the
// app opens, before any sync has run.
func (m Model) loadSyncHealth() tea.Cmd {
	store, team, teamID, now := m.deps.Store, m.deps.Team, m.deps.TeamID, m.deps.Now()
	load := m.nextLoad(srcSyncHealth)
	return func() tea.Msg {
		rep, err := doctor.Load(store, team, teamID, now)
		if err != nil {
			return dataErrMsg{src: srcSyncHealth, load: load, err: err}
		}
		return syncHealthMsg{load: load, rep: rep}
	}
}

// filter is the one scope every loader reads: the team and the repo filter
// (bot and hidden-member exclusion lives in the database views). The person
// drill-down and the exports go through it too, so a repo filter can never
// show on one view and not another.
func (m Model) filter() metrics.Filter {
	return metrics.Filter{TeamID: m.deps.TeamID, RepoIDs: m.repoIDs}
}

// startSync launches a background sync unless one is already running, the
// app is quitting, or the team is local-only. It owns the syncing state flip
// so every caller — startup, the s key, and team switches — behaves
// identically.
func (m *Model) startSync() tea.Cmd {
	if m.syncing || m.quitting || m.deps.Team.NoSync {
		return nil
	}
	m.syncing = true
	m.keys.SetSyncing(true) // the footer now offers to cancel
	m.err = nil             // a fresh attempt supersedes the last sync/app error
	m.syncStatus = "starting sync…"
	engine := syncer.New(m.deps.Store, m.deps.Doer, syncer.Options{
		BackfillDays: m.deps.Cfg.Sync.BackfillDays,
		PageSize:     m.deps.Cfg.Sync.PageSize,
		Concurrency:  m.deps.Cfg.Sync.Concurrency,
	})
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan syncer.Event, 16)
	m.syncCancel = cancel
	m.syncCh = ch
	targets := m.deps.Targets
	go func() { _ = engine.SyncAll(ctx, targets, ch) }()
	return tea.Batch(waitForSync(ch), m.spin.Tick)
}

// releaseSync forgets the current run. Cancel is idempotent, so calling it
// after a natural Complete only frees the context.
func (m *Model) releaseSync() {
	if m.syncCancel != nil {
		m.syncCancel()
		m.syncCancel = nil
	}
	m.syncCh = nil
	m.syncing = false
	m.cancelling = false
	m.keys.SetSyncing(false)
	m.active = map[string]int{}
}

// cancelSync stops the running sync on the user's say-so but keeps its
// stream: the engine finishes the write it is on and closes the channel,
// and the usual end of run reloads whatever pages landed. Pressing again
// while it winds down changes nothing.
func (m *Model) cancelSync() {
	if !m.syncing || m.cancelling {
		return
	}
	m.cancelling = true
	if m.syncCancel != nil {
		m.syncCancel()
	}
	m.syncStatus = "cancelling sync…"
}

// endSync closes out the current run, finished or cancelled, and reloads
// everything it may have changed. A cancelled run says so in a flash and
// leaves the freshness line alone: "synced just now" after a cancel would
// vouch for a cache the run did not finish filling. Failures are not
// announced here either. That line is cleared on the next sync, so it
// could only ever say "something broke during the run you just watched";
// the badge reads the recorded state instead and survives restarts.
func (m *Model) endSync() tea.Cmd {
	cancelled := m.cancelling
	m.releaseSync()
	m.syncStatus = ""
	cmds := []tea.Cmd{m.reloadAll(), m.loadTrends(), m.loadSyncHealth()}
	if cancelled {
		m.flash = "sync cancelled"
		cmds = append(cmds, clearFlashLater())
	} else {
		m.lastSyncDone = m.deps.Now()
	}
	return tea.Batch(cmds...)
}

// requestQuit cancels a running sync and holds the quit until the engine's
// event stream closes, which SyncAll guarantees happens after its last
// database write, so the deferred DB close in cmd/root never races a write.
// A second press, or the fallback timer, quits without waiting.
func (m *Model) requestQuit() tea.Cmd {
	if m.quitting || !m.syncing {
		// Also blocks a not-yet-processed startSyncMsg from launching a sync
		// after the quit is already underway.
		m.quitting = true
		return tea.Quit
	}
	m.quitting = true
	if m.syncCancel != nil {
		m.syncCancel()
	}
	m.syncStatus = "cancelling sync…"
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return quitTimeoutMsg{} })
}

func waitForSync(ch <-chan syncer.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return syncClosedMsg{ch: ch}
		}
		return syncEvMsg{ev: ev, ch: ch}
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		if m.themeLocked { // ui.theme outranks whatever the terminal reports
			return m, nil
		}
		m.theme = theme.New(msg.IsDark())
		m.spin.Style = lipgloss.NewStyle().Foreground(m.theme.Accent)
		for _, p := range m.pages {
			p.SetTheme(&m.theme)
		}
		m.ranger.SetTheme(&m.theme)
		if m.overlay == overlayWizard {
			m.wiz = m.wiz.WithTheme(m.theme)
		}
		return m, nil

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.help.SetWidth(msg.Width) // the full help drops columns instead of wrapping
		m.layoutPages()
		// The pickers scroll inside the same area the pages get, so they
		// follow the resize too; harmless while they are closed.
		m.picker.SetHeight(m.contentHeight())
		m.members.SetHeight(m.contentHeight())
		if m.overlay == overlayWizard {
			return m, m.updateWizard(m.wizardSize())
		}
		return m, nil

	case overlays.RangeChosenMsg:
		m.overlay = overlayNone
		m.custom = true
		m.window = metrics.Range(msg.From, msg.To)
		return m, m.reloadAll()

	case overlays.RangeCancelledMsg:
		m.overlay = overlayNone
		return m, nil

	case overlays.TeamChosenMsg:
		m.overlay = overlayNone
		if msg.Name == m.deps.Team.Name {
			return m, nil
		}
		return m.activateTeam(msg.Name)

	case overlays.TeamCancelledMsg:
		m.overlay = overlayNone
		return m, nil

	case overlays.TeamDeleteMsg:
		return m.deleteTeam(msg.Name)

	case overlays.TeamAddMsg:
		return m.openWizard()

	case wizard.DoneMsg:
		m.overlay = overlayNone
		switch {
		case msg.Err != nil:
			m.err = fmt.Errorf("setup: %w", msg.Err)
			return m, nil
		case msg.Team == nil:
			m.openSwitcher() // backed out: back to where a was pressed
			return m, nil
		}
		return m.addTeam(*msg.Team)

	case overlays.ReposChosenMsg:
		m.overlay = overlayNone
		m.repoIDs = msg.IDs
		// Trends ignore the window but not the repo filter, and reloadAll
		// leaves them out on purpose, so they are asked for here by name.
		return m, tea.Batch(m.reloadAll(), m.loadTrends())

	case overlays.ReposCancelledMsg:
		m.overlay = overlayNone
		return m, nil

	case overlays.MembersChosenMsg:
		m.overlay = overlayNone
		return m.setHidden(msg.Hidden)

	case overlays.MembersCancelledMsg:
		m.overlay = overlayNone
		return m, nil

	case pages.SortChangedMsg:
		if m.deps.Cfg.UI.Sort != msg.Key {
			m.deps.Cfg.UI.Sort = msg.Key
			m.persistCfg()
		}
		m.hint = m.teamStats.SortDoc()
		return m, clearFlashLater()

	case pages.MemberChosenMsg:
		return m, m.openPerson(msg.Login)

	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" { // always quittable, even under a modal
			return m, m.requestQuit()
		}
		switch m.overlay {
		case overlayRange:
			var cmd tea.Cmd
			m.ranger, cmd = m.ranger.Update(msg)
			return m, cmd
		case overlayTeam:
			var cmd tea.Cmd
			m.switcher, cmd = m.switcher.Update(msg)
			return m, cmd
		case overlayRepos:
			var cmd tea.Cmd
			m.picker, cmd = m.picker.Update(msg)
			return m, cmd
		case overlayMembers:
			var cmd tea.Cmd
			m.members, cmd = m.members.Update(msg)
			return m, cmd
		case overlayWizard:
			return m, m.updateWizard(msg)
		}
		// The active page gets first refusal (grid navigation, fullscreen
		// toggling); unclaimed keys fall through to the global keymap.
		if m.pageShown() && m.page().HandleKey(msg) {
			return m, nil
		}
		return m.handleKey(msg)

	case tea.MouseClickMsg:
		if m.overlay != overlayNone {
			return m, nil
		}
		return m.handleClick(msg)

	case tea.MouseWheelMsg:
		if m.overlay != overlayNone || !m.pageShown() {
			return m, nil
		}
		delta := 3
		if msg.Mouse().Button == tea.MouseWheelUp {
			delta = -3
		}
		m.page().Scroll(delta)
		return m, nil

	case dataMsg:
		if msg.load != m.loads[srcData] {
			return m, nil
		}
		m.loadErrs[srcData] = nil
		m.teamStats.SetData(msg.d.Rows)
		// The open drill-down's headline is a copy of its table row, and its
		// own reload, the shorter one, usually lands before the table's.
		if m.nav.cur == routePerson {
			m.person.SetRow(m.teamStats.RowFor(m.person.Login))
		}
		return m, m.charts.SetData(msg.d)

	case trendsMsg:
		if msg.load != m.loads[srcTrends] {
			return m, nil
		}
		m.loadErrs[srcTrends] = nil
		m.trends.SetData(msg.data)
		return m, nil

	case syncHealthMsg:
		if msg.load != m.loads[srcSyncHealth] {
			return m, nil
		}
		m.loadErrs[srcSyncHealth] = nil
		m.syncHealth.SetData(msg.rep)
		return m, nil

	case personMsg:
		if msg.load != m.loads[srcPerson] {
			return m, nil
		}
		m.loadErrs[srcPerson] = msg.err
		if msg.err != nil {
			// Still waiting, the page would open by itself at the next reload.
			m.nav.opening = ""
			return m, nil
		}
		// Only the load of a member the user still waits for opens the page.
		// Any other is a reload, or belongs to a page left before it opened.
		switch {
		case m.nav.opening != "" && msg.login == m.nav.opening:
			m.nav.to(routePerson)
		case !strings.EqualFold(msg.login, m.person.Login):
			return m, nil
		}
		// The row's login, not the message's: the cache may have learned the
		// account's capitals since this drill-down opened.
		row := m.teamStats.RowFor(msg.login)
		m.person.SetData(row.Login, row, msg.data.Repos, msg.data.Activity)
		return m, nil

	case dataErrMsg:
		if msg.load != m.loads[msg.src] {
			return m, nil
		}
		m.loadErrs[msg.src] = msg.err
		return m, nil

	case startSyncMsg:
		return m, m.startSync()

	case quitTimeoutMsg:
		if m.quitting { // the sync did not wind down in time; leave anyway
			return m, tea.Quit
		}
		return m, nil

	case pages.ChartTickMsg:
		// Straight to the charts page, not the active one: the bar springs
		// keep settling while another tab is in front.
		return m, m.charts.Update(msg)

	case syncEvMsg:
		if msg.ch != m.syncCh {
			// A cancelled run's stream: drop the event and stop pumping it.
			// The engine exits on its own now that its context is done.
			return m, nil
		}
		if m.quitting {
			// Keep draining so the engine can finish, but the only event
			// that matters now is the end of the run.
			if _, done := msg.ev.(syncer.Complete); done {
				return m, tea.Quit
			}
			return m, waitForSync(msg.ch)
		}
		if _, done := msg.ev.(syncer.Complete); done {
			// No waitForSync here: the channel close that follows Complete
			// carries no news, and pumping it would reload everything twice.
			return m, m.endSync()
		}
		if m.cancelling {
			// The run is winding down. What it still reports is not news,
			// and would write over the line that says so.
			return m, waitForSync(msg.ch)
		}
		switch ev := msg.ev.(type) {
		case syncer.RepoStarted:
			m.active[ev.Repo] = 0
			m.syncStatus = m.syncSummary()
		case syncer.RepoPage:
			m.active[ev.Repo] = ev.PRs
			m.syncStatus = m.syncSummary()
		case syncer.RateLimited:
			// Local time with the zone attached. Everything else statline
			// shows is UTC, so an unlabelled wall clock is a coin flip.
			m.syncStatus = "rate limited until " + ev.Until.Local().Format("15:04 MST")
		case syncer.RepoDone:
			// The error is not raised here: the engine has already recorded
			// it against the repo, and the sync-status view shows it whole
			// and per repo instead of shearing one of them into the status
			// bar and hiding the freshness line behind it. A failure that
			// could not even be recorded surfaces through the health load,
			// which reads the same broken database.
			delete(m.active, ev.Repo)
			m.syncStatus = m.syncSummary()
		case syncer.Classifying:
			// The pass after the walk. A failure is not a repo failure and
			// has no row to live on, so it flashes; the S view carries the
			// count that is left and the next sync resumes it.
			if ev.Err != nil {
				m.flash = "review classification stopped: " + ev.Err.Error()
				return m, tea.Batch(waitForSync(msg.ch), clearFlashLater())
			}
			m.syncStatus = fmt.Sprintf("classifying reviews · %d/%d", ev.Done, ev.Total)
		}
		return m, waitForSync(msg.ch)

	case syncClosedMsg:
		if msg.ch != m.syncCh {
			return m, nil
		}
		if m.quitting {
			return m, tea.Quit
		}
		// Reachable when the engine closes its stream without a Complete,
		// which a cancelled run may do; the close itself is the end.
		return m, m.endSync()

	case exportedMsg:
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		if !msg.native {
			// No native clipboard (e.g. SSH session): OSC52 through the
			// terminal instead.
			m.flash = "copied via terminal (OSC52)"
			return m, tea.Batch(tea.SetClipboard(msg.text), clearFlashLater())
		}
		m.flash = "copied as Markdown"
		return m, clearFlashLater()

	case openedMsg:
		if msg.err != nil {
			m.err = fmt.Errorf("opening %s: %w", msg.label, msg.err)
			m.flash = ""
			return m, nil
		}
		m.err = nil
		m.flash = "opened " + msg.label + " in your browser"
		return m, clearFlashLater()

	case clearFlashMsg:
		m.flash = ""
		m.hint = ""
		return m, nil

	case spinner.TickMsg:
		// Always advance the frame; only reschedule while a sync is live so
		// the chain dies when idle (startSync restarts it).
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		if !m.syncing {
			cmd = nil
		}
		if m.overlay == overlayWizard {
			// The wizard's spinner has its own ticks; each spinner ignores
			// the other's by id, so forwarding every tick is safe.
			cmd = tea.Batch(cmd, m.updateWizard(msg))
		}
		return m, cmd
	}

	if m.overlay == overlayWizard {
		// The wizard's own messages (its queries, list filtering, input
		// blinks) are private to it and arrive here unclaimed.
		return m, m.updateWizard(msg)
	}
	return m.updatePage(msg)
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.nav.jumpKey(msg) { // numeric tab shortcuts
		return m, nil
	}
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, m.requestQuit()
	case key.Matches(msg, m.keys.Help):
		m.help.ShowAll = !m.help.ShowAll
		m.layoutPages()
		return m, nil
	case key.Matches(msg, m.keys.CycleWindow):
		if m.custom {
			m.custom = false // leave custom mode, back to the current preset
		} else {
			m.winIdx = (m.winIdx + 1) % len(windowPresets)
		}
		m.window = metrics.LastDays(windowPresets[m.winIdx], m.deps.Now())
		// Presets persist; custom ranges never do, and leaving custom mode
		// back onto the unchanged preset saves nothing.
		if w := fmt.Sprintf("%dd", windowPresets[m.winIdx]); m.deps.Cfg.UI.Window != w {
			m.deps.Cfg.UI.Window = w
			m.persistCfg()
		}
		return m, m.reloadAll()
	case key.Matches(msg, m.keys.Range):
		m.ranger = overlays.NewRangePicker(&m.theme, m.deps.Now())
		m.overlay = overlayRange
		return m, nil
	case key.Matches(msg, m.keys.Team):
		m.openSwitcher()
		return m, nil
	case key.Matches(msg, m.keys.Repos):
		choices := m.repoChoices()
		if len(choices) == 0 {
			m.flash = "no repos configured for this team"
			return m, clearFlashLater()
		}
		m.picker = overlays.NewRepoPicker(&m.theme, choices, m.repoIDs)
		m.picker.SetHeight(m.contentHeight())
		m.overlay = overlayRepos
		return m, nil
	case key.Matches(msg, m.keys.Members):
		choices := make([]overlays.MemberChoice, 0, len(m.deps.Team.Members))
		for _, mem := range m.deps.Team.Members {
			choices = append(choices, overlays.MemberChoice{Login: mem.Login, Hidden: mem.Hidden})
		}
		if len(choices) == 0 {
			m.flash = "no members configured for this team"
			return m, clearFlashLater()
		}
		// Open on the person in front of you: the drill-down's subject, or
		// the table's selected row.
		login := m.teamStats.SelectedLogin()
		if m.nav.cur == routePerson {
			login = m.person.Login
		}
		m.members = overlays.NewMemberPicker(&m.theme, choices, login)
		m.members.SetHeight(m.contentHeight())
		m.overlay = overlayMembers
		return m, nil
	case key.Matches(msg, m.keys.Sync):
		if m.deps.Team.NoSync {
			m.flash = "sync disabled for this team (no_sync)"
			return m, clearFlashLater()
		}
		if m.syncing {
			m.cancelSync()
			return m, nil
		}
		return m, m.startSync()
	case key.Matches(msg, m.keys.Tab):
		m.nav.cycle()
		return m, nil
	case key.Matches(msg, m.keys.SyncStatus):
		// Toggles, the way t closes the team switcher: the key that opened
		// a non-tab view is the obvious way back out of it.
		if m.nav.cur == routeSyncStatus {
			return m, m.leaveSyncStatus()
		}
		m.nav.enter(routeSyncStatus)
		return m, nil
	case key.Matches(msg, m.keys.Drill):
		if m.nav.cur == routeTeam {
			if login := m.teamStats.SelectedLogin(); login != "" {
				return m, m.openPerson(login)
			}
		}
		return m, nil
	case key.Matches(msg, m.keys.Back):
		switch m.nav.cur {
		case routePerson, routeTeam: // on the team tab it drops a page still loading
			m.nav.to(routeTeam)
		case routeSyncStatus:
			return m, m.leaveSyncStatus()
		}
		return m, nil
	case key.Matches(msg, m.keys.Export):
		return m, m.exportCurrent()
	case key.Matches(msg, m.keys.Open):
		return m.openSelected()
	}
	if !m.pageShown() {
		return m, nil
	}
	return m.updatePage(msg)
}

// openSelected hands the highlighted pull request to the browser. The
// open-PR card is the one view that names a PR today, so anywhere else the
// key says where to find one instead of doing nothing.
func (m Model) openSelected() (tea.Model, tea.Cmd) {
	pr, ok := m.charts.SelectedPR()
	if m.nav.cur != routeCharts || !ok {
		m.flash = "o opens a PR from the Open PRs card on the charts tab"
		return m, clearFlashLater()
	}
	// Repo is owner/name straight from the cache, which mirrors the config;
	// sanitized anyway before it can reach the status bar.
	label := text.Sanitize(fmt.Sprintf("%s#%d", pr.Repo, pr.Number))
	url := fmt.Sprintf("https://%s/%s/pull/%d", gh.Host(), pr.Repo, pr.Number)
	open := m.deps.Browser
	return m, func() tea.Msg { return openedMsg{label: label, err: open(url)} }
}

func (m Model) handleClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Mouse().Button != tea.MouseLeft {
		return m, nil
	}
	if m.nav.clickTab(msg, m.z) {
		return m, nil
	}
	// Only the active page sees the click, so a stale zone left over from
	// another route's render can never match.
	return m, m.page().HandleClick(msg)
}

// page is the active route's view.
func (m Model) page() Page { return m.pages[m.nav.cur] }

func (m Model) updatePage(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.page().Update(msg)
}

// layoutPages hands every page the current content area. Both resize
// triggers — the terminal's WindowSizeMsg and the help toggle changing the
// footer height — land here, so the two paths can never drift.
func (m *Model) layoutPages() {
	ch := m.contentHeight()
	for _, p := range m.pages {
		p.SetSize(m.width, ch)
	}
}

// setNoSync tells the pages whether the active team is local-only. It
// follows the team rather than a data load, so the empty state is right
// before the first data lands, and right again after a team switch.
func (m *Model) setNoSync(v bool) {
	m.teamStats.SetNoSync(v)
	m.charts.SetNoSync(v)
	m.trends.SetNoSync(v)
}

// leaveSyncStatus returns to the route sync status was opened from. A member
// page reloads on the way back: reloadAll passes it by while it is off screen.
func (m *Model) leaveSyncStatus() tea.Cmd {
	m.nav.back()
	if m.nav.cur == routePerson {
		return m.loadPerson(m.person.Login)
	}
	return nil
}

// reloadAll refreshes the data behind whichever views are live, a member page
// still waiting to open included. Trends is deliberately not: its weekly
// series ignores the time window, so only sync completion and team switches
// issue loadTrends.
func (m *Model) reloadAll() tea.Cmd {
	cmds := []tea.Cmd{m.loadData()}
	login := m.nav.opening
	if login == "" && m.nav.cur == routePerson {
		login = m.person.Login
	}
	if login != "" {
		cmds = append(cmds, m.loadPerson(login))
	}
	return tea.Batch(cmds...)
}

// teamNames lists the configured profiles in file order.
func (m Model) teamNames() []string {
	names := make([]string, len(m.deps.Cfg.Teams))
	for i, t := range m.deps.Cfg.Teams {
		names[i] = t.Name
	}
	return names
}

// openSwitcher shows the team switcher over the page.
func (m *Model) openSwitcher() {
	m.switcher = overlays.NewTeamSwitcher(&m.theme, m.teamNames(), m.deps.Team.Name)
	m.overlay = overlayTeam
}

// openWizard runs the setup wizard inside the app, over the page, with the
// app's palette and the content area's size. It ends with a wizard.DoneMsg.
func (m Model) openWizard() (tea.Model, tea.Cmd) {
	m.wiz = wizard.New(m.deps.Doer, m.teamNames()).Embedded(m.theme)
	m.overlay = overlayWizard
	size := m.updateWizard(m.wizardSize())
	return m, tea.Batch(m.wiz.Init(), size)
}

// wizardSize is the resize the wizard gets: the content area, not the
// terminal, since the header, status bar and footer stay around it.
func (m Model) wizardSize() tea.WindowSizeMsg {
	return tea.WindowSizeMsg{Width: m.width, Height: m.contentHeight()}
}

// updateWizard forwards one message to the embedded wizard.
func (m *Model) updateWizard(msg tea.Msg) tea.Cmd {
	model, cmd := m.wiz.Update(msg)
	if w, ok := model.(wizard.Model); ok {
		m.wiz = w
	}
	return cmd
}

// addTeam appends a profile the wizard built and switches to it. The
// switch persists default_team, and that one save writes the new profile
// too; the sync it starts fills the cache for the new repos.
func (m Model) addTeam(team config.Team) (tea.Model, tea.Cmd) {
	m.deps.Cfg.Teams = append(m.deps.Cfg.Teams, team)
	model, cmd := m.activateTeam(team.Name)
	m2, ok := model.(Model)
	if !ok || m2.err != nil { // a flash would sit in front of the error
		return model, cmd
	}
	m2.flash = "added team " + text.Sanitize(team.Name)
	return m2, tea.Batch(cmd, clearFlashLater())
}

// activateTeam switches the live team profile: re-mirrors config into the
// DB, rebuilds sync targets, and refreshes data plus a background sync.
func (m Model) activateTeam(name string) (tea.Model, tea.Cmd) {
	team, ok := m.deps.Cfg.TeamByName(name)
	if !ok {
		m.err = fmt.Errorf("team %q not in config", name)
		return m, nil
	}
	teamID, repoIDs, err := m.deps.Store.MirrorTeam(team)
	if err != nil {
		m.err = err
		return m, nil
	}
	m.err = nil
	m.deps.Team = team
	m.deps.TeamID = teamID
	// Cancellation below is asynchronous, so the old team's sync may still be
	// ranging the old slice for a moment; build a fresh one. Reusing the
	// backing array would rewrite targets underneath it and store PRs against
	// the wrong repo.
	targets := make([]syncer.Target, 0, len(team.Repos))
	for _, r := range team.Repos {
		targets = append(targets,
			syncer.Target{Owner: r.Owner, Name: r.Name, RepoID: repoIDs[r.String()]})
	}
	m.deps.Targets = targets
	m.repoIDs = nil // the ids named the old team's repos
	m.nav.home()
	m.setNoSync(team.NoSync)
	m.teamStats.ClearFilter() // typed against the old team's logins
	m.teamStats.SetData(nil)
	m.trends.Reset()
	// Cancel the old team's sync and forget its stream, so its late events
	// can't flip state under the run startSync begins for the new team.
	m.releaseSync()
	cmds := []tea.Cmd{m.loadData(), m.loadTrends(), m.loadSyncHealth(), m.startSync()}
	// After startSync: it clears m.err, which would swallow a save failure.
	if m.deps.Cfg.DefaultTeam != name {
		m.deps.Cfg.DefaultTeam = name
		m.persistCfg()
	}
	return m, tea.Batch(cmds...)
}

// deleteTeam removes a team profile from the DB mirror and the config. The
// switcher blocks deleting the last team; the guard here is a backstop. The
// overlay stays open so the user can keep managing teams.
func (m Model) deleteTeam(name string) (tea.Model, tea.Cmd) {
	idx := -1
	for i, t := range m.deps.Cfg.Teams {
		if t.Name == name {
			idx = i
			break
		}
	}
	if idx < 0 || len(m.deps.Cfg.Teams) <= 1 {
		return m, nil
	}
	// DB first: config is the source of truth, so a failed config save after
	// this leaves nothing broken — MirrorTeam re-creates rows on activation.
	if err := m.deps.Store.DeleteTeam(name); err != nil {
		m.err = err
		return m, nil
	}
	m.err = nil
	m.deps.Cfg.Teams = append(m.deps.Cfg.Teams[:idx], m.deps.Cfg.Teams[idx+1:]...)

	// Re-point the default before saving so the config stays valid. The
	// active team can differ from the default under a --team override.
	active := m.deps.Team.Name
	if active == name {
		active = m.deps.Cfg.Teams[0].Name
	}
	if m.deps.Cfg.DefaultTeam == name {
		m.deps.Cfg.DefaultTeam = active
	}

	names := make([]string, len(m.deps.Cfg.Teams))
	for i, t := range m.deps.Cfg.Teams {
		names[i] = t.Name
	}
	m.switcher = overlays.NewTeamSwitcher(&m.theme, names, active)
	if m.deps.Team.Name == name {
		// Save after activating: activateTeam clears m.err on success,
		// which would swallow a save failure. DefaultTeam already points
		// at the new team, so activateTeam skips its own redundant save.
		model, cmd := m.activateTeam(active)
		if m2, ok := model.(Model); ok {
			m2.persistCfg()
			return m2, cmd
		}
		return model, cmd
	}
	m.persistCfg()
	return m, nil
}

// setHidden writes the members' hidden flags to config and re-mirrors the
// team into the cache, because the metrics read team_members.hidden there
// rather than from config, then reloads every number: a hidden member
// leaves the team totals as well as the table. Config goes first. It is
// the source of truth, and the next startup re-mirrors it anyway; a failed
// save still applies in memory, as every other in-app change does.
func (m Model) setHidden(hidden map[string]bool) (tea.Model, tea.Cmd) {
	idx := -1
	for i, t := range m.deps.Cfg.Teams {
		if t.Name == m.deps.Team.Name {
			idx = i
			break
		}
	}
	if idx < 0 {
		m.err = fmt.Errorf("team %q not in config", m.deps.Team.Name)
		return m, nil
	}
	changed := false
	members := m.deps.Cfg.Teams[idx].Members
	for j := range members {
		if h, ok := hidden[members[j].Login]; ok && h != members[j].Hidden {
			members[j].Hidden = h
			changed = true
		}
	}
	if !changed {
		return m, nil
	}
	m.deps.Team = m.deps.Cfg.Teams[idx]
	m.err = nil
	m.persistCfg()
	if _, _, err := m.deps.Store.MirrorTeam(m.deps.Team); err != nil {
		m.err = fmt.Errorf("updating the cache's member list: %w", err)
		return m, nil
	}
	// The picker names members as the config does, the drill-down as the
	// cache does, so the two may differ in capitals.
	hidSubject := slices.ContainsFunc(members, func(mem config.Member) bool {
		return mem.Hidden && strings.EqualFold(mem.Login, m.person.Login)
	})
	if hidSubject {
		// The drill-down's subject just left every view, so neither the screen
		// nor the way back from sync status may land on their page.
		if m.nav.cur == routePerson {
			m.nav.to(routeTeam)
		}
		if m.nav.prev == routePerson {
			m.nav.prev = routeTeam
		}
	}
	cmds := []tea.Cmd{m.reloadAll(), m.loadTrends()}
	if m.err == nil { // a flash in front of a save error would hide it
		n := 0
		for _, mem := range m.deps.Team.Members {
			if mem.Hidden {
				n++
			}
		}
		m.flash = fmt.Sprintf("%d of %d members hidden", n, len(m.deps.Team.Members))
		cmds = append(cmds, clearFlashLater())
	}
	return m, tea.Batch(cmds...)
}

// persistCfg writes the in-memory config back to disk after an in-app state
// change (team switch, window preset, sort column, hidden members). Failure
// surfaces in the status bar; the session keeps running on the in-memory
// value either way.
func (m *Model) persistCfg() {
	if err := config.Save(m.deps.Cfg); err != nil {
		m.err = fmt.Errorf("saving config: %w", err)
	}
}

func (m Model) exportCurrent() tea.Cmd {
	md := m.page().Export(m.exportScope(), m.window)
	clip := m.deps.Clipboard
	return func() tea.Msg {
		native, err := clip(md)
		return exportedMsg{native: native, text: md, err: err}
	}
}

// repoChoices lists the active team's repos for the picker. They come from
// the sync targets, which are the config list with cache ids attached and
// are rebuilt on every team switch, so the picker never offers a repo the
// filter could not name.
func (m Model) repoChoices() []overlays.RepoChoice {
	out := make([]overlays.RepoChoice, 0, len(m.deps.Targets))
	for _, t := range m.deps.Targets {
		out = append(out, overlays.RepoChoice{ID: t.RepoID, Name: t.Owner + "/" + t.Name})
	}
	return out
}

// filteredRepos names the repos the filter keeps, in config order; nil when
// every repo is in scope.
func (m Model) filteredRepos() []string {
	if len(m.repoIDs) == 0 {
		return nil
	}
	keep := make(map[int64]bool, len(m.repoIDs))
	for _, id := range m.repoIDs {
		keep[id] = true
	}
	var names []string
	for _, t := range m.deps.Targets {
		if keep[t.RepoID] {
			names = append(names, text.Sanitize(t.Owner+"/"+t.Name))
		}
	}
	return names
}

// scopeLabel is the header's repo-filter segment: the repo when one is in
// scope, a count when several are, empty when the filter is off.
func (m Model) scopeLabel() string {
	names := m.filteredRepos()
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	default:
		return fmt.Sprintf("%d/%d repos", len(names), len(m.deps.Targets))
	}
}

// exportScope is the heading the exports carry in place of the bare team
// name while a repo filter is on. A pasted table that covers one repo has
// to say so, or it reads as the whole team's numbers.
func (m Model) exportScope() string {
	names := m.filteredRepos()
	if len(names) == 0 {
		return m.deps.Team.Name
	}
	return m.deps.Team.Name + " · " + strings.Join(names, ", ")
}

func clearFlashLater() tea.Cmd {
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg { return clearFlashMsg{} })
}

// contentHeight is the rows available to the active page after the header,
// status bar, and help footer take theirs. It measures the footer instead
// of guessing at it. The full help renders one row per binding in its
// tallest column, six today, and the constant this replaced said three, so
// every ? pushed the frame three rows past the bottom of the terminal.
func (m Model) contentHeight() int {
	h := m.height - 2 - lipgloss.Height(m.help.View(m.footerKeys())) // header + status bar + footer
	return max(h, 3)
}

// wizardKeys is the footer while the wizard is open. Every other key goes
// to the wizard, which shows its own help under each step, so the page
// keys would be a lie there; ctrl+c is the one the app still answers.
type wizardKeys struct{}

var wizardQuit = key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit"))

func (wizardKeys) ShortHelp() []key.Binding  { return []key.Binding{wizardQuit} }
func (wizardKeys) FullHelp() [][]key.Binding { return [][]key.Binding{{wizardQuit}} }

// footerKeys is what the help footer describes: the wizard's one key while
// it is open, the app keymap otherwise. contentHeight measures the same
// footer, so the wizard gets the rows the shorter footer frees.
func (m Model) footerKeys() help.KeyMap {
	if m.overlay == overlayWizard {
		return wizardKeys{}
	}
	return m.keys
}

func (m Model) View() tea.View {
	if m.width == 0 {
		return tea.NewView("loading…")
	}

	header := m.headerLine()
	status := m.statusLine()
	helpView := m.help.View(m.footerKeys())

	body := m.pageView()
	switch m.overlay {
	case overlayRange:
		body = lipgloss.Place(m.width, m.contentHeight(), lipgloss.Center, lipgloss.Center,
			m.ranger.View())
	case overlayTeam:
		body = lipgloss.Place(m.width, m.contentHeight(), lipgloss.Center, lipgloss.Center,
			m.switcher.View())
	case overlayRepos:
		body = lipgloss.Place(m.width, m.contentHeight(), lipgloss.Center, lipgloss.Center,
			m.picker.View())
	case overlayMembers:
		body = lipgloss.Place(m.width, m.contentHeight(), lipgloss.Center, lipgloss.Center,
			m.members.View())
	case overlayWizard:
		// A page, not a modal: it fills the content area from the top left
		// the way it fills a terminal of its own.
		body = lipgloss.Place(m.width, m.contentHeight(), lipgloss.Left, lipgloss.Top,
			m.wiz.View().Content)
	}

	content := lipgloss.JoinVertical(lipgloss.Left, header, body, status, helpView)
	v := tea.NewView(m.z.Scan(content))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// minWidth is the narrowest terminal a page is drawn on. Every page keeps its
// numbers whole down to it; below it the edge would cut some, and -100% cut to
// -100 still reads as a number.
const minWidth = 64

// pageShown reports whether the terminal is wide enough for the active page.
// A page that is not shown gets no keys either: they would type into a search
// or change the sort unseen.
func (m Model) pageShown() bool { return m.width >= minWidth }

// pageView is the active page or, on a terminal under minWidth, a message in
// its place. An open overlay covers either.
func (m Model) pageView() string {
	if m.pageShown() {
		return m.page().View()
	}
	msg := fmt.Sprintf("terminal too narrow (need ≥ %d columns)\nresize to see this page", minWidth)
	msg = m.theme.HelpDesc.Width(min(m.width, lipgloss.Width(msg))).Render(msg) // wraps when narrower still
	return lipgloss.Place(m.width, m.contentHeight(), lipgloss.Center, lipgloss.Center, msg)
}

func (m Model) headerLine() string {
	title := m.theme.Title.Render("Statline")
	tabs := "  " + m.nav.renderTabs(&m.theme, m.z)
	meta := m.headerMeta(m.width - lipgloss.Width(title) - lipgloss.Width(tabs))
	return lipgloss.JoinHorizontal(lipgloss.Center, title, tabs, m.theme.Header.Render(meta))
}

// headerMeta says in w cells what the numbers cover and how they are sorted.
// Short of room it gives up the wide gaps, then the sort, which the team table
// marks on the column itself, then the end of a name: the team's before the
// repo filter's, because the filter and the window change what the numbers
// mean.
func (m Model) headerMeta(w int) string {
	parts := []string{text.Sanitize(m.deps.Team.Name)}
	if scope := m.scopeLabel(); scope != "" {
		parts = append(parts, scope)
	}
	names := len(parts)
	parts = append(parts, m.window.Label)
	line := func(gap string, parts []string) string { return gap + strings.Join(parts, gap) }

	sorted := append(slices.Clone(parts), "sort "+m.teamStats.SortLabel())
	if s := text.Fit(w, line("  ·  ", sorted), line(" · ", sorted), line(" · ", parts)); s != "" {
		return s
	}
	for i, name := range parts[:names] {
		if over := text.Width(line(" · ", parts)) - w; over > 0 {
			parts[i] = text.Truncate(name, max(text.Width(name)-over, 1))
		}
	}
	return text.Truncate(line(" · ", parts), w)
}

// firstError returns the app-level error or, failing that, the first live
// loader error, so any failure surfaces even while other loads succeed.
func (m Model) firstError() error {
	if m.err != nil {
		return m.err
	}
	for _, e := range m.loadErrs {
		if e != nil {
			return e
		}
	}
	return nil
}

// failingRepos is the badge count. New always builds the page, but the
// status-bar tests construct a Model literal with no pages at all, and a
// status line that panics on one is a worse bargain than a nil check.
func (m Model) failingRepos() int {
	if m.syncHealth == nil {
		return 0
	}
	return m.syncHealth.Failing()
}

func (m Model) statusLine() string {
	style := m.theme.StatusBar
	var line string
	switch {
	case m.flash != "":
		line = "✓ " + m.flash
	case m.hint != "":
		line = m.hint
	case m.firstError() != nil:
		// Errors wrap API and config content; strip anything that could
		// smuggle an escape sequence onto the status bar.
		style = m.theme.StatusError
		line = "error: " + text.Sanitize(m.firstError().Error())
	case m.syncing:
		line = m.spin.View() + " " + m.syncStatus
	case m.syncStatus != "":
		line = m.syncStatus
	case m.failingRepos() > 0:
		// Above the freshness line and below anything transient: a repo
		// that stopped syncing outlives the session that noticed, and
		// "synced 4m ago" is exactly the reassurance it must not give.
		line = fmt.Sprintf("⚠ %d repo(s) failing · press S", m.failingRepos())
	case !m.lastSyncDone.IsZero():
		line = "✓ synced " + humanSince(m.deps.Now(), m.lastSyncDone)
	default:
		line = "ready"
	}
	// Truncate by display cells: byte slicing here used to shear the ✓ (and
	// any wide character) into mojibake on narrow windows.
	if m.width > 5 {
		line = text.Truncate(line, m.width-2)
	}
	return style.Width(m.width).Render(line)
}

// syncSummary condenses concurrent repo walks into one status line.
func (m Model) syncSummary() string {
	if len(m.active) == 0 {
		return "finishing sync…"
	}
	total := 0
	for _, n := range m.active {
		total += n
	}
	return fmt.Sprintf("syncing %d repo(s) · %d PRs", len(m.active), total)
}

// humanSince is how long ago a moment in this session was, in the coarse
// vocabulary the status bar has room for. It takes now rather than reading
// the wall clock, so the freshness line follows Deps.Now like everything
// else the app renders and a pinned clock produces a pinned age.
func humanSince(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
}
