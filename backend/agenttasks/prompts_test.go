package agenttasks_test

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
)

// TASK-038: what an agent is told, whole — the prompt as it is assembled for a turn, not the
// pieces it is assembled from. A prompt is behaviour: a change to one shows here as a diff of
// prose, to be read before it is accepted.
//
//	go test ./backend/agenttasks -run TestWhatAnAgentIsTold -update
//
// rewrites the files under testdata/prompts.
var updatePrompts = flag.Bool("update", false, "rewrite the prompts under testdata/prompts instead of comparing with them")

// told compares got with the prompt kept under name, or keeps it when the test is run with -update.
func told(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "prompts", name+".txt")
	if *updatePrompts {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(got+"\n"), 0o600))
		return
	}
	want, err := os.ReadFile(path) //nolint:gosec // a file of this package's own testdata
	require.NoError(t, err, "no prompt kept under that name: run the test with -update and read what it wrote")
	assert.Equal(t, strings.TrimSuffix(string(want), "\n"), got, "the prompt changed: read the difference, then run with -update")
}

const (
	accountOfTheWork = "Summary — the export writes its header once.\nChanges — export.go: the header moved out of the loop.\n" +
		"Verification — go test ./export passed.\nDecisions — none.\nNot done — Nothing."
	accountOfTheFix = "Summary — the header row is written once.\nChanges — export.go:40.\nVerification — go test ./export passed.\n" +
		"Decisions — none.\nNot done — Nothing."
)

func TestWhatAnAgentIsToldOnASingleTurn(t *testing.T) {
	b := newBench(t)
	b.place.instructions = "Ask before touching QA."
	b.place.protected = []string{"terraform apply *"}
	b.place.folders = []extradirs.Dir{{Path: "/work/docs"}}
	b.place.tools = withMap

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
	require.NoError(t, err)
	b.settled(t)

	turns := b.engine.asked()
	require.Len(t, turns, 1)
	told(t, "single-turn.system", turns[0].SystemPrompt)
	assert.Equal(t, "Add the export.", turns[0].Prompt, "the task is the person's words and nothing else")
}

func TestWhatAnAgentIsToldAtEachStepOfAPipeline(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go\n+\twriteHeader(w)"
	b.engine.script = said("Steps — 1. export.go: write the header once.", accountOfTheWork, verdictFix, accountOfTheFix, verdictOK)

	b.startPipeline(t, planReview)
	b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 5, "the plan, the work, a review that requires a fix, the fix, the review again")
	told(t, "pipeline.plan.system", turns[0].SystemPrompt)
	told(t, "pipeline.plan", turns[0].Prompt)
	told(t, "pipeline.work.system", turns[1].SystemPrompt)
	told(t, "pipeline.work", turns[1].Prompt)
	told(t, "pipeline.review.system", turns[2].SystemPrompt)
	told(t, "pipeline.review", turns[2].Prompt)
	told(t, "pipeline.work-after-review", turns[3].Prompt)
	told(t, "pipeline.review-again", turns[4].Prompt)
}

// TASK-042: what a check of a plan is told, what the plan's author is told of what it requires,
// and what the check is told when the plan comes back.
func TestWhatTheCheckOfAPlanAndThePlansAuthorAreTold(t *testing.T) {
	b := newBench(t)
	id := b.withCheckedPlan(t, 2)
	b.engine.script = said("Steps — 1. export.go: write the header once.", planCheckFix,
		"Steps — 1. export.go: write the header once, as docs/questions.md:59 says.", planCheckOK, accountOfTheWork, verdictOK)

	b.startPipeline(t, id)
	b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 6)
	told(t, "pipeline.plan-check", turns[1].Prompt)
	told(t, "pipeline.plan-after-check", turns[2].Prompt)
	told(t, "pipeline.plan-check-again", turns[3].Prompt)
}

