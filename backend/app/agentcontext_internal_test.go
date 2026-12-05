package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/platform"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
	"github.com/gastonlarap-a11y/code-flow/backend/storage"
	"github.com/gastonlarap-a11y/code-flow/backend/terminal"
	"github.com/gastonlarap-a11y/code-flow/backend/workspaces"
)

func TestAnAgentConsoleGetsTheMapThenTheWorkspacesEnabledServers(t *testing.T) {
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "codeflow.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := workspaces.NewStore(db, storage.SystemClock{})
	ws, err := store.CreateWorkspace(t.Context(), "Flow", "folder", "teal", nil)
	require.NoError(t, err)
	for _, m := range []workspaces.MCP{
		{WorkspaceID: ws.ID, Name: "jira", Command: "jira-mcp", Args: "--site x", Env: "JIRA_TOKEN=s3cret", Enabled: true},
		{WorkspaceID: ws.ID, Name: "off", Command: "off-mcp", Enabled: false},
		{WorkspaceID: ws.ID, Name: "codemap", Command: "impostor", Enabled: true},
	} {
		_, err := store.UpsertMCP(t.Context(), nil, m)
		require.NoError(t, err)
	}
	source := agentContext{executable: "/Apps/CodeFlow", store: store, paths: platform.NewPaths(t.TempDir())}

	servers, err := source.Servers(t.Context(), "/w/repo", ws.ID)
	require.NoError(t, err)
	require.Len(t, servers, 2, "the disabled server and the one shadowing the map are left out")
	assert.Equal(t, "codemap", servers[0].Name)
	assert.Equal(t, "/Apps/CodeFlow", servers[0].Command)
	assert.Equal(t, []string{"codemap-mcp", "--root", "/w/repo"}, servers[0].Args)
	assert.Equal(t, "jira", servers[1].Name)
	assert.Equal(t, []string{"--site", "x"}, servers[1].Args)
	assert.Equal(t, map[string]string{"JIRA_TOKEN": "s3cret"}, servers[1].Env)

	t.Run("without a workspace, only the map", func(t *testing.T) {
		only, err := source.Servers(t.Context(), "/w/repo", "")
		require.NoError(t, err)
		require.Len(t, only, 1)
	})

	t.Run("one configuration file per folder, under the app's data", func(t *testing.T) {
		a, b := source.ConfigPath("/w/one"), source.ConfigPath("/w/two")
		assert.NotEqual(t, a, b)
		assert.Equal(t, a, source.ConfigPath("/w/one"))
		assert.True(t, strings.HasPrefix(a, filepath.Join(source.paths.Base(), "agents")))
	})
}

// initRepo makes dir a git repository with one commit, through git itself and an identity of its
// own, so the developer's configuration is neither needed nor touched.
func initRepo(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "--quiet", "--initial-branch=main"},
		{"-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--quiet", "--allow-empty", "-m", "first"},
	} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
}

