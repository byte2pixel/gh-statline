# Changelog

## Unreleased

- Trends now charts abandoned pull requests (closed without merging) and the
  median approval-to-merge wait week by week, and the movers list includes
  members whose abandoned count rose or fell. The trends export gains the
  columns `prs_closed_unmerged` and `approval_to_merge_p50_seconds`; the
  columns it had are unchanged. With eight metric cards, a short terminal such
  as 80×24 draws shorter charts: one row of bars over the dates, and a
  one-line sparkline for the two new cards.
- The line counting members with none, on the fullscreen count cards of
  Trends, now reads "1 member" for one member, "PRs merged" on the Merged card
  and "PRs" in capitals. Before, it read "1 members", "no merged" and "no prs
  opened".
- Trends headlines no longer lose part of a number on a narrow terminal. At
  80 columns the review card could read `49 this wk ▲69` for a rise of 69%.
  A headline too long for its card now drops "this wk" and, if that is not
  enough, the change on the week before.
- Charts headlines no longer lose part of a word or a number on a narrow
  terminal either. At 80 columns PR throughput read `76 opene`, and the punch
  card showed `22` for 226 events. A headline too long for its card now drops
  whole words. Where not even the shortest wording fits, the card shows its
  title alone; fullscreen (`f`) always has the whole headline.
- The Charts cards themselves no longer cut their content at the right edge on
  a narrow terminal. At 80 columns the punch card's last column could read `3`
  for 31, and 1204 reviews `1`. Counts now stay whole: the punch card
  narrows its columns and then puts more hours in each, and long logins end in
  `…`. Legends and titles use shorter words, or the legend is left out. PR
  throughput keeps its newest days; before, it lost them. Counts of four digits
  in "Who reviews whom" are whole at any width, in fullscreen too, and
  fullscreen Cycle time no longer loses the end of `28.6h (12 merged)`.
- Review outcomes now draws equal counts in a reviewer's bar at equal length.
  Before, the later parts of a bar came out too short: two approvals, one
  comment and two change requests could draw as 10, 4 and 7 cells. They now
  draw as 9, 5 and 9. The printed totals were right and are unchanged.
- Review outcomes now shows dismissed reviews as their own part of a
  reviewer's bar and breakdown. Before, only the total counted them: four
  approvals, one comment and one dismissed review read `6 (4/1/0)` beside a
  bar one review short, and now read `6 (4/1/0/1)`. The fourth part and its
  name appear once somebody in view has a dismissed review. The table that `y`
  copies from the card gains a Dismissed column before Total. The person page
  and its export name dismissed reviews beside their total too; where that
  line is too long for the terminal, the page words it shorter. The totals
  were right and are unchanged.
- The Movers card on Trends no longer cuts its right-hand list on a narrow
  terminal. At 64 columns a faller showed a name and a metric but no change,
  and with logins of seven letters or more part of the change was missing at 80
  columns too. Every mover now shows its whole change: the card narrows its
  gaps, then drops the streak, writes `merged` for `PRs merged`, ends long
  logins in `…` and last drops the two counts. Fullscreen (`f`) has them all.
- Fullscreen Movers no longer cuts the change on a narrow terminal either. At
  64 columns one login of 20 letters made `+200%` read `+200` on every line.
  The list now narrows its gaps, then moves the sparkline behind the change.
  Only a login too long even then ends in `…`: at 64 columns, one of more than
  about 30 letters. A sparkline or streak without room to show whole waits past
  the edge, where `l` pans to it, and the ranking rule under the list wraps.
- The person page no longer cuts numbers on a narrow terminal. At 64 columns 28
  comments received read `2`, and the abandoned rate and the heading of the
  repo table's Comments column were cut off; a member with counts of three and
  four digits lost numbers at 80 columns too. Every number is now whole.
  Numbers too long for two lines take three or more, with the
  abandoned count beside the PRs, and the repo table shows fewer rows to make
  room. A repository name too long for its column ends in `…`.
