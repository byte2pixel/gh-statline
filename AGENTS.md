# AGENTS.md — working on Statline as an agent

Statline (`gh statline`) is a Go TUI that aggregates GitHub pull-request
stats per team member across configured repos: a local SQLite cache is
filled by an incremental GraphQL sync, `internal/metrics` computes the
numbers, and Bubble Tea renders them. **The numbers are the product** —
correctness of metric definitions matters more than anything else here.

## Before you push

Run these from the repository root. The first line makes your local
toolchain the one CI uses, the `go` line of `go.mod` (PowerShell:
`$env:GOTOOLCHAIN = "go$(go list -m -f '{{.GoVersion}}')"`). Without it a
newer local Go can make `golangci-lint` panic ("file requires newer Go
version"), and `govulncheck` reports on a different standard library.

```sh
export GOTOOLCHAIN="go$(go list -m -f '{{.GoVersion}}')"
go build ./...        # pure Go, no CGO, works on Windows/macOS/Linux
go test ./...         # full suite; no network or credentials
golangci-lint run     # v2.16.0, pinned in ci.yml; bare `go vet` is not enough
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
gofmt -l .            # must print nothing; the lint check covers it too
go test -race ./...   # needs cgo; may not run on Windows, CI runs it
```

CI runs these checks on every pull request. Branch protection requires the
first two rows; fix a failure in any of the others all the same.

| Check | What it runs |
|---|---|
| `test (ubuntu-latest)`, `test (macos-latest)`, `test (windows-latest)` | `go build` and `go test`; the Linux leg also measures coverage with `-coverpkg=./...` (the honest number, since the app tests drive most of the TUI pages) and uploads it to Codecov |
| `lint` | `golangci-lint run`, with errcheck and the gofmt and goimports formatters (`.golangci.yml`) |
| `race` | `go test -race ./...` on Linux |
| `vuln` | `govulncheck`, which reports only vulnerabilities this code reaches |
| SonarCloud Code Analysis | static analysis configured in SonarCloud, not in this repository |

Codecov statuses are informational (`codecov.yml`) and never block a merge.

**A `vuln` failure in the standard library** tracks the toolchain, not this
code: raise the `go` line in `go.mod` to the patch release that carries the
fix (CI and the release build both install exactly that version). For a
module, `go get <module>@<fixed version>` and `go mod tidy`. Moving `go.mod`
to a new Go minor also needs a `golangci-lint` built with that Go: bump the
pin in `ci.yml`, here and in `CONTRIBUTING.md` together.

## Trying it without a terminal or a GitHub account

Always point the config and cache at scratch files first, with absolute
paths (`go test` runs inside the package directory). Otherwise you read and
write the developer's real ones.

```sh
S=$(mktemp -d)
export STATLINE_CONFIG="$S/config.yml" STATLINE_DB="$S/cache.db"
go run . seed    # deterministic 38-member "demo" team, 120d of history ending now
STATLINE_DUMP=1 go test -count=1 ./internal/tui/app -run TestDumpView -v
GH_HOST=github.com GH_TOKEN=demo-no-sync go run .   # the TUI itself; needs a real terminal
```

- The TUI builds its GitHub client before anything else, so it needs a token
  even though the demo team is `no_sync` and nothing is sent. The
  placeholder above is enough, and keeps your real sign-in out of it. The
  dump harness, `export` and `doctor` need none.
- `STATLINE_DUMP_VIEW` picks what the dump renders: `team` (default),
  `charts`, `charts-full:N` (the Nth chart card fullscreen, counted from 0),
  `trends`, `person`, `syncstatus`, `range`.
- `STATLINE_DUMP_PRE` and `_POST` send single-character keys before and
  after switching view, comma-separated, e.g. `PRE="w,w"`.
- `STATLINE_DUMP_NOW` (RFC 3339) pins the clock. For before/after dumps,
  seed once and reuse one instant at or after the seeding. Keys that change
  the window or sort are saved to the config and carry into every later
  command, so after a dump that sends them, restore a copy of the seeded
  `config.yml` before the next dump or export.
- `--config` and `--db` do the same as the two variables on every command,
  and win over them. The README demo GIF is scripted in `vhs/demo.tape`.

## Architecture map

Data flow: `gh` (GraphQL) → `syncer` (incremental walk) → `db` (SQLite cache)
→ `metrics` (all numbers) → `tui/pages` + `export` (render).

| Package | Role | Notes |
|---|---|---|
| `internal/cmd` | Cobra commands: root TUI, `init`, `sync`, `doctor`, `export`, `seed` (hidden), `version` | `setup.go: bootstrap()` is the shared startup path; `seams.go` holds the `runProgram`/`newClient`/`clock` swap points tests rely on |
| `internal/config` | YAML config: teams, members, repos, bot globs, UI prefs | Wizard writes it; in-app changes rewrite it (comments don't survive) |
| `internal/gh` | Auth, GraphQL client, query documents | `Doer` interface is the one seam to GitHub; tests fake it with JSON fixtures. `runner` (`auth.go`) is the seam for the `gh auth token` subprocess |
| `internal/db` | SQLite cache: schema, migrations, writes | Cache is disposable; deleting it costs a re-sync. Pool capped at 1 conn — drain/close `sql.Rows` before the next query |
| `internal/syncer` | Incremental PR walk, rate limiting, retry | TUI-agnostic; progress via typed `Event` channel |
| `internal/metrics` | **Single source of truth for every number** | SQL for counts, Go for medians; golden tests pin exact values |
| `internal/doctor` | Per-repo sync health from `sync_state` | New surfaces showing sync health go through `doctor.Report` |
| `internal/seed` | Deterministic fake data generator | `no_sync: true` teams are never fetched |
| `internal/export` | Markdown / CSV / JSON export | One `Doc` per view (`views.go`) renders to all three; column keys are a public contract |
| `internal/tui/*` | Bubble Tea v2 app: pages, overlays, wizard, components, theme, keys | `app.go` routes; `Deps` carries every outside-world seam (Doer, clock, clipboard, browser); pages are mostly pure render from precomputed data; `components` holds the chart primitives and the checklist shared by the wizard's review steps and the in-app pickers |

## Invariants (do not break silently)

### Data and time

- **All times are unix epoch seconds UTC** in the DB and in `metrics.Window`
  (half-open `[Start, End)`). `PunchCard` buckets by **local time**.
- **The config file is the source of truth for teams.**
  `(*db.Store).MirrorTeam` copies one team into
  `teams`/`team_members`/`team_repos`: the selected team at startup, and
  again on a team switch or a member change. Never treat those tables as
  authoritative, or as holding every configured team.
- **Schema changes are new migrations** (`internal/db/migrations/NNNN_*.sql`,
  applied in order by `PRAGMA user_version`). Every migration that has
  shipped is frozen: a cache that ran it never runs it again.
- **The clock is injected.** `metrics` takes `now` or a `Window` and never
  reads it; `syncer.Engine` and `db.Store` carry their own clock (the engine
  its sleep too); the app reads `Deps.Now` and hands it to the range picker;
  `export` and `doctor` read `clock` (`cmd/seams.go`). New time-dependent
  code does the same, and its tests pin `fixedNow`.
- **Sync walks by `updatedAt` descending** with a per-repo watermark minus a
  1h overlap. It stops at the watermark, however old that is, once
  `backfill_until` reaches the backfill horizon, and at the horizon until
  then: stopping short of an older watermark would leave a hole inside the
  coverage the cache claims. A multi-page walk is verified against a
  post-walk probe of the list head and re-walked if the list moved
  underneath it (`maxWalkAttempts`; the last attempt commits anyway). So
  merged and closed PRs untouched since before `backfill_until` are
  invisible.
- **Open PRs are cached at any age.** After the walk commits, `syncOpen`
  lists every open PR and fetches by id those the cache does not hold as
  open. It moves neither the watermark nor `backfill_until`, and its failure
  marks the repo failing while the walk's bookkeeping stands.
  `last_synced_at` is stamped, and `last_error` cleared, only after it
  succeeds.
- **Coverage honesty.** `CoverageFloor` gates the tile deltas and trends
  length so we never show numbers the cache can't back: it is the latest
  `backfill_until` among the repos in scope (the team's, narrowed by the repo
  filter), since before it at least one of them has no data, and it is
  unknown until each of them has one. `backfill_until` records the depth a
  walk actually reached, not the configured horizon. Preserve that when
  adding views.
- **`SavePullRequests` is delete-and-replace** for a PR's reviews and
  comments: re-syncs are idempotent and dismissals and deletions need no
  diffing.

### Who counts (one rule, in the database)

- **Exclusion is read-time policy**: synced data stays complete. Two views
  define it: `bot_actors` (typed Bot by GitHub, or matching an `exclude_bots`
  glob; `db/migrations/0002_exclusion_views.sql`) and
  `visible_members(team_id, login)` (the roster minus hidden members and
  bots; `db/migrations/0004_login_spelling.sql`). `Store.MirrorBotGlobs`
  feeds the globs in; `config.SQLGlobs` translates them, pinned against
  `config.BotMatcher` by `config/sqlglob_test.go`.
- **A roster login matches its account in any capitals.** The cache holds one
  spelling per account (`SavePullRequests` renames the older rows) and
  `visible_members` answers in it, so queries compare logins exactly. Code
  that compares a configured login with a query's login ignores case.
- **Hidden members and bots are excluded as actors** from every number.
  Activity *towards* a visible member still counts: a hidden teammate's
  comment on your PR, first review of it or approval of it.
- **Self-activity never counts**: reviews and comments on your own PR
  (`author_login != p.author_login`).
- **The repo filter is read-time scope too.** `Filter.RepoIDs` is session
  state (the `R` picker), never config, and clears on a team switch; nil and
  empty both mean every team repo.

### Writing a metric query

- Build it from the fragments in `metrics/query.go`; never write a bot or
  hidden predicate by hand. `visibleMember(col)` scopes the actor column,
  `notBot(col)` a counterparty who need only be human, `teamRepos()` and
  `repoScope()` scope the rows. Every query over `pull_requests` has
  `repoScope()`.
- Run it with `runQuery`, binding `namedArgs(f, w)` (`:team`, `:start`,
  `:end`, `:repos`); a statement omits what it does not need. No statement
  here takes a positional `?`.
- **Values are bound, never joined.** Fragments and `runQuery` take
  `sqlText`: a constant in the source becomes one by itself, a runtime string
  does not compile. SonarCloud (go:S2077) flags joined SQL because it cannot
  see that, so joined SQL reaches the driver in `runQuery` alone. Don't
  convert to `sqlText`, call `Query` on joined SQL, or copy a filter into a
  literal to quiet the scan.
- The person queries (`PersonRepos`, `PersonActivity`) add `:login` and scope
  their actor column with `oneMember(col)`, which matches it in any capitals
  and applies `visibleMember`: a hidden member, a bot or a login off the
  roster gets no rows, whoever calls.
- **Prefilter trap**: a query that counts by several timestamps first
  narrows rows with `WHERE (p.created_at >= :start OR ...)`. A count keyed on
  another timestamp must extend that clause, or rows created before the
  window are silently missed. It compiles and returns wrong numbers.
  `fillPRCounts` and `TrendSeries` cover `created_at`, `merged_at` and
  `closed_at`; `fillMedians`, `Throughput` and `PersonRepos` cover only the
  first two.

## Metric definitions (read before touching metrics)

README "Metric definitions" is the user-facing statement; keep the two
agreeing.

- **Review-thread replies are comments, not reviews.** GitHub delivers a
  reply inside a thread as an implicit `COMMENTED` review holding that one
  comment, which `comment_count` already counts. The walk cannot tell it from
  a review, so `syncer.classify` fetches `has_body` and `first_reply` by
  review id afterwards (`gh.FetchReviewFacts`, 100 per request) into
  `review_facts`, which survives re-syncs. The `thread_replies` view is the
  only definition. A query that counts reviews adds `notThreadReply("r.id")`;
  one that also sums comments keeps every row and puts `isReview("r.id")` in
  its `CASE`. A review without facts counts as a review, never a guess
  (`doctor.Report.Unclassified` says how many).
- `DISMISSED` counts as a review given, in its own `Row.Dismissed` bucket:
  GitHub rewrote the state, but the review happened. `ReviewsGiven` is the
  sum of the four states.
- **Attribution**: opened and size go to the created window; merged, cycle
  time and approval-to-merge to the merge window; TTFR to the PR's created
  window (the review may fall outside it). A new event-dated metric goes to
  the event's own timestamp; that is a definition choice, so say so in the PR.
- **TTFR**: the first non-bot, non-author review.
- **Approval to merge** (`ApprMergeP50`): `merged_at` minus the last
  `APPROVED` review at or before the merge, by someone other than the author
  who is not a bot (hidden and non-roster approvers count). A dismissed
  approval no longer reads `APPROVED`. A merge with no such approval is no
  sample.
- **Closed unmerged** (`PRsClosed`): `closed_at` set and `merged_at` empty,
  in the window holding `closed_at`. The rate shown beside it is closed over
  closed plus merged (`abandonRate` in `tui/pages`).
- Draft PRs count everywhere except `OpenAging`. Closed-unmerged PRs count
  toward opened and size but give no cycle sample.
- **Medians are lower-middle** (`median()`), so the result is an observed
  value. No data is `0` for `CycleTimeP50`, `TTFRP50` and `ApprMergeP50`, and
  `-1` for `SizeP50`.
- **Trends** use fixed 7-day buckets ending now, independent of the UI
  window, and each week takes the attribution above. `Movers` flags
  `prior == 0` as `IsNew` (no percentage, ranked first by volume).
  `metricDefs` holds each mover metric's label, whether more is worse, and
  its volume floor; the floors are load-bearing for the UI.

## Change process

- **A metric change or new metric needs golden tests** in `internal/metrics`
  (see `metrics_test.go: fixture()`: hand-computed, exact values, a comment
  explaining each number). If it changes a definition, say so in the PR
  description and update README "Metric definitions".
- `metrics/exclusion_test.go` and `seed/golden_test.go` catch exclusion and
  drift mistakes. Run `go test ./internal/seed -run Golden -update` only for
  a deliberate change to the numbers, and name it in the PR.
- **Two guards read source.** `metrics/guard_test.go` fails on a query the
  exclusion or repo-filter suite does not call, on a review-reading query
  that `replyCases` (`metrics/threadreply_test.go`) does not name, and on a
  positional `?`, joined SQL run outside `runQuery` or a conversion to
  `sqlText`; it cannot see what a suite asserts. `guidance_test.go`
  fails when a file or symbol this document puts in backticks is gone.
- User-visible changes get a `CHANGELOG.md` line under `## Unreleased` (add
  the heading if the last release took it).
- Keep PRs focused; commits are squash-merged, so title and description
  matter.
- Keep export (`internal/export`) and the README key table in step with UI
  changes.
- **Keep this file true**: if your change makes a sentence here wrong, fix it
  in the same PR.

## Recipes

### A new team metric

1. `metrics/metrics.go`: a `Row` field that documents its sentinel; a query
   in a `fill*` step of `TeamStats` (prefilter trap above); for a median, the
   team value in `TeamMedians`.
2. `metrics/load.go`: the previous-window value in `TileTrend` and
   `LoadDashboard`.
3. `metrics/metrics_test.go` golden values; `metrics/repofilter_test.go` the
   filtered path; `metrics/exclusion_test.go` noise from excluded actors (and
   `takeSnapshot` for a new entry point). Anything that reads reviews also
   gets a case in `metrics/threadreply_test.go` and its name in
   `replyCases`. `metrics/guard_test.go` fails while a new query is missing
   from one of those three.
4. `export/teamcolumns.go`: one `TeamColumn` appended to `teamColumns` (so
   CSV positions hold), which declares the export and the team page at once:
   a machine key, a one-line `Doc` of at most `maxDocWidth`, the `Cell` that
   reads the value, and its `PageColumn` (the `ui.sort` key, title, width,
   drop priority and place on screen; check the width comment above the
   list). A key rename breaks somebody's script or saved sort. Add the
   sentence in `PersonDoc` (`export/views.go`). Update
   `export/golden_test.go`, `export/machine_test.go`,
   `export/markdown_test.go`, `tui/pages/teamstats_test.go` and
   `tui/pages/sortdoc_test.go`.
5. `tui/pages/charts.go` for the stat tile, `deltas.go` for its delta colour
   (`deltaBurden` when more is bad), `person.go` for the drill-down;
   `charts_test.go` and `person_test.go`.
6. If it belongs in Trends: its weekly series on `TeamTrend` in
   `metrics/trends.go`, and for a count the movers should rank, a series on
   `MemberTrend`, a `Metric` constant and its `metricDefs` row; then
   `trends_test.go`, the card in `tui/pages/trends.go` and `trendcards.go`,
   `trendWeekColumns` in `export/views.go` and the card's key in
   `tui/pages/cardexport_test.go`. If not, say in the PR that Trends leaves
   it out.
7. `go test ./internal/seed -run Golden -update`, and check that existing
   columns under `seed/testdata` are unchanged. Teach `seed/seed.go` any data
   the metric needs.
8. `README.md` (features and "Metric definitions"), `CHANGELOG.md`, and this
   file.

### A chart card

1. New data: a query in `metrics/charts.go` or `series.go`, a field on
   `metrics.Dashboard` filled in `LoadDashboard`, golden and repo-filter
   tests, and noise in `exclusion_test.go`; a card that reads reviews also
   gets a case in `threadreply_test.go`.
2. `tui/pages/cards.go`: a type implementing `card[renderCtx]` (`key`,
   `title`, `headline`, `body`, `export`), with an empty state.
3. `tui/pages/charts.go`: add it to `newCardGrid` and its layout. The grid is
   3×3 and sized for three rows (`minGridH`, `gridGeometry`), so a tenth card
   is a layout change; `dump_test.go` also assumes three across.
4. Add its key to `TestEveryCardExportIsRectangular` in
   `tui/pages/cardexport_test.go`, pin its table there, and add it to
   `renderCharts` in `seed/golden_test.go`.
5. `README.md`, `CHANGELOG.md`. Removing a card is the same list backwards.

### A page

1. `tui/app/app.go`: a `route` constant before `numRoutes`, a `Model` field,
   construction in `New`, and an entry in the `pages` array (every route
   needs one).
2. `tui/pages`: a type implementing `app.Page` (`tui/app/page.go`). It keeps
   its numbers whole from `minWidth` (64 columns) up; on a narrower terminal
   the app shows a message in its place and sends it no keys.
3. A tab: a `tabDef` in `newRouter` (`router.go`) and its key in `keys.go`,
   including `FullHelp`. Not a tab: `router.enter`/`back`, and `litTab` if it
   is a drill-down.
4. Data: a message type, a `loadSrc` before `numLoadSrcs`, and a loader that
   scopes through `m.filter()`. The loader numbers itself with `nextLoad` and
   the message carries that number, so `Update` can drop every load but the
   newest. Call it from everything that changes its inputs: `Init`, `endSync`,
   `activateTeam`, `setHidden`, and the window and repo-filter handlers
   (`reloadAll` reloads only the dashboard and person).
5. `setNoSync` if its empty state mentions sync; a `STATLINE_DUMP_VIEW` case
   in `dump_test.go`; `README.md` keys and features; `CHANGELOG.md`.

### A GitHub (GraphQL) field

1. `gh/queries.go`: `prFields` (the walk query and the open-PR lookup by id
   both select it) **and** the overflow query for the same object
   (`prReviewsQuery`, `prCommentsQuery`), plus the node struct. Nested
   connections raise the rate-limit cost of every page.
2. `syncer.convertPR`, a new migration, then the `db` struct and both the
   insert and `ON CONFLICT` lists in `SavePullRequests`.
3. A fake-`Doer` test in `syncer`, and `seed/seed.go` if a view needs it.
4. Cached rows stay empty until GitHub updates the PR or the cache is
   rebuilt: decide what empty means to the reader and say so.

### A migration

1. Add `internal/db/migrations/NNNN_description.sql` with the next number. It
   runs once, in a transaction.
2. To change a view, `DROP VIEW` and `CREATE VIEW` in the new file.
3. Test the behaviour with `db.Open(":memory:")`. An older build refuses a
   cache with a newer schema, so say in the PR that downgrading means
   deleting the cache.

## Testing patterns to copy

- Tests use `db.Open(":memory:")` and fake `gh.Doer` implementations. A test
  that touches config persistence sets `t.Setenv("STATLINE_CONFIG", ...)` to
  a temp path (`tui/app/app_test.go: testDeps`).
- `metrics/metrics_test.go`: golden-value fixture, rows built with
  `store.SavePullRequests`, offsets from the pinned `fixedNow`.
- `syncer/engine_test.go`: `pagedDoer` serves canned pages keyed on query and
  cursor; asserts watermark and backfill state.
- `tui/app/app_test.go`: `teatest` harness with `emptyPageDoer`; `testDeps`
  pins `Deps.Now` and fakes `Deps.Clipboard`.
- `tui/app/persist_test.go`, `sync_test.go`: config persistence and
  sync-event bridging.
- `syncer/retry_test.go`, `ratelimit_test.go`: `sleepRecorder` and the pinned
  engine clock, no real sleeps.
- `gh/auth_test.go`: `isolateAuth` and a recording `runner`; no real `gh`.
- `cmd/cmd_test.go`: `isolate` swaps `runProgram`/`newClient` and drives
  `rootCmd` headlessly. `cmd/export_test.go: pinClock` pins `clock`.

## Known weak points

Current as of this writing; delete an entry when you fix it.

- No clock seam in `cmd/sync.go` or `cmd/seed.go`. Don't add to them.
- A renamed repo never heals by itself, because sync targets come from
  config; `doctor` and the `S` view say so.

## Style

- Package docs explain *why* (see `metrics`, `db/open.go`); keep that bar.
- Comments document invariants and GitHub API quirks, not mechanics. Match
  the existing compact, declarative comment voice.
- Errors: wrap with context (`fmt.Errorf("fetching %s: %w", ...)`);
  errcheck exclusions are only `Rows.Close`/`DB.Close`/`Tx.Rollback`.