func TestWhatALeadAndAPartOfItsTeamAreTold(t *testing.T) {
	b := newBench(t)
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: accountOfTheWork}

	b.teamed(t)

	turns := b.engine.asked()
	require.Len(t, turns, 3, "the lead and two parts, one after the other")
	told(t, "team.lead.system", turns[0].SystemPrompt)
	told(t, "team.lead", turns[0].Prompt)
	told(t, "team.part-with-a-dependency", turns[2].Prompt)
}

func TestWhatARacesJudgeIsTold(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: accountOfTheWork}
	b.place.diff = "diff --git a/export.go b/export.go"
	tasks := b.raced(t, twoContenders)

	b.engine.script = []agenttasks.Outcome{{Text: `{"ranking":[{"id":"A","rank":1,"reason":"Smaller."},{"id":"B","rank":2,"reason":"Larger."}],"summary":"A."}`}}
	_, err := b.runner.Compare(t.Context(), tasks[0].GroupID)
	require.NoError(t, err)

	told(t, "race.judge.system", b.engine.asked()[2].SystemPrompt)
}

// Every prompt the package keeps as a file is there and says something: `brief` answers "" for a
// name it does not have, and a turn told nothing would run all the same.
func TestEveryPromptThePackageNamesIsKept(t *testing.T) {
	for _, prompt := range []struct{ name, value string }{
		{"SystemPrompt", agenttasks.SystemPrompt},
		{"ReadOnlySystemPrompt", agenttasks.ReadOnlySystemPrompt},
		{"ContextStepSystemPrompt", agenttasks.ContextStepSystemPrompt},
	} {
		assert.NotEmpty(t, prompt.value, prompt.name)
	}
	for _, role := range agenttasks.Roles() {
		assert.True(t, strings.HasPrefix(role.Prompt, "You are "), "role %s is told who it is", role.ID)
		sentences := strings.Count(role.Prompt, ". ") + 1
		assert.GreaterOrEqual(t, sentences, 3, "role %s says what to care about, what to deliver and what to leave alone", role.ID)
		assert.LessOrEqual(t, sentences, 6, "role %s is a role, not a manual", role.ID)
	}

	// The five headings a writing turn ends under are what the card, the next step and a part
	// that depends on this one read.
	for _, heading := range []string{"Summary —", "Changes —", "Verification —", "Decisions —", "Not done —"} {
		assert.Contains(t, agenttasks.SystemPrompt, heading)
	}
	// And the sections a plan is asked for are what the step that carries it out is handed.
	plan := readPrompt(t, "step-plan")
	for _, heading := range []string{"Acceptance criteria —", "Findings —", "Approach —", "Steps —", "Risks —", "Out of scope —", "Assumptions —"} {
		assert.Contains(t, plan, heading)
	}
}

func readPrompt(t *testing.T, name string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("prompts", name+".txt")) //nolint:gosec // this package's own prompts
	require.NoError(t, err)
	return string(text)
}

// No prompt shouts: the engines these are written for follow a plain instruction, and one in
// capitals is over-applied (the vendors' own guidance, TASK-038). Headings are the exception —
// short lines with nothing after them.
func TestNoPromptShouts(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("prompts", "*.txt"))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, file := range files {
		text, err := os.ReadFile(file) //nolint:gosec // this package's own prompts
		require.NoError(t, err)
		for _, word := range []string{"CRITICAL", "IMPORTANT", "MUST", "NEVER", "ALWAYS"} {
			assert.NotContains(t, string(text), word, file)
		}
		assert.NotContains(t, string(text), "{{ ", file)
	}
}

