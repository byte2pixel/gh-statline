# AGENTS.md — working on Statline as an agent

Statline (`gh statline`) is a Go TUI that aggregates GitHub pull-request
stats per team member across configured repos: a local SQLite cache is
filled by an incremental GraphQL sync, `internal/metrics` computes the
numbers, and Bubble Tea renders them. **The numbers are the product** —
correctness of metric definitions matters more than anything else here.

## Build, test, lint

```sh
go build ./...        # pure Go, no CGO, works on Windows/macOS/Linux
go test ./...         # full suite, no network, no real config touched
go test -race ./...   # CI runs this on Linux (needs cgo; may not run on Windows)
go test ./... -coverpkg=./... -coverprofile=coverage.txt   # what CI uploads to
                      # Codecov; -coverpkg is the honest number, since the
                      # app tests drive most of the TUI pages
golangci-lint run     # CI parity (v2.16.0, pinned in ci.yml); errcheck
                      # included — bare `go vet` is NOT enough
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...   # CI runs this too
gofmt -l .            # must be clean before pushing
```

- Go 1.27. CI matrix: Linux/macOS/Windows build+test, Linux `-race`, golangci-lint.
  The Linux test leg uploads coverage to Codecov; its statuses are
  informational (`codecov.yml`) and never block a merge.
- Tests use `db.Open(":memory:")` and fake `gh.Doer` implementations. Nothing
  needs credentials or the network. If your test touches config persistence,
  set `t.Setenv("STATLINE_CONFIG", ...)` to a temp path (see
  `internal/tui/app/app_test.go: testDeps`) so you never clobber the
  developer's real `config.yml`.
- `STATLINE_CONFIG` and `STATLINE_DB` env vars redirect the config file and
  cache DB, as do `--config`/`--db` on every command (the flag wins) — use
  either for any manual experiment.

## Manual/visual verification without a terminal session

The TUI can be rendered headlessly against seeded data:

```sh
go run . seed                       # deterministic 38-member "demo" team, 120d history
STATLINE_DUMP=1 go test ./internal/tui/app -run TestDumpView -v
# STATLINE_DUMP_VIEW=charts|trends, STATLINE_DUMP_PRE/_POST send keystrokes, e.g. PRE="w,w"
# STATLINE_DUMP_NOW=2026-09-06T00:00:00Z pins the clock so before/after dumps diff cleanly
```

Point `STATLINE_CONFIG`/`STATLINE_DB` at scratch paths first so seed data
stays out of real config. The README demo GIF is scripted in `vhs/demo.tape`.

## Architecture map

Data flow: `gh` (GraphQL) → `syncer` (incremental walk) → `db` (SQLite cache)
→ `metrics` (all numbers) → `tui/pages` + `export` (render).

