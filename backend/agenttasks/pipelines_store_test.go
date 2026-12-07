package agenttasks_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
)

// TASK-017: a workspace's own pipelines.

func twoSteps(name string) agenttasks.Pipeline {
	return agenttasks.Pipeline{
		Name: name, MaxMinutes: 60,
		Steps: []agenttasks.Step{
			{ID: "write", Kind: agenttasks.StepWork, Role: "backend", Check: true, Retries: 1},
			{ID: "audit", Kind: agenttasks.StepReview, Role: "security", OnFail: "write", Retries: 2},
		},
	}
}

func TestAWorkspaceKeepsPipelinesOfItsOwnBesideTheBuiltInOnes(t *testing.T) {
	store, _ := newStore(t)

	saved, err := store.SavePipeline(t.Context(), "w1", twoSteps("  Write and audit  "))
	require.NoError(t, err)
	assert.NotEmpty(t, saved.ID)
	assert.Equal(t, "Write and audit", saved.Name)
	assert.False(t, saved.Builtin)

	mine, err := store.Pipelines(t.Context(), "w1")
	require.NoError(t, err)
	builtin := len(agenttasks.Pipelines())
	require.Len(t, mine, builtin+1)
	for _, pipeline := range mine[:builtin] {
		assert.True(t, pipeline.Builtin, "the built-in ones first")
	}
	assert.Equal(t, saved, mine[builtin])
	require.NoError(t, jsonwire.AssertNoNilSlices(mine))

	theirs, err := store.Pipelines(t.Context(), "w2")
	require.NoError(t, err)
	assert.Len(t, theirs, builtin, "another workspace sees only the built-in ones")
	_, err = store.Pipeline(t.Context(), "w2", saved.ID)
	require.ErrorIs(t, err, agenttasks.ErrUnknownPipeline, "and cannot run this one")

	saved.Name, saved.Steps[0].Retries = "Write, audit", 3
	replaced, err := store.SavePipeline(t.Context(), "w1", saved)
	require.NoError(t, err)
	assert.Equal(t, saved.ID, replaced.ID)
	read, err := store.Pipeline(t.Context(), "w1", saved.ID)
	require.NoError(t, err)
	assert.Equal(t, "Write, audit", read.Name)
	assert.Equal(t, 3, read.Steps[0].Retries)

	require.NoError(t, store.DeletePipeline(t.Context(), "w1", saved.ID))
	mine, err = store.Pipelines(t.Context(), "w1")
	require.NoError(t, err)
	assert.Len(t, mine, builtin)
	require.NoError(t, store.DeletePipeline(t.Context(), "w1", saved.ID), "deleting what is gone is not an error")
}

func TestAPipelineThatCouldNotRunIsNotStored(t *testing.T) {
	store, _ := newStore(t)
	cases := map[string]struct {
		change func(*agenttasks.Pipeline)
		want   string
	}{
		"no name":                        {func(p *agenttasks.Pipeline) { p.Name = "  " }, "needs a name"},
		"no steps":                       {func(p *agenttasks.Pipeline) { p.Steps = nil }, "between 1 and 16 steps"},
		"a step with no id":              {func(p *agenttasks.Pipeline) { p.Steps[0].ID = " " }, "a step with no id"},
		"a step named twice":             {func(p *agenttasks.Pipeline) { p.Steps[1].ID = "write" }, "twice"},
		"a kind there is not":            {func(p *agenttasks.Pipeline) { p.Steps[0].Kind = "deploy" }, "unknown kind"},
		"work sent back to nothing":      {func(p *agenttasks.Pipeline) { p.Steps[1].OnFail = "gone" }, "which is not a step"},
		"a review sent back to a review": {func(p *agenttasks.Pipeline) { p.Steps[1].OnFail = "audit" }, "which neither writes nor plans"},
		"too many retries":               {func(p *agenttasks.Pipeline) { p.Steps[0].Retries = 9 }, "between 0 and 8 times"},
		"negative minutes":               {func(p *agenttasks.Pipeline) { p.MaxMinutes = -1 }, "minutes are between"},
		"a negative budget":              {func(p *agenttasks.Pipeline) { p.MaxUSD = -2 }, "cannot be negative"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			pipeline := twoSteps("Write and audit")
			test.change(&pipeline)

			_, err := store.SavePipeline(t.Context(), "w1", pipeline)

			require.ErrorContains(t, err, test.want)
			if pipeline.Name != "  " {
				assert.Contains(t, err.Error(), "Write and audit", "named as the person named it, not by an id")
			}
		})
	}
	all, err := store.Pipelines(t.Context(), "w1")
	require.NoError(t, err)
	assert.Len(t, all, len(agenttasks.Pipelines()), "the built-in ones and nothing else")
}

func TestTheBuiltInPipelinesCannotBeChangedAndAWorkspaceKeepsSoMany(t *testing.T) {
	store, _ := newStore(t)

	builtin := twoSteps("Mine now")
	builtin.ID = planReview
	_, err := store.SavePipeline(t.Context(), "w1", builtin)
	require.ErrorIs(t, err, agenttasks.ErrBuiltinPipeline)
	require.ErrorIs(t, store.DeletePipeline(t.Context(), "w1", planReview), agenttasks.ErrBuiltinPipeline)

	gone := twoSteps("Never saved")
	gone.ID = "no-such-id"
	_, err = store.SavePipeline(t.Context(), "w1", gone)
	require.ErrorIs(t, err, agenttasks.ErrUnknownPipeline, "replacing needs something to replace")

	for i := range 32 {
		_, err := store.SavePipeline(t.Context(), "w1", twoSteps(fmt.Sprintf("Pipeline %d", i)))
		require.NoError(t, err)
	}
	_, err = store.SavePipeline(t.Context(), "w1", twoSteps("One too many"))
	require.ErrorIs(t, err, agenttasks.ErrTooManyPipelines)
}

func TestATaskRunsThroughAWorkspacesOwnPipeline(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go"
	own, err := b.store.SavePipeline(t.Context(), "w1", twoSteps("Write and audit"))
	require.NoError(t, err)
	b.engine.script = said("Added the export.", verdictOK)

	b.startPipeline(t, own.ID)
	task := b.finished(t)

	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	assert.Equal(t, own.ID, task.Pipeline)
	turns := b.engine.asked()
	require.Len(t, turns, 2)
	assert.False(t, turns[0].ReadOnly)
	assert.True(t, turns[1].ReadOnly)
	assert.Equal(t, agenttasks.VerdictSchema, turns[1].Schema)
}

// A pipeline deleted while a task of it was halted: going on answers that it is gone, instead of
// starting over through something else.
func TestGoingOnWithATaskWhosePipelineWasDeletedIsRefused(t *testing.T) {
	b := newBench(t)
	own, err := b.store.SavePipeline(t.Context(), "w1", twoSteps("Write and audit"))
	require.NoError(t, err)
	b.engine.failAt = map[int]error{0: assert.AnError}
	b.startPipeline(t, own.ID)
	require.Equal(t, agenttasks.ProgressHalted, b.finished(t).Progress.State)

	require.NoError(t, b.store.DeletePipeline(t.Context(), "w1", own.ID))
	_, err = b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID})

	require.ErrorIs(t, err, agenttasks.ErrUnknownPipeline)
	assert.Len(t, b.engine.asked(), 1)
}
