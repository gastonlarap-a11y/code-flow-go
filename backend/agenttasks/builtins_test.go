package agenttasks_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
)

// What comes built in (TASK-035, TASK-036): the pipelines for the work most often done, each step's
// own instruction, and the ways of starting a task a workspace has before anyone configures one.

const diagnosis = "Root cause — export.go:40 writes the header inside the loop."

func TestAPipelineThatOnlyInvestigatesEndsInReviewWithItsReport(t *testing.T) {
	b := newBench(t)
	b.engine.script = said("Answer — the exporter streams rows; export.go:12.")

	b.startPipeline(t, "investigate")
	task := b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 1)
	assert.True(t, turns[0].ReadOnly, "it reads and changes nothing")
	assert.Contains(t, turns[0].Prompt, "answer with a report")
	assert.Contains(t, turns[0].Prompt, "Do not change any file.")
	assert.Contains(t, turns[0].Prompt, "Task:\nAdd the export.")
	assert.NotContains(t, turns[0].Prompt, "Write an implementation plan", "its own instruction is instead of the plan's")

	assert.Equal(t, agenttasks.StatusReview, task.Status)
	assert.Equal(t, "Answer — the exporter streams rows; export.go:12.", task.Result, "the report is the result")
	assert.Empty(t, b.place.committed, "nothing was written, so nothing was committed")
}

func TestABugIsDiagnosedBeforeItIsFixed(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go"
	b.engine.script = said(diagnosis, "Moved the header out of the loop.", verdictOK)

	b.startPipeline(t, "fix-bug")
	task := b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 3)
	diagnose, fix := turns[0], turns[1]

	assert.True(t, diagnose.ReadOnly)
	assert.Contains(t, diagnose.SystemPrompt, "You are QA")
	assert.Contains(t, diagnose.Prompt, "Find out why the bug")

	assert.False(t, fix.ReadOnly)
	assert.Contains(t, fix.Prompt, diagnosis, "the diagnosis is handed to the step that fixes")
	assert.Contains(t, fix.Prompt, "For this step:\nFix the cause the diagnosis above names")
	assert.Less(t, strings.Index(fix.Prompt, diagnosis), strings.Index(fix.Prompt, "For this step:"),
		"a work step's own instruction comes after the task and what it builds on")
	assert.Contains(t, fix.Prompt, `If what step "diagnose" answered cannot be done as written`, "it may object to the diagnosis")
	assert.NotContains(t, fix.Prompt, "An earlier step has already worked", "nothing was written before it")

	assert.Equal(t, agenttasks.StatusReview, task.Status)
	assert.Contains(t, task.Result, "Moved the header out of the loop.")
}

func TestADiagnosisObjectedToIsAnsweredInFullAgain(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go"
	b.engine.script = said(diagnosis,
		`{"signal":"object","claim":"export.go:40 is not in a loop","evidence":"export.go:38-44 is a plain block"}`,
		"Root cause — export.go:52 appends the header twice.", "Removed the second append.", verdictOK)

	b.startPipeline(t, "fix-bug")
	task := b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 5)
	again := turns[2]
	assert.True(t, again.ReadOnly)
	assert.Contains(t, again.Prompt, "export.go:40 is not in a loop")
	assert.Contains(t, again.Prompt, "answer in full again")
	assert.Contains(t, again.Prompt, "What this step is for:\nFind out why the bug", "it is still a diagnosis, not a plan")
	assert.NotContains(t, again.Prompt, "the complete plan")
	assert.Contains(t, turns[3].Prompt, "export.go:52 appends the header twice", "the fix is built on the diagnosis that stands")
	assert.Equal(t, agenttasks.StatusReview, task.Status)
}

func TestTheTestsAreAnotherStepsAndTheResultSaysBoth(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go"
	b.engine.script = said("Added the export.", "Added export_test.go with the empty and the error case.", verdictOK)

	b.startPipeline(t, "implement-test-review")
	task := b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 3)
	implement, test := turns[0], turns[1]

	assert.NotContains(t, implement.Prompt, "For this step:", "a step with no instruction of its own is told what it always was")
	assert.Contains(t, test.SystemPrompt, "You are QA")
	assert.Contains(t, test.Prompt, "An earlier step has already worked on this task in this checkout")
	assert.Contains(t, test.Prompt, "`git diff base000`", "where its work starts")
	assert.Contains(t, test.Prompt, "Its own account:\nAdded the export.")
	assert.Contains(t, test.Prompt, "For this step:\nThe step before this one implemented the task")

	assert.Len(t, b.place.committed, 2, "each step that writes is committed on its own")
	assert.Equal(t, agenttasks.StatusReview, task.Status)
	assert.Contains(t, task.Result, "implement:\nAdded the export.", "what was built")
	assert.Contains(t, task.Result, "test:\nAdded export_test.go", "and what was tested")
}

