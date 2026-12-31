package metrics

import (
	"reflect"
	"slices"
	"testing"

	"github.com/byte2pixel/gh-statline/internal/config"
)

// GitHub logins ignore case, so a roster typed with other capitals names the
// same accounts (GHS-7's goal: no silent zeros for such an entry).

func rowLogins(rows []Row) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Login)
	}
	return out
}

// Every dataset is the one the exact roster gives, under GitHub's spelling,
// and the hidden member and both bots stay out however they are typed.
func TestRosterCapitalsChangeNoNumber(t *testing.T) {
	store, f, repoID := exclusionFixture(t)
	addExcludedNoise(t, store, repoID)
	exact := takeSnapshot(t, store, f)

	if _, _, err := store.MirrorTeam(config.Team{
		Name: "t", Org: "acme",
		Members: []config.Member{
			{Login: "ALICE"}, {Login: "Bob"},
			{Login: "CAROL", Hidden: true},
			{Login: "Svc-Bot"},
			{Login: "Renovate-Team"},
		},
		Repos: []config.Repo{{Owner: "acme", Name: "api"}},
	}); err != nil {
		t.Fatal(err)
	}
	typed := takeSnapshot(t, store, f)

	if got, want := rowLogins(typed.Dash.Rows), []string{"alice", "bob"}; !slices.Equal(got, want) {
		t.Fatalf("rows = %q, want %q", got, want)
	}
	if alice := typed.Dash.Rows[0]; alice.PRsOpened != 1 || alice.PRsMerged != 1 || alice.CommentsRecv != 3 {
		t.Errorf("alice = %+v, want 1 opened, 1 merged, 3 comments received", alice)
	}
	if !reflect.DeepEqual(exact, typed) {
		t.Errorf("the roster's capitals moved a number:\n exact %+v\n typed %+v", exact, typed)
	}

	// A caller holding the roster's own spelling gets the same drill-down.
	d, err := LoadPerson(store.DB, f, LastDays(30, fixedNow), "ALICE")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Repos) != 1 || d.Repos[0].PRsOpened != 1 {
		t.Errorf("ALICE's repos = %+v, want acme/api with 1 PR opened", d.Repos)
	}
	if !reflect.DeepEqual(d.Activity, exact.Activity) {
		t.Errorf("ALICE's activity = %v, want alice's %v", d.Activity, exact.Activity)
	}
}

// A roster that lists one account twice in different capitals counts it once,
// hiding either entry hides it, and an account the cache has never seen keeps
// the roster's spelling.
func TestRosterEntriesForOneAccount(t *testing.T) {
	store, f, _ := exclusionFixture(t)
	if _, _, err := store.MirrorTeam(config.Team{
		Name: "t", Org: "acme",
		Members: []config.Member{
			{Login: "Alice"}, {Login: "alice"},
			{Login: "bob"}, {Login: "BOB", Hidden: true},
			{Login: "Dana"},
		},
		Repos: []config.Repo{{Owner: "acme", Name: "api"}},
	}); err != nil {
		t.Fatal(err)
	}

	rows, err := TeamStats(store.DB, f, LastDays(30, fixedNow))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := rowLogins(rows), []string{"Dana", "alice"}; !slices.Equal(got, want) {
		t.Errorf("rows = %q, want %q", got, want)
	}
}
