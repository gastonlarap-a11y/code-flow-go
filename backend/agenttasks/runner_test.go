package agenttasks_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
)

// fakeEngine answers each turn with what the test queued, when the test lets it.
type fakeEngine struct {
	mu      sync.Mutex
	turns   []agenttasks.Turn
	stopped []string
	// gate, when set, holds every turn until it is closed or the turn is stopped.
	gate    chan struct{}
	halt    chan struct{}
	outcome agenttasks.Outcome
	err     error
	// script, while it has any left, answers the turns in order instead of outcome.
	script []agenttasks.Outcome
	// failAt fails the turn of that number, counted from 0, before the script is read.
	failAt map[int]error
}

func (e *fakeEngine) Turn(_ context.Context, _ string, turn agenttasks.Turn) (agenttasks.Outcome, error) {
	e.mu.Lock()
	e.turns = append(e.turns, turn)
	gate, halt := e.gate, e.halt
	if err := e.failAt[len(e.turns)-1]; err != nil {
		e.mu.Unlock()
		return agenttasks.Outcome{SessionID: "conv-failed"}, err
	}
	if len(e.script) > 0 {
		next := e.script[0]
		e.script = e.script[1:]
		e.mu.Unlock()
		return next, nil
	}
	e.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-halt:
			return agenttasks.Outcome{}, errors.New("killed")
		}
	}
	return e.outcome, e.err
}

func (e *fakeEngine) Stop(runID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopped = append(e.stopped, runID)
	if e.halt != nil {
		close(e.halt)
		e.halt = nil
	}
}

func (e *fakeEngine) asked() []agenttasks.Turn {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]agenttasks.Turn(nil), e.turns...)
}

// fakePlace is a project folder and the worktrees made of it.
type fakePlace struct {
	mu sync.Mutex
	// folders are the workspace's context folders (AGT-028).
	folders []extradirs.Dir
	// instructions is what the person wrote for every agent of the workspace (TASK-021).
	instructions string
	// protected are the workspace's protected commands (AGT-030).
	protected []string
	// allowed are the rules the workspace allows its agents without asking (TASK-040).
	allowed []string
	// auto is the workspace leaving the rest to the engine's classifier (TASK-044).
	auto bool
	// skills is the folder the workspace's skills were staged in for a turn (TASK-046).
	skills string
	// strays, when set, is how many uncommitted files each asking finds, the last one repeating:
	// what a turn that was only to read left behind (TASK-039). restored records what was put back,
	// and restoreErr is what putting it back answers.
	strays     []int
	restored   []string
	restoreErr error
	// What a context step meets in its folder (TASK-020): the uncommitted files on each asking,
	// or the reason it may not update it.
	pending     [][]agenttasks.FolderFile
	folderErr   error
	folderAsked []string
	repo        string
	worktree    string
	opened      []string
	committed   []string
	discarded   []string
	// commitErr is what every commit answers instead of committing: a hook that refuses it, a
	// repository with no identity. uncommitted is how many files a worktree is found to hold.
	commitErr   error
	uncommitted int
	// from is the branch each worktree was made from, "" for where the project stands.
	from   []string
	merged []string
	// conflicts answers the n-th merge (from 1) with these paths instead of merging.
	conflicts map[int][]string
	// What settling a conflict meets (TASK-019): the files the integration branch conflicts on in
	// the part's checkout, whether merging it there fails, and the files still carrying markers
	// after the agent's turn. mergedInto and abandoned record what was asked.
	inConflict   []string
	mergeIntoErr error
	unresolved   []string
	mergedInto   []string
	abandoned    []string
	// another makes the folder of a worktree after the first.
	another func() string
	// checks are the verification command's results in order; the last one repeats. None is a
	// project without a command.
	checks []agenttasks.Check
	// diff is what a review step is shown.
	diff  string
	roles map[string]agenttasks.Role
	// agents are the workspace's agents by id, for a turn the person gave one (TASK-026).
	agents map[string]agenttasks.Role
	// squashed are the hand-overs asked for (TASK-025); squashErr is what the next one answers.
	squashed  []string
	squashErr error
	// tools is what a turn is handed to ask (TASK-037), and readTools what a read-only one is when
	// it differs; toolsAsked records each asking and toolsRemoved how many were taken away again.
	tools        agenttasks.Toolbox
	readTools    *agenttasks.Toolbox
	toolsAsked   []toolsAsk
	toolsRemoved int
}

