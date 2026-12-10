package agenttasks_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
)

// TASK-020: the context steps a pipeline ends with are run once for a race or a team.

var draftInFolder = [][]agenttasks.FolderFile{{{Path: "draft.md", Added: 3}}}

// racedThrough starts a race through a pipeline and waits until every contender is under review.
func (b *bench) racedThrough(t *testing.T, pipeline string) []agenttasks.Task {
	t.Helper()
	started, err := b.runner.StartRace(t.Context(), agenttasks.RaceRequest{
		TaskID: b.task.ID, Pipeline: pipeline, Contenders: []agenttasks.Contender{{Provider: "claude"}, {Provider: "codex"}},
	})
	require.NoError(t, err)
	var tasks []agenttasks.Task
	require.Eventually(t, func() bool {
		tasks, err = b.store.GroupTasks(t.Context(), started[0].GroupID)
		if err != nil {
			return false
		}
		for _, task := range tasks {
			if task.Run == nil || task.Status != agenttasks.StatusReview {
				return false
			}
		}
		return true
	}, 5*time.Second, 5*time.Millisecond)
	// A contender's card moves to review a moment before its goroutine lets the task go, and a
	// Keep or Start that arrives in between is refused as busy.
	for _, task := range tasks {
		require.Eventually(t, func() bool { return !b.runner.Busy(task.ID) }, 5*time.Second, 5*time.Millisecond)
	}
	return tasks
}

// rests waits until a task's pipeline is neither running nor about to: done or halted.
func (b *bench) rests(t *testing.T, id, state string) agenttasks.Task {
	t.Helper()
	var task agenttasks.Task
	require.Eventually(t, func() bool {
		var err error
		task, err = b.store.Get(t.Context(), id)
		if err != nil || task.Progress == nil || task.Progress.State != state {
			return false
		}
		return state != agenttasks.ProgressDone || task.Status == agenttasks.StatusReview
	}, 5*time.Second, 5*time.Millisecond)
	return task
}

func (b *bench) folderIs(pending [][]agenttasks.FolderFile) {
	b.place.mu.Lock()
	defer b.place.mu.Unlock()
	b.place.pending, b.place.folderAsked = pending, nil
}

func TestARaceStopsBeforeItsClosingAndTheContenderKeptRunsIt(t *testing.T) {
	b := newBench(t)
	own := b.saved(t, writeThenRecord("Write and record"))
	b.engine.outcome = agenttasks.Outcome{Text: "Added the export.", SessionID: "conv"}

	tasks := b.racedThrough(t, own.ID)

	require.Len(t, b.engine.asked(), 2, "one work turn each, and none in the folder")
	assert.Empty(t, b.place.folderAsked, "no contender looks at the folder, let alone writes to it")
	for _, task := range tasks {
		require.NotNil(t, task.Progress)
		assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
		assert.Equal(t, 1, task.Progress.StepIndex, "it stopped before the closing")
		assert.Equal(t, 2, task.Progress.Steps)
		assert.NotContains(t, task.Result, "Context folder")
	}

	b.folderIs([][]agenttasks.FolderFile{{}, {{Path: "decisions/ADR-007.md", Added: 24}}})
	b.engine.mu.Lock()
	b.engine.outcome = agenttasks.Outcome{Text: "Wrote ADR-007."}
	b.engine.mu.Unlock()
	kept, err := b.runner.Keep(t.Context(), tasks[1].ID)
	require.NoError(t, err)
	assert.Empty(t, kept.GroupID)
	kept = b.rests(t, kept.ID, agenttasks.ProgressDone)

	turns := b.engine.asked()
	require.Len(t, turns, 3, "the closing ran once, for the one that stays")
	record := turns[2]
	assert.Equal(t, docsFolder, record.WorkDir)
	assert.Equal(t, []extradirs.Dir{{Path: tasks[1].Run.WorkPath}}, record.Folders, "it reads the kept contender's own checkout")
	assert.Contains(t, record.Prompt, "Added the export.", "the work's own account outlives the stop")
	assert.Equal(t, []string{tasks[0].Run.WorkPath}, b.place.discarded)

	assert.Equal(t, 2, kept.Progress.StepIndex)
	require.Len(t, kept.Progress.Updated, 1)
	assert.Equal(t, "record", kept.Progress.Updated[0].Step)
	assert.Contains(t, kept.Result, "Context folder "+docsFolder+" — 1 file(s) changed, NOT committed:")
	require.NoError(t, jsonwire.AssertNoNilSlices(kept))
}

func TestAClosingThatCannotStartWaitsOnThePersonAndIsRetriedAlone(t *testing.T) {
	b := newBench(t)
	own := b.saved(t, writeThenRecord("Write and record"))
	b.engine.outcome = agenttasks.Outcome{Text: "Added the export.", SessionID: "conv"}
	tasks := b.racedThrough(t, own.ID)

	b.folderIs(draftInFolder)
	kept, err := b.runner.Keep(t.Context(), tasks[0].ID)
	require.NoError(t, err, "the contender is kept all the same")

	assert.Empty(t, kept.GroupID)
	assert.Equal(t, agenttasks.StatusActive, kept.Status, "it waits on the person")
	assert.Equal(t, agenttasks.ProgressHalted, kept.Progress.State)
	assert.Equal(t, "record", kept.Progress.Step)
	assert.Contains(t, kept.Progress.Note, "found 1 uncommitted file(s) in "+docsFolder)
	assert.Len(t, b.engine.asked(), 2, "no turn is spent in the folder")

	b.folderIs(nil)
	_, err = b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: kept.ID})
	require.NoError(t, err)
	kept = b.rests(t, kept.ID, agenttasks.ProgressDone)

	turns := b.engine.asked()
	require.Len(t, turns, 3, "only the closing is run again")
	assert.Equal(t, docsFolder, turns[2].WorkDir)
	require.Len(t, kept.Progress.Updated, 1)
}

