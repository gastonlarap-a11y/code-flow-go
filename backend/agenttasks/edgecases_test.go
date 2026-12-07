package agenttasks_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
)

// errHookRefused is a repository's own pre-commit hook saying no — or a repository with no
// identity, which refuses every commit the same way.
var errHookRefused = errors.New("pre-commit hook failed: lint found 3 problems")

// A turn's work is read from its commit by everything that comes after — a review, a team's merge.
// A commit the repository refused used to be swallowed: the turn was called finished, a team merged
// a branch with none of the work in it and removed, forced, the worktree that held it.
func TestWorkThatCouldNotBeCommittedIsNeverCalledFinished(t *testing.T) {
	t.Run("a single turn fails with git's reason and keeps its answer", func(t *testing.T) {
		b := newBench(t)
		b.place.commitErr = errHookRefused
		b.engine.outcome = agenttasks.Outcome{Text: "Added the export.", SessionID: "conv-1"}

		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
		require.NoError(t, err)
		task := b.settled(t)

		assert.Equal(t, agenttasks.RunFailed, task.Run.State)
		assert.Contains(t, task.Run.Error, "could not be committed")
		assert.Contains(t, task.Run.Error, errHookRefused.Error())
		assert.Equal(t, "Added the export.", task.Run.Text, "what the agent answered is still there to read")
		assert.Equal(t, agenttasks.StatusActive, task.Status, "it waits on the person, not in Review")
		assert.Empty(t, task.Result)
		assert.Empty(t, b.place.discarded, "the work is in the worktree: it stays")
	})

	t.Run("a pipeline stops at the step, and no reviewer reads half a change", func(t *testing.T) {
		b := newBench(t)
		b.place.commitErr = errHookRefused
		b.place.diff = "diff --git a/export.go b/export.go"
		b.engine.script = said("the plan", "Added the export.", verdictOK)

		b.startPipeline(t, planReview)
		task := b.finished(t)

		assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
		assert.Equal(t, "implement", task.Progress.Step)
		assert.Contains(t, task.Progress.Note, "could not be committed")
		assert.Contains(t, task.Progress.Note, errHookRefused.Error())
		assert.Len(t, b.engine.asked(), 2, "the plan and the work: the review is not spent")
	})

	t.Run("a team's part fails: it is not merged and its worktree is not removed", func(t *testing.T) {
		b := newBench(t)
		b.place.commitErr = errHookRefused
		b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
		b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}

		_, team := b.teamed(t)

		assert.Equal(t, agenttasks.TeamHalted, team.State)
		require.Len(t, team.Items, 2)
		assert.Equal(t, agenttasks.ItemFailed, team.Items[0].State)
		assert.Contains(t, team.Items[0].Note, "could not be committed")
		assert.Equal(t, agenttasks.ItemWaiting, team.Items[1].State, "what depends on it never starts")
		assert.Empty(t, b.place.merged, "a branch without the work is not merged")
		assert.Empty(t, b.place.discarded, "the only copy of the work is in that worktree")
	})
}

// Removing a merged part's worktree is forced. One that still holds uncommitted files — what the
// project's check wrote, anything a commit did not take — is kept for the person to look at.
func TestAMergedPartsWorktreeIsKeptWhileItHoldsUncommittedFiles(t *testing.T) {
	b := newBench(t)
	b.place.uncommitted = 2
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}

	_, team := b.teamed(t)

	assert.Equal(t, agenttasks.TeamDone, team.State)
	assert.Len(t, b.place.merged, 2)
	assert.Empty(t, b.place.discarded)
}

