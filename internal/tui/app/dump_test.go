package app

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/byte2pixel/gh-statline/internal/config"
	"github.com/byte2pixel/gh-statline/internal/db"
	"github.com/byte2pixel/gh-statline/internal/syncer"
)

// TestDumpView is a development harness, not a CI test: with STATLINE_DUMP=1
// (plus STATLINE_CONFIG/STATLINE_DB pointing at real data) it boots the app
// against that data and prints the rendered team stats as plain text. Run:
//
//	STATLINE_DUMP=1 go test ./internal/tui/app -run TestDumpView -v
//
// It renders a snapshot of the cache and skips the start-up sync, so the
// cache is only read. Keys that save a setting still write the config.
func TestDumpView(t *testing.T) {
	if os.Getenv("STATLINE_DUMP") == "" {
		t.Skip("set STATLINE_DUMP=1 to dump the rendered view")
	}
	final := dumpView(t)
	fmt.Println("────────────────────────── rendered view ──────────────────────────")
	fmt.Println(stripANSI(final.View().Content))
	fmt.Println("────────────────────────────────────────────────────────────────────")
	fmt.Printf("route=%d overlay=%d personLogin=%q selected=%q err=%v\n",
		final.nav.cur, final.overlay, final.person.Login, final.teamStats.SelectedLogin(), final.err)
}

