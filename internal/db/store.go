package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/byte2pixel/gh-statline/internal/config"
)

// PullRequest is a fully-hydrated PR as fetched from GitHub, including its
// reviews and conversation comments. Times are unix epoch seconds UTC.
type PullRequest struct {
	ID           string // GraphQL node id
	RepoID       int64
	Number       int
	Author       string
	AuthorIsBot  bool
	Title        string
	State        string // OPEN | MERGED | CLOSED
	IsDraft      bool
	CreatedAt    int64
	MergedAt     *int64
	ClosedAt     *int64
	UpdatedAt    int64
	Additions    int
	Deletions    int
	ChangedFiles int
	Reviews      []Review
	Comments     []IssueComment
}

type Review struct {
	ID           string
	Author       string
	AuthorIsBot  bool
	State        string // APPROVED | CHANGES_REQUESTED | COMMENTED | DISMISSED
	SubmittedAt  int64
	CommentCount int // review-thread comments authored in this review
}

type IssueComment struct {
	ID          string
	Author      string
	AuthorIsBot bool
	CreatedAt   int64
}

// Store wraps the SQL handle with Statline's write and lookup operations.
type Store struct {
	DB  *sql.DB
	now func() time.Time // stamps synced_at; tests pin it
}

func NewStore(sqldb *sql.DB) *Store { return &Store{DB: sqldb, now: time.Now} }

// UpsertRepo ensures a repos row exists and returns its id.
func (s *Store) UpsertRepo(owner, name string) (int64, error) {
	_, err := s.DB.Exec(`INSERT INTO repos (owner, name) VALUES (?, ?)
		ON CONFLICT (owner, name) DO NOTHING`, owner, name)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.DB.QueryRow(`SELECT id FROM repos WHERE owner = ? AND name = ?`, owner, name).Scan(&id)
	return id, err
}