- The activity chart on the person page now always covers the whole time window.
  Before, it drew one bar per day and silently left out the oldest days that
  did not fit: of 90 days, a terminal of 64 columns showed the newest 60 and
  one of 80 columns the newest 76. Where the days do not fit, a bar now adds
  up two or more of them, and the caption says so: `PRs + reviews per 2 days`.
- That chart no longer starts with blank cells that look like quiet days where
  the days fit with room to spare: there were 31 before the 30-day window at 80
  columns, and 25 before the 90-day window at 120. It now starts at the oldest
  day, bars widen to use the room, and a quiet day shows a faint dot, as on the
  Trends page.
- The summary line of the sync status view (`S`) no longer runs off a narrow
  terminal. It takes 84 columns for a local-only team, so at 80 columns
  `local-only (no_sync)` read `local-only (no_s`. A summary too long for one
  line now continues on the next.
- On a terminal narrower than 64 columns every page now gives way to a message
  saying that it is too narrow. Before, pages were drawn at any width and the
  edge could cut a number: at 40 columns a fall of 100% on the Movers card
  read `-100`.
- The header and the key hints beside a fullscreen card's title now shorten on
  a narrow terminal instead of being cut off. At 80 columns the header ended in
  `sort Merg` and fullscreen Movers in `h/l p`. The header narrows its gaps,
  then drops the sort (the team table still marks that column), then cuts a
  long team or repository name with `…`. The hints drop `y copy` first, which
  the help line below also names.
- The open-PR card now shows open pull requests of any age. Before, one left
  untouched since before the backfill horizon (120 days by default) never
  reached the cache, so the oldest could be missing. Every sync now also
  lists each repository's open PRs and fetches the ones the cache does not
  have; the first sync after upgrading takes longer where there are many.
  Those PRs also count in a custom date range reaching back past what the
  cache covers.
- A roster login typed with other capitals than GitHub's (`Alice` for
  `alice`) now shows that member's numbers. Before, it showed zeros with no
  warning. The cache upgrades on first start; an older statline cannot open
  it afterwards, so going back means deleting the cache and syncing again.
- A member's page could keep old numbers after a sync or a window change: the
  headline while the page was open, and the whole page when the sync status
  view (`S`) was open over it. It now reloads with the table, and hiding that
  member from the status view no longer leaves their page to return to.
- Leaving a member's page while it was still loading no longer brings it back.
  Before, the page opened whenever its load finished, so two quick presses of
  `esc` from the sync status view, or a window change and then `esc`, could
  reopen it, and choosing two members in quick succession could show the first.
- A member's page opened just before a window change now shows the new window
  throughout. Before, its repository rows and activity line could stay on the
  old window, under a headline for the new one, until the next reload. A repo
  filter change or a sync finishing while the page loads is covered too.
- Changing the window several times in a row now always ends on the last one.
  Before, with a cache large enough for the reloads to overlap, the team table,
  the charts and a member's headline could stay on an earlier window, under a
  header naming the last, until the next reload. Trends and the sync status
  view could likewise keep the repo filter or team just left.
- Released macOS binaries now need macOS 13 or later: statline is built with
  Go 1.27, which dropped macOS 12.
- Coverage now follows the shallowest repository in view, not the deepest.
  A team's period deltas and long trends disappear until its newest
  repository is synced as deep as the window needs (`sync --backfill N`
  deepens it, and so does time passing). Before, a repository added to an established team left them
  showing, computed over weeks that repository had no data for. The repo
  filter (`R`) now uses the picked repositories' own coverage, and the date
  `S` and `doctor` print is the team's shallowest.
- With a single week of history, the trends page and its export now say
  `1 week`. Before, they said `1 weeks`.
- With less than four weeks of history, the movers card on the trends page
  says once, in its heading, that movers unlock at 4 weeks. Before, the card's
  body repeated it.
