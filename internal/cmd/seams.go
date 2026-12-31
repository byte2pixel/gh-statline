package cmd

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/byte2pixel/gh-statline/internal/gh"
)

// What would otherwise make the command layer untestable: running a
// full-screen Bubble Tea program, building a real GitHub client and reading
// the wall clock. Variables so tests swap in a headless runner, a fake Doer
// and a pinned instant.
var (
	runProgram = func(m tea.Model) (tea.Model, error) { return tea.NewProgram(m).Run() }
	newClient  = gh.NewClient
	clock      = time.Now
)
