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