// dumpView boots the app as the STATLINE_* variables describe and returns
// the model holding the frame to print.
func dumpView(t *testing.T) Model {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	team, ok := cfg.TeamByName("")
	if !ok {
		t.Fatal("no default team")
	}
	dbPath, err := config.DBPath()
	if err != nil {
		t.Fatal(err)
	}
	sqldb, err := db.Open(snapshotCache(t, dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer sqldb.Close()

	store := db.NewStore(sqldb)
	teamID, repoIDs, err := store.MirrorTeam(team)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MirrorBotGlobs(cfg.ExcludeBots); err != nil {
		t.Fatal(err)
	}
	var targets []syncer.Target
	for _, r := range team.Repos {
		targets = append(targets, syncer.Target{Owner: r.Owner, Name: r.Name, RepoID: repoIDs[r.String()]})
	}

	deps := Deps{
		DB: sqldb, Store: store, Cfg: cfg, Team: team, TeamID: teamID,
		Targets: targets,
		Doer:    emptyPageDoer{}, // no network: render whatever is cached
	}
	// STATLINE_DUMP_NOW (RFC 3339) pins the clock so windows and week
	// buckets stop drifting between runs; dumps taken before and after a
	// change then diff on rendering alone.
	if v := os.Getenv("STATLINE_DUMP_NOW"); v != "" {
		now, err := time.Parse(time.RFC3339, v)
		if err != nil {
			t.Fatal(err)
		}
		deps.Now = func() time.Time { return now }
	}

	loaded := make(chan struct{})
	pending := 3 // the loads Init starts: dashboard, trends, sync health
	filter := func(_ tea.Model, msg tea.Msg) tea.Msg {
		switch msg.(type) {
		case startSyncMsg:
			// emptyPageDoer's empty answer passes for a complete walk, so
			// the frame would claim a sync and coverage the cache lacks.
			return nil
		case dataMsg, trendsMsg, syncHealthMsg, dataErrMsg:
			if pending--; pending == 0 {
				close(loaded)
			}
		}
		return msg
	}
	tm := teatest.NewTestModel(t, New(deps), teatest.WithInitialTermSize(110, 24),
		teatest.WithProgramOptions(tea.WithFilter(filter)))
	select {
	case <-loaded:
	case <-time.After(10 * time.Second):
		t.Fatal("the cached data did not load")
	}

	// STATLINE_DUMP_PRE/POST send comma-separated keys before/after the view
	// switch, e.g. PRE="w,w" cycles the window, POST="l,l,j" pans a chart.
	sendKeys := func(env string) {
		for _, k := range strings.Split(os.Getenv(env), ",") {
			if k == "" {
				continue
			}
			tm.Send(tea.KeyPressMsg{Code: rune(k[0]), Text: k})
			time.Sleep(300 * time.Millisecond)
		}
	}
	sendKeys("STATLINE_DUMP_PRE")

	// STATLINE_DUMP_VIEW selects the rendered route: team (default),
	// charts, charts-full:N (fullscreen the Nth card), trends, person,
	// syncstatus, or range.
	view := os.Getenv("STATLINE_DUMP_VIEW")
	switch {
	case view == "charts":
		tm.Send(tea.KeyPressMsg{Code: '2', Text: "2"})
		time.Sleep(1500 * time.Millisecond) // let the bar springs settle
	case view == "trends":
		tm.Send(tea.KeyPressMsg{Code: '3', Text: "3"})
		time.Sleep(500 * time.Millisecond)
	case strings.HasPrefix(view, "charts-full"):
		tm.Send(tea.KeyPressMsg{Code: '2', Text: "2"})
		// Cards sit in a 3-wide grid: rows down, then columns across.
		n, _ := strconv.Atoi(strings.TrimPrefix(view, "charts-full:"))
		for i := 0; i < n/3; i++ {
			tm.Send(tea.KeyPressMsg{Code: 'j', Text: "j"})
		}
		for i := 0; i < n%3; i++ {
			tm.Send(tea.KeyPressMsg{Code: 'l', Text: "l"})
		}
		tm.Send(tea.KeyPressMsg{Code: 'f', Text: "f"})
		time.Sleep(1500 * time.Millisecond)
	case view == "person":
		tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
		time.Sleep(500 * time.Millisecond)
	case view == "syncstatus":
		tm.Send(tea.KeyPressMsg{Code: 'S', Text: "S", Mod: tea.ModShift})
		time.Sleep(500 * time.Millisecond)
	case view == "range":
		tm.Send(tea.KeyPressMsg{Code: 'r', Text: "r"})
		time.Sleep(300 * time.Millisecond)
	}
	sendKeys("STATLINE_DUMP_POST")
	tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

	final, ok := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(Model)
	if !ok {
		t.Fatal("unexpected final model type")
	}
	return final
}

// snapshotCache copies the cache at path to a temporary file, because
// opening it the usual way already writes: db.Open migrates it, which locks
// an older statline out, and the team and bot globs are mirrored into it.
// VACUUM INTO sees one consistent state, WAL included, even while the app
// has the cache open.
func snapshotCache(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	// A file URI needs the slash that a Windows drive path lacks.
	uri := url.URL{
		Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(abs), "/"),
		RawQuery: "mode=ro",
	}
	src, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	snapshot := filepath.Join(t.TempDir(), "cache.db")
	if _, err := src.Exec(`VACUUM INTO ?`, snapshot); err != nil {
		t.Fatalf("reading the cache %s: %v", path, err)
	}
	return snapshot
}

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)`)

func stripANSI(s string) string { return ansiRE.ReplaceAllString(s, "") }

// A dump shows the cache as it is and leaves it that way, so it is safe to
// point at real data: a sync against emptyPageDoer would stamp a sync time
// and a coverage floor the cache has not earned. The cache stays open here,
// as it is while the app runs, so its latest writes are still in the WAL.
func TestDumpLeavesTheCacheAlone(t *testing.T) {
	deps := testDeps(t)
	if err := config.Save(deps.Cfg); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "cache.db")
	if _, err := deps.DB.Exec(`VACUUM INTO ?`, path); err != nil {
		t.Fatal(err)
	}
	cache, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	store := db.NewStore(cache)
	repoID := deps.Targets[0].RepoID
	synced := fixedNow.AddDate(0, 0, -3).Unix()
	floor := fixedNow.AddDate(0, 0, -30).Unix()
	if err := store.SetSyncState(db.SyncState{
		RepoID: repoID, WatermarkUpdated: &synced, BackfillUntil: &floor, LastSyncedAt: &synced,
	}); err != nil {
		t.Fatal(err)
	}
	// data_version moves when any other connection commits to the file.
	version := func() (v int) {
		t.Helper()
		if err := cache.QueryRow(`PRAGMA data_version`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := version()

	t.Setenv("STATLINE_DB", path)
	t.Setenv("STATLINE_DUMP_NOW", fixedNow.Format(time.RFC3339))
	t.Setenv("STATLINE_DUMP_VIEW", "syncstatus")
	t.Setenv("STATLINE_DUMP_PRE", "")
	t.Setenv("STATLINE_DUMP_POST", "")
	view := stripANSI(dumpView(t).View().Content)

	if after := version(); after != before {
		t.Errorf("the dump wrote to the cache: data_version %d, was %d", after, before)
	}
	st, err := store.GetSyncState(repoID)
	if err != nil {
		t.Fatal(err)
	}
	if *st.LastSyncedAt != synced || *st.BackfillUntil != floor {
		t.Errorf("sync_state = synced %d, floor %d; want %d, %d",
			*st.LastSyncedAt, *st.BackfillUntil, synced, floor)
	}
	row := regexp.MustCompile(`acme/api .*`).FindString(view)
	if got := strings.Fields(row); !slices.Equal(got, []string{
		"acme/api", "3.0d", "ago", "2026-02-08", "3.0d", "ago", "ok",
	}) {
		t.Errorf("sync status row = %q, want the cache's own sync time and floor\n%s", got, view)
	}
}