// toolsAsk is one asking for a turn's tools.
type toolsAsk struct {
	repo, root string
	readOnly   bool
}

func (p *fakePlace) ProjectPath(context.Context, string) (string, error) { return p.repo, nil }

func (p *fakePlace) Fork(_ context.Context, _, name string) (string, error) {
	return "agent/" + name, nil
}

func (p *fakePlace) Merge(_ context.Context, _, branch, target string) ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.merged = append(p.merged, branch+" → "+target)
	if conflicts, has := p.conflicts[len(p.merged)]; has {
		return conflicts, nil
	}
	return nil, nil
}

func (p *fakePlace) MergeInto(_ context.Context, path, target string) ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.mergedInto = append(p.mergedInto, target+" → "+path)
	return p.inConflict, p.mergeIntoErr
}

func (p *fakePlace) Unresolved(context.Context, string, []string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.unresolved
}

func (p *fakePlace) Abandon(_ context.Context, path string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.abandoned = append(p.abandoned, path)
	return nil
}

func (p *fakePlace) Open(_ context.Context, _, name, from string) (string, string, string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.opened = append(p.opened, name)
	p.from = append(p.from, from)
	// The first worktree is the one the tests know; each one after it is a folder of its own.
	dir := p.worktree
	if len(p.opened) > 1 && p.another != nil {
		dir = p.another()
	}
	return dir, "agent/" + name, "base000", nil
}

func (p *fakePlace) Verify(context.Context, string, string) (agenttasks.Check, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.checks) == 0 {
		return agenttasks.Check{}, false
	}
	check := p.checks[0]
	if len(p.checks) > 1 {
		p.checks = p.checks[1:]
	}
	return check, true
}

func (p *fakePlace) Changes(context.Context, string, string, int) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.diff, nil
}

func (p *fakePlace) Measure(context.Context, string, string) (agenttasks.Size, error) {
	return agenttasks.Size{Files: 2, Added: 30, Removed: 4}, nil
}

func (p *fakePlace) Discard(_ context.Context, _, path string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.discarded = append(p.discarded, path)
	return os.RemoveAll(path)
}

// Tools answers the toolbox the test set, recording what it was asked for and that it was taken
// away again.
func (p *fakePlace) Tools(_ context.Context, repo, root string, readOnly bool) (agenttasks.Toolbox, func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.toolsAsked = append(p.toolsAsked, toolsAsk{repo: repo, root: root, readOnly: readOnly})
	box := p.tools
	if readOnly && p.readTools != nil {
		box = *p.readTools
	}
	return box, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.toolsRemoved++
	}
}

func (p *fakePlace) Protected(context.Context, string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.protected
}

func (p *fakePlace) Instructions(context.Context, string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.instructions
}

func (p *fakePlace) Reach(context.Context, string, string) (string, []extradirs.Dir) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.folders) == 0 {
		return "", nil
	}
	return "CONTEXT FOLDERS", p.folders
}

// ContextFolder answers what the folder is scripted to hold: pending[n] on the n-th asking (the
// last one from then on), or folderErr.
func (p *fakePlace) ContextFolder(_ context.Context, _, folder string) ([]agenttasks.FolderFile, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.folderAsked = append(p.folderAsked, folder)
	if p.folderErr != nil {
		return nil, p.folderErr
	}
	if len(p.pending) == 0 {
		return []agenttasks.FolderFile{}, nil
	}
	at := min(len(p.folderAsked), len(p.pending)) - 1
	return p.pending[at], nil
}

func (p *fakePlace) Role(_ context.Context, _, role string) (agenttasks.Role, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	found, has := p.roles[role]
	return found, has
}

func (p *fakePlace) Agent(_ context.Context, _, id string) (agenttasks.Role, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	found, has := p.agents[id]
	return found, has
}

