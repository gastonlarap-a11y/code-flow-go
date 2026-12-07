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

const diamondPlan = `{"summary":"Model first, then the two sides, then the wiring.","items":[
	{"id":"a","role":"backend","title":"Export model","goal":"Add the export model.","depends_on":[]},
	{"id":"b","role":"frontend","title":"Export button","goal":"Add the button.","depends_on":["a"]},
	{"id":"c","role":"wizard","title":"Export docs","goal":"Document it.","depends_on":["a"]},
	{"id":"d","role":"qa","title":"Export tests","goal":"Test it end to end.","depends_on":["b","c"]}]}`

const chainPlan = `{"summary":"One after the other.","items":[
	{"id":"a","role":"developer","title":"First","goal":"Do the first.","depends_on":[]},
	{"id":"b","role":"developer","title":"Second","goal":"Do the second.","depends_on":["a"]}]}`

// teamed starts a team on the bench's task and waits until it is no longer running.
func (b *bench) teamed(t *testing.T) (agenttasks.Task, agenttasks.Team) {
	t.Helper()
	_, err := b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: b.task.ID})
	require.NoError(t, err)
	return b.teamEnded(t)
}

func (b *bench) teamEnded(t *testing.T) (agenttasks.Task, agenttasks.Team) {
	t.Helper()
	var lead agenttasks.Task
	require.Eventually(t, func() bool {
		var err error
		lead, err = b.store.Get(t.Context(), b.task.ID)
		if err != nil || lead.Progress == nil {
			return false
		}
		switch lead.Progress.State {
		case agenttasks.ProgressHalted:
			return true
		case agenttasks.ProgressDone:
			return lead.Status == agenttasks.StatusReview // the card moves after the team is marked done
		default:
			return false
		}
	}, 5*time.Second, 5*time.Millisecond)
	// What is stored says the team ended a moment before its goroutine lets the lead go, and a
	// test that goes on with the team at once would be refused as busy — on a slow machine only.
	require.Eventually(t, func() bool { return !b.runner.Busy(b.task.ID) }, 5*time.Second, 5*time.Millisecond)
	team, err := b.runner.Team(t.Context(), lead.GroupID)
	require.NoError(t, err)
	require.NotNil(t, team)
	return lead, *team
}