- A card on the charts page with nothing to show says so once, in its heading:
  review outcomes, cycle time, first review, PR size, comments, open PRs and
  the punch card. Before, the card's body repeated it, mostly in other words.
  On a narrow terminal the heading of such a card now wraps instead of being
  cut off.
- A repository left unsynced for longer than `backfill_days` (120 by default)
  now catches up on the whole pause. Before, the next sync stopped at
  `backfill_days`: PRs last updated between the old sync and that point were
  never fetched, or stayed open in the cache after they had merged or closed,
  while the coverage date still included those days. The first sync after
  such a pause takes longer. A cache that already has such a gap keeps it;
  `sync --backfill N`, with N reaching back past the date `doctor` prints for
  that repository, fetches it.
- Statline no longer copies a view by itself as it starts. On Windows, mostly
  on a busy computer, the end of an answer the terminal sends at start could
  be read as the `y` key, which replaced whatever was on the clipboard. No
  letter or digit of such an answer acts as a key any more, on any system.
- First-run setup and `gh statline init` close on the second `esc` in a row, and
  say so after the first. Before, one `esc` closed them, and so could an answer
  the terminal sends at start, if it paused after its first character. `ctrl+c`
  still closes them at once.
- The manual form of first-run setup and `gh statline init` now says `esc quit`
  for an account without organizations, where `esc` quits. It said `esc back`.

## v0.5.0 (2026-11-01)