func (p *fakePlace) Squash(_ context.Context, path, base, message string, paths []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.squashed = append(p.squashed, path+" "+base+" "+message+" "+strings.Join(paths, ","))
	return p.squashErr
}

func (p *fakePlace) Commit(_ context.Context, path, message string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.commitErr != nil {
		return false, p.commitErr
	}
	p.committed = append(p.committed, path+" "+message)
	return true, nil
}

func (p *fakePlace) Pending(context.Context, string) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.strays) > 0 {
		count := p.strays[0]
		if len(p.strays) > 1 {
			p.strays = p.strays[1:]
		}
		return count, nil
	}
	return p.uncommitted, nil
}

func (p *fakePlace) Allowed(context.Context, string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.allowed
}

func (p *fakePlace) Auto(context.Context, string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.auto
}

func (p *fakePlace) Skills(context.Context, string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.skills
}

func (p *fakePlace) Restore(_ context.Context, path string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.restored = append(p.restored, path)
	return p.restoreErr
}

type changes struct {
	mu    sync.Mutex
	tasks []agenttasks.Task
}

func (c *changes) Emit(name string, payload any) {
	if name != agenttasks.EventChanged {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tasks = append(c.tasks, payload.(agenttasks.Task)) //nolint:forcetypeassert // the event's payload is a Task, and a test that panics on anything else is the assertion
}

func (c *changes) all() []agenttasks.Task {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]agenttasks.Task(nil), c.tasks...)
}

func (c *changes) last() (agenttasks.Task, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.tasks) == 0 {
		return agenttasks.Task{}, false
	}
	return c.tasks[len(c.tasks)-1], true
}

type bench struct {
	store  *agenttasks.Store
	engine *fakeEngine
	place  *fakePlace
	events *changes
	runner *agenttasks.Runner
	task   agenttasks.Task
}

func newBench(t *testing.T) *bench {
	t.Helper()
	store, _ := newStore(t)
	b := &bench{
		store:  store,
		engine: &fakeEngine{},
		place:  &fakePlace{repo: t.TempDir(), worktree: t.TempDir(), another: t.TempDir},
		events: &changes{},
	}
	b.runner = agenttasks.NewRunner(store, b.engine, b.place, b.events)
	task, err := store.Save(t.Context(), agenttasks.Task{WorkspaceID: "w1", ProjectID: new("p1"), Title: "Export CSV", Goal: "Add the export."})
	require.NoError(t, err)
	b.task = task
	return b
}

// settled waits until the task's latest turn is no longer live, and answers the task.
func (b *bench) settled(t *testing.T) agenttasks.Task {
	t.Helper()
	// The turn's goroutine announces the task one last time once everything about its end is
	// stored — the row, the commit, the card's move — and that announcement is the only one that
	// carries a turn that is over. It has to be about the task's latest turn, not an earlier one.
	var task agenttasks.Task
	require.Eventually(t, func() bool {
		last, ok := b.events.last()
		if !ok || last.Run == nil || last.Run.State == agenttasks.RunQueued || last.Run.State == agenttasks.RunRunning {
			return false
		}
		var err error
		task, err = b.store.Get(t.Context(), b.task.ID)
		return err == nil && task.Run != nil && task.Run.ID == last.Run.ID
	}, 10*time.Second, 5*time.Millisecond)
	// And that announcement comes a moment before the goroutine lets the task go.
	require.Eventually(t, func() bool { return !b.runner.Busy(b.task.ID) }, 5*time.Second, 5*time.Millisecond)
	return task
}