| Package | Role | Notes |
|---|---|---|
| `internal/cmd` | Cobra commands: root TUI, `init`, `sync`, `doctor`, `export`, `seed` (hidden), `version` | `setup.go: bootstrap()` is the shared startup path; `seams.go` holds the `runProgram`/`newClient` swap points tests rely on |
| `internal/config` | YAML config: teams, members, repos, bot globs, UI prefs | File is source of truth; wizard writes it; in-app changes rewrite it (comments don't survive) |
| `internal/gh` | Auth, GraphQL client, query documents | `Doer` interface is the ONE seam to GitHub; tests fake it with JSON fixtures. `runner` (`auth.go`) is the seam for the `gh auth token` subprocess |
| `internal/db` | SQLite cache: schema, migrations, writes | Cache is disposable; deleting it costs a re-sync. Pool capped at 1 conn — drain/close `sql.Rows` before the next query |
| `internal/syncer` | Incremental PR walk, rate limiting, retry | TUI-agnostic; progress via typed `Event` channel |
| `internal/metrics` | **Single source of truth for every number** | SQL for counts, Go for medians; golden tests pin exact values |
| `internal/seed` | Deterministic fake data generator | `no_sync: true` teams are never fetched |
| `internal/export` | Markdown / CSV / JSON export | One `Doc` per view (`views.go`) renders to all three; column keys are a public contract |
| `internal/tui/*` | Bubble Tea v2 app: pages, overlays, wizard, components, theme, keys | `app.go` routes; `Deps` carries every outside-world seam (Doer, clock, clipboard, browser); pages are mostly pure render from precomputed data; `components` holds the chart primitives and the checklist shared by the wizard's two review steps and both in-app pickers |

### Key invariants (do not break silently)

- **All times are unix epoch seconds UTC** in the DB and in `metrics.Window`
  (half-open `[Start, End)`).
- **Bot and hidden-member exclusion is read-time policy, not sync-time**:
  synced data stays complete. It is defined once, in the database
  (`internal/db/migrations/0002_exclusion_views.sql`): `bot_actors` is
  every known login GitHub typed as a Bot (`users.is_bot`) or matching an
  `exclude_bots` glob, and `visible_members(team_id, login)` is the roster
  minus hidden members and `bot_actors`. The globs reach the DB through
  `Store.MirrorBotGlobs` (called right after `MirrorTeam` by `bootstrap`
  and `seed`, delete-and-reinsert like the rosters); `config.SQLGlobs`
  translates them and `config/sqlglob_test.go` pins the translation
  against `config.BotMatcher`, which is now the reference semantics only.
  `metrics/query.go` is the only way a query reaches the views:
  `visibleMember(col)` for an actor the team shows, `notBot(col)` for a
  counterparty who need not be a member but must be human (who reviewed
  you, who commented on you — see `fillCommentsReceived`, `firstReviews`).
- **Self-activity never counts**: reviews or comments on your own PR are
  excluded everywhere (`author_login != p.author_login`).
- **The repo filter is read-time scope, like bots**: `Filter.RepoIDs`
  narrows every number through `repoScope()`, which reads the ids as one
  JSON array (`:repos`, NULL when the filter is off) via `json_each`; nil
  and empty both mean all team repos. It is session state
  (`app.Model.repoIDs`, set by the `R` picker), never config, and clears
  on a team switch because the ids are cache-local. Every query over
  `pull_requests` includes `repoScope()`; `metrics/repofilter_test.go`
  pins every entry point's filtered path.
- **Every metric query binds the same named parameters**: `namedArgs(f, w)`
  yields `:team`, `:start`, `:end`, `:repos`, and a statement simply omits
  the ones it does not need (the driver binds by name). There is no
  positional `?` in `internal/metrics`, so argument order cannot be wrong.
- **Hidden members** (`hidden: true`) and bot members are excluded as
  *actors* everywhere, but their data stays in the cache. One enforcement
  path: the `visible_members` view, through `visibleMember(col)` on the
  actor column of every query, whether it feeds a per-member map or a
  team-level aggregate. Activity *towards* a visible member still counts —
  a hidden teammate's comment on your PR is still a comment you received
  (`exclusion_test.go: TestHiddenMembersStillCountTowardsVisibleOnes`).
- **Medians are lower-middle** (`median()` in metrics.go) so the result is an
  actually-observed value. `0`/`-1` are the "no data" sentinels
  (CycleTimeP50/TTFRP50 zero, SizeP50 -1).
- **Sync walks by `updatedAt` DESC** with a per-repo watermark minus 1h
  overlap; the walk stops at watermark-or-backfill-horizon. A multi-page
  walk is verified against a post-walk probe of the list head and re-walked
  if the list mutated underneath it (`maxWalkAttempts`). Consequence: PRs
  untouched since before the backfill horizon are invisible. `CoverageFloor`
  gates the tile deltas and trends length so we never show numbers the cache
  can't back; `backfill_until` records the depth a walk actually reached,
  not the configured horizon. Preserve that honesty when adding views.
- **`SavePullRequests` is delete-and-replace** for a PR's reviews/comments —
  idempotent re-syncs, handles dismissals/deletions without diffing. Sync
  bookkeeping (`sync_state`) commits only after a verified walk (after
  `maxWalkAttempts` dirty retries, the final attempt commits anyway).
- **Config file is source of truth for teams**; `db.MirrorTeam` re-mirrors it
  into `teams`/`team_members`/`team_repos` on every startup. Never treat the
  DB team tables as authoritative.
- **DB schema changes** go in a new `internal/db/migrations/NNNN_*.sql` file
  (applied by `PRAGMA user_version` ordering). Never edit `0001_init.sql`.

### Metric definition gotchas (read before touching metrics)

- **Review-thread replies are comments, not reviews** (#105). GitHub
  delivers a reply inside a thread as an implicit `COMMENTED` review holding
  that one comment; `comment_count` already counts it as a comment. The
  walk cannot tell it from a review, so `syncer.classify` runs after every
  walk and fetches two facts by review id (`gh.FetchReviewFacts`, 100 per
  request) for each candidate, a `COMMENTED` review with exactly one
  comment: `has_body` and `first_reply`, kept in `review_facts` beside
  `reviews` (migration 0003) so delete-and-replace re-syncs leave them
  alone. The definition is the `thread_replies` view, nowhere else: no
  body, one comment, replying to an existing thread. A query that counts
  reviews adds `notThreadReply("r.id")`; one that also sums comments keeps
  every row and puts `isReview("r.id")` in its `CASE`. A review without
  facts counts as a review, never a guess; `doctor.Report.Unclassified`
  says how many. `metrics/threadreply_test.go` pins every entry point.
- `DISMISSED` counts as a review given, in its own `Row.Dismissed` bucket.
  GitHub rewrites the state (usually a push invalidating an approval) but
  the review happened, and every count outside `fillReviewCounts` is a bare
  `COUNT(*)` that always included it. `ReviewsGiven` is the sum of all four
  state buckets.
- TTFR = first non-bot, non-author review on PRs *created* in the window;
  the review itself may fall outside the window.
- Cycle time is attributed to the merge week/window; size to the created
  window; TTFR to the created window. Trends (`trends.go`) use fixed 7-day
  buckets ending "now", independent of the UI window. For new event-dated
  metrics (e.g. closes), attribute to the event's own timestamp window by
  analogy — and say so in the PR, since it is a definition choice.
- **`fillPRCounts` prefilter trap**: the PR queries prefilter with
  `WHERE (p.created_at >= ? OR p.merged_at >= ?)` before the per-column
  CASE counts. A new count keyed on another timestamp (e.g. `closed_at`)
  must also extend that OR clause, or rows created before the window are
  silently missed. Compiles fine, returns wrong numbers.
- `PunchCard` uses **local time**; everything else is UTC.
- Draft PRs count in every metric except `OpenAging` (which filters
  `is_draft = 0`). Closed-unmerged PRs count toward "opened" and size but
  produce no cycle sample.

## Change process

- **Any metric change or new metric needs golden tests** in
  `internal/metrics` (see `metrics_test.go: fixture()` — a hand-computed
  scenario with exact expected values, comments explaining each number).
  If a change alters a definition, say so explicitly in the PR description
  and update README "Metric definitions".
- **Never write a bot or hidden predicate by hand** in `internal/metrics`,
  and never append a positional argument: a new query is static text built
  from the fragments in `query.go` (`teamRepos`, `repoScope`,
  `visibleMember`, `notBot`) and binds `namedArgs`. Two suites catch a
  miss: `metrics/exclusion_test.go` snapshots every entry point with the
  excluded actors busy, and `seed/golden_test.go` pins the seeded team's
  exports byte for byte (`go test ./internal/seed -run Golden -update`
  only for a deliberate definition change, named in the PR).
- User-visible changes get a `CHANGELOG.md` line under `## Unreleased`.
- Keep PRs focused; commits are squash-merged so PR title/description matter.
- Export (`internal/export`) and README key tables must stay in sync with
  UI changes. A view's columns are declared once in `export/views.go` and
  render to Markdown, CSV and JSON from there, so adding a metric means
  adding a `Column` (with its machine key) and a `Cell`, not editing three
  renderers. Golden tests pin the Markdown byte for byte. A column key
  rename breaks somebody's script, so it is never a side effect of
  rewording a heading. A team column also carries a one-line `Doc` (#121):
  the status bar shows the sort column's when the sort changes, so a new
  team column needs one (under `maxDocWidth`, pinned by a test) and the
  page's `colDef.export` must name the export key it belongs to.
- New GraphQL fields: extend the query documents in `gh/queries.go`, the
  node structs, `syncer.convertPR`, the DB schema (new migration), and the
  store — in that order — and add a fake-`Doer` test in `syncer`.

## Testing patterns to copy

- `internal/metrics/metrics_test.go` — golden-value fixture: build PRs via
  `store.SavePullRequests`, assert exact Row values. Offsets hang off the
  pinned `fixedNow`, never the wall clock.
- `internal/syncer/engine_test.go` — `pagedDoer` fake serving canned JSON
  pages keyed on query document + cursor; asserts watermark/backfill state.
- `internal/tui/app/app_test.go` — `teatest` harness with `emptyPageDoer`;
  drives the real Bubble Tea program and greps rendered output. `testDeps`
  pins `Deps.Now` and fakes `Deps.Clipboard`, so no test touches the real
  clipboard.
- `internal/tui/app/persist_test.go` / `sync_test.go` — config persistence
  and sync-event bridging.
- `internal/syncer/retry_test.go` + `ratelimit_test.go` — `sleepRecorder`
  plus the pinned engine clock: the retry ladder, Retry-After and 403
  classification, and the shared rate-limit pause, no real sleeps.
- `internal/gh/auth_test.go` — `isolateAuth` plus a recording `runner`: the
  `gh auth token` fallback without spawning gh.
- `internal/cmd/cmd_test.go` — `isolate` swaps `runProgram`/`newClient` and
  drives `rootCmd` headlessly (first-run wizard, sync exit status).

## Known weak points (verified against the code, good first targets)

1. ~~`internal/gh` and `internal/config` have no test files~~ Fixed: see
   `gh/client_test.go` (`Classify`, `Actor`) and `config/config_test.go`
   + `load_test.go` (`BotMatcher`, defaults, validation, YAML round-trip).
   The `gh auth token` fallback (`auth.go`) is covered via the `runner`
   seam (`auth_test.go`).
2. ~~`sync_state.last_error` is written but **never read by any UI**~~
   Fixed: `internal/doctor` derives per-repo health from `sync_state`
   (`db.ListSyncStates`), rendered by the `S` view (`tui/pages/syncstatus.go`),
   the status-bar badge, and `gh statline doctor`, which exits non-zero
   when any repo is failing as `sync` already did. Renamed repos still
   never self-heal because targets come from config, so the view says so
   in as many words. New surfaces reading this data should go through
   `doctor.Report`, not re-derive it.
3. ~~`botLogins()` loads the entire `users` table into an `IN (...)` list per
   query~~ Fixed (#106): exclusion is the `bot_actors` and
   `visible_members` views (`db/migrations/0002_exclusion_views.sql`), fed
   by `Store.MirrorBotGlobs`; a query says `IN (SELECT login FROM
   visible_members WHERE team_id = :team)` through `metrics/query.go` and
   nothing else. No metric query reads `users` any more.
4. ~~Metric SQL strings are assembled by concatenation with positional `?`
   args appended in matching order~~ Fixed (#106): every statement binds
   `namedArgs` (`:team`, `:start`, `:end`, `:repos`) and the repo filter is
   one JSON array through `json_each` (`repoScope()`), so there is no
   argument order to get wrong. `metrics/repofilter_test.go` still pins
   every entry point's filtered path and `metrics/exclusion_test.go` every
   entry point's exclusion; `seed/golden_test.go` pins the numbers.
5. `Movers` flags `prior == 0` as `IsNew` (no percentage; ranked ahead of
   percentage movers by volume) and volume floors are hardcoded
   (`moverFloor`) — tune with care, values are load-bearing for the
   Trends UI.
6. ~~Time-based tests use real `time.Now()` offsets; there is no clock
   injection~~ Fixed: the `metrics` entry points take `now` explicitly
   (`LastDays`, `TrendSeries`, `OpenAging`, `LoadDashboard`), the syncer
   `Engine` and `db.Store` carry injectable clocks (the engine also an
   injectable sleep), the app reads `Deps.Now`, and every time-relative
   test pins one instant (`fixedNow`). New time-dependent code takes `now`
   or reads a seam; never call `time.Now()` in `metrics`, `syncer` or `db`.

## Style

- Package docs explain *why* (see `metrics`, `db/open.go`); keep that bar.
- Comments document invariants and GitHub API quirks, not mechanics. Match
  the existing compact, declarative comment voice.
- Errors: wrap with context (`fmt.Errorf("fetching %s: %w", ...)`);
  errcheck exclusions are only `Rows.Close`/`DB.Close`/`Tx.Rollback`.