func TestADelicateChangeIsReadTwiceAndEitherReadingSendsItBack(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go"
	securityFix := `{"verdict":"fix","must":[{"file":"export.go","line":7,"text":"the file name reaches the shell unquoted"}],"should":[],"nit":[]}`
	b.engine.script = said("1. touch export.go", "Added the export.", verdictOK, securityFix, "Quoted the file name.", verdictOK, verdictOK)

	b.startPipeline(t, "plan-implement-double-review")
	task := b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 7)
	assert.Contains(t, turns[2].SystemPrompt, "You are the reviewer")
	assert.Contains(t, turns[3].SystemPrompt, "You are the security reviewer")
	assert.Contains(t, turns[4].Prompt, "the file name reaches the shell unquoted", "the security reading sends the work back to the step that writes")
	assert.False(t, turns[4].ReadOnly)
	assert.Contains(t, turns[5].SystemPrompt, "You are the reviewer", "and what comes back is read by both again")
	assert.Contains(t, turns[6].SystemPrompt, "You are the security reviewer")
	assert.Equal(t, agenttasks.StatusReview, task.Status)
}

func TestAStepsOwnInstructionIsKeptWhereItMeansSomething(t *testing.T) {
	store, _ := newStore(t)
	steps := func(prompt string) []agenttasks.Step {
		return []agenttasks.Step{
			{ID: "plan", Kind: agenttasks.StepPlan, Role: "architect", Prompt: prompt},
			{ID: "write", Kind: agenttasks.StepWork, Role: "developer", Prompt: prompt},
			{ID: "review", Kind: agenttasks.StepReview, Role: "reviewer", OnFail: "write", Prompt: prompt},
		}
	}

	saved, err := store.SavePipeline(t.Context(), "w1", agenttasks.Pipeline{Name: "Told", Steps: steps("  Keep the public API as it is.  ")})
	require.NoError(t, err)
	assert.Equal(t, "Keep the public API as it is.", saved.Steps[0].Prompt)
	assert.Equal(t, "Keep the public API as it is.", saved.Steps[1].Prompt)
	assert.Empty(t, saved.Steps[2].Prompt, "a review's verdict is always the same thing")

	atTheLimit := strings.Repeat("a", 4000)
	_, err = store.SavePipeline(t.Context(), "w1", agenttasks.Pipeline{Name: "At the limit", Steps: steps(atTheLimit)})
	require.NoError(t, err)

	for _, at := range []int{0, 1} {
		long := steps("short")
		long[at].Prompt = atTheLimit + "a"
		_, err = store.SavePipeline(t.Context(), "w1", agenttasks.Pipeline{Name: "Too long", Steps: long})
		require.ErrorContains(t, err, "is told too much", long[at].ID)
	}
}

func TestTheBuiltInStepsAreEachToldSomething(t *testing.T) {
	told := map[string][]string{
		"investigate":           {"report"},
		"fix-bug":               {"diagnose", "fix"},
		"implement-test-review": {"test"},
	}
	found := 0
	for _, pipeline := range agenttasks.Pipelines() {
		assert.True(t, pipeline.Builtin, pipeline.ID)
		for _, step := range pipeline.Steps {
			want := false
			for _, id := range told[pipeline.ID] {
				want = want || id == step.ID
			}
			if !want {
				assert.Empty(t, step.Prompt, "%s/%s", pipeline.ID, step.ID)
				continue
			}
			found++
			// An embedded prompt that was renamed or lost reads as "", which would silently make
			// the step an ordinary one.
			assert.Greater(t, len(step.Prompt), 200, "%s/%s", pipeline.ID, step.ID)
			assert.LessOrEqual(t, len(step.Prompt), 4000, "%s/%s", pipeline.ID, step.ID)
		}
	}
	assert.Equal(t, 4, found)
	assert.Len(t, agenttasks.Pipelines(), 7)
}

// The renderer translates what is built in by its id, and shows the English name here for an id it
// does not know: a pipeline or a template added without its line there would be the one entry of
// its menu in another language, and nothing else would say so.
func TestEveryBuiltInHasItsNameInTheRenderer(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "lib", "agents", "tasks.ts"))
	require.NoError(t, err)
	labels := string(source)
	// A key that is an identifier is written bare; any other is quoted.
	named := func(id string) bool {
		return strings.Contains(labels, `"`+id+`": "tasks.`) || strings.Contains(labels, "  "+id+`: "tasks.`)
	}

	for _, pipeline := range agenttasks.Pipelines() {
		assert.True(t, named(pipeline.ID), "PIPELINE_LABEL in tasks.ts has no name for %q", pipeline.ID)
	}
	for _, template := range agenttasks.BuiltinLaunchTemplates() {
		assert.True(t, named(template.ID), "TEMPLATE_LABEL in tasks.ts has no name for %q", template.ID)
	}
}

