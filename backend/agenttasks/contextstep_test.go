package agenttasks_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
)

// TASK-020: a pipeline's closing step that updates a context folder.

// docsFolder is an absolute path that needs no folder behind it: the fake workplace answers for it.
var docsFolder = filepath.Join(string(filepath.Separator), "work", "docs")

func writeThenRecord(name string) agenttasks.Pipeline {
	return agenttasks.Pipeline{
		Name: name, MaxMinutes: 60,
		Steps: []agenttasks.Step{
			{ID: "write", Kind: agenttasks.StepWork, Role: "developer"},
			{ID: "record", Kind: agenttasks.StepContext, Folder: docsFolder, Prompt: "  Record the decision this change makes.  "},
		},
	}
}

func (b *bench) saved(t *testing.T, pipeline agenttasks.Pipeline) agenttasks.Pipeline {
	t.Helper()
	own, err := b.store.SavePipeline(t.Context(), "w1", pipeline)
	require.NoError(t, err)
	return own
}

func TestAContextStepUpdatesItsFolderAndCommitsNothingThere(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go"
	b.place.pending = [][]agenttasks.FolderFile{
		{}, // before the step: the folder is clean
		{{Path: "decisions/ADR-007.md", Added: 24}, {Path: "index.md", Added: 1, Removed: 1}},
	}
	own := b.saved(t, writeThenRecord("Write and record"))
	b.engine.script = said("Added the export.", "Wrote ADR-007.")

	b.startPipeline(t, own.ID)
	task := b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 2)
	work, record := turns[0], turns[1]
	assert.Equal(t, b.place.worktree, work.WorkDir)

	assert.Equal(t, docsFolder, record.WorkDir, "the turn runs in the folder it updates")
	assert.False(t, record.ReadOnly)
	assert.Equal(t, []extradirs.Dir{{Path: b.place.worktree}}, record.Folders, "the task's checkout is handed over to be read, not written")
	assert.Contains(t, record.SystemPrompt, "Do not commit, push or publish anything")
	assert.NotContains(t, record.SystemPrompt, "CONTEXT FOLDERS", "it is told about its one folder, not the workspace's list")
	assert.Contains(t, record.Prompt, "Record the decision this change makes.")
	assert.Contains(t, record.Prompt, "Add the export.", "the task's goal")
	assert.Contains(t, record.Prompt, "Added the export.", "the work's own account")
	assert.Contains(t, record.Prompt, "diff --git a/export.go", "what the task changed")
	assert.Contains(t, record.Prompt, b.place.worktree)

	assert.Equal(t, []string{b.place.worktree + " feat(agent): Export CSV"}, b.place.committed,
		"the work step's commit and no other: nothing is ever committed in the folder")

	assert.Equal(t, agenttasks.StatusReview, task.Status)
	assert.Contains(t, task.Result, "Added the export.")
	assert.Contains(t, task.Result, "Context folder "+docsFolder+" — 2 file(s) changed, NOT committed:")
	assert.Contains(t, task.Result, "- decisions/ADR-007.md (+24 −0)")

	require.NotNil(t, task.Progress)
	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	require.Len(t, task.Progress.Updated, 1)
	update := task.Progress.Updated[0]
	assert.Equal(t, "record", update.Step)
	assert.Equal(t, docsFolder, update.Folder)
	assert.Equal(t, "Wrote ADR-007.", update.Summary)
	assert.Len(t, update.Files, 2)
	require.NoError(t, jsonwire.AssertNoNilSlices(task))

	runs, err := b.store.Runs(t.Context(), task.ID)
	require.NoError(t, err)
	require.Len(t, runs, 2)
	assert.Equal(t, b.place.worktree, runs[1].WorkPath, "the step's turn is one of the task's, in the place the task is worked on")
}

func TestAContextStepThatChangesNothingSaysSo(t *testing.T) {
	b := newBench(t)
	own := b.saved(t, writeThenRecord("Write and record"))
	b.engine.script = said("Added the export.", "Nothing to record.")

	b.startPipeline(t, own.ID)
	task := b.finished(t)

	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	assert.Contains(t, task.Result, "Context folder "+docsFolder+": nothing was changed.")
	require.Len(t, task.Progress.Updated, 1)
	assert.Empty(t, task.Progress.Updated[0].Files)
	require.NoError(t, jsonwire.AssertNoNilSlices(task))
}

func TestAContextStepStopsBeforeItsTurnWhenTheFolderIsNotItsToUpdate(t *testing.T) {
	tests := []struct {
		name    string
		arrange func(*fakePlace)
		want    string
	}{
		{
			name:    "the folder has uncommitted changes of someone's",
			arrange: func(p *fakePlace) { p.pending = [][]agenttasks.FolderFile{{{Path: "draft.md", Added: 3}}} },
			want:    "found 1 uncommitted file(s) in " + docsFolder + ": commit or discard them there, then resume",
		},
		{
			name:    "the folder may not be changed",
			arrange: func(p *fakePlace) { p.folderErr = errors.New("agents may not change this context folder") },
			want:    "cannot update " + docsFolder + ": agents may not change this context folder",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBench(t)
			tt.arrange(b.place)
			own := b.saved(t, writeThenRecord("Write and record"))
			b.engine.script = said("Added the export.")

			b.startPipeline(t, own.ID)
			task := b.finished(t)

			assert.Len(t, b.engine.asked(), 1, "no turn is spent in the folder")
			assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
			assert.Equal(t, "record", task.Progress.Step)
			assert.Contains(t, task.Progress.Note, tt.want)
			assert.Equal(t, agenttasks.StatusActive, task.Status, "it waits on the person")
		})
	}
}

