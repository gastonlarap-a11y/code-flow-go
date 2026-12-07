package agenttasks_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
)

// TASK-028: a run started to have its plan approved stops once the plan is written, with nothing
// built on it, and what the person then says decides what happens.

func (b *bench) startApproving(t *testing.T, id string) agenttasks.Task {
	t.Helper()
	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Pipeline: id, ApprovePlan: true})
	require.NoError(t, err)
	return b.finished(t)
}

// resumed starts the halted task again and waits for the turns that follow to have been taken.
func (b *bench) resumed(t *testing.T, request agenttasks.StartRequest, turns int) agenttasks.Task {
	t.Helper()
	request.TaskID = b.task.ID
	_, err := b.runner.Start(t.Context(), request)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(b.engine.asked()) == turns }, 5*time.Second, 5*time.Millisecond)
	return b.finished(t)
}

func TestAPlanToApproveStopsThePipelineBeforeAnythingIsBuilt(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff"
	b.engine.script = said("1. touch export.go")

	task := b.startApproving(t, planReview)

	require.Len(t, b.engine.asked(), 1, "the plan and nothing after it")
	require.NotNil(t, task.Progress)
	assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Equal(t, "plan", task.Progress.Step)
	assert.Equal(t, agenttasks.AwaitingPlan, task.Progress.Awaiting)
	assert.True(t, task.Progress.ApprovePlan)
	assert.Equal(t, 1, task.Progress.Attempt, "waiting is not failing: no attempt is spent")
	assert.Contains(t, task.Progress.Note, "approve it")
	assert.Empty(t, b.place.committed)
}

func TestAnApprovedPlanIsBuiltAsItStands(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff"
	b.engine.script = said("1. touch export.go")
	b.startApproving(t, planReview)

	b.engine.script = said("Added the export.", verdictOK)
	task := b.resumed(t, agenttasks.StartRequest{Approve: true}, 3)

	turns := b.engine.asked()
	work := turns[1]
	assert.False(t, work.ReadOnly, "the step after the plan, not the plan again")
	assert.Contains(t, work.Prompt, "1. touch export.go", "it is handed the plan that was approved")
	assert.Contains(t, work.Prompt, "Add the export.")
	assert.NotContains(t, work.Prompt, "Continue with the task", "it never started: it is told what a first turn is")
	assert.Empty(t, work.SessionID)

	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	assert.Empty(t, task.Progress.Awaiting)
	assert.Equal(t, agenttasks.StatusReview, task.Status)
}

// TASK-022, TASK-028: whoever waits for the plan is there to answer what it cannot decide, so a
// plan to approve may ask though its pipeline — a built-in one here — never says a step may.
func TestAPlanToApproveMayAskThoughItsPipelineDoesNotSaySo(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff"
	b.engine.script = said(askTwo)

	task := b.startApproving(t, planReview)

	require.Len(t, b.engine.asked(), 1)
	assert.Contains(t, b.engine.asked()[0].Prompt, agenttasks.AskShape)
	assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Empty(t, task.Progress.Awaiting, "a question is not a plan: there is nothing to approve yet")
	assert.Equal(t, 1, task.Progress.Asks)
	require.Len(t, task.Progress.Questions, 2)

	// Answered, it writes the plan — which is then the person's to approve, with nothing left to answer.
	b.engine.script = said("1. write export.go as CSV")
	task = b.resumed(t, agenttasks.StartRequest{Message: "CSV. Admins only."}, 2)

	assert.Equal(t, agenttasks.AwaitingPlan, task.Progress.Awaiting)
	assert.Empty(t, task.Progress.Questions)
	assert.Empty(t, b.place.committed)

	// The same pipeline with nobody waiting for its plan decides by itself, as it always did.
	alone := newBench(t)
	alone.place.diff = "diff"
	alone.engine.script = said("1. touch export.go", "Added the export.", verdictOK)
	alone.startPipeline(t, planReview)
	alone.finished(t)
	assert.NotContains(t, alone.engine.asked()[0].Prompt, agenttasks.AskShape)
}

func TestAPlanAskedToChangeIsWrittenAgainAndWaitsAgain(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff"
	b.engine.script = said("1. touch export.go")
	b.startApproving(t, planReview)

	b.engine.script = said("1. touch export.go\n2. add its test")
	task := b.resumed(t, agenttasks.StartRequest{Message: "Add a test to the plan."}, 2)

	again := b.engine.asked()[1]
	assert.True(t, again.ReadOnly, "the plan step again")
	assert.Equal(t, "conv-a", again.SessionID, "in the conversation that wrote the plan")
	assert.Contains(t, again.Prompt, "Add a test to the plan.")
	assert.Contains(t, again.Prompt, "complete plan")

	assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Equal(t, agenttasks.AwaitingPlan, task.Progress.Awaiting, "the changed plan is the person's to approve too")

	// And the plan that is built is the one that replaced it.
	b.engine.script = said("Added both.", verdictOK)
	b.resumed(t, agenttasks.StartRequest{Approve: true}, 4)
	assert.Contains(t, b.engine.asked()[2].Prompt, "2. add its test")
}

func TestAPipelineRunsThroughWhenNobodyAskedToApproveItsPlan(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff"
	b.engine.script = said("the plan", "Added the export.", verdictOK)

	b.startPipeline(t, planReview)
	task := b.finished(t)

	assert.Len(t, b.engine.asked(), 3)
	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	assert.False(t, task.Progress.ApprovePlan)
}

func TestApprovingMeansNothingToARunThatDoesNotWaitForIt(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff"
	b.engine.script = said("the plan")
	b.engine.failAt = map[int]error{1: assert.AnError}
	b.startPipeline(t, planReview)
	halted := b.finished(t)
	require.Equal(t, "implement", halted.Progress.Step)

	b.engine.failAt = nil
	b.engine.script = said("Added the export.", verdictOK)
	b.resumed(t, agenttasks.StartRequest{Approve: true}, 4)

	assert.Contains(t, b.engine.asked()[2].Prompt, "Continue with the task", "the step it stopped at, not the one after")
}

func TestOneTurnWithAPlanToApproveIsThePlanAndTheWork(t *testing.T) {
	b := newBench(t)
	b.engine.script = said("1. touch export.go")

	task := b.startApproving(t, agenttasks.PlanThenImplement)
	require.Equal(t, agenttasks.AwaitingPlan, task.Progress.Awaiting)

	b.engine.script = said("Added the export.")
	task = b.resumed(t, agenttasks.StartRequest{Approve: true}, 2)

	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	assert.Equal(t, "Added the export.", task.Result)
}