// A task is read every time one of its turns changes state. It carries its latest turn and what
// all of them spent — and nothing of any other task's turns, in its workspace or out of it.
func TestATaskCarriesItsLatestTurnAndWhatAllOfThemSpent(t *testing.T) {
	store, _ := newStore(t)
	ctx := t.Context()
	save := func(workspace, title string) agenttasks.Task {
		task, err := store.Save(ctx, agenttasks.Task{WorkspaceID: workspace, Title: title})
		require.NoError(t, err)
		return task
	}
	turn := func(task agenttasks.Task, text string, tokens *int64, usd *float64) agenttasks.Run {
		run, err := store.BeginRun(ctx, agenttasks.Run{TaskID: task.ID, State: agenttasks.RunRunning, Prompt: "the whole diff"})
		require.NoError(t, err)
		run.State, run.Text, run.BilledTokens, run.CostUSD = agenttasks.RunDone, text, tokens, usd
		run, err = store.UpdateRun(ctx, run)
		require.NoError(t, err)
		return run
	}

	export, imported, idle, elsewhere := save("w1", "Export"), save("w1", "Import"), save("w1", "Idle"), save("w2", "Elsewhere")
	turn(export, "first", new(int64(100)), new(0.10))
	turn(export, "second", nil, nil) // an engine that reported no usage
	last := turn(export, "third", new(int64(40)), new(0.05))
	other := turn(imported, "imported", new(int64(7)), new(0.01))
	turn(elsewhere, "elsewhere", new(int64(999)), new(9.0))

	t.Run("read alone", func(t *testing.T) {
		task, err := store.Get(ctx, export.ID)
		require.NoError(t, err)
		require.NotNil(t, task.Run)
		assert.Equal(t, last.ID, task.Run.ID)
		assert.Equal(t, "third", task.Run.Text)
		assert.Equal(t, "the whole diff", task.Run.Prompt)
		assert.Equal(t, int64(140), task.SpentTokens)
		assert.InDelta(t, 0.15, task.SpentUSD, 1e-9)
	})

	t.Run("read with its workspace's", func(t *testing.T) {
		tasks, err := store.List(ctx, "w1")
		require.NoError(t, err)
		require.Len(t, tasks, 3)
		assert.Equal(t, last.ID, tasks[0].Run.ID)
		assert.Equal(t, int64(140), tasks[0].SpentTokens)
		assert.Equal(t, other.ID, tasks[1].Run.ID)
		assert.Equal(t, int64(7), tasks[1].SpentTokens)
		assert.Nil(t, tasks[2].Run, "a task that never ran has no turn")
		assert.Zero(t, tasks[2].SpentTokens)
	})

	t.Run("a task that never ran, read alone", func(t *testing.T) {
		task, err := store.Get(ctx, idle.ID)
		require.NoError(t, err)
		assert.Nil(t, task.Run)
		assert.Zero(t, task.SpentUSD)
	})
}

// slowEngine answers every turn after took, whatever happens to its context.
type slowEngine struct {
	took  time.Duration
	mu    sync.Mutex
	turns int
}

func (e *slowEngine) Turn(context.Context, string, agenttasks.Turn) (agenttasks.Outcome, error) {
	e.mu.Lock()
	e.turns++
	e.mu.Unlock()
	time.Sleep(e.took)
	return agenttasks.Outcome{Text: "done"}, nil
}

func (e *slowEngine) Stop(string) {}

