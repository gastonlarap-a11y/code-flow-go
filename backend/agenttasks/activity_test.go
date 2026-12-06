package agenttasks_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
)

// TASK-029: a finished turn says which tools it called and how many files it read under where it
// worked and under each context folder — one it never opened included.
func TestATurnKeepsWhatItCalledAndWhereItRead(t *testing.T) {
	b := newBench(t)
	b.place.folders = []extradirs.Dir{{Path: "/work/docs"}, {Path: "/work/notes"}}
	b.engine.outcome = agenttasks.Outcome{
		Text: "Read it all.",
		Seen: &agenttasks.Seen{
			Tools: map[string]int{"Read": 5, "Grep": 2, "Bash": 2},
			Read: []string{
				b.place.worktree + "/main.go",
				"README.md", // named from where the turn works
				"/work/docs/adr/adr-001.md",
				"/work/docs/flows/one.md",
				"/somewhere/else.txt",
			},
		},
	}

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
	require.NoError(t, err)
	task := b.settled(t)

	require.NotNil(t, task.Run.Activity)
	assert.Equal(t, []agenttasks.ToolCount{{Name: "Read", Count: 5}, {Name: "Bash", Count: 2}, {Name: "Grep", Count: 2}}, task.Run.Activity.Tools)
	assert.Equal(t, []agenttasks.ReadGroup{
		{Root: b.place.worktree, Kind: agenttasks.ReadWork, Files: 2},
		{Root: "/work/docs", Kind: agenttasks.ReadContext, Files: 2},
		{Root: "/work/notes", Kind: agenttasks.ReadContext, Files: 0},
		{Root: "", Kind: agenttasks.ReadElsewhere, Files: 1},
	}, task.Run.Activity.Reads)

	// Stored, not only held: the journey reads it back.
	runs, err := b.store.Runs(t.Context(), b.task.ID)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, task.Run.Activity, runs[0].Activity)
	require.NoError(t, jsonwire.AssertNoNilSlices(runs))
}

// A turn that failed read what it read: the summary does not wait for a good end.
func TestATurnThatFailsKeepsWhatItDid(t *testing.T) {
	b := newBench(t)
	b.engine.err = assert.AnError
	b.engine.outcome = agenttasks.Outcome{Seen: &agenttasks.Seen{Tools: map[string]int{"Read": 1}, Read: []string{b.place.worktree + "/a.go"}}}

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
	require.NoError(t, err)
	task := b.settled(t)

	assert.Equal(t, agenttasks.RunFailed, task.Run.State)
	require.NotNil(t, task.Run.Activity)
	assert.Equal(t, 1, task.Run.Activity.Reads[0].Files)
}

// An engine that names no tool call leaves no summary, and the wire says null rather than an
// empty one.
func TestATurnWhoseEngineNamedNothingHasNoSummary(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: "Done."}

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
	require.NoError(t, err)

	assert.Nil(t, b.settled(t).Run.Activity)
}
