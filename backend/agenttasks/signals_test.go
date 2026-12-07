package agenttasks_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
)

const (
	askTwo     = `{"signal":"ask","questions":[{"question":"CSV or XLSX?","options":["CSV","XLSX"],"recommended":"CSV: nothing else reads XLSX"},{"question":"Who may export?","options":[],"recommended":""}]}`
	objection  = `{"signal":"object","claim":"the plan calls Exporter.Stream, which does not exist","evidence":"export.go:12 declares only Exporter.Write"}`
	noEvidence = `{"signal":"object","claim":"the plan is wrong","evidence":"  "}`
)

// talking is a pipeline whose plan may ask and whose work may object to the plan.
func talking(name string) agenttasks.Pipeline {
	return agenttasks.Pipeline{
		Name: name, MaxMinutes: 60,
		Steps: []agenttasks.Step{
			{ID: "plan", Kind: agenttasks.StepPlan, Role: "architect", Ask: true},
			{ID: "write", Kind: agenttasks.StepWork, Role: "developer", Retries: 1, ObjectTo: "plan"},
		},
	}
}

func (b *bench) startOwn(t *testing.T, pipeline agenttasks.Pipeline) {
	t.Helper()
	own, err := b.store.SavePipeline(t.Context(), "w1", pipeline)
	require.NoError(t, err)
	b.startPipeline(t, own.ID)
}

// resume starts the halted task again with what the person wrote, and waits for turn number turns.
func (b *bench) resume(t *testing.T, message string, turns int) agenttasks.Task {
	t.Helper()
	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Message: message})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(b.engine.asked()) == turns }, 5*time.Second, 5*time.Millisecond)
	return b.finished(t)
}

// The shapes a step is shown are the ones its answer is read with: an example that the reader
// refused would be an instruction nobody can follow.
func TestTheSignalsAStepIsShownAreTheOnesThatAreRead(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		signal string
		ok     bool
	}{
		{"the question it is shown", agenttasks.AskShape, agenttasks.SignalAsk, true},
		{"the objection it is shown", agenttasks.ObjectShape, agenttasks.SignalObject, true},
		{"a question in a fence, with a word before it", "Here:\n```json\n" + askTwo + "\n```", agenttasks.SignalAsk, true},
		{"an objection with no evidence is still one, to be refused", noEvidence, agenttasks.SignalObject, true},
		{"questions with nothing asked", `{"signal":"ask","questions":[{"question":"  "}]}`, "", false},
		{"an objection with no claim", `{"signal":"object","claim":"","evidence":"x"}`, "", false},
		{"another signal", `{"signal":"done"}`, "", false},
		{"a verdict", verdictOK, "", false},
		{"prose", "Added the export in export.go.", "", false},
		{"prose with braces", "I changed func main() { run() } as planned.", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			signal, ok := agenttasks.ParseSignal(tc.text)
			require.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.signal, signal.Signal)
		})
	}
}