// TASK-007: a turn's hour is for the turn. Three turns of one model run at once, so the fourth
// waits for one to end — and that wait used to be taken out of its hour: queued long enough, it
// failed "stopped after 1h0m0s" having never run.
func TestATurnsTimeStartsWhenItHasItsSlotNotWhileItWaitsForOne(t *testing.T) {
	const took, limit = 300 * time.Millisecond, 500 * time.Millisecond

	store, _ := newStore(t)
	engine := &slowEngine{took: took}
	place := &fakePlace{repo: t.TempDir(), worktree: t.TempDir(), another: t.TempDir}
	runner := agenttasks.NewRunner(store, engine, place, &changes{})
	runner.SetTurnLimit(limit)

	// One more than a model runs at once: the last waits a whole turn, then takes its own — 600ms
	// from its start, past the limit counted from there and well within it counted from its slot.
	ids := make([]string, 0, 4)
	for _, title := range []string{"One", "Two", "Three", "Four"} {
		task, err := store.Save(t.Context(), agenttasks.Task{WorkspaceID: "w1", ProjectID: new("p1"), Title: title})
		require.NoError(t, err)
		_, err = runner.Start(t.Context(), agenttasks.StartRequest{TaskID: task.ID, Provider: "claude", Model: "opus"})
		require.NoError(t, err)
		ids = append(ids, task.ID)
	}

	for _, id := range ids {
		var task agenttasks.Task
		require.Eventually(t, func() bool {
			var err error
			task, err = store.Get(t.Context(), id)
			return err == nil && task.Run != nil && task.Run.State != agenttasks.RunQueued && task.Run.State != agenttasks.RunRunning
		}, 10*time.Second, 5*time.Millisecond)
		assert.Equal(t, agenttasks.RunDone, task.Run.State, "%s: %s", task.Title, task.Run.Error)
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	assert.Equal(t, 4, engine.turns)
}

// reviewFirst is a pipeline whose first step cannot begin on a checkout nothing changed.
func reviewFirst() agenttasks.Pipeline {
	return agenttasks.Pipeline{
		Name: "Review what is there",
		Steps: []agenttasks.Step{
			{ID: "review", Kind: agenttasks.StepReview, OnFail: "fix"},
			{ID: "fix", Kind: agenttasks.StepWork},
		},
	}
}

// A start that fails after making its worktree used to leave it behind: on no card, in no run, and
// one more every time the person tried again.
func TestAWorktreeMadeForAStartThatFailedIsRemoved(t *testing.T) {
	t.Run("the one this start made", func(t *testing.T) {
		b := newBench(t)
		pipeline := b.saved(t, reviewFirst())

		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Pipeline: pipeline.ID})

		require.ErrorContains(t, err, "no change to review")
		assert.Len(t, b.place.opened, 1)
		assert.Equal(t, []string{b.place.worktree}, b.place.discarded)

		_, err = b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID})
		require.NoError(t, err, "the task is still there to be started")
	})

	t.Run("never the one the task already worked in", func(t *testing.T) {
		b := newBench(t)
		b.engine.outcome = agenttasks.Outcome{Text: "Added the export.", SessionID: "conv-1"}
		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
		require.NoError(t, err)
		b.settled(t)
		pipeline := b.saved(t, reviewFirst())

		_, err = b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Pipeline: pipeline.ID})

		require.ErrorContains(t, err, "no change to review")
		assert.Empty(t, b.place.discarded, "it holds the task's work")
	})
}

// A pipeline that only reads has no work step to give an account: what it found is its plan, and
// the card used to reach Review with nothing on it.
func TestAPipelineThatOnlyReadsEndsWithWhatItFound(t *testing.T) {
	b := newBench(t)
	pipeline := b.saved(t, agenttasks.Pipeline{
		Name:  "Look into it",
		Steps: []agenttasks.Step{{ID: "report", Kind: agenttasks.StepPlan}},
	})
	b.engine.script = said("The export fails because the writer is closed twice (export.go:40).")

	b.startPipeline(t, pipeline.ID)
	b.finished(t)

	var task agenttasks.Task
	require.Eventually(t, func() bool {
		var err error
		task, err = b.store.Get(t.Context(), b.task.ID)
		return err == nil && task.Status == agenttasks.StatusReview
	}, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, "The export fails because the writer is closed twice (export.go:40).", task.Result)
	assert.Empty(t, b.place.committed, "it wrote nothing")
}

// TASK-012: two attempts by the same engine and model are a race too, and read the same on the
// board and in the comparison unless they are numbered.
func TestContendersOfTheSameEngineAndModelAreToldApart(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: "Added the export."}

	tasks := b.raced(t, []agenttasks.Contender{
		{Provider: "claude", Model: "opus"}, {Provider: "codex"}, {Provider: "claude", Model: "opus"},
	})

	titles := make([]string, 0, len(tasks))
	for _, task := range tasks {
		titles = append(titles, task.Title)
	}
	assert.Equal(t, []string{"Export CSV · claude opus #1", "Export CSV · codex", "Export CSV · claude opus #2"}, titles)
}