// TASK-005: a turn in a worktree of its own, to the end — answered, measured, committed, and the
// card moved to Review.
func TestATaskRunsUnattendedAndLandsInReview(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{
		Text: "Added the export; tests pass.", SessionID: "conv-1", Provider: "claude", Model: "opus",
		BilledTokens: new(int64(1200)), CachedTokens: new(int64(9000)), CostUSD: new(0.42),
	}

	started, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
	require.NoError(t, err)
	assert.Equal(t, agenttasks.StatusActive, started.Status)
	require.NotNil(t, started.Run)
	assert.Equal(t, b.place.worktree, started.Run.WorkPath)
	assert.Equal(t, b.place.repo, started.Run.RepoPath)
	assert.Contains(t, started.Run.Branch, "agent/task-export-csv-")

	task := b.settled(t)
	assert.Equal(t, agenttasks.StatusReview, task.Status)
	assert.Equal(t, "Added the export; tests pass.", task.Result)
	assert.Equal(t, agenttasks.RunDone, task.Run.State)
	assert.Equal(t, "conv-1", task.Run.SessionID)
	assert.Equal(t, "opus", task.Run.Model)
	assert.NotEmpty(t, task.Run.EndedAt)
	assert.Equal(t, int64(1200), task.SpentTokens)
	assert.InDelta(t, 0.42, task.SpentUSD, 1e-9)

	asked := b.engine.asked()
	require.Len(t, asked, 1)
	assert.Equal(t, "Add the export.", asked[0].Prompt)
	assert.Equal(t, b.place.worktree, asked[0].WorkDir)
	assert.Equal(t, agenttasks.SystemPrompt, asked[0].SystemPrompt)
	assert.False(t, asked[0].ReadOnly)
	assert.Equal(t, []string{b.place.worktree + " feat(agent): Export CSV"}, b.place.committed)

	runs, err := b.store.Runs(t.Context(), b.task.ID)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	require.NoError(t, jsonwire.AssertNoNilSlices(runs))
}

// A workspace's context folders reach an unattended turn as they reach a console (AGT-028): the
// folders themselves, and the note about them after what every turn is told.
func TestATurnIsHandedTheWorkspacesContextFolders(t *testing.T) {
	b := newBench(t)
	b.place.folders = []extradirs.Dir{{Path: "/work/docs"}, {Path: "/work/notes", Writable: true}}

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
	require.NoError(t, err)
	b.settled(t)

	asked := b.engine.asked()
	require.Len(t, asked, 1)
	assert.Equal(t, b.place.folders, asked[0].Folders)
	assert.Equal(t, agenttasks.SystemPrompt+"\n\nCONTEXT FOLDERS", asked[0].SystemPrompt)
}

// TASK-021: what the person wrote for every agent of the workspace reaches a background turn as it
// reaches a console — before the folders' note, and with or without folders.
func TestATurnIsToldTheWorkspacesInstructions(t *testing.T) {
	told := agenttasks.SystemPrompt + "\n\n" + agenttasks.WorkspaceInstructionsHeading + "\nAsk before touching QA."

	cases := []struct {
		name    string
		folders []extradirs.Dir
		want    string
	}{
		{"with no context folders", nil, told},
		{"and then about its context folders", []extradirs.Dir{{Path: "/work/docs"}}, told + "\n\nCONTEXT FOLDERS"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newBench(t)
			b.place.instructions = "Ask before touching QA."
			b.place.folders = tc.folders

			_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
			require.NoError(t, err)
			b.settled(t)

			asked := b.engine.asked()
			require.Len(t, asked, 1)
			assert.Equal(t, tc.want, asked[0].SystemPrompt)
		})
	}
}

// AGT-030: a turn is refused the workspace's protected commands, and told which they are.
func TestATurnIsRefusedTheWorkspacesProtectedCommands(t *testing.T) {
	b := newBench(t)
	b.place.protected = []string{"terraform apply *", "az *"}

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
	require.NoError(t, err)
	b.settled(t)

	asked := b.engine.asked()
	require.Len(t, asked, 1)
	assert.Equal(t, b.place.protected, asked[0].Protected)
	assert.Contains(t, asked[0].SystemPrompt, "PROTECTED COMMANDS\n")
	assert.Contains(t, asked[0].SystemPrompt, "- terraform apply *\n- az *\n")

	t.Run("and a workspace that protects none says nothing", func(t *testing.T) {
		b := newBench(t)
		_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
		require.NoError(t, err)
		b.settled(t)

		assert.Empty(t, b.engine.asked()[0].Protected)
		assert.Equal(t, agenttasks.SystemPrompt, b.engine.asked()[0].SystemPrompt)
	})
}