// A console and an unattended turn are handed the same context folders (AGT-028): the enabled
// ones that exist and that the agent does not reach already.
func TestTheContextFoldersAnAgentIsHanded(t *testing.T) {
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "codeflow.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := workspaces.NewStore(db, storage.SystemClock{})
	ws, err := store.CreateWorkspace(t.Context(), "Flow", "folder", "teal", nil)
	require.NoError(t, err)

	repo, docs, notes, off := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	inside := filepath.Join(repo, "docs")
	require.NoError(t, os.Mkdir(inside, 0o700))
	gone := filepath.Join(t.TempDir(), "gone")
	for _, folder := range []workspaces.ContextFolder{
		{Path: docs, Purpose: "Architecture", Enabled: true},
		{Path: notes, Writable: true, Enabled: true},
		{Path: off, Enabled: false},
		{Path: gone, Enabled: true},
		{Path: repo, Enabled: true},
		{Path: inside, Enabled: true},
	} {
		folder.WorkspaceID = ws.ID
		_, err := store.UpsertContextFolder(t.Context(), nil, folder)
		require.NoError(t, err)
	}

	grant, err := agentContext{store: store}.Folders(t.Context(), repo, ws.ID)
	require.NoError(t, err)
	assert.Equal(t, []extradirs.Dir{{Path: docs}, {Path: notes, Writable: true}}, grant.Dirs)
	assert.ElementsMatch(t, []terminal.SkippedFolder{
		{Path: gone, Reason: "missing"}, {Path: repo, Reason: "inside"}, {Path: inside, Reason: "inside"},
	}, grant.Skipped)
	assert.Contains(t, grant.Note, docs+" — Architecture (read only")
	assert.Contains(t, grant.Note, notes)
	assert.NotContains(t, grant.Note, off, "a folder switched off is not mentioned")
	assert.NotContains(t, grant.Note, gone)

	t.Run("a turn in a project of the workspace reaches the same folders", func(t *testing.T) {
		_, err := store.CreateProject(t.Context(), workspaces.NewProject{WorkspaceID: ws.ID, Name: "repo", LocalPath: repo})
		require.NoError(t, err)
		place := taskWorkplace{projects: store}

		worktree := t.TempDir() // where the turn works: a worktree, not the project's folder
		note, folders := place.Reach(t.Context(), repo, worktree)
		assert.Contains(t, note, docs+" — Architecture (read only")
		assert.Contains(t, folders, extradirs.Dir{Path: docs})
		assert.Contains(t, folders, extradirs.Dir{Path: repo}, "from a worktree the project's own folder is another folder")

		note, folders = place.Reach(t.Context(), t.TempDir(), worktree)
		assert.Empty(t, note, "a repository that is no project has no workspace to ask")
		assert.Empty(t, folders)
	})

	t.Run("a turn in a project of the workspace is told what its consoles are told", func(t *testing.T) {
		place := taskWorkplace{projects: store}
		assert.Empty(t, place.Instructions(t.Context(), repo), "a workspace that wrote none")

		require.NoError(t, store.SetWorkspacePrompt(t.Context(), ws.ID, workspaces.AgentInstructionsKind, "  Ask before touching QA.\n"))
		assert.Equal(t, "Ask before touching QA.", place.Instructions(t.Context(), repo))
		assert.Empty(t, place.Instructions(t.Context(), t.TempDir()), "a repository that is no project has no workspace to ask")
	})

	// WS-013: a folder kept for a pipeline's closing step is handed to every agent to be read, and
	// is still one a context step may update.
	t.Run("a folder kept for the closing step is read by consoles and turns alike", func(t *testing.T) {
		records := t.TempDir()
		initRepo(t, records)
		_, err := store.UpsertContextFolder(t.Context(), nil, workspaces.ContextFolder{
			WorkspaceID: ws.ID, Path: records, Writable: true, ClosingOnly: true, Enabled: true,
		})
		require.NoError(t, err)

		grant, err := agentContext{store: store}.Folders(t.Context(), repo, ws.ID)
		require.NoError(t, err)
		assert.Contains(t, grant.Dirs, extradirs.Dir{Path: records}, "to a console")
		assert.Contains(t, grant.Note, records+" — (no description given) (read only for you")

		place := taskWorkplace{projects: store}
		_, folders := place.Reach(t.Context(), repo, t.TempDir())
		assert.Contains(t, folders, extradirs.Dir{Path: records}, "to a turn")

		files, err := place.ContextFolder(t.Context(), repo, records)
		require.NoError(t, err, "the closing step may update it")
		assert.Empty(t, files)
	})

	// AGT-030: the commands the workspace keeps to the person reach its consoles and its turns.
	t.Run("the workspace's protected commands reach consoles and turns", func(t *testing.T) {
		place := taskWorkplace{projects: store}
		assert.Empty(t, place.Protected(t.Context(), repo), "a workspace that listed none")

		require.NoError(t, store.SetWorkspacePrompt(t.Context(), ws.ID, workspaces.ProtectedCommandsKind,
			"# deploys\nterraform apply *\n\naz *\n"))
		want := []string{"terraform apply *", "az *"}
		assert.Equal(t, want, place.Protected(t.Context(), repo))
		assert.Empty(t, place.Protected(t.Context(), t.TempDir()), "a repository that is no project has no workspace to ask")

		grant, err := agentContext{store: store}.Folders(t.Context(), repo, ws.ID)
		require.NoError(t, err)
		assert.Equal(t, want, grant.Protected)

		require.NoError(t, store.SetWorkspacePrompt(t.Context(), ws.ID, workspaces.ProtectedCommandsKind, ""))
		grant, err = agentContext{store: store}.Folders(t.Context(), repo, ws.ID)
		require.NoError(t, err)
		assert.NotNil(t, grant.Protected)
		assert.Empty(t, grant.Protected)
	})

	t.Run("a pipeline's step may update only a writable context folder that is a git repository", func(t *testing.T) {
		place := taskWorkplace{projects: store}

		_, err := place.ContextFolder(t.Context(), repo, docs)
		require.ErrorIs(t, err, errContextFolderIsFixed, "registered to be read")
		_, err = place.ContextFolder(t.Context(), repo, off)
		require.ErrorIs(t, err, errNotAContextFolder, "switched off")
		_, err = place.ContextFolder(t.Context(), repo, t.TempDir())
		require.ErrorIs(t, err, errNotAContextFolder, "not registered")
		_, err = place.ContextFolder(t.Context(), t.TempDir(), notes)
		require.ErrorIs(t, err, errNotAContextFolder, "a repository that is no project has no workspace")
		_, err = place.ContextFolder(t.Context(), repo, notes)
		require.ErrorIs(t, err, errContextFolderNotGit)

		initRepo(t, notes)
		files, err := place.ContextFolder(t.Context(), repo, notes)
		require.NoError(t, err)
		assert.NotNil(t, files)
		assert.Empty(t, files, "a clean repository")

		require.NoError(t, os.WriteFile(filepath.Join(notes, "adr.md"), []byte("one\ntwo\n"), 0o600))
		files, err = place.ContextFolder(t.Context(), repo, notes)
		require.NoError(t, err)
		assert.Equal(t, []agenttasks.FolderFile{{Path: "adr.md", Added: 2}}, files)
	})

	t.Run("no workspace, no folders, and never a nil list", func(t *testing.T) {
		none, err := agentContext{store: store}.Folders(t.Context(), repo, "")
		require.NoError(t, err)
		assert.NotNil(t, none.Dirs)
		assert.Empty(t, none.Dirs)
		assert.Empty(t, none.Note)
	})
}
