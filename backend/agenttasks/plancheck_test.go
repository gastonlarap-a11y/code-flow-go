package agenttasks_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
)

// TASK-042: a review step that sends back to a plan checks that plan — before the person is asked
// to approve it and before anything is built on it — and what it requires is the plan's to answer.

const (
	planCheckFix = `{"verdict":"fix","must":[{"file":"docs/questions.md","line":59,"text":"the plan says the states are documented nowhere; this line lists them"}],"should":[],"nit":[]}`
	planCheckOK  = `{"verdict":"ok","must":[],"should":[{"file":"docs/questions.md","line":3,"text":"say which test covers step 2"}],"nit":[]}`
	stillMissing = "the plan says the states are documented nowhere; this line lists them"
)

// checkedPlan is a plan, its check, the work and the review of the work.
func checkedPlan(checkRetries int) agenttasks.Pipeline {
	return agenttasks.Pipeline{Name: "Checked plan", Steps: []agenttasks.Step{
		{ID: "plan", Kind: agenttasks.StepPlan, Role: "architect"},
		{ID: "check", Kind: agenttasks.StepReview, Role: "reviewer", OnFail: "plan", Retries: checkRetries},
		{ID: "implement", Kind: agenttasks.StepWork, Role: "developer"},
		{ID: "review", Kind: agenttasks.StepReview, Role: "reviewer", OnFail: "implement", Retries: 2},
	}}
}

func (b *bench) withCheckedPlan(t *testing.T, checkRetries int) string {
	t.Helper()
	b.place.diff = "diff --git a/export.go b/export.go"
	saved, err := b.store.SavePipeline(t.Context(), "w1", checkedPlan(checkRetries))
	require.NoError(t, err)
	return saved.ID
}

func TestACheckOfAPlanReadsThePlanAndSendsItBackToBeWrittenAgain(t *testing.T) {
	b := newBench(t)
	id := b.withCheckedPlan(t, 2)
	b.engine.script = said("1. map the states by hand", planCheckFix, "1. map the states as docs/questions.md:59 lists them",
		planCheckOK, "Mapped the states.", verdictOK)

	b.startPipeline(t, id)
	task := b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 6, "the plan, its check, the plan again, its check again, the work, its review")

	check := turns[1]
	assert.True(t, check.ReadOnly)
	assert.Equal(t, agenttasks.VerdictSchema, check.Schema)
	assert.Contains(t, check.Prompt, "Check the plan below")
	assert.Contains(t, check.Prompt, "Plan:\n1. map the states by hand", "it is handed the plan: there is no change yet")
	assert.NotContains(t, check.Prompt, "Change:")
	assert.Empty(t, check.SessionID, "it has not read the plan's author's conversation")

	again := turns[2]
	assert.True(t, again.ReadOnly, "the plan step, not the work")
	assert.Equal(t, "conv-a", again.SessionID, "in the conversation that wrote the plan")
	assert.Contains(t, again.Prompt, stillMissing)
	assert.Contains(t, again.Prompt, "complete plan")

	second := turns[3]
	assert.Equal(t, "conv-b", second.SessionID, "the check goes on in its own conversation")
	assert.Contains(t, second.Prompt, "another round of your check")
	assert.Contains(t, second.Prompt, stillMissing, "it is reminded what it required")
	assert.Contains(t, second.Prompt, "Plan:\n1. map the states as docs/questions.md:59 lists them")

	assert.Contains(t, turns[4].Prompt, "1. map the states as docs/questions.md:59 lists them", "the work is handed the plan that passed")
	assert.Contains(t, turns[5].Prompt, "Change:", "a review of the work reads the change, as it always did")

	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	require.NotNil(t, task.Progress.Review)
	assert.Equal(t, 1, task.Progress.Review.Should, "the card's tally is the review of the change")
	assert.NotContains(t, task.Result, "say which test covers step 2", "what the check noted is about the plan, not the result")
	assert.Contains(t, task.Result, "name the constant")
}

