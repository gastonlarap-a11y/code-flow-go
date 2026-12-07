package agenttasks_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
)

// TASK-034: the effort a turn is asked for travels the way its model does, and the turn's row
// keeps the one its engine was really handed.
func TestATurnIsAskedForItsEffortAndRemembersTheOneItRanAt(t *testing.T) {
	tests := []struct {
		name string
		// asked is the request's effort; agent is the effort of the workspace's agent it names.
		asked, agent string
		// handed is what the engine reports it was given.
		handed string
		// wantTurn is what the turn carries; wantRun what its row says once it is over.
		wantTurn, wantRun string
	}{
		{name: "none asked for", wantTurn: "", wantRun: ""},
		{name: "the one asked for", asked: "high", handed: "high", wantTurn: "high", wantRun: "high"},
		{name: "the agent's, when none is asked for", agent: "xhigh", handed: "xhigh", wantTurn: "xhigh", wantRun: "xhigh"},
		{name: "what the person chose beside the agent wins over the agent's", asked: "low", agent: "xhigh", handed: "low", wantTurn: "low", wantRun: "low"},
		{name: "one the engine does not take is asked for, and recorded as not handed", asked: "high", handed: "", wantTurn: "high", wantRun: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBench(t)
			b.place.agents = map[string]agenttasks.Role{"a1": {ID: "developer", Prompt: "You are careful.", Effort: tt.agent}}
			b.engine.outcome = agenttasks.Outcome{Text: "done", Provider: "claude", Model: "opus", Effort: tt.handed}

			request := agenttasks.StartRequest{TaskID: b.task.ID, Effort: tt.asked}
			if tt.agent != "" {
				request.Agent = "a1"
			}
			started, err := b.runner.Start(t.Context(), request)
			require.NoError(t, err)
			require.NotNil(t, started.Run)
			task := b.settled(t)

			asked := b.engine.asked()
			require.Len(t, asked, 1)
			assert.Equal(t, tt.wantTurn, asked[0].Effort)
			assert.Equal(t, tt.wantRun, task.Run.Effort)

			runs, err := b.store.Runs(t.Context(), b.task.ID)
			require.NoError(t, err)
			require.Len(t, runs, 1)
			assert.Equal(t, tt.wantRun, runs[0].Effort, "the row, not only the task that carries it")
		})
	}

	t.Run("a queued turn says the effort it was asked for", func(t *testing.T) {
		b := newBench(t)
		b.engine.gate, b.engine.halt = make(chan struct{}), make(chan struct{})

		started, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Effort: "max"})
		require.NoError(t, err)

		assert.Equal(t, "max", started.Run.Effort)
		close(b.engine.gate)
		b.settled(t)
	})
}

// A pipeline's step works with its own agent's model and effort; where that agent names none, with
// what the pipeline was started with. A model is an engine's, though: one chosen for the pipeline
// is not handed to a step whose agent is on another engine.
func TestAPipelinesStepsAreCastWithWhatTheirAgentNamesAndElseWhatItWasStartedWith(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go"
	b.place.roles = map[string]agenttasks.Role{
		// Names everything: nothing of the request reaches it.
		"architect": {ID: "architect", Prompt: "You are the architect.", Provider: "claude", Model: "opus", Effort: "max"},
		// On the engine the request's model is a model of, and names none of its own: it takes it.
		"developer": {ID: "developer", Prompt: "You are the developer.", Provider: "claude"},
		// Another engine and no model: the request's model is not its engine's.
		"reviewer": {ID: "reviewer", Prompt: "You are the reviewer.", Provider: "codex"},
	}
	b.engine.script = said("the plan", "Added the export.", verdictOK)

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{
		TaskID: b.task.ID, Pipeline: planReview, Provider: "claude", Model: "sonnet", Effort: "high",
	})
	require.NoError(t, err)
	b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 3)
	type cast struct{ provider, model, effort string }
	got := make([]cast, 0, 3)
	for _, turn := range turns {
		got = append(got, cast{turn.Provider, turn.Model, turn.Effort})
	}
	assert.Equal(t, []cast{
		{"claude", "opus", "max"},    // the architect's own
		{"claude", "sonnet", "high"}, // the developer's agent names only that engine: what the pipeline was started with
		{"codex", "", "high"},        // the reviewer's engine, that engine's default model, the pipeline's effort
	}, got)
}