- Two questions no view answered: once a PR is approved, how long does it
  sit before someone merges it, and how many PRs die without merging? The
  team table gains `A→M` (median wait from the last approval to the merge,
  PRs merged in the window) and `Abnd` (PRs closed without merging, in the
  window holding the close); both are five columns wide and the first to
  hide on a narrow terminal, so a 120-column terminal shows every column.
  The charts page gains two stat tiles, `Appr→merge` and `Abandoned` with
  the share of resolved PRs that died, both with window-over-window deltas,
  and the tiles now sit flush like the cards below them so all eight fit.
  The person page puts its timings on a second line. Exports append
  `approval_to_merge_p50_seconds` and `prs_closed_unmerged` after the
  existing columns, so CSV positions do not move (#107).
- The team table says what a column counts. Changing the sort column with
  `h`/`l` or the arrows now puts that column's one-line definition in the
  status bar for a few seconds, so a surprising number can be checked
  without leaving the app for the README. The definitions are declared
  once, beside the export column keys, and the long form stays in README
  "Metric definitions" (#121).
- A reply inside a review thread no longer counts as a review. GitHub
  delivers such a reply as a "commented" review holding that one comment,
  and statline counted it twice: once in the commented column and once in
  comments given. It now counts once, as a comment, so reviews given, the
  commented column, the review outcomes card, the who-reviews-whom matrix,
  the trends and person pages, and time to first review all go down by the
  replies they used to include; comments given and received are unchanged.
  A review with a summary, with several comments, or whose single comment
  opens a new thread is still a review. Telling a reply from a review
  takes a lookup the walk cannot afford on every page, so each sync now
  classifies after its walk, a hundred reviews per request, with progress
  in the status bar; an existing cache converges on the next sync without
  being deleted. Until a review is classified it counts as it did before,
  and the `S` view, `doctor`, and both `--json` outputs say how many are
  still waiting (#105).
- The setup wizard confirms members and repos on separate steps. The
  review was one scrolling list with the repos under the members, so on a
  team of any size the repos sat below the fold and enter saved the
  profile before they were ever seen. Now the members are a stop and the
  repos are a stop, each headed by how many of how many are included and
  ending in a footer that names the next step. Both are the list the
  in-app `m` and `R` pickers use, so `/` narrows a big team, `a` and `n`
  check or clear what the query shows, and long lists scroll. A profile
  with no members is refused; one with no repos is allowed after a
  warning, since orgs often assign a team no repos and the README says
  to add them by hand (#104).
- The setup wizard imports whole teams. It asked GitHub for the first 100
  of everything and stopped, so at a large org the team picker ended
  partway through the alphabet, and a big team arrived with its members
  and repos silently cut. Every list now pages to the end, teams sorted
  by name, and the picker title and the review headings carry counts.
  When GitHub reports more than the wizard could fetch, a note under the
  step title says how many of each are showing out of how many exist, and
  where the rest go. A failure on any page still drops the import to the
  manual form, as a failure on the first page always did (#103).
- The wizard's org and team pickers no longer quit on `v`. The list widget's
  default keymap bound its quit key to `v` and labelled it `select`, so the
  help under the picker invited a key that ended `gh statline init` with
  `setup aborted` and, from the team switcher, quit the app. The pickers
  now show the wizard's own help line, the app footer under an in-app
  wizard offers only `ctrl+c`, an import that fails partway says which team
  it was importing, and a picker follows a resize made on another step.
- Internal: bot and hidden-member exclusion is one rule in the cache
  database, two views fed by the `exclude_bots` globs at startup, and
  every metric query binds named parameters with the repo filter as one
  JSON array. Adding a metric needs no exclusion edits and the repo
  filter cannot be appended out of order. No number changes: the seeded
  team's exports are pinned byte for byte, and every entry point is
  pinned with excluded members busy. No metric query loads the `users`
  table into Go any more; the views cost a few milliseconds per
  dashboard load on a 38-member cache, below what the app can show (#106).

## v0.4.0 (2026-09-10)

- `a` in the team switcher runs the setup wizard inside the app. Adding a
  profile meant quitting for `gh statline init` and starting over; the
  switcher could switch and delete but not add. The wizard is the same
  one, hosted over the page in the app's palette, and it ends by saving
  the profile and switching to it, sync included. `esc` on its first step
  returns to the switcher, and the same key now backs out of a standalone
  `init` too, where before only ctrl+c did (#53).
- `m` opens a member picker: every configured member with a checkbox,
  checked meaning shown, the cursor on the row you were on. `enter` writes
  the `hidden:` flags to the config file, which until now was the only
  place they could be set, so hiding someone who left the team meant
  quitting to edit YAML. The cache's copy of the flag is updated in the
  same step, since the metrics read it from there, and every number
  reloads: a hidden member leaves the totals as well as the table. The
  picker refuses to hide everyone, and it shares its scrolling, `/` search
  and `a`/`n` keys with the repo picker. As with the other in-app saves,
  the rewrite drops YAML comments (#53).
- `s` while a sync is running cancels it. The footer reads `s cancel sync`
  for as long as one runs, so the key's second meaning is on screen; the
  status bar says `cancelling sync…` while the engine finishes the write it
  is on, then the pages reload with whatever landed and a flash says the
  run was cancelled. A cancelled run does not update the `synced N ago`
  line, which would otherwise vouch for a cache the run did not finish
  filling. Until now the only way to stop a long sync was to quit (#53).
- `/` on the team table narrows it to the logins containing what you type,
  the way `/` already works in the repo picker and the setup wizard. A
  thirty-eight member team meant paging to reach a row. While typing, every
  key is text, so `q` and the sort keys wait; `enter` keeps the narrowed
  table and hands the keys back, `esc` clears it, and a sync finishing
  underneath leaves the query alone. `y` copies the rows on screen, whose
  logins say which subset they are. The numbers are untouched: this is a
  view of the table, not a filter on the metrics (#53).
- `o` opens a pull request from the "Open PRs now" card in your browser:
  the oldest while the card has the focus on the charts grid, or the marked
  row once the card is expanded, where `j`/`k` walk the five stalest. The
  card was the one place in the app that named a PR and then left you to
  type its number into a browser yourself. The URL is built for the host
  `gh` is logged in to, so it works on Enterprise Server, and the launcher
  is `gh`'s own: `GH_BROWSER`, then `gh config get browser`, then
  `BROWSER`, then the OS default (#53).
- `--config` and `--db` on every command point statline at another config
  file and cache, and `--version` works on the root command. The env vars
  `STATLINE_CONFIG` and `STATLINE_DB` did the same, but only from the
  environment, which is awkward for a one-off run and easy to leave set by
  mistake; a flag outranks its env var, as in `gh`. `gh statline --version`
  prints the same line as `gh statline version`, so either spelling answers
  the first question in a bug report (#53).
- `gh statline export` prints any view (team, person, trends, sync status)
  as Markdown, CSV or JSON, to stdout or a file. Export existed in exactly
  one form before this: press `y`, get Markdown, on the clipboard, which is
  no use to a spreadsheet, a dashboard, or anything running from cron. Like
  `doctor` it reads the cache only, so it works offline and on local-only
  teams, and `--format md` is byte for byte what `y` copies. `sync --json`
  and `doctor --json` finish the headless path with one parseable object
  saying which repo failed, when it last synced cleanly, and how far back
  the cache covers, in place of `Printf` output a script would have to
  scrape. All three name their per-repo fields identically (#52).
- The three formats render from one representation instead of three
  renderers that would drift apart on the first metric change. A view
  declares its columns once, with a stable machine key beside each display
  heading, so rewording a column in the UI cannot rename it in someone's
  spreadsheet. The "no data" sentinels collapse at that boundary too: a
  median nobody has a sample for is `null` in JSON and an empty CSV field,
  never the `0` or `-1` the metrics layer uses internally, which a dashboard
  would have averaged in as a measurement (#52).
- `R` opens a repo picker that narrows every view to a subset of the
  team's repos: the team table, the charts and their tiles, the trends, the
  person drill-down, and what `y` copies. The header names the repo, or
  says `2/5 repos`, and the exported heading lists them, so a table pasted
  into a per-repo standup cannot pass for the whole team's numbers. The
  list scrolls inside the terminal and `/` narrows it by name, with `a`
  and `n` checking or clearing whatever is shown, so a team with a hundred
  repos gets down to the three that matter in a few keystrokes. The
  filter is one-shot per session, like a custom date range, and a team
  switch drops it. The metrics layer had supported this from the start,
  correctly, behind a field nothing in the UI ever set; the SQL that
  applies it appends its arguments by hand, so the remaining entry points
  got golden tests before the key went live (#51).
- The app has a sync-status view on `S`, and the status bar carries
  `⚠ N repo(s) failing` for as long as any repo is failing. The count is
  read from the cache rather than from the running session, so a repo that
  broke yesterday is a warning the moment the app opens, not something you
  learn if you happen to watch the next sync. The view lists every repo
  with its last clean sync, the date the cache covers back to, and the
  failure in full underneath the row it belongs to; `y` copies the lot as
  Markdown. Repo failures no longer take over the status bar either: one
  wrapped API error truncated into that line used to hide the freshness
  message behind it until the next sync, while saying nothing about which
  of the other repos were also stale (#50).
- `gh statline doctor` reports per-repo sync health from the cache: when
  each repo last completed a walk, how far back the cache honestly covers,
  and the error from its last failed sync. `sync_state` has recorded all of
  this since the schema was written and nothing ever read it back, so a repo
  that fails every sync — renamed, made private, deleted — showed up only as
  numbers that stopped moving, which looks exactly like a quiet week. The
  command reads the cache only, so it works offline and on local-only teams,
  and it exits non-zero when any repo is failing, which is what makes it
  useful next to `sync` in cron. A repo that no longer resolves gets told so
  in as many words: sync targets come from the config file, so that failure
  never self-heals (#50).
- A cache written by a newer version of statline is now refused on open,
  with an explanation, instead of opening and failing later. Migrations run
  when their version is above `PRAGMA user_version`, so a database from a
  newer build had nothing left to apply and opened cleanly; the mismatch
  surfaced afterwards as scattered `no such column` errors with nothing
  pointing at the cause. Reachable by rolling back an extension upgrade, or
  by syncing a cache directory between machines on different versions. The
  error names both schema versions and the cache path, and says to delete it
  or upgrade (#49).
- In-app config changes are validated before they reach disk, and the write
  is flushed before the rename. A mutation that produced an invalid config
  used to write a file the next start rejected outright, so the failure
  landed far from the change that caused it; it is reported on the spot now
  and the last good file is left untouched. The temp-file-and-rename dance
  also promised more than it delivered, since without an fsync a power loss
  between the write and the rename can publish a zero-length config (#49).
- Expanding the `?` help no longer pushes the bottom of the frame off
  screen. The layout budgeted three rows for the full help while it renders
  one row per binding in its tallest column, which is six, so the status bar
  and footer ran past the last line of the terminal. The layout measures the
  footer now, so it stays right as bindings come and go. The test for it
  found one more row: the team table sized its viewport against a header it
  did not have yet, leaving that page one row too tall from startup until
  the first resize (#54).
- Rate-limit reset times now name their zone, as in `rate limited until
  17:04 CDT`, in the TUI and in `gh-statline sync`. They are the only clock
  times statline shows in local time rather than UTC, because they answer
  "when can I retry" rather than "when did this happen", and unlabelled they
  were a coin flip. The README states the rule, including the punch card's
  deliberate local-time bucketing (#54).
- `ui.theme: light|dark` pins the palette instead of asking the terminal for
  its background color. Terminals that never answer that query, among them
  older conhost and some tmux and CI setups, kept the dark-assumed default
  on a light background. The chrome was hard to read, the light-mode chart
  ramps never engaged, and there was no way to say otherwise. A pinned theme
  also skips the query. Hand-edited only, since the app never writes the key
  and leaves a config that doesn't set it alone (#54).
- `GH_HOST` and a `gh` logged in to a GitHub Enterprise Server are no longer
  ignored. Token lookup and the API endpoint both read a hardcoded
  `github.com`, so an enterprise-only login failed with "no GitHub
  credentials found" and no hint at which host statline had searched. Both
  now resolve the host the way `gh` does, and the failure names that host
  and the env var that works there, which is `GH_ENTERPRISE_TOKEN` outside
  github.com. The queries are still only tested against github.com, so GHES
  is best effort (#54).
- An empty charts, trends, or team view on a local-only (`no_sync`) team no
  longer says "press s to sync". That key answers "sync disabled for this
  team", so the hint sent the only people who ever read it nowhere. It now
  points them at seeding or importing data, and the trends page stops
  promising the view unlocks after the first full sync (#54).
- Sync retries now follow GitHub's instructions instead of a fixed
  2s/8s/20s/45s ladder: a `Retry-After` or spent-quota reset is honoured
  (bounded to 10 minutes and 1 hour respectively) and pauses every worker,
  not just the one that hit it. A 403 that is not a rate limit (SAML
  enforcement, missing scope, IP allowlist) fails the repo at once instead
  of after 75 seconds of retries, and a transient GraphQL error
  (`INTERNAL`, a nested-field timeout) is re-asked instead of failing the
  repo for the run. `sync.concurrency` is capped at 10, and a rate-limit
  pause is reported once with its duration rather than once per worker
  (#40).
- Charts and trends now share one card-grid shell. What changes on screen:
  the fullscreen keys (`f`, `d`/`u`, `g`/`G`, `space`, `home`/`end`) live in
  the keymap and show up in `?` help; trends fullscreen cards pan with
  `h`/`l` like the charts; `h`/`l` on the charts grid stop at the row edge
  instead of wrapping onto the next row; the movers streak badge reads
  "up 4w running" everywhere, including the Markdown export; and an exact
  tie between two metrics of one member ranks opened, merged, reviews,
  comments. The dump harness takes `STATLINE_DUMP_NOW` to pin its clock
  (#47).
- A PR whose GitHub node id changed while keeping its repo and number
  (repo deleted and recreated under the same name, PR transferred, org
  migration) used to fail that repo's sync forever; the only way out was
  deleting the cache. The stale cached row is now replaced and sync
  continues (#39).
- PR titles (and every other externally sourced string) are now sanitized
  before they reach the terminal or the Markdown export: escape sequences
  (CSI/OSC and friends) are stripped whole, so a hostile title in a watched
  repo can no longer retitle your terminal window or inject control
  sequences into a paste. Truncation and column padding now count display
  cells instead of bytes/runes, fixing mojibake on narrow windows and
  misaligned charts for CJK/emoji content. Config validation additionally
  rejects team names, orgs, logins, and repos containing control
  characters (#43).
- A failed sync can no longer damage a repo's incremental bookkeeping.
  The failure path used to write the whole `sync_state` row back and, if
  the preceding read failed, that write NULLed the watermark and backfill
  floor, forcing a full re-backfill and blanking trends until it
  finished. Failures now record only `last_error`, `last_synced_at` means
  "last successful walk" instead of being bumped on failures, and
  quitting mid-sync no longer leaves `last_error = "context canceled"`
  behind (#38).
- Incremental sync can no longer silently lose PRs to a mid-walk reorder:
  after any walk that spanned multiple pages, the engine re-probes the top
  of the PR list and re-walks (up to 3 attempts) if anything changed
  underneath it. A PR whose `updatedAt` is missing or zero now fails that
  repo's sync instead of masquerading as the stop condition and truncating
  the walk. `backfill_until` records the depth a walk actually reached
  rather than the configured horizon, so coverage-gated views (tile
  deltas, trend length) can briefly shorten for a repo that had
  over-claimed — it deepens again automatically on the next sync (#37).
- Quitting during a sync now cancels it and exits once the last write has
  landed, instead of leaving the sync writing to a database the app had
  already closed. Press quit a second time to leave without waiting.
  Switching teams cancels the old team's sync and starts one for the new
  team; before, the old sync kept running and the new team did not sync
  until you pressed `s`. Also closed: a short startup window where `s`
  could launch a second concurrent sync over the same cache (#36).
- Percent changes are now computed one way everywhere: rounded to the
  nearest whole percent (`metrics.PctChange`). The stat tiles used to
  truncate while the movers card rounded, so the same 7→10 week could read
  ▲42% on a tile and +43% in the movers list (#41).
- Movers: a member whose prior weeks were empty is now flagged as `new`
  instead of being clamped to +100%. New activity ranks ahead of every
  percentage riser (ordered by volume among itself), so a 0→20 ramp can no
  longer rank below a 6→18 tripling or drop off the card entirely. The
  "new" label and streak-badge rules are now defined once in `metrics` and
  shared by the trends card, its fullscreen view, and the Markdown
  export (#41).
- Fix: the review matrix counted reviews on bot-authored PRs (dependabot,
  renovate, and friends) in its "(others)" column, and folded that
  column's running total into the heat-map maximum, washing out the color
  ramp across the real member↔member cells. Bot-authored PRs are excluded,
  and "(others)" no longer sets the scale (#41).

- The default `exclude_bots` globs now include `copilot*`, so Copilot code
  review (login `copilot-pull-request-reviewer`, no `[bot]` suffix) is
  excluded by the glob backstop and not only by the synced bot flag.
  Configs written by older versions keep their saved list; add the glob by
  hand to get the same cover (#62).
- `gh statline sync` now exits non-zero when any repo fails to sync, so
  cron jobs and scripts notice stale data instead of silently trusting old
  numbers.
- Reviews GitHub has marked dismissed now count as reviews given and get
  their own `Dism` column. The team table was the only view that dropped
  them, so a person's review total could be lower there than in the trends,
  the review matrix, or their own per-repo breakdown (#35).
- Fix: hidden members and bots were excluded from the team table but still
  counted in every chart, so the throughput card could disagree with the
  "PRs opened" tile for the same window, and hiding a teammate did not
  remove them from the charts. A team member flagged as a bot by GitHub also
  kept its own stat line unless a glob happened to match its login (#34).
- Fix: copying the open-PR aging card as Markdown produced a broken table
  whenever a pull-request title contained a `|` or a line break. Cell
  contents are now escaped, and numeric columns line up to the right like
  the team stats table (#45).
- Fix: sorting by Cycle, TTFR, or Size put the members with no data at the
  top instead of the bottom, so the default descending sort could open on a
  screen of dashes. They now sort last whichever way the column is sorted (#42).
- Fix: a custom date range labelled itself with your local calendar day
  while covering UTC days, so the header could name a day the numbers did
  not cover (#42).
- Fix: switching teams while a sync was running rewrote the repo list that
  sync was still walking, so pull requests could be cached against another
  team's repository (#32).
- Fix: the SQLite cache and its write-ahead log were created world-readable,
  exposing pull-request titles from private repositories to other users on
  the machine. They are now owner-only, and existing caches are tightened
  the next time statline opens them (#33).

## v0.3.0 (2026-08-12)

- Teams can now be deleted from inside the app: press `d` in the team
  switcher (`t`), confirm with `y`. Deleting the active team switches to
  the first remaining team in the config; the last team can't be
  deleted (#21).
- Fix: the who-reviews-whom matrix now fits 3-digit review counts instead
  of truncating them; cells are right-aligned like the punch card (#23).

## v0.2.0 (2026-08-11)

- Statline now remembers how you leave it: switching teams updates
  `default_team`, and time-window or sort-column changes persist under
  `ui:`, so the next launch reopens the same view. Custom date ranges
  and `--team` remain one-shot. These in-app saves rewrite `config.yml`,
  so hand-written YAML comments there don't survive a session.

## v0.1.1 (2026-08-10)

- Fix: the `/` filter in the setup wizard's org and team pickers now
  actually narrows the list (#15).
- Fix: chart cards on the Charts tab respond to mouse clicks — first
  click focuses, second click expands (#16).

## v0.1.0 (2026-08-09)

Initial release.

- Team stats: PRs opened/merged, reviews by state (approved / commented /
  changes requested), comments given vs received, median cycle time,
  time-to-first-review, and PR size per member; sortable, responsive
  columns.
- Charts dashboard: a 3×3 card grid that always fits one screen — PR
  throughput, review outcomes, cycle-time trend, who-reviews-whom matrix,
  first-review latency, PR sizes, open-PR aging, and an activity punch
  card, with spring-animated bars. Cards expand to scrollable fullscreen
  views; the review matrix pans with pinned name labels. Throughput
  buckets adapt to the window (6-hour at 7d up to 3-day at 90d).
- Stat tiles compare the current window to the previous one (▲/▼ deltas,
  plus team cycle/TTFR p50 tiles on wide terminals), shown only once the
  cache provably covers the earlier period.
- Trends tab: every headline metric as a card with its 12-week trajectory
  and week-over-week delta, plus a movers card ranking the members whose
  recent 4 weeks shifted most vs the prior 4 (percent change gated by
  per-metric volume floors, streak badges). Cards expand to fullscreen —
  count metrics break down into per-member weekly sparklines, movers drop
  the top-3 cap. Weekly buckets are fixed regardless of the time window
  and truncate at the cache's proven coverage instead of showing zeros.
- Hidden `seed` command generating a deterministic local-only demo team
  (38 members, 120 days) for development and screenshots; `no_sync: true`
  marks a team profile as never fetched from GitHub.
- Person drill-down: headline stats, daily activity sparkline, per-repo
  breakdown.
- Time windows: 7/14/30/90-day presets plus custom date ranges.
- First-run setup wizard importing a GitHub org team; `init` adds more
  team profiles; in-app team switcher.
- Local SQLite cache with watermark-based incremental sync, concurrent
  repo walks, shared rate limiting, and retry with backoff.
- Headless `sync` command for cron use.
- Markdown export of any view to the clipboard.
- Keyboard-first controls with clickable tabs/rows and wheel scrolling.
- Light/dark adaptive Charm-style theme; colorblind-safe chart palette.