// TASK-022: a step that may ask stops the pipeline with its questions, and what the person answers
// goes to the same step, in the same conversation.
func TestAStepThatMayAskStopsForThePersonAndGoesOnWithTheAnswer(t *testing.T) {
	b := newBench(t)
	b.engine.script = said(askTwo)

	b.startOwn(t, talking("Talking"))
	task := b.finished(t)

	require.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Equal(t, "plan", task.Progress.Step)
	assert.Equal(t, 1, task.Progress.Asks)
	assert.Equal(t, agenttasks.StatusActive, task.Status, "the board's «needs you»")
	for _, said := range []string{"1. CSV or XLSX?", "- CSV", "- XLSX", "Recommended: CSV: nothing else reads XLSX", "2. Who may export?"} {
		assert.Contains(t, task.Progress.Note, said)
	}
	// TASK-041: and as they were asked, for the person to answer by choosing — a question with no
	// choices keeps a list, which the renderer maps over.
	assert.Equal(t, []agenttasks.Question{
		{Question: "CSV or XLSX?", Options: []string{"CSV", "XLSX"}, Recommended: "CSV: nothing else reads XLSX"},
		{Question: "Who may export?", Options: []string{}, Recommended: ""},
	}, task.Progress.Questions)
	require.NoError(t, jsonwire.AssertNoNilSlices(task))
	first := b.engine.asked()[0]
	assert.True(t, strings.HasSuffix(first.Prompt, "Otherwise answer as usual."))
	assert.Contains(t, first.Prompt, agenttasks.AskShape)
	assert.NotContains(t, first.Prompt, agenttasks.ObjectShape, "the plan may ask, not object")

	b.engine.script = []agenttasks.Outcome{{Text: "1. write export.go as CSV", SessionID: "conv-a"}, {Text: "Added the export."}}
	task = b.resume(t, "CSV. Admins only.", 3)

	turns := b.engine.asked()
	assert.Equal(t, "conv-a", turns[1].SessionID, "the conversation that asked is the one that is answered")
	assert.True(t, strings.HasPrefix(turns[1].Prompt, "CSV. Admins only."))
	assert.Contains(t, turns[1].Prompt, "complete plan")
	assert.Contains(t, turns[2].Prompt, "1. write export.go as CSV", "the plan made with the answer is the one that is followed")
	assert.Contains(t, turns[2].Prompt, agenttasks.ObjectShape)
	assert.NotContains(t, turns[2].Prompt, agenttasks.AskShape)
	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	assert.Empty(t, task.Progress.Questions, "answered: nothing is left to choose")
	require.NoError(t, jsonwire.AssertNoNilSlices(task))
	assert.Len(t, b.place.committed, 1, "a question commits nothing; the work does")
}

// The rounds are counted across the halts each question is: past them the step is no longer
// offered the question, and one that asks anyway is not answered with another turn.
func TestAStepStopsBeingOfferedQuestionsAfterItsRounds(t *testing.T) {
	b := newBench(t)
	b.engine.script = said(askTwo)
	b.startOwn(t, talking("Talking"))
	task := b.finished(t)

	for round := 2; round <= agenttasks.MaxAsks; round++ {
		b.engine.script = said(askTwo)
		task = b.resume(t, "Decide.", round)
		require.Equal(t, round, task.Progress.Asks)
	}

	b.engine.script = said(askTwo)
	task = b.resume(t, "Decide.", agenttasks.MaxAsks+1)

	last := b.engine.asked()[agenttasks.MaxAsks]
	assert.NotContains(t, last.Prompt, agenttasks.AskShape, "it has to decide now")
	assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Contains(t, task.Progress.Note, "asked again after its 3 rounds")
}

// A step the pipeline did not let ask is one that decides: what looks like a question is its answer.
func TestASignalAStepWasNotOfferedIsItsOrdinaryAnswer(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff"
	b.engine.script = said(askTwo, "Added the export.", verdictOK)

	b.startPipeline(t, planReview)
	task := b.finished(t)

	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	turns := b.engine.asked()
	require.Len(t, turns, 3)
	assert.NotContains(t, turns[0].Prompt, agenttasks.AskShape)
	assert.Contains(t, turns[1].Prompt, askTwo, "handed on as the plan it was taken for")
}

// TASK-023: an objection with evidence goes back to the step it objects to, in that step's own
// conversation; the objector then starts over from what stands.
func TestAnObjectionWithEvidenceIsAnsweredByTheStepItObjectsTo(t *testing.T) {
	b := newBench(t)
	b.engine.script = []agenttasks.Outcome{
		{Text: "1. call Exporter.Stream", SessionID: "conv-plan"},
		{Text: objection, SessionID: "conv-write"},
		{Text: "Corrected: 1. call Exporter.Write", SessionID: "conv-plan"},
		{Text: "Added the export.", SessionID: "conv-write-2"},
	}

	b.startOwn(t, talking("Talking"))
	task := b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 4)
	answer, again := turns[2], turns[3]
	assert.Equal(t, "conv-plan", answer.SessionID, "the plan's author answers where it planned")
	assert.True(t, answer.ReadOnly)
	assert.Contains(t, answer.Prompt, `Step "write", working from your answer, objects`)
	assert.Contains(t, answer.Prompt, "export.go:12 declares only Exporter.Write")

	assert.Empty(t, again.SessionID, "the objector starts over, not from the turn that got stuck")
	assert.Contains(t, again.Prompt, "Corrected: 1. call Exporter.Write")
	assert.NotContains(t, again.Prompt, "1. call Exporter.Stream\n")
	assert.Contains(t, again.Prompt, `An earlier turn of this step objected to step "plan"`)

	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	assert.Contains(t, task.Result, "Objections between steps:")
	assert.Contains(t, task.Result, `Step "plan" answered: Corrected: 1. call Exporter.Write`)
	assert.Len(t, b.place.committed, 1, "the objection committed nothing; the work after it did")
}

