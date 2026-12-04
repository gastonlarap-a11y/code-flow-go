package ai_test

import (
	"context"
	"errors"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
)

// AI-062: a fix made in a worktree of the finding's branch.

// fakeWorktrees stands in for git: it records what was asked and answers as scripted.
type fakeWorktrees struct {
	dir       string          // where every worktree "is"
	refuse    map[string]bool // bases Open refuses
	changed   bool            // whether Commit finds anything to record
	commitErr error

	opened    []string // the base of each Open
	committed []string // the message of each Commit
	discarded int
}

func (w *fakeWorktrees) Open(_ context.Context, _, name, base string) (string, string, error) {
	w.opened = append(w.opened, base)
	if w.refuse[base] {
		return "", "", errors.New("invalid reference: " + base)
	}
	// A real directory: the engine is started in it.
	return w.dir, "agent/" + name, nil
}

func (w *fakeWorktrees) Commit(_ context.Context, _, message string) (bool, error) {
	w.committed = append(w.committed, message)
	return w.changed && w.commitErr == nil, w.commitErr
}

func (w *fakeWorktrees) Discard(context.Context, string, string) error {
	w.discarded++
	return nil
}

// checks answers the project's command once per call, in order, and counts the calls.
type checks struct {
	results []bool
	calls   int
}

func (c *checks) run(context.Context, string, string) (bool, string) {
	passed := c.results[min(c.calls, len(c.results)-1)]
	c.calls++
	if passed {
		return true, "ok"
	}
	return false, "FAIL price.test.ts > applies the discount"
}

// fixer is Operations on a CLI engine that answers one line, and whether it has a verify command.
func fixer(t *testing.T, verifyCommand string) ai.Operations {
	t.Helper()
	script(t, map[string]string{"SCRIPT_STDOUT": `{"type":"result","subtype":"success","is_error":false,"result":"Añadí la comprobación."}` + "\n"})
	rows := settings{"ai_provider": "claude", "claude_binary_path": engineBinary(t)}
	if verifyCommand != "" {
		rows["fix_verify_command:p1"] = verifyCommand
	}
	return ai.NewOperations(ai.NewRouter(rows), nil, nil, nil)
}

var fixRequest = ai.WorktreeFixRequest{
	ProjectID: "p1", Repo: "/repo", FindingPrompt: "Hallazgo F-002: desreferencia nula", Branch: "feat/price", Label: "F-002 null-dereference",
}

func TestAFixIsMadeApartAndEndsAsOneCommit(t *testing.T) {
	worktrees := &fakeWorktrees{dir: t.TempDir(), changed: true}
	never := &checks{results: []bool{true}}

	fix, err := fixer(t, "").FixInWorktreeWith(t.Context(), worktrees, fixRequest, never.run)

	require.NoError(t, err)
	assert.Equal(t, []string{"origin/feat/price"}, worktrees.opened, "the branch as the remote has it")
	assert.Equal(t, []string{"fix(review): F-002 null-dereference"}, worktrees.committed)
	assert.True(t, fix.Committed)
	assert.Equal(t, "Añadí la comprobación.", fix.Text)
	assert.Regexp(t, regexp.MustCompile(`^agent/fix-feat-price-[0-9a-z]+$`), fix.Branch)
	assert.Nil(t, fix.Verification, "a project with no command is not checked")
	assert.Zero(t, never.calls)
	assert.Zero(t, worktrees.discarded)
	require.NoError(t, jsonwire.AssertNoNilSlices(fix))
}

func TestABranchTheRemoteDoesNotHaveIsOpenedFromTheLocalOne(t *testing.T) {
	worktrees := &fakeWorktrees{dir: t.TempDir(), changed: true, refuse: map[string]bool{"origin/feat/price": true}}

	_, err := fixer(t, "").FixInWorktreeWith(t.Context(), worktrees, fixRequest, (&checks{results: []bool{true}}).run)

	require.NoError(t, err)
	assert.Equal(t, []string{"origin/feat/price", "feat/price"}, worktrees.opened)
}

