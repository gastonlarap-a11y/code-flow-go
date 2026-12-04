package git_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func snapshot(t *testing.T, dir string) string {
	t.Helper()
	id, err := git.SnapshotTurn(ctx(t), dir)
	require.NoError(t, err)
	return id
}

func turns(t *testing.T, dir string) []git.Turn {
	t.Helper()
	got, err := git.ListTurns(ctx(t), dir)
	require.NoError(t, err)
	return got
}

// AGT-027: each turn can be gone back to, a file at a time, and nothing of git's own moves.
func TestATurnCanBeGoneBackToOneFileAtATime(t *testing.T) {
	repo := checkpointed(t)
	repo.write("other.txt", "other\n")
	repo.commit("second file")
	head := repo.git("rev-parse", "HEAD")

	first := snapshot(t, repo.Path)
	require.NotEmpty(t, first)

	// The first turn: the agent rewrites one file and creates another.
	repo.write("tracked.txt", "turn one\n")
	repo.write("new.txt", "made in turn one\n")
	second := snapshot(t, repo.Path)
	require.NotEmpty(t, second)

	// The second turn: it rewrites both again, and commits.
	repo.write("tracked.txt", "turn two\n")
	repo.write("other.txt", "turn two\n")
	repo.commit("the agent's commit")

	listed := turns(t, repo.Path)
	require.Len(t, listed, 2)
	assert.Equal(t, second, listed[0].ID, "newest first")
	assert.Equal(t, []string{"other.txt", "tracked.txt"}, listed[0].ChangedPaths)
	assert.Equal(t, []string{"new.txt", "other.txt", "tracked.txt"}, listed[1].ChangedPaths,
		"what going back would touch now, the file the first turn created included")
	require.NoError(t, jsonwire.AssertNoNilSlices(listed))

	// One file back to where the second turn began; the other stays as the agent left it.
	restored, err := git.RestoreTurn(ctx(t), repo.Path, second, []string{"tracked.txt", "../outside.txt", "never-changed.txt"})
	require.NoError(t, err)
	assert.Equal(t, []string{"tracked.txt"}, restored, "only what differs is written, whatever was named")
	assert.Equal(t, "turn one\n", read(t, repo, "tracked.txt"))
	assert.Equal(t, "turn two\n", read(t, repo, "other.txt"))

	// Everything back to where the first turn began: the file it created goes.
	restored, err = git.RestoreTurn(ctx(t), repo.Path, first, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"new.txt", "other.txt", "tracked.txt"}, restored)
	assert.Equal(t, "original\n", read(t, repo, "tracked.txt"))
	assert.NoFileExists(t, filepath.Join(repo.Path, "new.txt"))

	// The agent's commit is still the branch's tip: going back is an edit on top, not a reset.
	assert.NotEqual(t, head, repo.git("rev-parse", "HEAD"))
	assert.Equal(t, "the agent's commit", strings.TrimSpace(repo.git("log", "-1", "--format=%s")))
}

func TestATurnThatFollowsOneThatWroteNothingIsNotKept(t *testing.T) {
	repo := checkpointed(t)

	require.NotEmpty(t, snapshot(t, repo.Path))
	assert.Empty(t, snapshot(t, repo.Path), "the checkout is as the last snapshot left it")
	assert.Len(t, turns(t, repo.Path), 1)

	repo.write("tracked.txt", "changed\n")
	assert.NotEmpty(t, snapshot(t, repo.Path))
	assert.Len(t, turns(t, repo.Path), 2)
}

// Turns are one checkout's: another worktree of the repository has its own, the repository's undo
// list holds none of them, and removing the worktree removes them.
func TestTurnsBelongToTheirWorktree(t *testing.T) {
	repo := checkpointed(t)
	worktree := filepath.Join(t.TempDir(), "agent")
	repo.git("worktree", "add", "-b", "agent/task", worktree)

	// From a folder below the checkout's top, as an agent started there would be.
	require.NoError(t, os.MkdirAll(filepath.Join(worktree, "pkg"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(worktree, "pkg", "a.go"), []byte("package pkg\n"), 0o600))
	id := snapshot(t, filepath.Join(worktree, "pkg"))
	require.NotEmpty(t, id)

	assert.Len(t, turns(t, worktree), 1)
	assert.Empty(t, turns(t, repo.Path), "the main checkout does not see the worktree's turns")
	assert.Empty(t, list(t, repo), "and they take none of the repository's undo slots")

	require.NoError(t, os.WriteFile(filepath.Join(worktree, "pkg", "a.go"), []byte("package pkg // edited\n"), 0o600))
	restored, err := git.RestoreTurn(ctx(t), filepath.Join(worktree, "pkg"), id, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"pkg/a.go"}, restored, "paths are the checkout's, wherever it was asked from")
	content, err := os.ReadFile(filepath.Join(worktree, "pkg", "a.go"))
	require.NoError(t, err)
	assert.Equal(t, "package pkg\n", string(content))

	repo.git("worktree", "remove", "--force", worktree)
	assert.NotContains(t, repo.git("for-each-ref"), "codeflow/turns")
}

func TestOnlyTheLastTurnsAreKept(t *testing.T) {
	repo := checkpointed(t)
	for i := range 33 {
		repo.write("tracked.txt", string(rune('a'+i))+"\n")
		require.NotEmpty(t, snapshot(t, repo.Path))
	}
	assert.Len(t, turns(t, repo.Path), 30)
}

func TestTurnsRefuseWhatIsNotThere(t *testing.T) {
	repo := checkpointed(t)

	_, err := git.RestoreTurn(ctx(t), repo.Path, "1-gone", nil)
	require.ErrorContains(t, err, "no longer exists")

	_, err = git.SnapshotTurn(ctx(t), t.TempDir())
	require.ErrorIs(t, err, git.ErrNotARepository)
	_, err = git.ListTurns(ctx(t), t.TempDir())
	require.ErrorIs(t, err, git.ErrNotARepository)
}
