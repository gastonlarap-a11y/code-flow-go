package agenttasks_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
)

// TASK-044: a step that wrote and was refused something stops the pipeline for the person, who
// allows what it needed and has it repeated, or goes on without it.

var (
	dockerRefused = agenttasks.Refused{Tool: "Bash", What: "docker ps | head -3", Outside: true}
	commitRefused = agenttasks.Refused{Tool: "Bash", What: `cd . && git commit -m "wip"`}
)

func writeThenReview() agenttasks.Pipeline {
	return agenttasks.Pipeline{
		Name: "Write and review", MaxMinutes: 60,
		Steps: []agenttasks.Step{
			{ID: "write", Kind: agenttasks.StepWork, Role: "developer"},
			{ID: "review", Kind: agenttasks.StepReview, Role: "reviewer", OnFail: "write", Retries: 1},
		},
	}
}

// refusedIn is a turn's answer with what it was refused.
func refusedIn(text, session string, refused ...agenttasks.Refused) agenttasks.Outcome {
	return agenttasks.Outcome{
		Text: text, SessionID: session,
		Seen: &agenttasks.Seen{Tools: map[string]int{"Bash": 2}, Refused: refused},
	}
}

func TestWhatIsThePersonsToDecideLeavesOutCommitAndPush(t *testing.T) {
	cases := []struct {
		name    string
		refused []agenttasks.Refused
		want    []agenttasks.Refused
	}{
		{"nothing refused", []agenttasks.Refused{}, []agenttasks.Refused{}},
		{"a command", []agenttasks.Refused{dockerRefused}, []agenttasks.Refused{dockerRefused}},
		{"a commit after another command", []agenttasks.Refused{commitRefused}, []agenttasks.Refused{}},
		{"a push", []agenttasks.Refused{{Tool: "Bash", What: "git push origin HEAD"}}, []agenttasks.Refused{}},
		{"a commit piped", []agenttasks.Refused{{Tool: "Bash", What: "git add -A; git commit -m x | cat"}}, []agenttasks.Refused{}},
		{
			"git with another verb, and a commit that is not git's",
			[]agenttasks.Refused{{Tool: "Bash", What: "git fetch origin"}, {Tool: "Bash", What: "svn commit"}},
			[]agenttasks.Refused{{Tool: "Bash", What: "git fetch origin"}, {Tool: "Bash", What: "svn commit"}},
		},
		{
			"a page that names one is not a command",
			[]agenttasks.Refused{{Tool: "WebFetch", What: "git push"}},
			[]agenttasks.Refused{{Tool: "WebFetch", What: "git push"}},
		},
		{"one of each", []agenttasks.Refused{commitRefused, dockerRefused}, []agenttasks.Refused{dockerRefused}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, agenttasks.Decidable(&agenttasks.Activity{Refused: tc.refused}))
		})
	}
	assert.Empty(t, agenttasks.Decidable(nil))
}

func TestAStepThatWasRefusedSomethingStopsThePipeline(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go"
	own := b.saved(t, writeThenReview())
	b.engine.script = []agenttasks.Outcome{refusedIn("Added the export; could not run Docker.", "conv-a", dockerRefused, commitRefused)}

	b.startPipeline(t, own.ID)
	task := b.finished(t)

	require.Len(t, b.engine.asked(), 1, "the review does not judge work its author could not verify")
	require.NotNil(t, task.Progress)
	assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Equal(t, "write", task.Progress.Step)
	assert.Equal(t, agenttasks.AwaitingRefused, task.Progress.Awaiting)
	assert.Contains(t, task.Progress.Note, `Step "write" finished, but it was refused 1 thing(s)`)
	assert.Contains(t, task.Progress.Note, "- Bash: docker ps | head -3")
	assert.NotContains(t, task.Progress.Note, "git commit", "a commit is refused to every turn: nothing to decide")
	assert.Equal(t, agenttasks.StatusActive, task.Status)
	assert.Equal(t, []string{b.place.worktree + " feat(agent): Export CSV"}, b.place.committed, "what it wrote is kept all the same")
	require.NoError(t, jsonwire.AssertNoNilSlices(task))
}