// TASK-015: a part's goal is cut to what a task holds. Cut from the end, it lost its last lines —
// which parts the others are doing, the one thing that keeps two agents out of the same files.
func TestAPartIsToldWhatTheOthersAreDoingHoweverLongTheTaskIs(t *testing.T) {
	b := newBench(t)
	b.task.Goal = strings.TrimSpace(strings.Repeat("export every column the grid shows; ", 220)) // ~7 900 bytes of 8 000
	_, err := b.store.Save(t.Context(), b.task)
	require.NoError(t, err)
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}

	_, team := b.teamed(t)
	require.Equal(t, agenttasks.TeamDone, team.State, team.Note)

	first := b.engine.asked()[1].Prompt
	assert.LessOrEqual(t, len(first), 8000)
	assert.True(t, strings.HasPrefix(first, "Do the first."), "its own goal comes whole, and first")
	assert.Contains(t, first, "export every column the grid shows;", "as much of the larger task as fits")
	assert.Contains(t, first, "…")
	assert.True(t, strings.HasSuffix(first, "- Second"), "what gives way is the larger task, not the others' parts")
}

// An engine that cannot be held to a schema answers in prose around its object, and prose has
// braces of its own. Read from the first brace to the last, such an answer was not JSON at all.
func TestAnObjectIsReadAmongProseThatHasBracesOfItsOwn(t *testing.T) {
	fixWithBrace := `{"verdict":"fix","must":[{"file":"a.go","line":1,"text":"close the } the loop opens"}],"should":[],"nit":[]}`

	cases := []struct {
		name    string
		text    string
		verdict string
		read    bool
	}{
		{"the object alone", verdictOK, "ok", true},
		{"in a fence", "Here it is:\n```json\n" + verdictOK + "\n```", "ok", true},
		{"braces in the prose before it", "The handler returns {id, name} today, which is fine.\n\n" + verdictOK, "ok", true},
		{"braces in the prose after it", verdictFix + "\n\nSee func main() { run() } for where it starts.", "fix", true},
		{"a brace nothing closes before it", "The loop `for {` never ends on its own.\n" + verdictOK, "ok", true},
		{"a brace inside one of its strings", fixWithBrace, "fix", true},
		{"a draft and then the answer", "At first I thought " + verdictOK + " but on reading the caller: " + verdictFix, "fix", true},
		{"an object of another shape and then the answer", `{"note":"reading"}` + "\n" + verdictOK, "ok", true},
		{"prose", "Looks good to me!", "", false},
		{"only braces of prose", "I changed func main() { run() } as planned.", "", false},
		{"an object of another shape", `{"signal":"done"}`, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verdict, read := agenttasks.ParseVerdict(tc.text)
			require.Equal(t, tc.read, read)
			assert.Equal(t, tc.verdict, verdict.Verdict)
		})
	}

	t.Run("the string that held a brace is whole", func(t *testing.T) {
		verdict, read := agenttasks.ParseVerdict(fixWithBrace)
		require.True(t, read)
		require.Len(t, verdict.Must, 1)
		assert.Equal(t, "close the } the loop opens", verdict.Must[0].Text)
	})
}

// A reviewer whose answer cannot be read has done the review; only the answer is missing. It is
// asked for once more, in the reviewer's own conversation — and only once.
func TestAVerdictThatCouldNotBeReadIsAskedForOnceMore(t *testing.T) {
	t.Run("and the pipeline goes on with it", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		b.engine.script = said("the plan", "Added the export.", "Looks good to me!", verdictOK)

		b.startPipeline(t, planReview)
		task := b.finished(t)

		assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
		turns := b.engine.asked()
		require.Len(t, turns, 4)
		again := turns[3]
		assert.Equal(t, "conv-c", again.SessionID, "in the conversation that read the change")
		assert.True(t, again.ReadOnly)
		assert.Equal(t, agenttasks.VerdictSchema, again.Schema)
		assert.Contains(t, again.Prompt, "could not be read as a verdict")
		assert.Contains(t, again.Prompt, agenttasks.VerdictShape)
		assert.NotContains(t, again.Prompt, "diff --git", "the conversation already holds the change")
		assert.Equal(t, 1, task.Progress.Attempt, "asking again is not the step failing")
	})

	t.Run("a second answer that cannot be read stops it", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff"
		b.engine.script = said("the plan", "Added the export.", "Looks good to me!", "Still looks good!")

		b.startPipeline(t, planReview)
		task := b.finished(t)

		assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
		assert.Contains(t, task.Progress.Note, "could not be read as a verdict")
		assert.Len(t, b.engine.asked(), 4, "asked again once, never twice")
	})

	t.Run("an engine that keeps no conversation is not asked again", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff"
		b.engine.script = []agenttasks.Outcome{{Text: "the plan"}, {Text: "Added the export."}, {Text: "Looks good to me!"}}

		b.startPipeline(t, planReview)
		task := b.finished(t)

		assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
		assert.Len(t, b.engine.asked(), 3)
	})
}