func TestTheProjectsCommandJudgesTheFixAndAFailureBuysOneRepair(t *testing.T) {
	tests := []struct {
		name     string
		results  []bool
		calls    int
		passed   bool
		repaired bool
	}{
		{"passes at once", []bool{true}, 1, true, false},
		{"fails, then passes after the repair", []bool{false, true}, 2, true, true},
		{"still fails after the one repair", []bool{false, false}, 2, false, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			worktrees := &fakeWorktrees{dir: t.TempDir(), changed: true}
			check := &checks{results: test.results}

			fix, err := fixer(t, "pnpm test").FixInWorktreeWith(t.Context(), worktrees, fixRequest, check.run)

			require.NoError(t, err)
			require.NotNil(t, fix.Verification)
			assert.Equal(t, "pnpm test", fix.Verification.Command)
			assert.Equal(t, test.calls, check.calls, "never more than one repair")
			assert.Equal(t, test.passed, fix.Verification.Passed)
			assert.Equal(t, test.repaired, fix.Verification.Repaired)
			assert.Equal(t, !test.passed, fix.Verification.Output != "", "the output is kept only for a failure")
			assert.True(t, fix.Committed, "a fix that fails its check is still there to be read")
		})
	}
}

func TestAFixThatChangedNothingLeavesNoWorktreeBehind(t *testing.T) {
	worktrees := &fakeWorktrees{dir: t.TempDir(), changed: false}

	fix, err := fixer(t, "pnpm test").FixInWorktreeWith(t.Context(), worktrees, fixRequest, (&checks{results: []bool{true}}).run)

	require.NoError(t, err)
	assert.Equal(t, 1, worktrees.discarded)
	assert.Empty(t, fix.Branch)
	assert.Empty(t, fix.Path)
	assert.False(t, fix.Committed)
	assert.Nil(t, fix.Verification)
	assert.Equal(t, "Añadí la comprobación.", fix.Text, "the engine's reason is the answer")
}

func TestACommitThatFailsLeavesTheChangeAndSaysWhy(t *testing.T) {
	worktrees := &fakeWorktrees{dir: t.TempDir(), changed: true, commitErr: errors.New("git commit failed: Author identity unknown")}

	fix, err := fixer(t, "").FixInWorktreeWith(t.Context(), worktrees, fixRequest, (&checks{results: []bool{true}}).run)

	require.NoError(t, err)
	assert.False(t, fix.Committed)
	assert.NotEmpty(t, fix.Path, "the change is still in the worktree")
	assert.Contains(t, fix.CommitError, "Author identity unknown")
	assert.Zero(t, worktrees.discarded)
}

func TestARunThatFailsDiscardsItsWorktree(t *testing.T) {
	script(t, map[string]string{"SCRIPT_STDERR": "boom\n", "SCRIPT_EXIT": "3"})
	rows := settings{"ai_provider": "claude", "claude_binary_path": engineBinary(t)}
	worktrees := &fakeWorktrees{dir: t.TempDir(), changed: true}

	_, err := ai.NewOperations(ai.NewRouter(rows), nil, nil, nil).
		FixInWorktreeWith(t.Context(), worktrees, fixRequest, (&checks{results: []bool{true}}).run)

	require.Error(t, err)
	assert.Equal(t, 1, worktrees.discarded)
	assert.Empty(t, worktrees.committed)
}

func TestTheProjectsCommandIsRunInTheWorktree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the commands below are sh's")
	}
	dir := t.TempDir()

	passed, output := ai.RunVerification(t.Context(), dir, "pwd")
	assert.True(t, passed)
	assert.Contains(t, output, strings.TrimPrefix(dir, "/private"))

	passed, output = ai.RunVerification(t.Context(), dir, "echo broken >&2; exit 2")
	assert.False(t, passed)
	assert.Equal(t, "broken", output)
}

func TestAWorktreeNameIsSafeAndShort(t *testing.T) {
	now := time.Unix(1796390179, 0)
	valid := regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)

	for _, branch := range []string{"feat/price", "-/weird name/..", strings.Repeat("very-long-branch/", 10), ""} {
		name := ai.FixWorktreeName(branch, now)
		assert.Regexp(t, valid, name, "branch %q", branch)
		assert.True(t, strings.HasPrefix(name, "fix-"))
	}
	assert.Equal(t, "apply a review finding", ai.CommitLabel("  "))
	assert.Len(t, []rune(ai.CommitLabel(strings.Repeat("ñ", 90))), 60)
}