func TestAPlanToApproveWaitsUntilItsCheckHasPassedIt(t *testing.T) {
	b := newBench(t)
	id := b.withCheckedPlan(t, 2)
	b.engine.script = said("1. map the states by hand", planCheckFix, "1. map the states as listed", planCheckOK)

	task := b.startApproving(t, id)

	require.Len(t, b.engine.asked(), 4, "nobody is asked to approve a plan its check has not passed")
	assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Equal(t, agenttasks.AwaitingPlan, task.Progress.Awaiting)
	assert.Equal(t, "plan", task.Progress.Step, "what waits is the plan: asking for changes goes to its author")
	assert.Equal(t, 1, task.Progress.StepIndex)
	assert.Nil(t, task.Progress.Review, "nothing was built, so there is no review of a change to tally")
	assert.Empty(t, b.place.committed)

	// Approved, it goes on after the check — which is not asked again — with the plan that passed.
	b.engine.script = said("Mapped the states.", verdictOK)
	task = b.resumed(t, agenttasks.StartRequest{Approve: true}, 6)

	work := b.engine.asked()[4]
	assert.False(t, work.ReadOnly, "the step after the plan and its check")
	assert.Contains(t, work.Prompt, "1. map the states as listed")
	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
}

func TestAPlanChangedOnRequestIsCheckedAgainBeforeItWaitsAgain(t *testing.T) {
	b := newBench(t)
	id := b.withCheckedPlan(t, 2)
	b.engine.script = said("1. map the states", planCheckOK)
	b.startApproving(t, id)

	b.engine.script = said("1. map the states\n2. add the test", planCheckOK)
	task := b.resumed(t, agenttasks.StartRequest{Message: "Add a test to the plan."}, 4)

	turns := b.engine.asked()
	assert.Contains(t, turns[2].Prompt, "Add a test to the plan.")
	assert.Contains(t, turns[3].Prompt, "Plan:\n1. map the states\n2. add the test", "the check reads the plan that replaced it")
	assert.Equal(t, agenttasks.AwaitingPlan, task.Progress.Awaiting)
	assert.Equal(t, "plan", task.Progress.Step)
}

// A check and an author that do not agree are two agents: where the person decides on the plan,
// the plan reaches them with what its check still requires, and where nobody does it is a halt.
func TestAPlanItsCheckDoesNotPassIsThePersonsToDecideWhenTheyApproveIt(t *testing.T) {
	cases := map[string]struct {
		retries int
		script  []agenttasks.Outcome
		turns   int
		halt    string
	}{
		"the same requirement twice": {
			retries: 3, turns: 4, halt: "required the same fixes twice",
			script: said("1. by hand", planCheckFix, "1. still by hand", planCheckFix),
		},
		"no attempts left": {
			retries: 0, turns: 2, halt: "did not pass after 1 attempts",
			script: said("1. by hand", planCheckFix),
		},
	}
	for name, test := range cases {
		t.Run(name+", approving", func(t *testing.T) {
			b := newBench(t)
			id := b.withCheckedPlan(t, test.retries)
			b.engine.script = test.script

			task := b.startApproving(t, id)

			require.Len(t, b.engine.asked(), test.turns)
			assert.Equal(t, agenttasks.AwaitingPlan, task.Progress.Awaiting)
			assert.Equal(t, "plan", task.Progress.Step)
			assert.Contains(t, task.Progress.Note, "approve it")
			assert.Contains(t, task.Progress.Note, `Step "check" checked it and still requires`)
			assert.Contains(t, task.Progress.Note, stillMissing)

			// Their approval stands over the check's objection.
			b.engine.script = said("Mapped the states.", verdictOK)
			task = b.resumed(t, agenttasks.StartRequest{Approve: true}, test.turns+2)
			assert.False(t, b.engine.asked()[test.turns].ReadOnly, "the work, not the check again")
			assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
		})
		t.Run(name+", nobody approving", func(t *testing.T) {
			b := newBench(t)
			id := b.withCheckedPlan(t, test.retries)
			b.engine.script = test.script

			b.startPipeline(t, id)
			task := b.finished(t)

			require.Len(t, b.engine.asked(), test.turns)
			assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
			assert.Equal(t, "check", task.Progress.Step)
			assert.Empty(t, task.Progress.Awaiting)
			assert.Contains(t, task.Progress.Note, test.halt)
			assert.Empty(t, b.place.committed, "nothing is built on a plan that did not pass")
		})
	}
}