// TASK-014: a lead has read the repository by the time its plan is refused. It is told why, once,
// in the same conversation — a dependency that is not a part is cheaper to correct than a team to halt.
func TestAPlanThatWasRefusedIsAskedForOnceMore(t *testing.T) {
	tests := []struct{ name, first, told string }{
		{"one that could not be read", "I would start with the model.", "could not be read as a plan"},
		{"one that is not valid", `{"items":[{"id":"a","title":"A","goal":"g","depends_on":["z"]}]}`, `depends on \"z\"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBench(t)
			b.engine.script = []agenttasks.Outcome{{Text: tt.first, SessionID: "lead-1"}, {Text: chainPlan, SessionID: "lead-1"}}
			b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}

			_, team := b.teamed(t)

			require.Equal(t, agenttasks.TeamDone, team.State, team.Note)
			turns := b.engine.asked()
			require.Len(t, turns, 4, "the lead twice and the two parts")
			again := turns[1]
			assert.Equal(t, "lead-1", again.SessionID)
			assert.True(t, again.ReadOnly)
			assert.Contains(t, again.Prompt, strings.ReplaceAll(tt.told, `\"`, `"`))
			assert.Contains(t, again.Prompt, agenttasks.PlanShape)
			assert.NotContains(t, again.Prompt, "Add the export.", "the conversation already holds the task")
		})
	}

	t.Run("and a second refusal halts the team", func(t *testing.T) {
		b := newBench(t)
		b.engine.script = []agenttasks.Outcome{
			{Text: "I would start with the model.", SessionID: "lead-1"},
			{Text: "As I said, the model.", SessionID: "lead-1"},
		}

		_, team := b.teamed(t)

		assert.Equal(t, agenttasks.TeamHalted, team.State)
		assert.Contains(t, team.Note, "could not be read as a plan")
		assert.Len(t, b.engine.asked(), 2)
		assert.Empty(t, b.place.opened)
	})
}

// TASK-013: the judge has read every attempt by the time its ranking cannot be read.
func TestARankingThatCouldNotBeReadIsAskedForOnceMore(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: "done"}
	tasks := b.raced(t, twoContenders)

	b.engine.script = []agenttasks.Outcome{
		{Text: "They are both fine, though B is smaller.", SessionID: "judge-1"},
		{Text: `{"ranking":[{"id":"B","rank":1,"reason":"Smaller."},{"id":"A","rank":2,"reason":"Larger."}],"summary":"B."}`},
	}
	comparison, err := b.runner.Compare(t.Context(), tasks[0].GroupID)
	require.NoError(t, err)

	assert.Empty(t, comparison.JudgeNote)
	assert.Equal(t, tasks[1].ID, comparison.Winner)
	turns := b.engine.asked()
	require.Len(t, turns, 4, "the two contenders and the judge twice")
	first, again := turns[2], turns[3]
	assert.Contains(t, first.Prompt, agenttasks.JudgeShape, "an engine with no schema is shown the shape")
	assert.Equal(t, "judge-1", again.SessionID)
	assert.True(t, again.ReadOnly)
	assert.Contains(t, again.Prompt, "could not be read as a ranking")
	assert.NotContains(t, again.Prompt, "===== Attempt A =====")
}
