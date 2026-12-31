package metrics

import (
	"database/sql"
	"encoding/json"
)

// The rule for every query in this package: a query never spells out a bot
// or hidden-member predicate, and never appends a positional argument.
// Exclusion lives in the database as two views fed by the config mirror
// (migrations 0002 and 0004): visible_members(team_id, login) is the roster
// minus hidden members and bots, spelled as the cache spells each account,
// and bot_actors(login) is every known login typed Bot by GitHub or matching
// an exclude_bots glob. A query scopes an actor column with visibleMember or
// notBot, scopes rows to the team with teamRepos, honours the repo picker
// with repoScope, and binds namedArgs. A joined statement is sqlText and
// runs through runQuery.
// Adding a metric means writing the SELECT and nothing about exclusion.
//
// Every statement receives the same four named parameters whether or not
// it uses them all: :team, :start, :end, and :repos, the picker's repo ids
// as one JSON array or NULL. A parameter a statement does not mention is
// simply not bound, so argument order cannot be wrong. The person queries
// add :login.

// sqlText is SQL written in this package's source. An untyped constant
// becomes one by itself and a runtime string does not, so a login or a repo
// name joined into a statement fails to compile. A conversion would let one
// in, so guard_test.go fails on it.
type sqlText string

// runQuery is the package's one call that hands joined SQL to the driver.
func runQuery(dbh *sql.DB, q sqlText, args ...any) (*sql.Rows, error) {
	return dbh.Query(string(q), args...)
}

// teamRepos joins pull_requests p to the team's repos.
func teamRepos() sqlText {
	return ` JOIN team_repos tr ON tr.repo_id = p.repo_id AND tr.team_id = :team`
}

// repoScope narrows pull_requests p to the picker's repos; NULL means every
// team repo.
func repoScope() sqlText {
	return ` AND (:repos IS NULL OR p.repo_id IN (SELECT value FROM json_each(:repos)))`
}

// visibleMember restricts an actor column to the members the team's views
// show: on the roster, not hidden, not a bot.
func visibleMember(col sqlText) sqlText {
	return " AND " + col + ` IN (SELECT login FROM visible_members WHERE team_id = :team)`
}

// oneMember restricts an actor column to :login, in any capitals, and only
// while the team's views show them, so a person query answers nothing for a
// hidden member or a bot whoever calls it.
func oneMember(col sqlText) sqlText {
	return " " + col + " = :login COLLATE NOCASE" + visibleMember(col)
}

// notBot keeps a counterparty column human: a reviewer or commenter who is
// not on the roster still counts towards a member, unless it is a bot.
func notBot(col sqlText) sqlText {
	return " AND " + col + ` NOT IN (SELECT login FROM bot_actors)`
}

// isReview is true for a reviews row that is a review and not a reply
// inside a review thread (#105): GitHub mints an implicit COMMENTED
// review for such a reply, and it is a comment, which the comment sums
// already count through comment_count. The definition is the
// thread_replies view (migration 0003); a review whose facts have not been
// fetched yet is not in the view and counts as it always did. A count of
// reviews puts this in its WHERE through notThreadReply; a statement that
// also sums comments keeps every row and puts it in the CASE instead.
func isReview(col sqlText) sqlText {
	return col + ` NOT IN (SELECT id FROM thread_replies)`
}

// notThreadReply drops thread replies from a query that counts reviews.
func notThreadReply(col sqlText) sqlText {
	return " AND " + isReview(col)
}

// namedArgs is the parameter set every query binds.
func namedArgs(f Filter, w Window) []any {
	return []any{
		sql.Named("team", f.TeamID),
		sql.Named("start", w.Start),
		sql.Named("end", w.End),
		sql.Named("repos", jsonOrNil(f.RepoIDs)),
	}
}

// jsonOrNil encodes the repo filter for json_each, or NULL when the filter
// is off: nil and empty both mean every team repo.
func jsonOrNil(ids []int64) any {
	if len(ids) == 0 {
		return nil
	}
	b, err := json.Marshal(ids)
	if err != nil {
		// A slice of int64 always encodes.
		panic(err)
	}
	return string(b)
}