func TestWhatDoesNotStopAPipelineForARefusal(t *testing.T) {
	t.Run("only a commit or a push: the rule did its work", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		own := b.saved(t, writeThenReview())
		b.engine.script = []agenttasks.Outcome{refusedIn("Added the export.", "conv-a", commitRefused), {Text: verdictOK}}

		b.startPipeline(t, own.ID)
		task := b.finished(t)

		require.Len(t, b.engine.asked(), 2)
		assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	})

	t.Run("a step that only reads: its answer is what is judged", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		own := b.saved(t, writeThenReview())
		b.engine.script = []agenttasks.Outcome{{Text: "Added the export."}, refusedIn(verdictOK, "conv-b", dockerRefused)}

		b.startPipeline(t, own.ID)
		task := b.finished(t)

		assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
		assert.Equal(t, agenttasks.StatusReview, task.Status)
	})

	t.Run("a step whose verification failed goes back to its work, as ever", func(t *testing.T) {
		b := newBench(t)
		b.place.checks = []agenttasks.Check{{Command: "go test ./...", Passed: false, Output: "FAIL"}, {Command: "go test ./...", Passed: true}}
		b.engine.script = []agenttasks.Outcome{refusedIn("Added the export.", "conv-a", dockerRefused), {Text: "Fixed it."}}

		b.startPipeline(t, repair)
		task := b.finished(t)

		turns := b.engine.asked()
		require.Len(t, turns, 2)
		assert.Contains(t, turns[1].Prompt, "FAILED")
		assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	})

	t.Run("a task of a race: its card stands for the group", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		b.engine.outcome = refusedIn("Added the export.", "", dockerRefused)

		tasks := b.racedThrough(t, repair)

		for _, contender := range tasks {
			assert.Equal(t, agenttasks.ProgressDone, contender.Progress.State)
			assert.Empty(t, contender.Progress.Awaiting)
		}
	})
}

func TestGoingOnWithoutWhatWasRefused(t *testing.T) {
	t.Run("the next step takes its turn", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		own := b.saved(t, writeThenReview())
		b.engine.script = []agenttasks.Outcome{refusedIn("Added the export; could not run Docker.", "conv-a", dockerRefused), {Text: verdictOK}}
		b.startPipeline(t, own.ID)
		b.finished(t)

		task := b.resumed(t, agenttasks.StartRequest{Approve: true}, 2)

		review := b.engine.asked()[1]
		assert.True(t, review.ReadOnly)
		assert.Contains(t, review.Prompt, "diff --git a/export.go")
		assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
		assert.Equal(t, agenttasks.StatusReview, task.Status)
		assert.Contains(t, task.Result, "Added the export; could not run Docker.")
	})

	t.Run("past the last step there is no turn to take: the run ends as that step left it", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		b.place.pending = [][]agenttasks.FolderFile{{}, {{Path: "decisions/ADR-007.md", Added: 24}}}
		own := b.saved(t, writeThenRecord("Write and record"))
		b.engine.script = []agenttasks.Outcome{{Text: "Added the export."}, refusedIn("Wrote ADR-007.", "conv-b", dockerRefused)}
		b.startPipeline(t, own.ID)
		halted := b.finished(t)
		require.Equal(t, agenttasks.AwaitingRefused, halted.Progress.Awaiting)
		require.Equal(t, "record", halted.Progress.Step)
		require.Len(t, halted.Progress.Updated, 1, "what the step left is on the card while it waits")

		answered, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Approve: true})
		require.NoError(t, err)
		// The answer is the task as it ended: no new turn tells it from the event that said so, and
		// one read while the task still waited would put its card back to waiting.
		require.NotNil(t, answered.Progress)
		assert.Equal(t, agenttasks.ProgressDone, answered.Progress.State)
		assert.Empty(t, answered.Progress.Awaiting)
		assert.Equal(t, agenttasks.StatusReview, answered.Status)
		task := b.rests(t, b.task.ID, agenttasks.ProgressDone)

		assert.Len(t, b.engine.asked(), 2, "nothing ran again")
		assert.Equal(t, agenttasks.StatusReview, task.Status)
		assert.Contains(t, task.Result, "Added the export.")
		assert.Contains(t, task.Result, "Context folder "+docsFolder+" — 1 file(s) changed, NOT committed:")
		require.Len(t, task.Progress.Updated, 1)
		assert.Empty(t, task.Progress.Awaiting)
		require.NoError(t, jsonwire.AssertNoNilSlices(task))
	})
}