func TestAPipelineThatOnlyReadsIsNotForARaceOrATeam(t *testing.T) {
	b := newBench(t)

	_, err := b.runner.StartRace(t.Context(), agenttasks.RaceRequest{
		TaskID: b.task.ID, Pipeline: "investigate", Contenders: []agenttasks.Contender{{}, {}},
	})
	require.ErrorIs(t, err, agenttasks.ErrNothingWritten)

	_, err = b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: b.task.ID, Pipeline: "investigate"})
	require.ErrorIs(t, err, agenttasks.ErrNothingWritten)

	assert.Empty(t, b.engine.asked())
	assert.Empty(t, b.place.opened)
}

func TestTheSuggestedRosterIsOneAgentForEachBuiltInRole(t *testing.T) {
	roles := agenttasks.Roles()
	suggested := agenttasks.SuggestedAgents()
	require.Len(t, suggested, len(roles))

	names := make(map[string]bool, len(suggested))
	for i, agent := range suggested {
		assert.Equal(t, roles[i].ID, agent.Role, "in the roles' order")
		assert.Equal(t, roles[i].Prompt, agent.Prompt, "the role's own words, for the person to make theirs")
		assert.Contains(t, []string{"medium", "high"}, agent.Effort, agent.Role)
		assert.NotEqual(t, agent.Role, agent.Name, "%s has a name of its own", agent.Role)
		assert.False(t, names[agent.Name], "%s is called like another", agent.Name)
		names[agent.Name] = true
	}
}

// ---- launch templates (TASK-036) ----------------------------------------------------------------

func TestEveryWorkspaceHasTheBuiltInLaunchTemplatesFirst(t *testing.T) {
	store, _ := newStore(t)
	ctx := t.Context()

	_, err := store.SaveLaunchTemplate(ctx, "w1", agenttasks.LaunchTemplate{Name: "Mine", Launch: teamLaunch()})
	require.NoError(t, err)

	all, err := store.LaunchTemplates(ctx, "w1")
	require.NoError(t, err)
	require.NoError(t, jsonwire.AssertNoNilSlices(all))
	require.Len(t, all, 9)

	ids := make([]string, 0, len(all))
	for _, template := range all {
		ids = append(ids, template.ID)
	}
	assert.Equal(t, []string{
		"builtin:console-worktree", "builtin:quick-change", "builtin:feature-approved-plan", "builtin:bug-fix",
		"builtin:investigate", "builtin:delicate-change", "builtin:race-two-efforts", "builtin:team-reviewed-plan",
	}, ids[:8])
	assert.False(t, all[8].Builtin)
	assert.Equal(t, "Mine", all[8].Name)
}

func TestABuiltInLaunchTemplateNamesOnlyWhatEveryWorkspaceHas(t *testing.T) {
	store, _ := newStore(t)
	efforts := []string{"", "low", "medium", "high", "xhigh", "max"}

	for _, template := range agenttasks.BuiltinLaunchTemplates() {
		t.Run(template.ID, func(t *testing.T) {
			launch := template.Launch
			assert.True(t, template.Builtin)
			assert.NotEmpty(t, template.Name)
			// Whatever is the person's, or differs from one machine to the next, is left to them.
			assert.Empty(t, launch.Preset)
			assert.Empty(t, launch.Agent)
			assert.Empty(t, launch.Model)
			assert.Contains(t, efforts, launch.Effort)
			assert.Contains(t, []string{"console", "background"}, launch.Mode)
			assert.Contains(t, []string{"one", "race", "team"}, launch.Who)

			if launch.Pipeline != "" {
				pipeline, err := store.Pipeline(t.Context(), "w1", launch.Pipeline)
				require.NoError(t, err, "it names a pipeline there is")
				assert.True(t, pipeline.Builtin)
			}
			assert.Equal(t, launch.Who == "race", len(launch.Contenders) >= 2)
			for _, contender := range launch.Contenders {
				assert.Empty(t, contender.Provider)
				assert.Empty(t, contender.Model)
				assert.Contains(t, efforts, contender.Effort)
			}
		})
	}
}

func TestABuiltInLaunchTemplateIsNeitherReplacedNorDeleted(t *testing.T) {
	store, _ := newStore(t)
	ctx := t.Context()
	builtin := agenttasks.BuiltinLaunchTemplates()[1]

	builtin.Name = "Mine now"
	_, err := store.SaveLaunchTemplate(ctx, "w1", builtin)
	require.ErrorIs(t, err, agenttasks.ErrBuiltinTemplate)
	require.ErrorIs(t, store.DeleteLaunchTemplate(ctx, "w1", builtin.ID), agenttasks.ErrBuiltinTemplate)

	// Kept under another name it is the workspace's own, and changes like one.
	copied, err := store.SaveLaunchTemplate(ctx, "w1", agenttasks.LaunchTemplate{Name: "Quick, on max", Launch: builtin.Launch, Builtin: true})
	require.NoError(t, err)
	assert.False(t, copied.Builtin)
	assert.NotContains(t, copied.ID, "builtin:")
	require.NoError(t, store.DeleteLaunchTemplate(ctx, "w1", copied.ID))

	all, err := store.LaunchTemplates(ctx, "w1")
	require.NoError(t, err)
	assert.Len(t, all, len(agenttasks.BuiltinLaunchTemplates()))
}
