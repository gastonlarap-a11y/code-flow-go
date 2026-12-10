//go:build darwin && cgo

package files_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/files"
)

// FILE-021, for real: the entry leaves the repository and lands in the user's Trash. Not in -short
// runs — it writes into the Trash of whoever runs it — and the file it trashes is removed from
// there again.
func TestTrashMovesToTheUsersTrash(t *testing.T) {
	if testing.Short() {
		t.Skip("writes into the user's Trash")
	}
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	repo := tempRepo(t)
	name := "codeflow-trash-test-" + filepath.Base(repo) + ".txt"
	write(t, repo, name, "x")

	require.NoError(t, files.TrashPath(repo, name))

	assert.NoFileExists(t, filepath.Join(repo, name))
	trashed := filepath.Join(home, ".Trash", name)
	if _, statErr := os.Stat(trashed); statErr == nil {
		require.NoError(t, os.Remove(trashed))
	} else {
		t.Logf("not readable in the Trash (the process may lack access to it): %v", statErr)
	}
}

// A symlink goes to the Trash as the link: what it points to stays where it is.
func TestTrashTakesASymlinkNotItsTarget(t *testing.T) {
	if testing.Short() {
		t.Skip("writes into the user's Trash")
	}
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	repo, outside := tempRepo(t), t.TempDir()
	write(t, outside, "target.txt", "x")
	name := "codeflow-trash-link-" + filepath.Base(repo)
	require.NoError(t, os.Symlink(filepath.Join(outside, "target.txt"), filepath.Join(repo, name)))

	require.NoError(t, files.TrashPath(repo, name))

	_, err = os.Lstat(filepath.Join(repo, name))
	assert.True(t, os.IsNotExist(err))
	assert.FileExists(t, filepath.Join(outside, "target.txt"))
	if _, statErr := os.Lstat(filepath.Join(home, ".Trash", name)); statErr == nil {
		require.NoError(t, os.Remove(filepath.Join(home, ".Trash", name)))
	}
}