// Two rounds between the same two steps, and then it is the person's: with both positions.
func TestStepsThatDoNotSettleAnObjectionStopForThePerson(t *testing.T) {
	b := newBench(t)
	b.engine.script = said("plan v1", objection, "plan v2: it stands", objection, "plan v3: it stands", objection)

	b.startOwn(t, talking("Talking"))
	task := b.finished(t)

	assert.Len(t, b.engine.asked(), 2+2*agenttasks.MaxObjectionRounds)
	require.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Equal(t, "write", task.Progress.Step)
	assert.Contains(t, task.Progress.Note, "did not settle it in 2 rounds")
	assert.Contains(t, task.Progress.Note, `Step "plan" answered: plan v3: it stands`)
	assert.Contains(t, task.Progress.Note, "export.go:12 declares only Exporter.Write")
	assert.Empty(t, b.place.committed)
}

// "Sin evidencia no cuenta": the step is told so, at the cost of one of its attempts, and the step
// it objected to is not troubled.
func TestAnObjectionWithoutEvidenceDoesNotCount(t *testing.T) {
	b := newBench(t)
	b.engine.script = said("the plan", noEvidence, noEvidence)

	b.startOwn(t, talking("Talking"))
	task := b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 3, "the plan, and the two attempts the step has")
	assert.False(t, turns[2].ReadOnly, "the same step again, not the plan")
	assert.True(t, strings.HasPrefix(turns[2].Prompt, "Your objection gave no evidence"))
	assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Contains(t, task.Progress.Note, "without evidence")
}

func TestAPipelineRefusesSignalsThatCouldNotBeHeeded(t *testing.T) {
	steps := func(change func(steps []agenttasks.Step)) agenttasks.Pipeline {
		pipeline := talking("Talking")
		pipeline.Steps = append(pipeline.Steps, agenttasks.Step{ID: "audit", Kind: agenttasks.StepReview, OnFail: "write"})
		change(pipeline.Steps)
		return pipeline
	}
	cases := []struct {
		name   string
		change func(steps []agenttasks.Step)
		want   string
	}{
		{"a review that asks", func(s []agenttasks.Step) { s[2].Ask = true }, "cannot ask or object"},
		{"a review that objects", func(s []agenttasks.Step) { s[2].ObjectTo = "plan" }, "cannot ask or object"},
		{"an objection to itself", func(s []agenttasks.Step) { s[1].ObjectTo = "write" }, "not an earlier step"},
		{"an objection to a later step", func(s []agenttasks.Step) { s[0].ObjectTo = "write" }, "not an earlier step"},
		{"an objection to a step there is not", func(s []agenttasks.Step) { s[1].ObjectTo = "nope" }, "not an earlier step"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store, _ := newStore(t)
			_, err := store.SavePipeline(t.Context(), "w1", steps(tc.change))
			require.ErrorContains(t, err, tc.want)
		})
	}

	t.Run("and keeps the ones that can", func(t *testing.T) {
		store, _ := newStore(t)
		saved, err := store.SavePipeline(t.Context(), "w1", talking("Talking"))
		require.NoError(t, err)
		assert.True(t, saved.Steps[0].Ask)
		assert.Equal(t, "plan", saved.Steps[1].ObjectTo)
	})
}