// A plan with a check and nothing after them is a report that is verified: there is nothing to
// hold back, so nothing waits to be approved.
func TestACheckedPlanWithNothingAfterItEndsWithThePlan(t *testing.T) {
	b := newBench(t)
	saved, err := b.store.SavePipeline(t.Context(), "w1", agenttasks.Pipeline{Name: "Verified report", Steps: []agenttasks.Step{
		{ID: "report", Kind: agenttasks.StepPlan, Role: "architect", Prompt: "Report what the export does."},
		{ID: "check", Kind: agenttasks.StepReview, Role: "reviewer", OnFail: "report", Retries: 1},
	}})
	require.NoError(t, err)
	b.engine.script = said("It writes the header twice (export.go:40).", planCheckOK)

	task := b.startApproving(t, saved.ID)

	turns := b.engine.asked()
	require.Len(t, turns, 2)
	assert.Contains(t, turns[1].Prompt, "instead of an implementation plan:\nReport what the export does.",
		"the check is told what the step was asked for, so that it does not judge a report as a plan")
	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	assert.Equal(t, agenttasks.StatusReview, task.Status)
	assert.Equal(t, "It writes the header twice (export.go:40).", task.Result)
}

func TestACheckOfAPlanComesRightAfterThePlanItChecks(t *testing.T) {
	store, _ := newStore(t)
	step := func(id string, kind agenttasks.StepKind, onFail string) agenttasks.Step {
		return agenttasks.Step{ID: id, Kind: kind, OnFail: onFail}
	}
	cases := map[string]struct {
		steps []agenttasks.Step
		want  string
	}{
		"two checks of one plan": {steps: []agenttasks.Step{
			step("plan", agenttasks.StepPlan, ""), step("check", agenttasks.StepReview, "plan"), step("security", agenttasks.StepReview, "plan"),
			step("implement", agenttasks.StepWork, ""),
		}},
		"work between the plan and its check": {want: "comes right after it", steps: []agenttasks.Step{
			step("plan", agenttasks.StepPlan, ""), step("implement", agenttasks.StepWork, ""), step("check", agenttasks.StepReview, "plan"),
		}},
		"a check before its plan": {want: "comes right after it", steps: []agenttasks.Step{
			step("check", agenttasks.StepReview, "plan"), step("plan", agenttasks.StepPlan, ""),
		}},
		"another plan between them": {want: "comes right after it", steps: []agenttasks.Step{
			step("plan", agenttasks.StepPlan, ""), step("diagnose", agenttasks.StepPlan, ""), step("check", agenttasks.StepReview, "plan"),
		}},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := store.SavePipeline(t.Context(), "w1", agenttasks.Pipeline{Name: "Checked", Steps: test.steps})
			if test.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.want)
		})
	}
}

// TASK-041: what the person said is kept with the turn it began, and with no other.
func TestWhatThePersonSaidIsKeptWithTheTurnItBegan(t *testing.T) {
	b := newBench(t)
	id := b.withCheckedPlan(t, 2)
	b.engine.script = said("1. map the states", planCheckOK)
	b.startApproving(t, id)
	b.engine.script = said("1. map the states\n2. add the test", planCheckOK)
	b.resumed(t, agenttasks.StartRequest{Message: "  Add a test to the plan.  "}, 4)
	b.engine.script = said("Mapped the states.", verdictOK)
	b.resumed(t, agenttasks.StartRequest{Approve: true}, 6)

	runs, err := b.store.Runs(t.Context(), b.task.ID)
	require.NoError(t, err)
	require.Len(t, runs, 6)
	said := make([]string, 0, len(runs))
	for _, run := range runs {
		said = append(said, run.Message)
	}
	assert.Equal(t, []string{"", "", "Add a test to the plan.", "", "", ""}, said,
		"the plan written again on request, and neither the check that followed it nor the work an approval began")
}

func TestWhatThePersonSaidOnASingleTurnIsKeptWithIt(t *testing.T) {
	b := newBench(t)
	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
	require.NoError(t, err)
	b.settled(t)
	_, err = b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Message: "Use CSV."})
	require.NoError(t, err)
	b.settled(t)

	runs, err := b.store.Runs(t.Context(), b.task.ID)
	require.NoError(t, err)
	require.Len(t, runs, 2)
	assert.Empty(t, runs[0].Message, "the first turn is the task and nothing the person added")
	assert.Equal(t, "Use CSV.", runs[1].Message)
}
