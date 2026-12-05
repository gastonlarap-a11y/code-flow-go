package agenttasks_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
)

// TASK-018: a lead's plan read, and changed, before its parts start.

// planned starts a team that waits on its plan and answers it once the lead has answered.
func (b *bench) planned(t *testing.T) (agenttasks.Task, agenttasks.Team) {
	t.Helper()
	_, err := b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: b.task.ID, ReviewPlan: true})
	require.NoError(t, err)
	var lead agenttasks.Task
	require.Eventually(t, func() bool {
		lead, err = b.store.Get(t.Context(), b.task.ID)
		return err == nil && lead.Progress != nil && lead.Progress.State == agenttasks.ProgressPlanned
	}, 5*time.Second, 5*time.Millisecond)
	team, err := b.runner.Team(t.Context(), lead.GroupID)
	require.NoError(t, err)
	require.NotNil(t, team)
	return lead, *team
}

func TestAPlanToBeReviewedWaitsAndIsCarriedOutAsItWasChanged(t *testing.T) {
	b := newBench(t)
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}

	lead, team := b.planned(t)

	assert.Equal(t, agenttasks.TeamPlanned, team.State)
	assert.Equal(t, agenttasks.StatusActive, lead.Status)
	assert.Equal(t, "plan", lead.Progress.Step)
	assert.NotEmpty(t, team.Branch, "the branch its parts go into is already there")
	require.Len(t, team.Items, 2)
	assert.Len(t, b.engine.asked(), 1, "only the lead has been asked")
	require.NoError(t, jsonwire.AssertNoNilSlices(team))

	saved, err := b.runner.SavePlan(t.Context(), lead.GroupID, agenttasks.Plan{
		Summary: " All at once. ",
		Items: []agenttasks.PlanItem{
			{ID: "a", Role: "backend", Title: " First ", Goal: "Do the first, differently."},
			{ID: "x", Role: "wizard", Title: "Extra", Goal: "Do one more thing.", DependsOn: []string{"a"}},
			{ID: "y", Role: "qa", Title: "Tests", Goal: "Test both.", DependsOn: []string{"a", "x"}},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "All at once.", saved.Summary)
	require.Len(t, saved.Items, 3)
	assert.Equal(t, "First", saved.Items[0].Title)
	assert.Equal(t, "developer", saved.Items[1].Role, "a role nobody has is the default")
	assert.Equal(t, agenttasks.TeamPlanned, saved.State)
	require.NoError(t, jsonwire.AssertNoNilSlices(saved))
	assert.Len(t, b.engine.asked(), 1, "saving runs nothing")

	_, err = b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: lead.ID})
	require.NoError(t, err)
	_, done := b.teamEnded(t)

	assert.Equal(t, agenttasks.TeamDone, done.State)
	turns := b.engine.asked()
	require.Len(t, turns, 4, "the lead once, and the three parts of the changed plan")
	assert.Contains(t, turns[1].Prompt, "Do the first, differently.")
	for _, item := range done.Items {
		assert.Equal(t, agenttasks.ItemMerged, item.State, item.ID)
	}
}

func TestAPlanIsOnlyChangedWhileItWaitsAndOnlyForOneThatCouldRun(t *testing.T) {
	b := newBench(t)
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}
	lead, before := b.planned(t)

	cases := map[string]struct {
		plan agenttasks.Plan
		want string
	}{
		"no parts": {agenttasks.Plan{}, "between 1 and 8 parts"},
		"a part with no goal": {agenttasks.Plan{Items: []agenttasks.PlanItem{
			{ID: "a", Title: "First", Goal: "  "},
		}}, "no title or no goal"},
		"a part named twice": {agenttasks.Plan{Items: []agenttasks.PlanItem{
			{ID: "a", Title: "First", Goal: "Do it."}, {ID: " a ", Title: "Again", Goal: "Do it."},
		}}, "twice"},
		"a circle": {agenttasks.Plan{Items: []agenttasks.PlanItem{
			{ID: "a", Title: "First", Goal: "Do it.", DependsOn: []string{"b"}},
			{ID: "b", Title: "Second", Goal: "Do it.", DependsOn: []string{"a"}},
		}}, "circle"},
		"a dependency that is not a part": {agenttasks.Plan{Items: []agenttasks.PlanItem{
			{ID: "a", Title: "First", Goal: "Do it.", DependsOn: []string{"z"}},
		}}, "which is not a part"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := b.runner.SavePlan(t.Context(), lead.GroupID, test.plan)
			require.ErrorContains(t, err, test.want)
		})
	}
	kept, err := b.runner.Team(t.Context(), lead.GroupID)
	require.NoError(t, err)
	assert.Equal(t, before.Items, kept.Items, "a plan that was refused changes nothing")

	_, err = b.runner.SavePlan(t.Context(), "no-such-group", agenttasks.Plan{})
	require.ErrorIs(t, err, agenttasks.ErrGroupNotFound)

	_, err = b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: lead.ID})
	require.NoError(t, err)
	b.teamEnded(t)
	_, err = b.runner.SavePlan(t.Context(), lead.GroupID, agenttasks.Plan{Items: []agenttasks.PlanItem{
		{ID: "a", Title: "Late", Goal: "Too late."},
	}})
	require.ErrorIs(t, err, agenttasks.ErrPlanNotOpen)
}

func TestATeamNotAskedToWaitStartsItsPartsAtOnce(t *testing.T) {
	b := newBench(t)
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}

	_, team := b.teamed(t)

	assert.Equal(t, agenttasks.TeamDone, team.State)
	assert.False(t, team.ReviewPlan)
}
