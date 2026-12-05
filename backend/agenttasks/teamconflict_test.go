package agenttasks_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
)

// TASK-019: a part that conflicts with what the team already merged gets one automatic try.

// conflicting is a bench whose first part conflicts on its first merge, in two files.
func conflicting(t *testing.T) *bench {
	t.Helper()
	b := newBench(t)
	b.engine.script = []agenttasks.Outcome{
		{Text: chainPlan},
		{Text: "Did the first.", SessionID: "conv-first", Provider: "claude", Model: "sonnet"},
	}
	b.engine.outcome = agenttasks.Outcome{Text: "Settled."}
	b.place.conflicts = map[int][]string{1: {"export.go", "model.go"}}
	b.place.inConflict = []string{"export.go", "model.go"}
	return b
}

func TestAPartThatConflictsIsSettledByItsOwnAgentAndGetsIn(t *testing.T) {
	b := conflicting(t)

	lead, team := b.teamed(t)

	assert.Equal(t, agenttasks.TeamDone, team.State)
	assert.Equal(t, agenttasks.StatusReview, lead.Status)
	for _, item := range team.Items {
		assert.Equal(t, agenttasks.ItemMerged, item.State, item.ID)
		assert.Empty(t, item.Note, item.ID)
	}

	turns := b.engine.asked()
	require.Len(t, turns, 4, "the lead, the first part, its conflict, the second part")
	settle := turns[2]
	assert.Equal(t, "conv-first", settle.SessionID, "in the conversation that wrote the part")
	assert.Equal(t, "claude", settle.Provider)
	assert.Equal(t, "sonnet", settle.Model)
	assert.False(t, settle.ReadOnly)
	assert.Equal(t, turns[1].WorkDir, settle.WorkDir, "in the part's own checkout")
	assert.Contains(t, settle.Prompt, "- export.go\n- model.go")
	assert.Contains(t, settle.Prompt, "BOTH intentions")

	require.Len(t, b.place.mergedInto, 1, "one try, never a second")
	assert.True(t, strings.HasPrefix(b.place.mergedInto[0], team.Branch+" → "), b.place.mergedInto[0])
	assert.Empty(t, b.place.abandoned)
	committed := strings.Join(b.place.committed, "\n")
	assert.Contains(t, committed, "merge: bring the team's work into")

	runs, err := b.store.Runs(t.Context(), team.Items[0].TaskID)
	require.NoError(t, err)
	require.Len(t, runs, 2)
	assert.Equal(t, "conflict", runs[1].Step, "a turn of its own, counted with the part's")
	part, err := b.store.Get(t.Context(), team.Items[0].TaskID)
	require.NoError(t, err)
	assert.Equal(t, agenttasks.StatusDone, part.Status)
}

func TestAConflictThatIsNotSettledIsLeftForThePersonAsItWas(t *testing.T) {
	cases := map[string]struct {
		arrange func(*bench)
		want    string
		turns   int
		undone  bool
	}{
		"markers left in a file": {
			func(b *bench) { b.place.unresolved = []string{"model.go"} },
			"conflict markers were left in model.go", 3, true,
		},
		"the verification command fails on the result": {
			func(b *bench) {
				b.place.checks = []agenttasks.Check{{Command: "go test ./...", Passed: false, Output: "FAIL"}}
			},
			"verification command failed on the result ($ go test ./...)", 3, true,
		},
		"the agent's turn fails": {
			func(b *bench) { b.engine.failAt = map[int]error{2: errors.New("engine crashed")} },
			"the agent's turn failed: engine crashed", 3, true,
		},
		"the team's branch cannot be merged into the checkout": {
			func(b *bench) { b.place.mergeIntoErr = errors.New("local changes in the way") },
			"could not be merged into the part's checkout: local changes in the way", 2, false,
		},
		"it conflicts again": {
			func(b *bench) { b.place.conflicts[2] = []string{"export.go"} },
			"it conflicts again: export.go", 3, false,
		},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			b := conflicting(t)
			test.arrange(b)

			_, team := b.teamed(t)

			assert.Equal(t, agenttasks.TeamHalted, team.State)
			first := team.Items[0]
			assert.Equal(t, agenttasks.ItemConflict, first.State)
			assert.Contains(t, first.Note, "export.go, model.go", "what it conflicted on")
			assert.Contains(t, first.Note, test.want, "and why settling it did not work")
			assert.Equal(t, agenttasks.ItemWaiting, team.Items[1].State)
			assert.Len(t, b.engine.asked(), test.turns)
			assert.Len(t, b.place.mergedInto, 1, "one try")
			assert.Equal(t, test.undone, len(b.place.abandoned) == 1, "the unfinished merge is undone")
			assert.Empty(t, b.place.discarded, "the part's work stays where it is")

			part, err := b.store.Get(t.Context(), first.TaskID)
			require.NoError(t, err)
			assert.Equal(t, agenttasks.StatusReview, part.Status, "its card waits for the person")
		})
	}
}
