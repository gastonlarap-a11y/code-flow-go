package agenttasks_test

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
)

var twoContenders = []agenttasks.Contender{{Provider: "claude", Model: "opus"}, {Provider: "codex"}}

// raced starts a race and waits until every contender's turn is over.
func (b *bench) raced(t *testing.T, contenders []agenttasks.Contender) []agenttasks.Task {
	t.Helper()
	started, err := b.runner.StartRace(t.Context(), agenttasks.RaceRequest{TaskID: b.task.ID, Contenders: contenders})
	require.NoError(t, err)
	require.Len(t, started, len(contenders))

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

func TestARaceGivesTheSameGoalToEachContenderInAWorktreeOfItsOwn(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: "Added the export."}

	tasks := b.raced(t, twoContenders)

	assert.Equal(t, b.task.ID, tasks[0].ID, "the task it started from is the first contender")
	assert.Equal(t, "Export CSV · claude opus", tasks[0].Title)
	assert.Equal(t, "Export CSV · codex", tasks[1].Title)
	assert.Equal(t, tasks[0].GroupID, tasks[1].GroupID)
	assert.NotEmpty(t, tasks[0].GroupID)
	assert.NotEqual(t, tasks[0].Run.WorkPath, tasks[1].Run.WorkPath)
	assert.Len(t, b.place.opened, 2)

	turns := b.engine.asked()
	require.Len(t, turns, 2)
	engines := []string{turns[0].Provider + "/" + turns[0].Model, turns[1].Provider + "/" + turns[1].Model}
	assert.ElementsMatch(t, []string{"claude/opus", "codex/"}, engines)
	for _, turn := range turns {
		assert.Equal(t, "Add the export.", turn.Prompt)
	}
}

func TestARaceIsRefusedWhenItCouldNotBeOne(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(b *bench)
		request agenttasks.RaceRequest
		want    error
	}{
		{"one contender", nil, agenttasks.RaceRequest{Contenders: twoContenders[:1]}, agenttasks.ErrRaceSize},
		{"five contenders", nil, agenttasks.RaceRequest{Contenders: make([]agenttasks.Contender, 5)}, agenttasks.ErrRaceSize},
		{"an unknown pipeline", nil, agenttasks.RaceRequest{Contenders: twoContenders, Pipeline: "nope"}, agenttasks.ErrUnknownPipeline},
		{"a task that already ran", func(b *bench) {
			_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID})
			require.NoError(t, err)
			b.settled(t)
		}, agenttasks.RaceRequest{Contenders: twoContenders}, agenttasks.ErrRaceStarted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBench(t)
			if tt.prepare != nil {
				tt.prepare(b)
			}
			tt.request.TaskID = b.task.ID

			_, err := b.runner.StartRace(t.Context(), tt.request)

			require.ErrorIs(t, err, tt.want)
			all, listErr := b.store.List(t.Context(), "w1")
			require.NoError(t, listErr)
			assert.Len(t, all, 1, "no contender was made")
		})
	}
}

func TestComparingARaceMeasuresEachContenderAndHasAJudgeRankThem(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: "Added the export."}
	b.place.diff = "diff --git a/export.go b/export.go"
	b.place.checks = []agenttasks.Check{{Command: "go test ./...", Passed: true}}
	tasks := b.raced(t, twoContenders)

	b.engine.script = []agenttasks.Outcome{{Text: `{"ranking":[
		{"id":"B","rank":1,"reason":"Smaller and covered by a test."},
		{"id":"A","rank":2,"reason":"Works, but rewrites the writer."},
		{"id":"Z","rank":1,"reason":"not a contender"}],
		"summary":"B does the same with less."}`}}
	comparison, err := b.runner.Compare(t.Context(), tasks[0].GroupID)
	require.NoError(t, err)

	judge := b.engine.asked()[2]
	assert.True(t, judge.ReadOnly, "a judge only reads")
	assert.Equal(t, agenttasks.JudgeSchema, judge.Schema)
	assert.Equal(t, b.place.repo, judge.WorkDir)
	assert.Contains(t, judge.Prompt, "===== Attempt A =====")
	assert.Contains(t, judge.Prompt, "===== Attempt B =====")
	assert.Contains(t, judge.Prompt, "Project's check: passed")
	assert.Contains(t, judge.Prompt, "diff --git a/export.go")
	assert.NotContains(t, judge.Prompt, tasks[0].ID, "contenders are named by letter, not by id")
	labels := make([]string, 0, len(comparison.Standings))
	for _, standing := range comparison.Standings {
		labels = append(labels, standing.Label)
	}
	assert.Equal(t, []string{"A", "B"}, labels, "the dialog shows the letters the judge's reasons use")

	require.Len(t, comparison.Standings, 2)
	first, second := comparison.Standings[0], comparison.Standings[1]
	assert.Equal(t, 2, first.Rank)
	assert.Equal(t, 1, second.Rank)
	assert.Equal(t, "Smaller and covered by a test.", second.Reason)
	assert.Equal(t, tasks[1].ID, comparison.Winner)
	assert.Equal(t, "B does the same with less.", comparison.Summary)
	assert.True(t, first.Finished && first.CheckRan && first.CheckPassed)
	assert.Equal(t, agenttasks.Size{Files: 2, Added: 30, Removed: 4}, first.Size)
	assert.Empty(t, comparison.JudgeNote)
	require.NoError(t, jsonwire.AssertNoNilSlices(comparison))

	stored, err := b.runner.Race(t.Context(), tasks[0].GroupID)
	require.NoError(t, err)
	require.NotNil(t, stored)
	assert.Equal(t, comparison, *stored, "the comparison is kept on the race")
}