// What a pipeline was started with outlives its halts: going on with it names nothing — approving
// its plan, answering its question, a pause that ends by itself — and the steps that follow work
// on what the run was started with, not on the engine's defaults.
func TestAPipelineGoneOnWithWorksOnWhatItWasStartedWith(t *testing.T) {
	tests := []struct {
		name string
		// again is what the request that goes on with it names.
		again agenttasks.StartRequest
		want  [3]string
	}{
		{"naming nothing", agenttasks.StartRequest{Approve: true}, [3]string{"codex", "gpt-5.6", "high"}},
		{"naming another effort", agenttasks.StartRequest{Approve: true, Effort: "max"}, [3]string{"codex", "gpt-5.6", "max"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBench(t)
			b.place.diff = "diff"
			b.engine.script = said("1. touch export.go")
			_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{
				TaskID: b.task.ID, Pipeline: planReview, ApprovePlan: true, Provider: "codex", Model: "gpt-5.6", Effort: "high",
			})
			require.NoError(t, err)
			halted := b.finished(t)
			require.Equal(t, agenttasks.AwaitingPlan, halted.Progress.Awaiting)
			assert.Equal(t, "gpt-5.6", halted.Progress.Model, "kept with the run, where the card can read it")
			assert.Equal(t, "high", halted.Progress.Effort)

			b.engine.script = said("Added the export.", verdictOK)
			b.resumed(t, tt.again, 3)

			for _, turn := range b.engine.asked()[1:] {
				assert.Equal(t, tt.want, [3]string{turn.Provider, turn.Model, turn.Effort})
			}
		})
	}
}

// TASK-012: the same model at two efforts is a race, and each contender's card says which it is.
func TestARaceCanBeTheSameModelAtTwoEfforts(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: "Added the export."}

	tasks := b.raced(t, []agenttasks.Contender{
		{Provider: "claude", Model: "opus", Effort: "medium"},
		{Provider: "claude", Model: "opus", Effort: "xhigh"},
		{Effort: "low"},
	})

	titles := make([]string, 0, len(tasks))
	for _, task := range tasks {
		titles = append(titles, task.Title)
	}
	assert.Equal(t, []string{"Export CSV · claude opus medium", "Export CSV · claude opus xhigh", "Export CSV · low"}, titles)

	efforts := make([]string, 0, 3)
	for _, turn := range b.engine.asked() {
		efforts = append(efforts, turn.Provider+"/"+turn.Model+"/"+turn.Effort)
	}
	assert.ElementsMatch(t, []string{"claude/opus/medium", "claude/opus/xhigh", "//low"}, efforts)
}

// TASK-014: what a team is started with is its lead's and every part's, and is kept with the team
// — a team gone on with after a halt works on what it was started with.
func TestATeamWorksOnTheModelAndEffortItWasStartedWith(t *testing.T) {
	b := newBench(t)
	b.place.roles = map[string]agenttasks.Role{
		"lead": {ID: "lead", Prompt: "You are the lead.", Model: "opus", Effort: "max"},
	}
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}

	_, err := b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: b.task.ID, Provider: " claude ", Model: " sonnet ", Effort: "high"})
	require.NoError(t, err)
	_, team := b.teamEnded(t)

	require.Equal(t, agenttasks.TeamDone, team.State, team.Note)
	assert.Equal(t, "claude", team.Provider)
	assert.Equal(t, "sonnet", team.Model)
	assert.Equal(t, "high", team.Effort)

	turns := b.engine.asked()
	require.Len(t, turns, 3)
	assert.Equal(t, "opus", turns[0].Model, "the lead's own agent names its model")
	assert.Equal(t, "max", turns[0].Effort)
	assert.Equal(t, "claude", turns[0].Provider, "and names no engine: the team's")
	for _, part := range turns[1:] {
		assert.Equal(t, "claude", part.Provider)
		assert.Equal(t, "sonnet", part.Model)
		assert.Equal(t, "high", part.Effort)
	}
}

// TASK-033: the effort is part of how a task is started, kept with it and in a template.
func TestALaunchKeepsItsEffortAndEachContendersOwn(t *testing.T) {
	store, _ := newStore(t)

	saved, err := store.Save(t.Context(), agenttasks.Task{WorkspaceID: "w1", Title: "Export CSV", Launch: agenttasks.Launch{
		Mode: "background", Who: "race", Model: "opus", Effort: "  xhigh ",
		Contenders: []agenttasks.Contender{{Provider: "claude", Model: "opus", Effort: " medium "}, {Provider: "claude", Model: "opus", Effort: "max"}},
	}})
	require.NoError(t, err)

	assert.Equal(t, "xhigh", saved.Launch.Effort)
	assert.Equal(t, []agenttasks.Contender{
		{Provider: "claude", Model: "opus", Effort: "medium"},
		{Provider: "claude", Model: "opus", Effort: "max"},
	}, saved.Launch.Contenders)

	read, err := store.Get(t.Context(), saved.ID)
	require.NoError(t, err)
	assert.Equal(t, saved.Launch, read.Launch)
}