// The turn after the first goes on where that one worked, in the same conversation, and is told
// what the person wrote.
func TestAFollowUpContinuesWhereTheTaskWorked(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: "first", SessionID: "conv-1"}
	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
	require.NoError(t, err)
	b.settled(t)

	b.engine.outcome = agenttasks.Outcome{Text: "second", SessionID: "conv-1"}
	_, err = b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Message: "  Use semicolons.  "})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(b.engine.asked()) == 2 }, 5*time.Second, 5*time.Millisecond)
	task := b.settled(t)

	second := b.engine.asked()[1]
	assert.Equal(t, "Use semicolons.", second.Prompt)
	assert.Equal(t, "conv-1", second.SessionID)
	assert.Equal(t, b.place.worktree, second.WorkDir)
	assert.Len(t, b.place.opened, 1, "no second worktree")
	assert.Equal(t, "second", task.Result)
}

// TASK-008: a console opened on a turn's work and removed since still has its name on the task.
// The next turn with no console is the task's own, and the task says so — a name left there hid
// what the turn waits for (its plan to approve, its work to merge) behind a console that is gone.
func TestATurnWithNoConsoleLetsGoOfTheOneTheTaskNamed(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: "first", SessionID: "conv-1"}
	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
	require.NoError(t, err)
	opened := b.settled(t)
	opened.ConsoleKey = "agent-removed-since"
	_, err = b.store.Save(t.Context(), opened)
	require.NoError(t, err)

	started, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Message: "Go on."})
	require.NoError(t, err)
	assert.Empty(t, started.ConsoleKey)
	assert.Empty(t, b.settled(t).ConsoleKey)
}

// Without a worktree the agent works in the project's folder, and nothing is committed there: that
// checkout is the person's.
func TestWithoutAWorktreeNothingIsCommitted(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: "done"}
	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID})
	require.NoError(t, err)

	task := b.settled(t)
	assert.Equal(t, b.place.repo, task.Run.WorkPath)
	assert.Empty(t, task.Run.Branch)
	assert.Empty(t, b.place.committed)
	assert.Nil(t, task.Run.BilledTokens, "an engine that reported no usage is not a free run")
	assert.Zero(t, task.SpentTokens)
}

func TestATurnThatFailsLeavesTheTaskWaitingOnThePerson(t *testing.T) {
	b := newBench(t)
	b.engine.err = errors.New("AUTH_EXPIRED: log in again")
	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID})
	require.NoError(t, err)

	task := b.settled(t)
	assert.Equal(t, agenttasks.RunFailed, task.Run.State)
	assert.Equal(t, "AUTH_EXPIRED: log in again", task.Run.Error, "the engine's own words, sentinel first")
	assert.Equal(t, agenttasks.StatusActive, task.Status)
	assert.Empty(t, b.place.committed)
}

// One turn per task, and stopping it ends the engine's process, not only the wait for it.
func TestATaskRunsOneTurnAtATimeAndCanBeStopped(t *testing.T) {
	b := newBench(t)
	b.engine.gate, b.engine.halt = make(chan struct{}), make(chan struct{})

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(b.engine.asked()) == 1 }, 5*time.Second, 5*time.Millisecond)

	_, err = b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID})
	require.ErrorIs(t, err, agenttasks.ErrBusy)

	assert.True(t, b.runner.Stop(b.task.ID))
	task := b.settled(t)
	assert.Equal(t, agenttasks.RunStopped, task.Run.State)
	assert.Empty(t, task.Run.Error)
	assert.Equal(t, agenttasks.StatusActive, task.Status)
	b.engine.mu.Lock()
	assert.Equal(t, []string{task.Run.ID}, b.engine.stopped)
	b.engine.mu.Unlock()

	require.Eventually(t, func() bool { return !b.runner.Stop(b.task.ID) }, 5*time.Second, 5*time.Millisecond,
		"nothing is left to stop once the turn is over")
}