func TestATeamWorksItsLeadsPlanAsAGraphOnAnIntegrationBranch(t *testing.T) {
	b := newBench(t)
	b.engine.script = []agenttasks.Outcome{{Text: diamondPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}

	lead, team := b.teamed(t)

	turns := b.engine.asked()
	require.Len(t, turns, 5, "the lead and four parts")
	plan := turns[0]
	assert.True(t, plan.ReadOnly, "a lead only reads")
	assert.Equal(t, agenttasks.PlanSchema, plan.Schema)
	assert.Equal(t, b.place.repo, plan.WorkDir)
	assert.Contains(t, plan.SystemPrompt, "You are the technical lead")
	assert.Contains(t, plan.Prompt, "Add the export.")

	// The order the graph allows: a alone, then b and c in either order, then d.
	assert.Contains(t, turns[1].Prompt, "Add the export model.")
	assert.Contains(t, turns[1].SystemPrompt, "You are the backend developer")
	middle := turns[2].Prompt + turns[3].Prompt
	assert.Contains(t, middle, "Add the button.")
	assert.Contains(t, middle, "Document it.")
	assert.Contains(t, turns[4].Prompt, "Test it end to end.")
	assert.Contains(t, turns[4].SystemPrompt, "You are QA")
	assert.Contains(t, turns[4].Prompt, "- Export model", "a part is told what the others are doing")
	assert.NotContains(t, turns[4].Prompt, "- Export tests")

	require.NotEmpty(t, team.Branch)
	assert.True(t, strings.HasPrefix(team.Branch, "agent/team-export-csv-"), team.Branch)
	assert.Len(t, b.place.merged, 4)
	for i, from := range b.place.from {
		assert.Equal(t, team.Branch, from, "worktree %d starts from the integration branch", i)
		assert.True(t, strings.HasSuffix(b.place.merged[i], " → "+team.Branch))
	}
	assert.Len(t, b.place.discarded, 4, "a merged part's worktree holds nothing the branch does not")

	assert.Equal(t, agenttasks.TeamDone, team.State)
	require.Len(t, team.Items, 4)
	for _, item := range team.Items {
		assert.Equal(t, agenttasks.ItemMerged, item.State, item.ID)
		assert.NotEmpty(t, item.TaskID)
	}
	assert.Equal(t, "developer", team.Items[2].Role, "a role the lead made up falls back to the developer")
	require.NoError(t, jsonwire.AssertNoNilSlices(team))

	assert.Equal(t, agenttasks.StatusReview, lead.Status)
	assert.Contains(t, lead.Result, "Model first, then the two sides, then the wiring.")
	assert.Contains(t, lead.Result, "4 parts merged into "+team.Branch)
	assert.Equal(t, 4, lead.Progress.StepIndex)
	assert.Equal(t, 4, lead.Progress.Steps)

	parts, err := b.store.GroupTasks(t.Context(), lead.GroupID)
	require.NoError(t, err)
	require.Len(t, parts, 5, "the team's card and its four parts")
	for _, part := range parts[1:] {
		assert.Equal(t, agenttasks.StatusDone, part.Status, part.Title)
		assert.True(t, strings.HasPrefix(part.Title, "Export CSV · Export "), part.Title)
	}
}

func TestAPlanThatCouldNotBeRunHaltsTheTeamBeforeAnyPartStarts(t *testing.T) {
	tests := []struct{ name, plan, note string }{
		{"prose", "I would start with the model.", "could not be read as a plan"},
		{"no parts", `{"items":[],"summary":""}`, "between 1 and 8 parts"},
		{"an id used twice", `{"items":[{"id":"a","title":"A","goal":"g","depends_on":[]},{"id":"a","title":"B","goal":"g","depends_on":[]}]}`, `names part "a" twice`},
		{"a part with no goal", `{"items":[{"id":"a","title":"A","goal":" ","depends_on":[]}]}`, "no title or no goal"},
		{"an unknown dependency", `{"items":[{"id":"a","title":"A","goal":"g","depends_on":["z"]}]}`, `depends on "z"`},
		{"a part that depends on itself", `{"items":[{"id":"a","title":"A","goal":"g","depends_on":["a"]}]}`, "depends on itself"},
		{"a circle", `{"items":[{"id":"a","title":"A","goal":"g","depends_on":["b"]},{"id":"b","title":"B","goal":"g","depends_on":["a"]}]}`, "round in a circle"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBench(t)
			b.engine.script = []agenttasks.Outcome{{Text: tt.plan}}

			lead, team := b.teamed(t)

			assert.Equal(t, agenttasks.TeamHalted, team.State)
			assert.Contains(t, team.Note, tt.note)
			assert.Contains(t, lead.Progress.Note, tt.note)
			assert.Equal(t, agenttasks.StatusActive, lead.Status, "it waits on the person")
			assert.Len(t, b.engine.asked(), 1, "only the lead's turn was spent")
			assert.Empty(t, b.place.opened)
		})
	}
}