func TestAStepIsRepeatedOnceWhatItNeededIsAllowed(t *testing.T) {
	t.Run("a work step, in its own conversation, told why and what the person added", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		own := b.saved(t, writeThenReview())
		b.engine.script = []agenttasks.Outcome{
			refusedIn("Added the export; could not run Docker.", "conv-a", dockerRefused),
			{Text: "Added the export; the container tests pass.", SessionID: "conv-a"},
			{Text: verdictOK},
		}
		b.startPipeline(t, own.ID)
		b.finished(t)

		task := b.resume(t, "Allowed: Bash(docker ps *), Bash(head *)", 3)

		turns := b.engine.asked()
		again := turns[1]
		assert.Equal(t, "conv-a", again.SessionID)
		assert.False(t, again.ReadOnly)
		told(t, "pipeline.work-after-refusal", again.Prompt)
		assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
		assert.Contains(t, task.Result, "the container tests pass")

		runs, err := b.store.Runs(t.Context(), b.task.ID)
		require.NoError(t, err)
		require.Len(t, runs, 3)
		assert.Equal(t, "Allowed: Bash(docker ps *), Bash(head *)", runs[1].Message, "what the person said is kept with the turn it began")
	})

	t.Run("with nothing added it is still told why it is asked again", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		own := b.saved(t, writeThenReview())
		b.engine.script = []agenttasks.Outcome{refusedIn("Added the export.", "conv-a", dockerRefused), {Text: "Verified."}, {Text: verdictOK}}
		b.startPipeline(t, own.ID)
		b.finished(t)

		b.resume(t, "", 3)

		again := b.engine.asked()[1].Prompt
		assert.Contains(t, again, "some of your calls were refused")
		assert.NotContains(t, again, "The person adds")
		assert.NotContains(t, again, "Continue with the task")
	})

	t.Run("refused again, it stops again", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		own := b.saved(t, writeThenReview())
		b.engine.script = []agenttasks.Outcome{
			refusedIn("Added the export.", "conv-a", dockerRefused),
			refusedIn("Still could not.", "conv-a", dockerRefused),
		}
		b.startPipeline(t, own.ID)
		b.finished(t)

		task := b.resume(t, "Allowed: Bash(docker ps *)", 2)

		assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
		assert.Equal(t, agenttasks.AwaitingRefused, task.Progress.Awaiting)
	})

	t.Run("a context step goes on from what its first turn left in the folder, and says once what is there", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		left := []agenttasks.FolderFile{{Path: "decisions/ADR-007.md", Added: 24}}
		b.place.pending = [][]agenttasks.FolderFile{{}, left}
		own := b.saved(t, writeThenRecord("Write and record"))
		b.engine.script = []agenttasks.Outcome{
			{Text: "Added the export."},
			refusedIn("Wrote ADR-007.", "conv-b", dockerRefused),
			{Text: "Wrote ADR-007 and its index line.", SessionID: "conv-b"},
		}
		b.startPipeline(t, own.ID)
		b.finished(t)
		b.folderIs([][]agenttasks.FolderFile{left, append(left, agenttasks.FolderFile{Path: "index.md", Added: 1})})

		task := b.resume(t, "Allowed: Bash(docker ps *)", 3)

		again := b.engine.asked()[2]
		assert.Equal(t, docsFolder, again.WorkDir)
		assert.Equal(t, "conv-b", again.SessionID)
		assert.Contains(t, again.Prompt, "some of your calls were refused")
		assert.Contains(t, again.Prompt, "The person adds:\nAllowed: Bash(docker ps *)")
		assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
		require.Len(t, task.Progress.Updated, 1, "one account of the folder, as it stands now")
		assert.Len(t, task.Progress.Updated[0].Files, 2)
		assert.Equal(t, "Wrote ADR-007 and its index line.", task.Progress.Updated[0].Summary)
	})
}

