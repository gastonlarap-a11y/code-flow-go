package platform_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/platform"
)

// BOOT-033: the folder from before 4.0.0 moves to the new one on the first start.
func TestTheFolderBeforeTheRenameMovesToTheNewOne(t *testing.T) {
	notRunning := func() bool { return false }
	write := func(t *testing.T, path, content string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	read := func(t *testing.T, path string) string {
		t.Helper()
		raw, err := os.ReadFile(path) //nolint:gosec // a file this test wrote
		require.NoError(t, err)
		return string(raw)
	}
	setup := func(t *testing.T) (platform.Paths, platform.Paths) {
		t.Helper()
		home := t.TempDir()
		return platform.NewPaths(filepath.Join(home, "CodeFlow")), platform.NewPaths(filepath.Join(home, "CoraFlow"))
	}

	t.Run("the old folder, with its database and the database's siblings, becomes the new one", func(t *testing.T) {
		legacy, current := setup(t)
		write(t, filepath.Join(legacy.Base(), "codeflow.db"), "db")
		write(t, filepath.Join(legacy.Base(), "codeflow.db-wal"), "wal")
		write(t, filepath.Join(legacy.Base(), "codeflow.db-shm"), "shm")
		write(t, filepath.Join(legacy.Base(), "codeflow.db.bak-20261205"), "a backup keeps its name")
		write(t, filepath.Join(legacy.Base(), "worktrees", "repo-1", "w", "file"), "work")

		move, err := platform.MigrateLegacyBase(legacy, current, notRunning)
		require.NoError(t, err)
		assert.True(t, move.Moved)
		assert.NoDirExists(t, legacy.Base())
		assert.Equal(t, "db", read(t, current.Database()))
		assert.Equal(t, "wal", read(t, current.Database()+"-wal"))
		assert.Equal(t, "shm", read(t, current.Database()+"-shm"))
		assert.FileExists(t, filepath.Join(current.Base(), "codeflow.db.bak-20261205"))
		assert.Equal(t, "work", read(t, filepath.Join(current.Worktrees(), "repo-1", "w", "file")))

		again, err := platform.MigrateLegacyBase(legacy, current, notRunning)
		require.NoError(t, err)
		assert.False(t, again.Moved, "once moved, there is nothing to move")
	})

	t.Run("nothing to move on a machine that never had the old name", func(t *testing.T) {
		legacy, current := setup(t)
		move, err := platform.MigrateLegacyBase(legacy, current, func() bool { panic("not asked") })
		require.NoError(t, err)
		assert.False(t, move.Moved)
		assert.NoDirExists(t, current.Base(), "creating the folder is the directories stage's job")
	})

	t.Run("not while the app under its old name holds the folder", func(t *testing.T) {
		legacy, current := setup(t)
		write(t, filepath.Join(legacy.Base(), "codeflow.db"), "db")
		_, err := platform.MigrateLegacyBase(legacy, current, func() bool { return true })
		require.ErrorIs(t, err, platform.ErrLegacyRunning)
		assert.FileExists(t, filepath.Join(legacy.Base(), "codeflow.db"))
	})

	t.Run("what a refused start left at the new name is put aside, not deleted", func(t *testing.T) {
		legacy, current := setup(t)
		write(t, filepath.Join(legacy.Base(), "codeflow.db"), "db")
		write(t, filepath.Join(current.Logs(), "shell.log"), "the refused start")

		move, err := platform.MigrateLegacyBase(legacy, current, notRunning)
		require.NoError(t, err)
		assert.True(t, move.Moved)
		require.NotEmpty(t, move.Aside)
		assert.Equal(t, "the refused start", read(t, filepath.Join(move.Aside, "logs", "shell.log")))
		assert.Equal(t, "db", read(t, current.Database()))
	})

	t.Run("both folders hold data: the new one is used and the old one left alone", func(t *testing.T) {
		legacy, current := setup(t)
		write(t, filepath.Join(legacy.Base(), "codeflow.db"), "old")
		write(t, current.Database(), "new")

		move, err := platform.MigrateLegacyBase(legacy, current, notRunning)
		require.NoError(t, err)
		assert.True(t, move.Kept)
		assert.Equal(t, "old", read(t, filepath.Join(legacy.Base(), "codeflow.db")))
		assert.Equal(t, "new", read(t, current.Database()))
	})

	t.Run("a start interrupted between the folder and the database finishes the rename", func(t *testing.T) {
		legacy, current := setup(t)
		write(t, filepath.Join(current.Base(), "codeflow.db"), "db")
		write(t, current.Database()+"-wal", "wal moved already")

		_, err := platform.MigrateLegacyBase(legacy, current, notRunning)
		require.NoError(t, err)
		assert.Equal(t, "db", read(t, current.Database()))
		assert.Equal(t, "wal moved already", read(t, current.Database()+"-wal"))
		assert.NoFileExists(t, filepath.Join(current.Base(), "codeflow.db"))
	})
}
