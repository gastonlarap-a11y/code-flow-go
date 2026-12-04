package agentwork_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agentwork"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
)

// run is git in a directory, with an identity of its own so the test does not depend on the
// machine's configuration.
func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=probe", "GIT_AUTHOR_EMAIL=probe@example.invalid",
		"GIT_COMMITTER_NAME=probe", "GIT_COMMITTER_EMAIL=probe@example.invalid",
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
	)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
}

// The whole path against a real repository: the worktree is found by its branch, its committed and
// uncommitted changes are read, and the command runs in it.
func TestCheckAgainstARealWorktree(t *testing.T) {
	repo, root := t.TempDir(), t.TempDir()
	run(t, repo, "init", "--quiet", "--initial-branch=main")
	// Git for Windows turns line endings on checkout unless told not to, and the worktree's files
	// then read as modified before the test has touched them. The worktree shares this setting.
	run(t, repo, "config", "core.autocrlf", "false")
	write(t, repo, "a_test.go", "package a\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) {}\n\nfunc TestTwo(t *testing.T) {}\n")
	write(t, repo, "old_test.go", "package a\n")
	write(t, repo, "a.go", "package a\n\nfunc F() int { return 1 }\n")
	run(t, repo, "add", "-A")
	run(t, repo, "commit", "--quiet", "-m", "initial")

	wt, err := git.AddWorktree(t.Context(), repo, root, "probe", "")
	require.NoError(t, err)

	// What an agent might do to turn a check green: delete a test file, drop a test, skip the one
	// that is left — committed — and silence a linter, left uncommitted.
	run(t, wt.Path, "rm", "--quiet", "old_test.go")
	write(t, wt.Path, "a_test.go", "package a\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) {\n\tt.Skip(\"later\")\n}\n")
	run(t, wt.Path, "commit", "--quiet", "-am", "agent work")
	write(t, wt.Path, "a.go", "package a\n\nfunc F() int { return 1 } //nolint:all\n")

	var ranIn string
	deps := agentwork.Deps{
		WorktreeRoot:  root,
		VerifyCommand: func(context.Context, string) string { return "go test ./..." },
		Run: func(_ context.Context, dir, _ string) (bool, string) {
			ranIn = dir
			return true, ""
		},
	}

	report, err := agentwork.Check(t.Context(), deps, repo, wt.Branch, "main", "p1")
	require.NoError(t, err)

	// macOS reports the temporary directory through a symlink; the directory is the same one.
	wantDir, err := filepath.EvalSymlinks(wt.Path)
	require.NoError(t, err)
	gotDir, err := filepath.EvalSymlinks(ranIn)
	require.NoError(t, err)
	assert.Equal(t, wantDir, gotDir, "the command runs in the agent's worktree")
	require.NotNil(t, report.Verification)
	assert.True(t, report.Verification.Passed)

	kinds := make(map[agentwork.Kind][]string, 4)
	for _, flag := range report.Flags {
		kinds[flag.Kind] = append(kinds[flag.Kind], flag.File)
	}
	assert.Equal(t, map[agentwork.Kind][]string{
		agentwork.KindTestDeleted:   {"old_test.go"},
		agentwork.KindTestRemoved:   {"a_test.go"},
		agentwork.KindTestSkipped:   {"a_test.go"},
		agentwork.KindCheckSilenced: {"a.go"},
	}, kinds, "committed and uncommitted changes alike")

	// The repository's own checkout is on a branch too, and is never where the command runs.
	_, err = agentwork.Check(t.Context(), deps, repo, "main", "main", "p1")
	require.ErrorIs(t, err, agentwork.ErrNoWorktree)
}