// What the card said of a run so far outlives a halt: how its last review read, and what that
// review noted without requiring.
func TestWhatTheCardSaidOfARunOutlivesAHalt(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go"
	b.place.pending = [][]agenttasks.FolderFile{{}, {{Path: "decisions/ADR-007.md", Added: 24}}}
	pipeline := writeThenReview()
	pipeline.Steps = append(pipeline.Steps, agenttasks.Step{ID: "record", Kind: agenttasks.StepContext, Folder: docsFolder, Prompt: "Record the decision."})
	own := b.saved(t, pipeline)
	b.engine.script = []agenttasks.Outcome{{Text: "Added the export."}, {Text: verdictOK}, refusedIn("Wrote ADR-007.", "conv-c", dockerRefused)}
	b.startPipeline(t, own.ID)
	halted := b.finished(t)
	require.Equal(t, agenttasks.AwaitingRefused, halted.Progress.Awaiting)

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Approve: true})
	require.NoError(t, err)
	task := b.rests(t, b.task.ID, agenttasks.ProgressDone)

	require.NotNil(t, task.Progress.Review)
	assert.Equal(t, "ok", task.Progress.Review.Verdict)
	assert.Equal(t, 1, task.Progress.Review.Should)
	assert.Contains(t, task.Result, "Reviewer's notes:")
	assert.Contains(t, task.Result, "name the constant")
}

// TASK-044: whether what nothing allowed is left to the engine's classifier is the workspace's
// choice, and reaches every turn that has a shell.
func TestATurnWithAShellIsLeftToTheClassifierWhereTheWorkspaceSaysSo(t *testing.T) {
	t.Run("a turn that writes and a step that reads in the task's checkout", func(t *testing.T) {
		b := newBench(t)
		b.place.auto = true
		b.place.diff = "diff --git a/export.go b/export.go"
		b.engine.script = said("1. touch export.go", "Added the export.", verdictOK)

		b.startPipeline(t, planReview)
		b.finished(t)

		for at, turn := range b.engine.asked() {
			assert.True(t, turn.Auto, "turn %d", at)
		}
	})

	t.Run("a judge has no shell: nothing of its is anyone's to classify", func(t *testing.T) {
		b := newBench(t)
		b.place.auto = true
		b.engine.outcome = agenttasks.Outcome{Text: "Added the export."}
		b.place.diff = "diff --git a/export.go b/export.go"
		tasks := b.raced(t, twoContenders)

		b.engine.script = []agenttasks.Outcome{{Text: `{"ranking":[{"id":"A","rank":1,"reason":"Smaller."},{"id":"B","rank":2,"reason":"Larger."}],"summary":"A."}`}}
		_, err := b.runner.Compare(t.Context(), tasks[0].GroupID)
		require.NoError(t, err)

		assert.False(t, b.engine.asked()[2].Auto)
	})

	t.Run("a workspace that holds its agents to its rules", func(t *testing.T) {
		b := newBench(t)

		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
		require.NoError(t, err)
		b.settled(t)

		assert.False(t, b.engine.asked()[0].Auto)
	})
}
