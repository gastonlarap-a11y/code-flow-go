package agenttasks_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
)

// TASK-039: a step that only reads may run the commands its engine counts as reading — in the
// checkout made for the task, where a file it leaves can be undone, and nowhere else.
func TestAReadingStepInTheTasksCheckoutMayRunReadingCommands(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go"
	b.engine.script = said("1. touch export.go", "Added the export.", verdictOK)

	b.startPipeline(t, planReview)
	b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 3)
	plan, work, review := turns[0], turns[1], turns[2]
	assert.True(t, plan.ReadOnly)
	assert.True(t, plan.ReadShell, "a plan reads the history of the code it plans for")
	assert.False(t, work.ReadShell, "a step that writes has a shell of its own")
	assert.True(t, review.ReadShell)
}

func TestAReadingTurnInThePersonsOwnCheckoutHasNoShell(t *testing.T) {
	t.Run("a race's judge reads the repository itself", func(t *testing.T) {
		b := newBench(t)
		b.engine.outcome = agenttasks.Outcome{Text: "Added the export."}
		b.place.diff = "diff --git a/export.go b/export.go"
		tasks := b.raced(t, twoContenders)

		b.engine.script = []agenttasks.Outcome{{Text: `{"ranking":[{"id":"A","rank":1,"reason":"Smaller."},{"id":"B","rank":2,"reason":"Larger."}],"summary":"A."}`}}
		_, err := b.runner.Compare(t.Context(), tasks[0].GroupID)
		require.NoError(t, err)

		judge := b.engine.asked()[2]
		require.True(t, judge.ReadOnly)
		assert.False(t, judge.ReadShell, "a stray file there would be the person's to find")

		b.place.mu.Lock()
		defer b.place.mu.Unlock()
		assert.Empty(t, b.place.restored)
	})
}

// planRun is the one turn of a pipeline that stopped after its plan, as the store kept it.
func (b *bench) planRun(t *testing.T) agenttasks.Run {
	t.Helper()
	runs, err := b.store.Runs(t.Context(), b.task.ID)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	return runs[0]
}

// What Claude Code counts as reading is not exact — `git log --output=<file>` writes one — so a
// reading step's checkout is put back when the step leaves something in it.
func TestWhatAReadingStepLeavesInItsCheckoutIsUndone(t *testing.T) {
	tests := []struct {
		name     string
		strays   []int
		restore  error
		restored bool
		undone   int
	}{
		{"it left two files: they are removed and the turn says so", []int{0, 2}, nil, true, 2},
		{"it left nothing", []int{0, 0}, nil, false, 0},
		{"the checkout held something before it: that is somebody's, and stays", []int{1, 3}, nil, false, 0},
		{"it could not be put back: no count is claimed", []int{0, 2}, assert.AnError, true, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBench(t)
			b.engine.outcome = agenttasks.Outcome{
				Text: "1. touch export.go",
				Seen: &agenttasks.Seen{Tools: map[string]int{"Bash": 1}},
			}
			b.place.mu.Lock()
			b.place.strays = tt.strays
			b.place.restoreErr = tt.restore
			b.place.mu.Unlock()

			b.startApproving(t, planReview)
			plan := b.planRun(t)

			b.place.mu.Lock()
			restored := append([]string(nil), b.place.restored...)
			worktree := b.place.worktree
			b.place.mu.Unlock()
			if tt.restored {
				assert.Equal(t, []string{worktree}, restored)
			} else {
				assert.Empty(t, restored)
			}
			require.NotNil(t, plan.Activity)
			assert.Equal(t, tt.undone, plan.Activity.Undone)
		})
	}

	t.Run("a turn whose engine named no call still says what was undone", func(t *testing.T) {
		b := newBench(t)
		b.engine.outcome = agenttasks.Outcome{Text: "1. touch export.go"}
		b.place.mu.Lock()
		b.place.strays = []int{0, 1}
		b.place.mu.Unlock()

		b.startApproving(t, planReview)
		plan := b.planRun(t)

		require.NotNil(t, plan.Activity)
		assert.Equal(t, 1, plan.Activity.Undone)
		require.NoError(t, jsonwire.AssertNoNilSlices(plan))
	})

	t.Run("a turn that writes is never undone", func(t *testing.T) {
		b := newBench(t)
		b.place.mu.Lock()
		b.place.strays = []int{0, 4}
		b.place.mu.Unlock()

		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
		require.NoError(t, err)
		b.settled(t)

		b.place.mu.Lock()
		defer b.place.mu.Unlock()
		assert.Empty(t, b.place.restored)
	})
}