func TestAPartThatConflictsHaltsWhatDependsOnItAndTheTeamIsGoneOnWith(t *testing.T) {
	b := newBench(t)
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}
	// It conflicts, and conflicts again once its agent has had its one try at settling it (TASK-019).
	b.place.conflicts = map[int][]string{1: {"export.go", "model.go"}, 2: {"export.go"}}
	b.place.inConflict = []string{"export.go", "model.go"}

	lead, team := b.teamed(t)

	assert.Equal(t, agenttasks.TeamHalted, team.State)
	assert.Equal(t, agenttasks.ItemConflict, team.Items[0].State)
	assert.Contains(t, team.Items[0].Note, "export.go, model.go")
	assert.Equal(t, agenttasks.ItemWaiting, team.Items[1].State, "what depends on it never started")
	assert.Contains(t, team.Note, "0 of 2 parts")
	assert.Contains(t, team.Note, "export.go")
	assert.Len(t, b.engine.asked(), 3, "the lead, the part, and its one try at the conflict")
	assert.Empty(t, b.place.discarded, "work that did not get in is left where it is")
	conflicted := team.Items[0].TaskID

	// Started again, the team tries what did not get in — with no second plan.
	_, err := b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: lead.ID})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(b.engine.asked()) == 5 }, 5*time.Second, 5*time.Millisecond)
	lead, team = b.teamEnded(t)

	assert.Equal(t, agenttasks.TeamDone, team.State)
	assert.Equal(t, agenttasks.StatusReview, lead.Status)
	assert.NotEqual(t, conflicted, team.Items[0].TaskID, "a task of its own for the second try")
	for _, turn := range b.engine.asked()[1:] {
		assert.False(t, turn.ReadOnly, "the lead was not asked again")
	}
}

func TestATeamIsNotStartedTwiceNorRunAsASingleTurn(t *testing.T) {
	b := newBench(t)
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}
	lead, _ := b.teamed(t)

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: lead.ID, Message: "more"})
	require.ErrorIs(t, err, agenttasks.ErrIsTeam)
	_, err = b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: lead.ID})
	require.ErrorIs(t, err, agenttasks.ErrTeamStarted, "a team that finished is not started again")

	parts, err := b.store.GroupTasks(t.Context(), lead.GroupID)
	require.NoError(t, err)
	_, err = b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: parts[1].ID})
	require.ErrorIs(t, err, agenttasks.ErrTeamStarted, "a part is not a team")
}

func TestAGroupIsForgottenWithItsLastTask(t *testing.T) {
	b := newBench(t)
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}
	lead, _ := b.teamed(t)
	parts, err := b.store.GroupTasks(t.Context(), lead.GroupID)
	require.NoError(t, err)

	for i, part := range parts {
		team, err := b.runner.Team(t.Context(), lead.GroupID)
		require.NoError(t, err)
		require.NotNil(t, team, "still there with %d of its tasks deleted", i)
		require.NoError(t, b.store.Delete(t.Context(), part.ID))
	}

	_, err = b.runner.Team(t.Context(), lead.GroupID)
	require.ErrorIs(t, err, agenttasks.ErrGroupNotFound)
}

func TestStoppingTheTeamsCardStopsItsParts(t *testing.T) {
	b := newBench(t)
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}
	_, err := b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: b.task.ID})
	require.NoError(t, err)
	// Once the plan is in, hold the first part's turn and stop the team under it.
	require.Eventually(t, func() bool { return len(b.engine.asked()) >= 1 }, 5*time.Second, 5*time.Millisecond)
	b.runner.Stop(b.task.ID)

	lead, team := b.teamEnded(t)

	assert.Equal(t, agenttasks.TeamHalted, team.State)
	assert.Equal(t, agenttasks.StatusActive, lead.Status)
	for _, item := range team.Items {
		assert.NotEqual(t, agenttasks.ItemMerged, item.State)
	}
}

func TestWhatWasMidWayWhenTheAppClosedIsHaltedNotRunning(t *testing.T) {
	store, _ := newStore(t)
	task, err := store.Save(t.Context(), agenttasks.Task{WorkspaceID: "w1", Title: "Export CSV"})
	require.NoError(t, err)
	require.NoError(t, store.SetPipeline(t.Context(), task.ID, "plan-implement-review",
		&agenttasks.Progress{Step: "implement", StepIndex: 2, Steps: 3, Attempt: 1, State: agenttasks.ProgressRunning}))

	_, err = store.AbandonRuns(t.Context())
	require.NoError(t, err)

	after, err := store.Get(t.Context(), task.ID)
	require.NoError(t, err)
	require.NotNil(t, after.Progress)
	assert.Equal(t, agenttasks.ProgressHalted, after.Progress.State)
	assert.Equal(t, "implement", after.Progress.Step, "where it was is kept, to go on from")
	assert.Contains(t, after.Progress.Note, "closed")
}