// SavePullRequests writes one fetched page transactionally. Each PR is
// upserted; its reviews and comments are delete-and-replaced, which makes
// re-syncs idempotent and handles dismissed/deleted items without diffing.
// A stale row holding the same (repo_id, number) under a different node id
// (repo deleted and recreated, PR transferred) is evicted first, children
// and all, so one dead row cannot fail every future sync of its repo.
func (s *Store) SavePullRequests(prs []PullRequest) error {
	if len(prs) == 0 {
		return nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := s.now().Unix()
	for _, pr := range prs {
		if err := saveUser(tx, pr.Author, pr.AuthorIsBot); err != nil {
			return err
		}
		// The upsert below only resolves node-id conflicts, but the schema
		// also enforces UNIQUE (repo_id, number). Clear that slot of any row
		// with a different node id or the insert fails; reviews and comments
		// go with it via ON DELETE CASCADE.
		if _, err := tx.Exec(`DELETE FROM pull_requests WHERE repo_id = ? AND number = ? AND id != ?`,
			pr.RepoID, pr.Number, pr.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`
			INSERT INTO pull_requests
			  (id, repo_id, number, author_login, title, state, is_draft,
			   created_at, merged_at, closed_at, updated_at,
			   additions, deletions, changed_files, synced_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET
			  repo_id = excluded.repo_id, number = excluded.number,
			  author_login = excluded.author_login, title = excluded.title,
			  state = excluded.state, is_draft = excluded.is_draft,
			  created_at = excluded.created_at, merged_at = excluded.merged_at,
			  closed_at = excluded.closed_at, updated_at = excluded.updated_at,
			  additions = excluded.additions, deletions = excluded.deletions,
			  changed_files = excluded.changed_files, synced_at = excluded.synced_at`,
			pr.ID, pr.RepoID, pr.Number, pr.Author, pr.Title, pr.State, pr.IsDraft,
			pr.CreatedAt, pr.MergedAt, pr.ClosedAt, pr.UpdatedAt,
			pr.Additions, pr.Deletions, pr.ChangedFiles, now); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM reviews WHERE pr_id = ?`, pr.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM issue_comments WHERE pr_id = ?`, pr.ID); err != nil {
			return err
		}
		for _, r := range pr.Reviews {
			if err := saveUser(tx, r.Author, r.AuthorIsBot); err != nil {
				return err
			}
			if _, err := tx.Exec(`
				INSERT INTO reviews (id, pr_id, author_login, state, submitted_at, comment_count)
				VALUES (?, ?, ?, ?, ?, ?)
				ON CONFLICT (id) DO UPDATE SET
				  pr_id = excluded.pr_id, author_login = excluded.author_login,
				  state = excluded.state, submitted_at = excluded.submitted_at,
				  comment_count = excluded.comment_count`,
				r.ID, pr.ID, r.Author, r.State, r.SubmittedAt, r.CommentCount); err != nil {
				return err
			}
		}
		for _, c := range pr.Comments {
			if err := saveUser(tx, c.Author, c.AuthorIsBot); err != nil {
				return err
			}
			if _, err := tx.Exec(`
				INSERT INTO issue_comments (id, pr_id, author_login, created_at)
				VALUES (?, ?, ?, ?)
				ON CONFLICT (id) DO UPDATE SET
				  pr_id = excluded.pr_id, author_login = excluded.author_login,
				  created_at = excluded.created_at`,
				c.ID, pr.ID, c.Author, c.CreatedAt); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// saveUser records an actor, keeping one spelling per account. GitHub logins
// ignore case and every fetch carries the current spelling, while the metric
// queries compare logins exactly: an account that changed its capitals has its
// cached rows renamed first, or its numbers would split in two.
func saveUser(tx *sql.Tx, login string, isBot bool) error {
	var held string
	err := tx.QueryRow(`SELECT login FROM users WHERE login = ? COLLATE NOCASE`, login).Scan(&held)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	case held != login:
		if err := respell(tx, held, login); err != nil {
			return fmt.Errorf("renaming %s to %s: %w", held, login, err)
		}
	}
	_, err = tx.Exec(`INSERT INTO users (login, is_bot) VALUES (?, ?)
		ON CONFLICT (login) DO UPDATE SET is_bot = excluded.is_bot`, login, boolToInt(isBot))
	return err
}

// respell renames a login in every column that holds an actor.
func respell(tx *sql.Tx, from, to string) error {
	for _, q := range []string{
		`UPDATE users SET login = ? WHERE login = ?`,
		`UPDATE pull_requests SET author_login = ? WHERE author_login = ?`,
		`UPDATE reviews SET author_login = ? WHERE author_login = ?`,
		`UPDATE issue_comments SET author_login = ? WHERE author_login = ?`,
	} {
		if _, err := tx.Exec(q, to, from); err != nil {
			return err
		}
	}
	return nil
}

// NotCachedOpen returns those of ids that the cache does not hold as an open
// PR of repoID, in the order given.
func (s *Store) NotCachedOpen(repoID int64, ids []string) ([]string, error) {
	listed, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rs, err := s.DB.Query(`
		SELECT value FROM json_each(?)
		WHERE value NOT IN (SELECT id FROM pull_requests WHERE repo_id = ? AND state = 'OPEN')
		ORDER BY key`, string(listed), repoID)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []string
	for rs.Next() {
		var id string
		if err := rs.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rs.Err()
}

// SyncState is the per-repo incremental-sync bookkeeping.
type SyncState struct {
	RepoID           int64
	WatermarkUpdated *int64
	BackfillUntil    *int64
	LastSyncedAt     *int64
	LastError        *string
}

func (s *Store) GetSyncState(repoID int64) (SyncState, error) {
	st := SyncState{RepoID: repoID}
	err := s.DB.QueryRow(`SELECT watermark_updated, backfill_until, last_synced_at, last_error
		FROM sync_state WHERE repo_id = ?`, repoID).
		Scan(&st.WatermarkUpdated, &st.BackfillUntil, &st.LastSyncedAt, &st.LastError)
	if err == sql.ErrNoRows {
		return st, nil
	}
	return st, err
}

// SetSyncState overwrites every column, nil fields included — callers must
// pass a fully loaded state, not a partial one. It belongs to the success
// path; a failed sync records itself via SetSyncError instead.
func (s *Store) SetSyncState(st SyncState) error {
	_, err := s.DB.Exec(`
		INSERT INTO sync_state (repo_id, watermark_updated, backfill_until, last_synced_at, last_error)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (repo_id) DO UPDATE SET
		  watermark_updated = excluded.watermark_updated,
		  backfill_until = excluded.backfill_until,
		  last_synced_at = excluded.last_synced_at,
		  last_error = excluded.last_error`,
		st.RepoID, st.WatermarkUpdated, st.BackfillUntil, st.LastSyncedAt, st.LastError)
	return err
}

// SetSyncError records a failed sync without touching the incremental
// bookkeeping: the watermark and backfill floor keep describing the last
// successful walk, and last_synced_at the last clean sync.
func (s *Store) SetSyncError(repoID int64, msg string) error {
	_, err := s.DB.Exec(`
		INSERT INTO sync_state (repo_id, last_error) VALUES (?, ?)
		ON CONFLICT (repo_id) DO UPDATE SET last_error = excluded.last_error`,
		repoID, msg)
	return err
}

// RepoSyncState is one team repo's sync bookkeeping with its identity
// attached, as the sync-status views need it.
type RepoSyncState struct {
	SyncState
	Owner string
	Name  string
}

func (r RepoSyncState) String() string { return r.Owner + "/" + r.Name }

// ListSyncStates returns the sync bookkeeping for every repo in a team.
// The join runs through team_repos, so it follows the config mirror rather
// than the shared repos table, and it is a LEFT JOIN so a repo that has
// never completed a walk comes back with nil bookkeeping instead of
// dropping out — that repo is the one most likely to be the problem.
func (s *Store) ListSyncStates(teamID int64) ([]RepoSyncState, error) {
	rs, err := s.DB.Query(`
		SELECT r.id, r.owner, r.name,
		       ss.watermark_updated, ss.backfill_until, ss.last_synced_at, ss.last_error
		FROM team_repos tr
		JOIN repos r ON r.id = tr.repo_id
		LEFT JOIN sync_state ss ON ss.repo_id = tr.repo_id
		WHERE tr.team_id = ?
		ORDER BY r.owner, r.name`, teamID)
	if err != nil {
		return nil, err
	}
	defer rs.Close()

	var out []RepoSyncState
	for rs.Next() {
		var st RepoSyncState
		if err := rs.Scan(&st.RepoID, &st.Owner, &st.Name,
			&st.WatermarkUpdated, &st.BackfillUntil, &st.LastSyncedAt, &st.LastError); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rs.Err()
}

// MirrorTeam syncs one config team profile into the teams tables so metrics
// queries can join against membership. Config is the source of truth; rows
// not present in the config are removed. Returns the team id and the repo
// ids for the team's repos (creating repos rows as needed).
func (s *Store) MirrorTeam(t config.Team) (teamID int64, repoIDs map[string]int64, err error) {
	repoIDs = make(map[string]int64, len(t.Repos))
	for _, r := range t.Repos {
		id, err := s.UpsertRepo(r.Owner, r.Name)
		if err != nil {
			return 0, nil, err
		}
		repoIDs[r.String()] = id
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()

	if _, err = tx.Exec(`INSERT INTO teams (name, org, gh_team_slug) VALUES (?, ?, ?)
		ON CONFLICT (name) DO UPDATE SET org = excluded.org, gh_team_slug = excluded.gh_team_slug`,
		t.Name, t.Org, t.GHTeamSlug); err != nil {
		return 0, nil, err
	}
	if err = tx.QueryRow(`SELECT id FROM teams WHERE name = ?`, t.Name).Scan(&teamID); err != nil {
		return 0, nil, err
	}
	if _, err = tx.Exec(`DELETE FROM team_members WHERE team_id = ?`, teamID); err != nil {
		return 0, nil, err
	}
	for _, m := range t.Members {
		if _, err = tx.Exec(`INSERT INTO team_members (team_id, login, hidden) VALUES (?, ?, ?)`,
			teamID, m.Login, boolToInt(m.Hidden)); err != nil {
			return 0, nil, err
		}
	}
	if _, err = tx.Exec(`DELETE FROM team_repos WHERE team_id = ?`, teamID); err != nil {
		return 0, nil, err
	}
	for _, id := range repoIDs {
		if _, err = tx.Exec(`INSERT INTO team_repos (team_id, repo_id) VALUES (?, ?)`,
			teamID, id); err != nil {
			return 0, nil, err
		}
	}
	return teamID, repoIDs, tx.Commit()
}

// DeleteTeam removes a team profile row; team_members and team_repos cascade.
// Shared cache tables (repos, pull_requests, sync_state) are deliberately left
// alone: they are a rebuildable cache and repos may be shared across teams.
func (s *Store) DeleteTeam(name string) error {
	_, err := s.DB.Exec(`DELETE FROM teams WHERE name = ?`, name)
	return err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// MirrorBotGlobs syncs the config exclude_bots globs into bot_globs, the
// table behind the bot_actors and visible_members views. Config is the
// source of truth: the list is replaced wholesale in one transaction, on
// every startup, as MirrorTeam does for rosters.
func (s *Store) MirrorBotGlobs(globs []string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM bot_globs`); err != nil {
		return err
	}
	for _, p := range config.SQLGlobs(globs) {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO bot_globs (pattern) VALUES (?)`, p); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ReviewFacts is what the classification pass learns about one review by
// id (#105): whether it carries a summary body and whether its first
// comment replies to an existing thread. Known is false when GitHub no
// longer has the review; the row is still written, with NULL facts, so the
// id is never asked for again.
type ReviewFacts struct {
	ReviewID   string
	Known      bool
	HasBody    bool
	FirstReply bool
}

// replyCandidates is the one predicate for a review that might be a thread
// reply and is worth a facts lookup: COMMENTED with exactly one comment. A
// review with a body or several comments can only be a review, so the
// pass never fetches it; the thread_replies view agrees, so a review the
// pass skipped is never a reply.
const replyCandidates = `
	FROM reviews r
	JOIN pull_requests p ON p.id = r.pr_id
	WHERE r.state = 'COMMENTED' AND r.comment_count = 1
	  AND p.repo_id IN (SELECT value FROM json_each(?))
	  AND NOT EXISTS (SELECT 1 FROM review_facts f WHERE f.review_id = r.id)`

// ListUnclassifiedReviews returns up to limit ids of reply candidates in
// repoIDs that have no facts row, newest first so the windows the views
// show converge before the archive does.
func (s *Store) ListUnclassifiedReviews(repoIDs []int64, limit int) ([]string, error) {
	rs, err := s.DB.Query(`SELECT r.id`+replyCandidates+`
		ORDER BY r.submitted_at DESC, r.id LIMIT ?`, jsonIDs(repoIDs), limit)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []string
	for rs.Next() {
		var id string
		if err := rs.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rs.Err()
}

// CountUnclassifiedReviews is how many reply candidates in repoIDs still
// await their facts, and so still count as reviews.
func (s *Store) CountUnclassifiedReviews(repoIDs []int64) (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*)`+replyCandidates, jsonIDs(repoIDs)).Scan(&n)
	return n, err
}

// SaveReviewFacts records one batch of facts in a single transaction.
func (s *Store) SaveReviewFacts(facts []ReviewFacts) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, f := range facts {
		var hasBody, firstReply any
		if f.Known {
			hasBody, firstReply = boolToInt(f.HasBody), boolToInt(f.FirstReply)
		}
		if _, err := tx.Exec(`
			INSERT INTO review_facts (review_id, has_body, first_reply) VALUES (?, ?, ?)
			ON CONFLICT (review_id) DO UPDATE SET
			  has_body = excluded.has_body, first_reply = excluded.first_reply`,
			f.ReviewID, hasBody, firstReply); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// jsonIDs encodes repo ids for json_each. An empty list encodes as [] and
// matches nothing, which is the honest answer for no repos.
func jsonIDs(ids []int64) string {
	if len(ids) == 0 {
		return "[]"
	}
	b, err := json.Marshal(ids)
	if err != nil {
		panic(err) // a slice of int64 always encodes
	}
	return string(b)
}