// TASK-040: what the workspace allows without asking reaches every turn, and the turn is told —
// a step that only reads would otherwise never try the test run it was allowed.
func TestATurnIsHandedWhatTheWorkspaceAllowsAndToldSo(t *testing.T) {
	t.Run("allowed", func(t *testing.T) {
		b := newBench(t)
		b.place.allowed = []string{"Bash(go test *)", "WebFetch(domain:go.dev)"}

		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
		require.NoError(t, err)
		b.settled(t)

		turn := b.engine.asked()[0]
		assert.Equal(t, []string{"Bash(go test *)", "WebFetch(domain:go.dev)"}, turn.Allowed)
		assert.Contains(t, turn.SystemPrompt, "ALLOWED WITHOUT ASKING")
		assert.Contains(t, turn.SystemPrompt, "- Bash(go test *)")
	})

	t.Run("a reading step in the task's checkout, which has a shell to use them in", func(t *testing.T) {
		b := newBench(t)
		b.place.allowed = []string{"Bash(go test *)"}
		b.engine.outcome = agenttasks.Outcome{Text: "1. touch export.go"}

		b.startApproving(t, planReview)

		plan := b.engine.asked()[0]
		require.True(t, plan.ReadShell)
		assert.Equal(t, []string{"Bash(go test *)"}, plan.Allowed)
		assert.Contains(t, plan.SystemPrompt, "ALLOWED WITHOUT ASKING")
	})

	t.Run("a judge has no shell: it is handed none and told of none", func(t *testing.T) {
		b := newBench(t)
		b.place.allowed = []string{"Bash(go test *)"}
		b.engine.outcome = agenttasks.Outcome{Text: "Added the export."}
		b.place.diff = "diff --git a/export.go b/export.go"
		tasks := b.raced(t, twoContenders)

		b.engine.script = []agenttasks.Outcome{{Text: `{"ranking":[{"id":"A","rank":1,"reason":"Smaller."},{"id":"B","rank":2,"reason":"Larger."}],"summary":"A."}`}}
		_, err := b.runner.Compare(t.Context(), tasks[0].GroupID)
		require.NoError(t, err)

		judge := b.engine.asked()[2]
		assert.Empty(t, judge.Allowed)
		assert.NotContains(t, judge.SystemPrompt, "ALLOWED WITHOUT ASKING")
	})

	t.Run("nothing allowed is nothing said", func(t *testing.T) {
		b := newBench(t)

		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
		require.NoError(t, err)
		b.settled(t)

		turn := b.engine.asked()[0]
		assert.Empty(t, turn.Allowed)
		assert.Equal(t, agenttasks.SystemPrompt, turn.SystemPrompt)
	})
}

// TASK-046: the workspace's skills reach a turn nobody attends as they reach a console — the one
// that writes and the one that only reads alike — and a workspace with none hands over nothing.
func TestATurnIsHandedTheWorkspacesSkills(t *testing.T) {
	t.Run("a turn that writes", func(t *testing.T) {
		b := newBench(t)
		b.place.skills = "/data/agents/skills-plugin-ab12"

		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
		require.NoError(t, err)
		b.settled(t)

		turn := b.engine.asked()[0]
		assert.Equal(t, "/data/agents/skills-plugin-ab12", turn.SkillsPlugin)
		// The engine lists the skills to the model itself: the turn is told nothing more.
		assert.Equal(t, agenttasks.SystemPrompt, turn.SystemPrompt)
	})

	t.Run("a step that only reads", func(t *testing.T) {
		b := newBench(t)
		b.place.skills = "/data/agents/skills-plugin-ab12"
		b.engine.outcome = agenttasks.Outcome{Text: "1. touch export.go"}

		b.startApproving(t, planReview)

		plan := b.engine.asked()[0]
		require.True(t, plan.ReadOnly)
		assert.Equal(t, "/data/agents/skills-plugin-ab12", plan.SkillsPlugin)
	})

	t.Run("a workspace with no skills", func(t *testing.T) {
		b := newBench(t)

		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
		require.NoError(t, err)
		b.settled(t)

		assert.Empty(t, b.engine.asked()[0].SkillsPlugin)
	})
}

// TASK-040: what a turn was refused is kept with what it did, and read back from the store.
func TestWhatATurnWasRefusedIsKeptWithWhatItDid(t *testing.T) {
	refused := []agenttasks.Refused{{Tool: "Bash", What: "go test ./..."}, {Tool: "WebFetch", What: "https://go.dev/doc"}}

	t.Run("beside the tools it called", func(t *testing.T) {
		b := newBench(t)
		b.engine.outcome = agenttasks.Outcome{
			Text: "Could not run the tests.",
			Seen: &agenttasks.Seen{Tools: map[string]int{"Bash": 2, "Read": 1}, Refused: refused},
		}

		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
		require.NoError(t, err)
		task := b.settled(t)

		require.NotNil(t, task.Run.Activity)
		assert.Equal(t, refused, task.Run.Activity.Refused)

		runs, err := b.store.Runs(t.Context(), b.task.ID)
		require.NoError(t, err)
		require.Len(t, runs, 1)
		assert.Equal(t, refused, runs[0].Activity.Refused)
		require.NoError(t, jsonwire.AssertNoNilSlices(runs))
	})

	t.Run("a turn that was refused nothing answers an empty list, never null", func(t *testing.T) {
		b := newBench(t)
		b.engine.outcome = agenttasks.Outcome{Text: "Done.", Seen: &agenttasks.Seen{Tools: map[string]int{"Read": 1}}}

		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
		require.NoError(t, err)
		task := b.settled(t)

		raw, err := json.Marshal(task.Run.Activity)
		require.NoError(t, err)
		assert.Contains(t, string(raw), `"refused":[]`)
		assert.Contains(t, string(raw), `"undone":0`)
	})

	t.Run("a turn that called nothing and was refused something still has that to show", func(t *testing.T) {
		b := newBench(t)
		b.engine.outcome = agenttasks.Outcome{Text: "Refused.", Seen: &agenttasks.Seen{Refused: refused[:1]}}

		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
		require.NoError(t, err)
		task := b.settled(t)

		require.NotNil(t, task.Run.Activity)
		assert.Equal(t, refused[:1], task.Run.Activity.Refused)
		require.NoError(t, jsonwire.AssertNoNilSlices(task))
	})
}

// A turn kept before 3.37 has no list of refusals in its summary: read back, it is an empty one.
func TestASummaryKeptBeforeRefusalsIsReadWithNone(t *testing.T) {
	activity := agenttasks.DecodeActivity(`{"tools":[{"name":"Read","count":1}],"reads":[]}`)
	require.NotNil(t, activity)
	assert.Equal(t, []agenttasks.Refused{}, activity.Refused)
	assert.Zero(t, activity.Undone)
}
