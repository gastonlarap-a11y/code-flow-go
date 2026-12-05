package agenttasks_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
)

// TASK-025: a task's work leaves its worktree as one commit, of the files and under the message
// the person chose.
func TestATasksWorkIsHandedOverAsOneCommit(t *testing.T) {
	b := newBench(t)
	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
	require.NoError(t, err)
	b.settled(t)

	runs, err := b.store.Runs(t.Context(), b.task.ID)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	run := runs[0]
	require.NotEmpty(t, run.Base, "a worktree knows the commit it was made from")

	task, err := b.runner.Deliver(t.Context(), b.task.ID, "  fix(price): round half up \n", []string{"price.go", " ", "price_test.go"})
	require.NoError(t, err)
	assert.Equal(t, b.task.ID, task.ID)
	assert.Equal(t, []string{run.WorkPath + " " + run.Base + " fix(price): round half up price.go,price_test.go"}, b.place.squashed,
		"in the task's worktree, onto the commit it started from, the message trimmed and blank paths dropped")

	t.Run("what git refuses is said as git said it", func(t *testing.T) {
		b.place.squashErr = errors.New("git commit failed: hook refused")
		_, err := b.runner.Deliver(t.Context(), b.task.ID, "fix: x", []string{"a.go"})
		require.EqualError(t, err, "git commit failed: hook refused")

		b.place.squashErr = nil
		_, err = b.runner.Deliver(t.Context(), b.task.ID, "fix: x", []string{"a.go"})
		require.NoError(t, err, "the task is free again after a refusal")
	})
}

func TestAHandOverIsRefusedWhenThereIsNothingToMakeItOf(t *testing.T) {
	b := newBench(t)

	tests := []struct {
		name    string
		message string
		paths   []string
		want    error
	}{
		{"no message", "  ", []string{"a.go"}, agenttasks.ErrNoMessage},
		{"no file", "fix: x", []string{" "}, agenttasks.ErrNothingChosen},
		{"a task that never had a worktree", "fix: x", []string{"a.go"}, agenttasks.ErrNoWorktree},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := b.runner.Deliver(t.Context(), b.task.ID, tt.message, tt.paths)
			require.ErrorIs(t, err, tt.want)
			assert.Empty(t, b.place.squashed)
		})
	}
}

// TASK-026: a single turn works as the agent the person chose.
func TestATurnWorksAsTheAgentThePersonChose(t *testing.T) {
	b := newBench(t)
	b.place.agents = map[string]agenttasks.Role{
		"agent-7": {Prompt: "You answer from the requirement.", Provider: "claude", Model: "opus"},
	}

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true, Agent: "agent-7"})
	require.NoError(t, err)
	b.settled(t)

	asked := b.engine.asked()
	require.Len(t, asked, 1)
	assert.Equal(t, agenttasks.SystemPrompt+"\n\nYou answer from the requirement.", asked[0].SystemPrompt)
	assert.Equal(t, "claude", asked[0].Provider)
	assert.Equal(t, "opus", asked[0].Model)

	t.Run("an agent that is gone leaves the turn as routed", func(t *testing.T) {
		b := newBench(t)
		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true, Agent: "gone"})
		require.NoError(t, err)
		b.settled(t)

		assert.Equal(t, agenttasks.SystemPrompt, b.engine.asked()[0].SystemPrompt)
		assert.Empty(t, b.engine.asked()[0].Provider)
	})
}