func TestAReviewerIsRemindedFromItsSecondRoundWhatItRequired(t *testing.T) {
	const again = "This is another round of your review"

	t.Run("the round after it required a fix", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		b.engine.script = said("the plan", accountOfTheWork, verdictFix, accountOfTheFix, verdictOK)

		b.startPipeline(t, planReview)
		b.finished(t)

		turns := b.engine.asked()
		require.Len(t, turns, 5)
		assert.NotContains(t, turns[2].Prompt, again, "a first round has nothing to be reminded of")
		assert.Contains(t, turns[4].Prompt, again)
		reminder, rest, found := strings.Cut(turns[4].Prompt, "Review the change below")
		require.True(t, found, "and then it is told how to review, as the first time")
		assert.Contains(t, reminder, "export.go:40")
		assert.Contains(t, reminder, "the header row is written twice")
		assert.Contains(t, reminder, "What the author says it did about them:\n\nSummary — the header row is written once.",
			"where a requirement the author refused would be argued")
		assert.Contains(t, rest, "Change:\ndiff --git", "it reads the whole change again")
		assert.NotContains(t, turns[4].Prompt, "{{", "every placeholder is filled")
	})

	t.Run("each reviewer of a pipeline with two is reminded of its own", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		const securityFix = `{"verdict":"fix","must":[{"file":"export.go","line":7,"text":"the file name reaches a shell unquoted"}],"should":[],"nit":[]}`
		b.engine.script = said("the plan", accountOfTheWork, verdictOK, securityFix, accountOfTheFix, verdictOK, verdictOK)

		b.startPipeline(t, "plan-implement-double-review")
		b.finished(t)

		turns := b.engine.asked()
		require.Len(t, turns, 7, "plan, work, review, security, the fix, review, security")
		assert.NotContains(t, turns[5].Prompt, again, "the reviewer that passed the change required nothing")
		assert.Contains(t, turns[6].Prompt, again)
		assert.Contains(t, turns[6].Prompt, "the file name reaches a shell unquoted")
	})

	t.Run("a pipeline gone on with after a halt still knows what its reviewer required", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		b.engine.script = said("the plan", accountOfTheWork, verdictFix)
		b.engine.failAt = map[int]error{3: assert.AnError}
		b.startPipeline(t, planReview)
		halted := b.finished(t)
		require.Equal(t, agenttasks.ProgressHalted, halted.Progress.State)
		require.Equal(t, "implement", halted.Progress.Step, "the fix the reviewer required is where it stopped")

		b.engine.failAt = nil
		b.engine.script = said(accountOfTheFix, verdictOK)
		b.resumed(t, agenttasks.StartRequest{}, 6)

		review := b.engine.asked()[5]
		assert.Contains(t, review.Prompt, again)
		assert.Contains(t, review.Prompt, "the header row is written twice")
	})
}

func TestAPartIsToldTheTeamsApproachAndWhatItsDependenciesDelivered(t *testing.T) {
	b := newBench(t)
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Summary — added ExportRow in export/model.go.\nVerification — go test ./export passed."}

	b.teamed(t)

	turns := b.engine.asked()
	require.Len(t, turns, 3)
	first, second := turns[1].Prompt, turns[2].Prompt
	assert.Contains(t, first, "The approach the team follows: One after the other.")
	assert.NotContains(t, first, "What they say they delivered", "a part that depends on nothing")
	assert.Contains(t, second, "The approach the team follows: One after the other.")
	assert.Contains(t, second, "- First: Summary — added ExportRow in export/model.go. Verification — go test ./export passed.",
		"on one line, under the title of the part that wrote it")
	assert.Contains(t, second, "read that code before you build on it")
	assert.True(t, strings.HasPrefix(second, "Do the second."), "its own goal comes first")
}

func TestALeadIsToldToWriteGoalsThatStandAlone(t *testing.T) {
	b := newBench(t)
	b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
	b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}

	b.teamed(t)

	lead := b.engine.asked()[0].Prompt
	assert.Contains(t, lead, "At most 8 parts")
	assert.Contains(t, lead, "`role` is one of: architect, developer, backend, frontend, qa, reviewer, security.")
	assert.Contains(t, lead, "Write each goal to stand alone")
	assert.NotContains(t, lead, "{{", "every placeholder is filled")
	assert.Contains(t, lead, "Task:\nAdd the export.")
}