func TestAHaltedContextStepResumesThereWithWhatThePersonAdds(t *testing.T) {
	b := newBench(t)
	b.place.pending = [][]agenttasks.FolderFile{{{Path: "draft.md", Added: 3}}}
	own := b.saved(t, writeThenRecord("Write and record"))
	b.engine.script = said("Added the export.")
	b.startPipeline(t, own.ID)
	require.Equal(t, agenttasks.ProgressHalted, b.finished(t).Progress.State)

	// The person committed their draft; the folder is clean, and the step leaves one file.
	b.place.mu.Lock()
	b.place.pending, b.place.folderAsked = [][]agenttasks.FolderFile{{}, {{Path: "decisions/ADR-007.md", Added: 24}}}, nil
	b.place.mu.Unlock()
	b.engine.script = said("Wrote ADR-007.")
	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Message: "Number it 007."})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(b.engine.asked()) == 2 }, 5*time.Second, 5*time.Millisecond)
	task := b.finished(t)

	record := b.engine.asked()[1]
	assert.Equal(t, docsFolder, record.WorkDir, "the step it stopped at, not the work again")
	assert.Contains(t, record.Prompt, "Record the decision this change makes.")
	assert.Contains(t, record.Prompt, "The person adds:\nNumber it 007.")
	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	assert.Len(t, b.place.opened, 1, "in the worktree the task already had")
}

func TestAContextStepIsHeldToWhatItCanDo(t *testing.T) {
	store, _ := newStore(t)
	cases := map[string]struct {
		change func(*agenttasks.Pipeline)
		want   string
	}{
		"no folder":                {func(p *agenttasks.Pipeline) { p.Steps[1].Folder = " " }, "needs the context folder it updates"},
		"a folder that is no path": {func(p *agenttasks.Pipeline) { p.Steps[1].Folder = "docs" }, "needs the context folder it updates"},
		"nothing to do there":      {func(p *agenttasks.Pipeline) { p.Steps[1].Prompt = "  " }, "needs to say what to do in its folder"},
		"a check":                  {func(p *agenttasks.Pipeline) { p.Steps[1].Check = true }, "cannot be checked, retried or sent back"},
		"retries":                  {func(p *agenttasks.Pipeline) { p.Steps[1].Retries = 1 }, "cannot be checked, retried or sent back"},
		"sent back somewhere":      {func(p *agenttasks.Pipeline) { p.Steps[1].OnFail = "write" }, "cannot be checked, retried or sent back"},
		"work sent back to it":     {func(p *agenttasks.Pipeline) { p.Steps[0].OnFail = "record" }, "updates a folder and not the task"},
		"a review sent back to it": {
			func(p *agenttasks.Pipeline) {
				p.Steps = append(p.Steps, agenttasks.Step{ID: "audit", Kind: agenttasks.StepReview, Role: "reviewer", OnFail: "record"})
			},
			"which does not write",
		},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			pipeline := writeThenRecord("Write and record")
			test.change(&pipeline)
			_, err := store.SavePipeline(t.Context(), "w1", pipeline)
			require.ErrorContains(t, err, test.want)
		})
	}

	t.Run("as stored: trimmed, and only a context step keeps a folder", func(t *testing.T) {
		pipeline := writeThenRecord("Write and record")
		pipeline.Steps[0].Folder, pipeline.Steps[0].Prompt = docsFolder, "ignored"
		saved, err := store.SavePipeline(t.Context(), "w1", pipeline)
		require.NoError(t, err)
		assert.Empty(t, saved.Steps[0].Folder)
		assert.Empty(t, saved.Steps[0].Prompt)
		assert.Equal(t, "Record the decision this change makes.", saved.Steps[1].Prompt)

		read, err := store.Pipeline(t.Context(), "w1", saved.ID)
		require.NoError(t, err)
		assert.Equal(t, saved, read)
	})
}

// Several tasks through one such pipeline would all write to the same folder at once.
func TestAPipelineThatUpdatesAFolderIsNotForARaceOrATeam(t *testing.T) {
	b := newBench(t)
	own := b.saved(t, writeThenRecord("Write and record"))

	_, err := b.runner.StartRace(t.Context(), agenttasks.RaceRequest{
		TaskID: b.task.ID, Pipeline: own.ID,
		Contenders: []agenttasks.Contender{{Provider: "claude"}, {Provider: "codex"}},
	})
	require.ErrorIs(t, err, agenttasks.ErrContextStepInGroup)

	_, err = b.runner.StartTeam(t.Context(), agenttasks.TeamRequest{TaskID: b.task.ID, Pipeline: own.ID})
	require.ErrorIs(t, err, agenttasks.ErrContextStepInGroup)

	assert.Empty(t, b.engine.asked())
	assert.Empty(t, b.place.opened)
}
