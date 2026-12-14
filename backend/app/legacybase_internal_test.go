package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/platform"
	"github.com/gastonlarap-a11y/coraflow/backend/security"
	"github.com/gastonlarap-a11y/coraflow/backend/storage"
	"github.com/gastonlarap-a11y/coraflow/backend/workspaces"
)

// BOOT-033: once the data folder moved, what the database kept and the worktrees git keeps point
// at its new place.
func TestWhatPointedIntoTheOldFolderFollowsItsMove(t *testing.T) {
	home := t.TempDir()
	from, to := filepath.Join(home, "CodeFlow"), filepath.Join(home, "CoraFlow")
	sibling := filepath.Join(home, "CodeFlowNotes", "x")

	git := func(t *testing.T, dir string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		return string(out)
	}

	// One repository outside the folder and one cloned into it, each with a worktree the agents
	// view made under the folder.
	outside, inside := t.TempDir(), filepath.Join(from, "repos", "inside")
	require.NoError(t, os.MkdirAll(inside, 0o700))
	initRepo(t, outside)
	initRepo(t, inside)
	outsideTree := filepath.Join(from, "worktrees", "outside-1", "w1")
	insideTree := filepath.Join(from, "worktrees", "inside-2", "w2")
	git(t, outside, "worktree", "add", "--quiet", "-b", "w1", outsideTree)
	git(t, inside, "worktree", "add", "--quiet", "-b", "w2", insideTree)

	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "coraflow.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := workspaces.NewStore(db, storage.SystemClock{})
	ws, err := store.CreateWorkspace(t.Context(), "Flow", "folder", "teal", nil)
	require.NoError(t, err)
	_, err = store.CreateProject(t.Context(), workspaces.NewProject{WorkspaceID: ws.ID, Name: "inside", LocalPath: inside})
	require.NoError(t, err)
	_, err = store.CreateProject(t.Context(), workspaces.NewProject{WorkspaceID: ws.ID, Name: "outside", LocalPath: outside})
	require.NoError(t, err)
	layout := `{"sessions":[{"cwd":"` + jsonInner(outsideTree) + `"},{"cwd":"` + jsonInner(sibling) + `"}]}`
	require.NoError(t, store.SetSetting(t.Context(), "agents_layout", layout))

	require.NoError(t, os.Rename(from, to))
	var notes []string
	var failures []string
	SettleBaseMove(t.Context(), db, platform.BaseMove{From: from, To: to, Moved: true},
		func(s string) { notes = append(notes, s) }, func(s string) { failures = append(failures, s) })

	projects, err := store.ListAllProjects(t.Context())
	require.NoError(t, err)
	paths := map[string]string{}
	for _, p := range projects {
		paths[p.Name] = p.LocalPath
	}
	assert.Equal(t, filepath.Join(to, "repos", "inside"), paths["inside"])
	assert.Equal(t, outside, paths["outside"], "a project outside the folder stays where it is")

	saved, err := store.GetSetting(t.Context(), "agents_layout")
	require.NoError(t, err)
	require.NotNil(t, saved)
	assert.Contains(t, *saved, jsonInner(filepath.Join(to, "worktrees", "outside-1", "w1")))
	assert.Contains(t, *saved, jsonInner(sibling), "a folder whose name only starts the same is not the data folder")

	for _, tree := range []string{filepath.Join(to, "worktrees", "outside-1", "w1"), filepath.Join(to, "worktrees", "inside-2", "w2")} {
		git(t, tree, "status", "--short")
	}
	assert.Contains(t, git(t, outside, "worktree", "list"), filepath.Join(to, "worktrees", "outside-1", "w1"))
	assert.Contains(t, git(t, filepath.Join(to, "repos", "inside"), "worktree", "list"), filepath.Join(to, "worktrees", "inside-2", "w2"))
	assert.Empty(t, failures)
	require.Len(t, notes, 1)
	assert.True(t, strings.HasPrefix(notes[0], "legacy data: 2 record(s)"), notes[0])

	t.Run("a folder left in place keeps its records", func(t *testing.T) {
		before, err := store.GetSetting(t.Context(), "agents_layout")
		require.NoError(t, err)
		SettleBaseMove(t.Context(), db, platform.BaseMove{From: to, To: filepath.Join(home, "Elsewhere"), Kept: true}, func(string) {}, func(string) {})
		after, err := store.GetSetting(t.Context(), "agents_layout")
		require.NoError(t, err)
		assert.Equal(t, *before, *after)
	})
}

// The lock that tells the app under its old name is running is the one Wails takes for the old
// single-instance id, which was the keychain service too.
func TestTheOldSingleInstanceIDIsTheOldKeychainService(t *testing.T) {
	assert.Equal(t, security.LegacyService, platform.LegacyUniqueID)
}