func TestATeamRunsItsClosingOnceOnEverythingItMerged(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go"
	own := b.saved(t, writeThenRecord("Write and record"))
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}

	_, err := b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: b.task.ID, Pipeline: own.ID})
	require.NoError(t, err)
	lead, team := b.teamEnded(t)

	turns := b.engine.asked()
	require.Len(t, turns, 4, "the lead, two parts, and the closing once")
	record := turns[3]
	assert.Equal(t, docsFolder, record.WorkDir)
	assert.Contains(t, record.SystemPrompt, "Do not commit, push or publish anything")
	assert.Contains(t, record.Prompt, "Record the decision this change makes.")
	assert.Contains(t, record.Prompt, "Add the export.", "the team's task, not a part's")
	assert.Contains(t, record.Prompt, "One after the other.")
	assert.Contains(t, record.Prompt, "- First\n- Second")
	assert.Contains(t, record.Prompt, "diff --git a/export.go")

	// It reads a checkout of the integration branch, made for it and removed afterwards.
	require.Len(t, record.Folders, 1)
	checkout := record.Folders[0].Path
	last := len(b.place.opened) - 1
	assert.True(t, strings.HasPrefix(b.place.opened[last], "closing-"), b.place.opened[last])
	assert.Equal(t, team.Branch, b.place.from[last])
	assert.Contains(t, b.place.discarded, checkout)

	assert.Equal(t, agenttasks.TeamDone, team.State)
	assert.Equal(t, 1, team.ClosingSteps)
	require.Len(t, team.Closing, 1)
	assert.Equal(t, "record", team.Closing[0].Step)
	assert.Equal(t, agenttasks.StatusReview, lead.Status)
	assert.Contains(t, lead.Result, "2 parts merged into "+team.Branch)
	assert.Contains(t, lead.Result, "Context folder "+docsFolder)
	assert.Equal(t, 3, lead.Progress.Steps, "two parts and the closing")
	assert.Equal(t, 3, lead.Progress.StepIndex)
	assert.Equal(t, team.Closing, lead.Progress.Updated, "the card lists the folders like any task's")
	require.NoError(t, jsonwire.AssertNoNilSlices(team))

	runs, err := b.store.Runs(t.Context(), lead.ID)
	require.NoError(t, err)
	require.Len(t, runs, 2, "the plan and the closing are the lead's own turns")
	assert.Equal(t, "record", runs[1].Step)
	assert.Empty(t, runs[1].Branch, "it leaves the card no worktree to merge")
}

func TestATeamWhoseClosingCannotRunHaltsAndGoingOnRetriesOnlyTheClosing(t *testing.T) {
	b := newBench(t)
	own := b.saved(t, writeThenRecord("Write and record"))
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}
	b.folderIs(draftInFolder)

	_, err := b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: b.task.ID, Pipeline: own.ID})
	require.NoError(t, err)
	lead, team := b.teamEnded(t)

	assert.Equal(t, agenttasks.TeamHalted, team.State)
	assert.Contains(t, team.Note, "all 2 parts are in "+team.Branch+"; the closing did not finish")
	assert.Contains(t, team.Note, "found 1 uncommitted file(s) in "+docsFolder)
	assert.Equal(t, "closing", lead.Progress.Step)
	assert.Equal(t, agenttasks.StatusActive, lead.Status)
	assert.Len(t, b.engine.asked(), 3, "no turn is spent in the folder")

	b.folderIs(nil)
	_, err = b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: b.task.ID})
	require.NoError(t, err)
	// The halt it is gone on from is still what the card says until the team has saved again.
	require.Eventually(t, func() bool {
		again, err := b.runner.Team(t.Context(), lead.GroupID)
		return err == nil && again != nil && again.State == agenttasks.TeamDone
	}, 5*time.Second, 5*time.Millisecond)
	lead, team = b.teamEnded(t)

	turns := b.engine.asked()
	require.Len(t, turns, 4, "no part is worked on again")
	assert.Equal(t, docsFolder, turns[3].WorkDir)
	require.Len(t, team.Closing, 1)
	assert.Equal(t, agenttasks.StatusReview, lead.Status)
}

// Each task of a group would write to the same folder at once.
func TestAPipelineThatUpdatesAFolderBeforeItsEndIsNotForARaceOrATeam(t *testing.T) {
	record := agenttasks.Step{ID: "record", Kind: agenttasks.StepContext, Folder: docsFolder, Prompt: "Record it."}
	write := agenttasks.Step{ID: "write", Kind: agenttasks.StepWork, Role: "developer"}
	tests := []struct {
		name  string
		steps []agenttasks.Step
	}{
		{name: "a context step with work after it", steps: []agenttasks.Step{record, write}},
		{name: "nothing but context steps", steps: []agenttasks.Step{record}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBench(t)
			own := b.saved(t, agenttasks.Pipeline{Name: "Not for a group", MaxMinutes: 60, Steps: tt.steps})

			_, err := b.runner.StartRace(t.Context(), agenttasks.RaceRequest{
				TaskID: b.task.ID, Pipeline: own.ID,
				Contenders: []agenttasks.Contender{{Provider: "claude"}, {Provider: "codex"}},
			})
			require.ErrorIs(t, err, agenttasks.ErrContextStepInGroup)

			_, err = b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: b.task.ID, Pipeline: own.ID})
			require.ErrorIs(t, err, agenttasks.ErrContextStepInGroup)

			assert.Empty(t, b.engine.asked())
			assert.Empty(t, b.place.opened)
		})
	}
}