func TestAJudgeThatCannotRankLeavesTheFactsAndSaysWhy(t *testing.T) {
	tests := []struct {
		name   string
		answer agenttasks.Outcome
		err    error
		note   string
	}{
		{"prose", agenttasks.Outcome{Text: "They are both fine."}, nil, "could not be read as a ranking"},
		{"nobody ranked", agenttasks.Outcome{Text: `{"ranking":[],"summary":""}`}, nil, "ranked none"},
		{"an engine that fails", agenttasks.Outcome{}, errors.New("usage limit reached"), "usage limit reached"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBench(t)
			b.engine.outcome = agenttasks.Outcome{Text: "done"}
			tasks := b.raced(t, twoContenders)

			b.engine.outcome, b.engine.err = tt.answer, tt.err
			comparison, err := b.runner.Compare(t.Context(), tasks[0].GroupID)

			require.NoError(t, err, "the facts are still an answer")
			assert.Contains(t, comparison.JudgeNote, tt.note)
			assert.Empty(t, comparison.Winner)
			assert.True(t, comparison.Standings[0].Finished)
			assert.Zero(t, comparison.Standings[0].Rank)
		})
	}
}

func TestOnlyContendersThatFinishedAreJudged(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: "done"}
	tasks := b.raced(t, twoContenders)
	// The second contender's work is gone: its worktree was discarded by hand.
	require.NoError(t, os.RemoveAll(tasks[1].Run.WorkPath))

	comparison, err := b.runner.Compare(t.Context(), tasks[0].GroupID)
	require.NoError(t, err)

	assert.Len(t, b.engine.asked(), 2, "one finished contender needs no judge")
	assert.Equal(t, tasks[0].ID, comparison.Winner)
	assert.Equal(t, 1, comparison.Standings[0].Rank)
	assert.False(t, comparison.Standings[1].Finished)
	assert.Zero(t, comparison.Standings[1].Rank)
}

func TestARaceStillRunningIsNotComparedNorEnded(t *testing.T) {
	b := newBench(t)
	b.engine.gate, b.engine.halt = make(chan struct{}), make(chan struct{})
	started, err := b.runner.StartRace(t.Context(), agenttasks.RaceRequest{TaskID: b.task.ID, Contenders: twoContenders})
	require.NoError(t, err)

	_, err = b.runner.Compare(t.Context(), started[0].GroupID)
	require.ErrorIs(t, err, agenttasks.ErrRaceRunning)
	_, err = b.runner.Keep(t.Context(), started[0].ID)
	require.ErrorIs(t, err, agenttasks.ErrRaceRunning)

	close(b.engine.gate)
	require.Eventually(t, func() bool {
		tasks, err := b.store.GroupTasks(t.Context(), started[0].GroupID)
		return err == nil && tasks[0].Status == agenttasks.StatusReview && tasks[1].Status == agenttasks.StatusReview
	}, 5*time.Second, 5*time.Millisecond)
}

func TestKeepingOneContenderDiscardsTheOthers(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: "done"}
	tasks := b.raced(t, []agenttasks.Contender{{Provider: "claude"}, {Provider: "codex"}, {Provider: "gemini"}})

	kept, err := b.runner.Keep(t.Context(), tasks[1].ID)
	require.NoError(t, err)

	assert.Equal(t, tasks[1].ID, kept.ID)
	assert.Empty(t, kept.GroupID, "it stands alone from then on")
	assert.Equal(t, agenttasks.StatusReview, kept.Status, "still to be reviewed and merged like any agent's work")
	assert.ElementsMatch(t, []string{tasks[0].Run.WorkPath, tasks[2].Run.WorkPath}, b.place.discarded)
	assert.DirExists(t, tasks[1].Run.WorkPath)

	left, err := b.store.List(t.Context(), "w1")
	require.NoError(t, err)
	require.Len(t, left, 1)
	assert.Equal(t, kept.ID, left[0].ID)

	_, err = b.runner.Race(t.Context(), tasks[0].GroupID)
	require.ErrorIs(t, err, agenttasks.ErrGroupNotFound)
	_, err = b.runner.Keep(t.Context(), kept.ID)
	require.ErrorIs(t, err, agenttasks.ErrNotInARace)
}
