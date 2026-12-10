package files_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/files"
)

// FILE-020: a rename keeps the entry in its folder, refuses what would overwrite or move it, and
// lets the same entry change only its case.
func TestRenameGivesANewNameInTheSameFolder(t *testing.T) {
	t.Run("a file, and its new path", func(t *testing.T) {
		repo := tempRepo(t)
		write(t, repo, "docs/a.md", "x")

		moved, err := files.RenamePath(repo, "docs/a.md", " b.md ")
		require.NoError(t, err)
		assert.Equal(t, "docs/b.md", moved)
		assert.NoFileExists(t, filepath.Join(repo, "docs", "a.md"))
		assert.FileExists(t, filepath.Join(repo, "docs", "b.md"))
	})

	t.Run("a folder, with what is in it", func(t *testing.T) {
		repo := tempRepo(t)
		write(t, repo, "old/inner.txt", "x")

		moved, err := files.RenamePath(repo, "old", "new")
		require.NoError(t, err)
		assert.Equal(t, "new", moved)
		assert.FileExists(t, filepath.Join(repo, "new", "inner.txt"))
	})

	t.Run("an existing name is refused, not overwritten", func(t *testing.T) {
		repo := tempRepo(t)
		write(t, repo, "a.md", "mine")
		write(t, repo, "b.md", "theirs")

		_, err := files.RenamePath(repo, "a.md", "b.md")
		require.EqualError(t, err, "b.md already exists here")
		raw, readErr := os.ReadFile(filepath.Join(repo, "b.md"))
		require.NoError(t, readErr)
		assert.Equal(t, "theirs", string(raw))
	})

	t.Run("only its case", func(t *testing.T) {
		repo := tempRepo(t)
		write(t, repo, "readme.md", "x")

		moved, err := files.RenamePath(repo, "readme.md", "README.md")
		require.NoError(t, err)
		assert.Equal(t, "README.md", moved)
		entries, err := os.ReadDir(repo)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, "README.md", entries[0].Name())
	})

	t.Run("the same name is nothing to do", func(t *testing.T) {
		repo := tempRepo(t)
		write(t, repo, "a.md", "x")
		moved, err := files.RenamePath(repo, "a.md", "a.md")
		require.NoError(t, err)
		assert.Equal(t, "a.md", moved)
	})

	for _, name := range []string{"", "  ", "x/y", `x\y`, "..", "."} {
		t.Run("a name that is not one: "+name, func(t *testing.T) {
			repo := tempRepo(t)
			write(t, repo, "a.md", "x")
			_, err := files.RenamePath(repo, "a.md", name)
			require.Error(t, err)
			assert.FileExists(t, filepath.Join(repo, "a.md"))
		})
	}

	for _, rel := range []string{"", ".", "..", "../outside", "/etc/hosts", ".git", ".git/config", ".GIT/HEAD"} {
		t.Run("not an explorer entry: "+rel, func(t *testing.T) {
			repo := tempRepo(t)
			write(t, repo, ".git/config", "x")
			_, err := files.RenamePath(repo, rel, "z")
			require.Error(t, err)
		})
	}

	t.Run("nothing is renamed to .git", func(t *testing.T) {
		repo := tempRepo(t)
		write(t, repo, "a", "x")
		_, err := files.RenamePath(repo, "a", ".git")
		require.Error(t, err)
	})

	t.Run("a symlink is renamed as the link, not what it points to", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlinks need privileges on Windows")
		}
		repo := tempRepo(t)
		outside := t.TempDir()
		write(t, outside, "target.txt", "x")
		require.NoError(t, os.Symlink(filepath.Join(outside, "target.txt"), filepath.Join(repo, "link")))

		moved, err := files.RenamePath(repo, "link", "renamed")
		require.NoError(t, err)
		assert.Equal(t, "renamed", moved)
		assert.FileExists(t, filepath.Join(outside, "target.txt"), "what it pointed to is where it was")
	})
}

// FILE-021: the trash is never asked to take the repository, its .git, or anything outside it.
func TestTheTrashRefusesWhatIsNotAnExplorerEntry(t *testing.T) {
	for _, rel := range []string{"", ".", "..", "../outside", "/etc/hosts", ".git", ".git/config", "missing.txt"} {
		t.Run(rel, func(t *testing.T) {
			repo := tempRepo(t)
			write(t, repo, ".git/config", "x")
			require.Error(t, files.TrashPath(repo, rel))
			assert.FileExists(t, filepath.Join(repo, ".git", "config"))
		})
	}
}

// FILE-021: the repository itself is refused by name — the toast says what was refused, not an
// empty path.
func TestTheTrashNamesTheRepositoryWhenItRefusesIt(t *testing.T) {
	require.EqualError(t, files.TrashPath(tempRepo(t), ""), "the repository itself is not changed from the explorer")
}

// FILE-022: the file manager is handed the entry's own path, to select it.
func TestRevealHandsTheEntryToTheFileManager(t *testing.T) {
	repo := tempRepo(t)
	write(t, repo, "src/main.go", "x")
	opener := &fakeOpener{}

	require.NoError(t, files.RevealPath(opener, repo, "src/main.go"))
	assert.Equal(t, "main.go", filepath.Base(opener.revealed))

	require.Error(t, files.RevealPath(opener, repo, "../elsewhere"))
	require.Error(t, files.RevealPath(nil, repo, "src/main.go"))
}