// TASK-009: an agent is told when others are at work in the same repository, and only then.
func TestAnAgentIsToldWhenOthersWorkInTheSameRepository(t *testing.T) {
	b := newBench(t)
	b.engine.gate, b.engine.halt = make(chan struct{}), make(chan struct{})

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(b.engine.asked()) == 1 }, 5*time.Second, 5*time.Millisecond)

	second, err := b.store.Save(t.Context(), agenttasks.Task{WorkspaceID: "w1", ProjectID: new("p1"), Title: "Import CSV", Goal: "Add the import."})
	require.NoError(t, err)
	_, err = b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: second.ID, Worktree: true})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(b.engine.asked()) == 2 }, 5*time.Second, 5*time.Millisecond)

	turns := b.engine.asked()
	assert.NotContains(t, turns[0].SystemPrompt, agenttasks.ParallelNote, "alone when it started: nothing to say")
	assert.Contains(t, turns[1].SystemPrompt, agenttasks.ParallelNote)
	assert.True(t, strings.HasPrefix(turns[1].SystemPrompt, agenttasks.SystemPrompt), "added to what every turn is told, not instead of it")

	close(b.engine.gate)
	require.Eventually(t, func() bool {
		first, err1 := b.store.Get(t.Context(), b.task.ID)
		other, err2 := b.store.Get(t.Context(), second.ID)
		return err1 == nil && err2 == nil && first.Run.State == agenttasks.RunDone && other.Run.State == agenttasks.RunDone
	}, 10*time.Second, 5*time.Millisecond)
}

func TestATaskWithoutAProjectHasNowhereToRun(t *testing.T) {
	b := newBench(t)
	orphan, err := b.store.Save(t.Context(), agenttasks.Task{WorkspaceID: "w1", Title: "No project"})
	require.NoError(t, err)

	_, err = b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: orphan.ID})
	require.ErrorIs(t, err, agenttasks.ErrNoProject)
	_, err = b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: "nope"})
	require.ErrorIs(t, err, agenttasks.ErrNotFound)

	// Refused before anything was claimed: the task can be started once it has a project.
	orphan.ProjectID = new("p1")
	_, err = b.store.Save(t.Context(), orphan)
	require.NoError(t, err)
	_, err = b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: orphan.ID})
	require.NoError(t, err)
}

// No turn outlives the application: what the last process left marked as going is closed.
func TestTurnsLeftRunningAreClosedAtStartUp(t *testing.T) {
	b := newBench(t)
	run, err := b.store.BeginRun(t.Context(), agenttasks.Run{TaskID: b.task.ID, State: agenttasks.RunRunning})
	require.NoError(t, err)

	abandoned, err := b.store.AbandonRuns(t.Context())
	require.NoError(t, err)
	assert.Equal(t, int64(1), abandoned)

	task, err := b.store.Get(t.Context(), b.task.ID)
	require.NoError(t, err)
	assert.Equal(t, run.ID, task.Run.ID)
	assert.Equal(t, agenttasks.RunStopped, task.Run.State)
	assert.Contains(t, task.Run.Error, "closed")
	assert.NotEmpty(t, task.Run.EndedAt)
}

func TestTheRunCommands(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: "done"}
	registry := bridge.NewRegistry()
	agenttasks.Register(registry, agenttasks.Deps{Store: b.store, Runner: b.runner})
	service := bridge.NewService(registry, nil)

	invoke := func(method string, params map[string]any) string {
		t.Helper()
		raw, err := json.Marshal(params)
		require.NoError(t, err)
		out, err := service.Invoke(t.Context(), method, raw)
		require.NoError(t, err)
		return string(out)
	}

	started := invoke("start_agent_task_run", map[string]any{"request": map[string]any{"task_id": b.task.ID, "worktree": true}})
	assert.Contains(t, started, `"status":"active"`)
	assert.Contains(t, started, `"run":{`)
	b.settled(t)

	assert.Contains(t, invoke("list_agent_task_runs", map[string]any{"taskId": b.task.ID}), `"state":"done"`)
	assert.Equal(t, "null", invoke("stop_agent_task_run", map[string]any{"taskId": b.task.ID}),
		"stopping what is not running is not an error")
}
