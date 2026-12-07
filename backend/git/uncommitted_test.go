package git_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
)

func TestUncommittedListsWhatTheLastCommitDoesNotHold(t *testing.T) {
	repo := newTestRepo(t)
	repo.write("kept.md", "one\ntwo\n")
	repo.write("gone.md", "bye\n")
	repo.write("docs/guide.md", "a\nb\nc\n")
	repo.write(".gitignore", "ignored/\n")
	repo.commit("first")

	clean, err := git.Uncommitted(t.Context(), repo.Path)
	require.NoError(t, err)
	assert.Empty(t, clean)
	require.NoError(t, jsonwire.AssertNoNilSlices(clean), "never nil: the board maps over it")

	repo.write("kept.md", "one\nTWO\nthree\n")
	repo.remove("gone.md")
	repo.write("docs/new.md", "x\ny") // no trailing newline: still two lines
	repo.write("ignored/cache.txt", "never listed\n")
	repo.writeBytes("logo.bin", []byte{0x89, 0x00, 0x01})
	repo.write("staged.md", "s\n")
	repo.git("add", "staged.md")

	files, err := git.Uncommitted(t.Context(), repo.Path)
	require.NoError(t, err)
	assert.Equal(t, []git.UncommittedFile{
		{Path: "docs/new.md", Added: 2, Untracked: true},
		{Path: "gone.md", Removed: 1},
		{Path: "kept.md", Added: 2, Removed: 1},
		{Path: "logo.bin", Untracked: true},
		{Path: "staged.md", Added: 1},
	}, files)

	t.Run("a folder inside the repository answers for itself alone", func(t *testing.T) {
		files, err := git.Uncommitted(t.Context(), filepath.Join(repo.Path, "docs"))
		require.NoError(t, err)
		assert.Equal(t, []git.UncommittedFile{{Path: "new.md", Added: 2, Untracked: true}}, files)
	})
}

// TASK-039: a worktree a reading turn wrote in is put back to its last commit; what git ignores
// was never the turn's writing and stays.
func TestRestoreCleanPutsAWorktreeBackToItsLastCommit(t *testing.T) {
	repo := newTestRepo(t)
	repo.write("kept.md", "one\n")
	repo.write("gone.md", "bye\n")
	repo.write(".gitignore", "ignored/\n")
	repo.commit("first")
	head := repo.git("rev-parse", "HEAD")

	repo.write("kept.md", "changed\n")
	repo.remove("gone.md")
	repo.write("stray.patch", "left by a command that was to read\n")
	repo.write("notes/deep/stray.md", "and a folder of them\n")
	repo.write("staged.md", "s\n")
	repo.git("add", "staged.md")
	repo.write("ignored/cache.txt", "a build cache\n")

	require.NoError(t, git.RestoreClean(t.Context(), repo.Path))

	left, err := git.Uncommitted(t.Context(), repo.Path)
	require.NoError(t, err)
	assert.Empty(t, left)
	assert.Equal(t, head, repo.git("rev-parse", "HEAD"), "no commit is made or lost")
	assert.NoFileExists(t, filepath.Join(repo.Path, "stray.patch"))
	assert.NoDirExists(t, filepath.Join(repo.Path, "notes"))
	assert.FileExists(t, filepath.Join(repo.Path, "gone.md"))
	assert.FileExists(t, filepath.Join(repo.Path, "ignored", "cache.txt"), "what git ignores is not the turn's")

	t.Run("a clean worktree is left as it is", func(t *testing.T) {
		require.NoError(t, git.RestoreClean(t.Context(), repo.Path))
		assert.Equal(t, head, repo.git("rev-parse", "HEAD"))
	})

	t.Run("a folder that is no repository says so", func(t *testing.T) {
		require.Error(t, git.RestoreClean(t.Context(), t.TempDir()))
	})
}

func TestUncommittedBeforeTheFirstCommit(t *testing.T) {
	repo := newTestRepo(t)
	repo.write("a.md", "a\n")
	repo.write("b.md", "b\n")
	repo.git("add", "b.md")

	files, err := git.Uncommitted(t.Context(), repo.Path)
	require.NoError(t, err)
	assert.Equal(t, []git.UncommittedFile{
		{Path: "a.md", Added: 1, Untracked: true},
		{Path: "b.md", Added: 1},
	}, files)
}
