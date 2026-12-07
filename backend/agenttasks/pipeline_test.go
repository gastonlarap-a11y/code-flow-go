package agenttasks_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
)

const (
	planReview = "plan-implement-review"
	repair     = "implement-verify-repair"

	verdictOK  = `{"verdict":"ok","must":[],"should":[{"file":"export.go","line":12,"text":"name the constant"}],"nit":[]}`
	verdictFix = `{"verdict":"fix","must":[{"file":"export.go","line":40,"text":"the header row is written twice"}],"should":[],"nit":[]}`
)

// finished waits until the task's pipeline is no longer running, and answers the task.
func (b *bench) finished(t *testing.T) agenttasks.Task {
	t.Helper()
	var task agenttasks.Task
	require.Eventually(t, func() bool {
		last, ok := b.events.last()
		if !ok || last.Progress == nil || last.Progress.State == agenttasks.ProgressRunning ||
			last.Progress.State == agenttasks.ProgressPaused {
			return false
		}
		task = last
		return true
	}, 5*time.Second, 5*time.Millisecond)
	// Its last announcement comes a moment before its goroutine lets the task go: a test that
	// goes on with it at once is not to be refused as busy.
	require.Eventually(t, func() bool { return !b.runner.Busy(b.task.ID) }, 5*time.Second, 5*time.Millisecond)
	return task
}

func (b *bench) startPipeline(t *testing.T, id string) {
	t.Helper()
	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Pipeline: id})
	require.NoError(t, err)
}

func said(texts ...string) []agenttasks.Outcome {
	out := make([]agenttasks.Outcome, 0, len(texts))
	for i, text := range texts {
		out = append(out, agenttasks.Outcome{Text: text, SessionID: "conv-" + string(rune('a'+i))})
	}
	return out
}

func TestAPipelinePlansImplementsAndIsReviewed(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go"
	b.engine.script = said("1. touch export.go", "Added the export.", verdictOK)

	b.startPipeline(t, planReview)
	task := b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 3)

	plan, work, review := turns[0], turns[1], turns[2]
	assert.True(t, plan.ReadOnly, "a plan step only reads")
	assert.Contains(t, plan.SystemPrompt, "You are the architect")
	assert.Empty(t, plan.Schema)

	assert.False(t, work.ReadOnly)
	assert.Contains(t, work.Prompt, "Add the export.")
	assert.Contains(t, work.Prompt, "1. touch export.go", "the plan is handed to the step that writes")
	assert.Contains(t, work.SystemPrompt, "You are the developer")

	assert.True(t, review.ReadOnly, "a review step only reads")
	assert.Equal(t, agenttasks.VerdictSchema, review.Schema)
	assert.Contains(t, review.Prompt, "diff --git a/export.go")
	for _, turn := range turns {
		assert.Equal(t, b.place.worktree, turn.WorkDir, "every step works in the task's one worktree")
	}
	assert.Len(t, b.place.opened, 1)

	assert.Equal(t, agenttasks.StatusReview, task.Status)
	assert.Contains(t, task.Result, "Added the export.")
	assert.Contains(t, task.Result, "export.go:12 — name the constant", "what the reviewer noted without requiring")
	assert.Equal(t, planReview, task.Pipeline)
	require.NotNil(t, task.Progress)
	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	assert.Equal(t, 3, task.Progress.Dispatches)

	runs, err := b.store.Runs(t.Context(), task.ID)
	require.NoError(t, err)
	require.Len(t, runs, 3)
	assert.Equal(t, []string{"plan", "implement", "review"}, []string{runs[0].Step, runs[1].Step, runs[2].Step})
	assert.Equal(t, "base000", runs[2].Base)
}

func TestAFailedCheckSendsTheWorkBackToBeRepaired(t *testing.T) {
	b := newBench(t)
	b.place.checks = []agenttasks.Check{
		{Command: "go test ./...", Passed: false, Output: "FAIL export_test.go:9"},
		{Command: "go test ./...", Passed: true},
	}
	b.engine.script = said("Added the export.", "Fixed the test.")

	b.startPipeline(t, repair)
	task := b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 2)
	assert.Contains(t, turns[1].Prompt, "FAIL export_test.go:9")
	assert.Contains(t, turns[1].Prompt, "$ go test ./...")
	assert.Equal(t, "conv-a", turns[1].SessionID, "the repair goes on in the conversation that wrote the change")

	assert.Equal(t, agenttasks.StatusReview, task.Status)
	assert.Equal(t, "Fixed the test.", task.Result)
	assert.Len(t, b.place.committed, 2, "each work step's changes are committed")
}

func TestACheckThatKeepsFailingStopsThePipelineAndAsksThePerson(t *testing.T) {
	b := newBench(t)
	b.place.checks = []agenttasks.Check{{Command: "make test", Passed: false, Output: "FAIL"}}
	b.engine.outcome = agenttasks.Outcome{Text: "tried"}

	b.startPipeline(t, repair)
	task := b.finished(t)

	assert.Len(t, b.engine.asked(), 4, "the first attempt and its three retries")
	assert.Equal(t, agenttasks.StatusActive, task.Status, "it waits on the person, where it was")
	assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Contains(t, task.Progress.Note, "did not pass after 4 attempts")
}

func TestAReviewThatRequiresFixesSendsTheWorkBack(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff"
	b.engine.script = said("the plan", "Added the export.", verdictFix, "Wrote the header once.", verdictOK)

	b.startPipeline(t, planReview)
	task := b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 5)
	assert.Contains(t, turns[3].Prompt, "export.go:40 — the header row is written twice")
	assert.Equal(t, "conv-b", turns[3].SessionID, "the developer's own conversation")
	assert.Equal(t, "conv-c", turns[4].SessionID, "and the reviewer's")
	assert.Equal(t, agenttasks.StatusReview, task.Status)
	assert.Contains(t, task.Result, "Wrote the header once.")
}

func TestAReviewerAndADeveloperWhoWillNotAgreeAreStopped(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff"
	b.engine.script = said("the plan", "Added the export.", verdictFix, "I disagree.", verdictFix)

	b.startPipeline(t, planReview)
	task := b.finished(t)

	assert.Len(t, b.engine.asked(), 5, "no third round")
	assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Contains(t, task.Progress.Note, "the same fixes twice")
	assert.Equal(t, agenttasks.StatusActive, task.Status)
}

func TestAnAnswerThatIsNoVerdictStopsThePipeline(t *testing.T) {
	tests := []struct{ name, answer, note string }{
		{"prose", "Looks good to me!", "could not be read as a verdict"},
		{"an unknown verdict", `{"verdict":"maybe","must":[]}`, "could not be read as a verdict"},
		{"fix with nothing to fix", `{"verdict":"fix","must":[],"should":[],"nit":[]}`, "without saying what"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBench(t)
			b.place.diff = "diff"
			b.engine.script = said("the plan", "Added the export.", tt.answer)

			b.startPipeline(t, planReview)
			task := b.finished(t)

			assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
			assert.Contains(t, task.Progress.Note, tt.note)
		})
	}
}

func TestAVerdictWrappedInProseIsStillRead(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff"
	b.engine.script = said("the plan", "Added the export.", "Here is my verdict:\n```json\n"+verdictOK+"\n```")

	b.startPipeline(t, planReview)

	assert.Equal(t, agenttasks.ProgressDone, b.finished(t).Progress.State)
}

func TestWorkThatChangedNothingIsNotReviewed(t *testing.T) {
	b := newBench(t)
	b.engine.script = said("the plan", "Nothing to do.")

	b.startPipeline(t, planReview)
	task := b.finished(t)

	assert.Len(t, b.engine.asked(), 2, "no reviewer's turn is spent on an empty change")
	assert.Contains(t, task.Progress.Note, "no change to review")
	assert.Contains(t, task.Progress.Note, "Nothing to do.", "with what the work said of itself: why is the next question")
}

func TestAStepThatFailsStopsThePipelineAndItResumesThere(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff"
	b.engine.script = said("the plan")
	b.engine.err = errors.New("usage limit reached")

	b.startPipeline(t, planReview)
	task := b.finished(t)

	require.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Equal(t, "implement", task.Progress.Step)
	assert.Contains(t, task.Progress.Note, "usage limit reached")

	// Started again with no pipeline named, it goes on at the step it stopped at.
	b.engine.err = nil
	b.engine.script = said("Added the export.", verdictOK)
	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(b.engine.asked()) == 4 }, 5*time.Second, 5*time.Millisecond)
	task = b.finished(t)

	turns := b.engine.asked()
	assert.True(t, turns[0].ReadOnly)
	assert.False(t, turns[2].ReadOnly, "the step that failed, not the plan again")
	assert.Contains(t, turns[2].Prompt, "Continue with the task")
	assert.Len(t, b.place.opened, 1, "in the worktree it already had")
	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	assert.Equal(t, agenttasks.StatusReview, task.Status)
}

func TestAWorkspaceAgentTakesTheRoleItIsNamedFor(t *testing.T) {
	b := newBench(t)
	b.place.roles = map[string]agenttasks.Role{
		"developer": {ID: "developer", Prompt: "You write Go for this team.", Provider: "codex", Model: "gpt-x"},
	}
	b.engine.script = said("Added the export.")

	b.startPipeline(t, repair)
	b.finished(t)

	turn := b.engine.asked()[0]
	assert.Contains(t, turn.SystemPrompt, "You write Go for this team.")
	assert.NotContains(t, turn.SystemPrompt, "You are the developer.")
	assert.Equal(t, "codex", turn.Provider)
	assert.Equal(t, "gpt-x", turn.Model)
}

func TestAnUnknownPipelineIsRefusedBeforeAnythingStarts(t *testing.T) {
	b := newBench(t)

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Pipeline: "nope"})

	require.ErrorIs(t, err, agenttasks.ErrUnknownPipeline)
	assert.Empty(t, b.place.opened)
	assert.Empty(t, b.engine.asked())
}

func TestOneTurnAfterAPipelineLeavesNoPipelineBehind(t *testing.T) {
	b := newBench(t)
	b.engine.script = said("Added the export.")
	b.startPipeline(t, repair)
	b.finished(t)

	b.engine.outcome = agenttasks.Outcome{Text: "renamed"}
	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Message: "Rename it."})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(b.engine.asked()) == 2 }, 5*time.Second, 5*time.Millisecond)
	task := b.settled(t)

	assert.Empty(t, task.Pipeline)
	assert.Nil(t, task.Progress)
}

func TestTheBuiltInPipelinesAreValidAndTheirRolesExist(t *testing.T) {
	roles := make(map[string]bool)
	for _, role := range agenttasks.Roles() {
		roles[role.ID] = true
		assert.NotEmpty(t, role.Prompt, role.ID)
	}
	for _, pipeline := range agenttasks.Pipelines() {
		require.NotEmpty(t, pipeline.Steps, pipeline.ID)
		for _, step := range pipeline.Steps {
			assert.True(t, roles[step.Role], "%s: step %s names role %q", pipeline.ID, step.ID, step.Role)
		}
	}
}
