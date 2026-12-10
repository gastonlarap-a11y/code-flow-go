package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

// TASK-037: an unattended turn is started on a file of its own naming the map and — when it
// writes — the workspace's enabled servers, and the file is gone when the turn is over.
func TestAnUnattendedTurnIsHandedTheMapAndWhenItWritesTheWorkspacesServers(t *testing.T) {
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "codeflow.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := workspaces.NewStore(db, storage.SystemClock{})
	ws, err := store.CreateWorkspace(t.Context(), "Flow", "folder", "teal", nil)
	require.NoError(t, err)
	for _, m := range []workspaces.MCP{
		{WorkspaceID: ws.ID, Name: "jira", Command: "jira-mcp", Args: "--site x", Env: "JIRA_TOKEN=s3cret", Enabled: true},
		{WorkspaceID: ws.ID, Name: "off", Command: "off-mcp", Enabled: false},
		{WorkspaceID: ws.ID, Name: "my server, v2", Command: "odd-mcp", Enabled: true},
	} {
		_, err := store.UpsertMCP(t.Context(), nil, m)
		require.NoError(t, err)
	}
	repo, worktree := t.TempDir(), t.TempDir()
	_, err = store.CreateProject(t.Context(), workspaces.NewProject{WorkspaceID: ws.ID, Name: "repo", LocalPath: repo})
	require.NoError(t, err)
	source := agentContext{executable: "/Apps/CodeFlow", store: store, paths: platform.NewPaths(t.TempDir())}
	place := taskWorkplace{projects: store, servers: source.Servers}

	// written is the configuration a turn was started on, as the engine reads it.
	type written struct {
		MCPServers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	read := func(t *testing.T, path string) written {
		t.Helper()
		raw, err := os.ReadFile(path) //nolint:gosec // the file this test just had written
		require.NoError(t, err)
		var config written
		require.NoError(t, json.Unmarshal(raw, &config))
		return config
	}

	t.Run("a turn that writes: the map of its checkout, then the enabled servers", func(t *testing.T) {
		box, done := place.Tools(t.Context(), repo, worktree, false)
		require.NotEmpty(t, box.Config)
		assert.Equal(t, []string{"codemap", "jira"}, box.Servers,
			"not the one switched off, nor the one whose name cannot go in an allow list")
		assert.True(t, box.Map)

		config := read(t, box.Config)
		require.Len(t, config.MCPServers, 2)
		assert.Equal(t, "/Apps/CodeFlow", config.MCPServers["codemap"].Command)
		assert.Equal(t, []string{"codemap-mcp", "--root", worktree}, config.MCPServers["codemap"].Args,
			"the map of where the turn works, not of the project's own folder")
		assert.Equal(t, []string{"--site", "x"}, config.MCPServers["jira"].Args)
		assert.Equal(t, map[string]string{"JIRA_TOKEN": "s3cret"}, config.MCPServers["jira"].Env)

		if runtime.GOOS != "windows" {
			info, err := os.Stat(box.Config)
			require.NoError(t, err)
			assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "a server's env can hold its credentials")
		}

		done()
		_, err := os.Stat(box.Config)
		require.ErrorIs(t, err, os.ErrNotExist, "nothing of the turn's is left behind")
		done() // twice is once
	})

	t.Run("a turn that only reads: the map alone", func(t *testing.T) {
		box, done := place.Tools(t.Context(), repo, worktree, true)
		t.Cleanup(done)
		assert.Equal(t, []string{"codemap"}, box.Servers)
		assert.True(t, box.Map)
		assert.Len(t, read(t, box.Config).MCPServers, 1)
	})

	t.Run("each turn has a file of its own", func(t *testing.T) {
		first, doneFirst := place.Tools(t.Context(), repo, worktree, false)
		t.Cleanup(doneFirst)
		second, doneSecond := place.Tools(t.Context(), repo, worktree, false)
		t.Cleanup(doneSecond)
		assert.NotEqual(t, first.Config, second.Config, "two turns at once do not share, or remove, each other's")
	})

	t.Run("a repository that is no project still has its map", func(t *testing.T) {
		stray := t.TempDir()
		box, done := place.Tools(t.Context(), stray, stray, false)
		t.Cleanup(done)
		assert.Equal(t, []string{"codemap"}, box.Servers)
	})

	t.Run("without this binary's path there is no map, only the servers", func(t *testing.T) {
		blind := taskWorkplace{projects: store, servers: agentContext{store: store}.Servers}
		box, done := blind.Tools(t.Context(), repo, worktree, false)
		t.Cleanup(done)
		assert.Equal(t, []string{"jira"}, box.Servers)
		assert.False(t, box.Map)

		box, done = blind.Tools(t.Context(), repo, worktree, true)
		assert.NotNil(t, done)
		assert.Equal(t, agenttasks.Toolbox{}, box, "a reading turn with no map is handed nothing, and no file is written")
	})

	t.Run("a workplace built without servers hands nothing", func(t *testing.T) {
		box, done := taskWorkplace{projects: store}.Tools(t.Context(), repo, worktree, false)
		require.NotNil(t, done)
		done()
		assert.Equal(t, agenttasks.Toolbox{}, box)
	})

	t.Run("servers that cannot be listed do not cost the turn its map", func(t *testing.T) {
		failing := taskWorkplace{projects: store, servers: func(ctx context.Context, root, workspaceID string) ([]terminal.MCPServer, error) {
			if workspaceID != "" {
				return nil, assert.AnError
			}
			return source.Servers(ctx, root, "")
		}}
		box, done := failing.Tools(t.Context(), repo, worktree, false)
		t.Cleanup(done)
		assert.Equal(t, []string{"codemap"}, box.Servers)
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

	grant, err := agentContext{store: store}.Folders(t.Context(), repo, ws.ID, nil)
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

		grant, err := agentContext{store: store}.Folders(t.Context(), repo, ws.ID, nil)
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

		grant, err := agentContext{store: store}.Folders(t.Context(), repo, ws.ID, nil)
		require.NoError(t, err)
		assert.Equal(t, want, grant.Protected)

		require.NoError(t, store.SetWorkspacePrompt(t.Context(), ws.ID, workspaces.ProtectedCommandsKind, ""))
		grant, err = agentContext{store: store}.Folders(t.Context(), repo, ws.ID, nil)
		require.NoError(t, err)
		assert.NotNil(t, grant.Protected)
		assert.Empty(t, grant.Protected)
	})

	// TASK-040: what the workspace allows its agents without asking reaches its unattended turns —
	// as rules, and only the lines that are one.
	t.Run("what the workspace allows without asking reaches its turns", func(t *testing.T) {
		place := taskWorkplace{projects: store}
		assert.Empty(t, place.Allowed(t.Context(), repo), "a workspace that allowed nothing")

		require.NoError(t, store.SetWorkspacePrompt(t.Context(), ws.ID, workspaces.AgentAllowedKind,
			"# checks\ngo test *\nEdit\nWebFetch(domain:go.dev)\n"))
		assert.Equal(t, []string{"Bash(go test *)", "WebFetch(domain:go.dev)"}, place.Allowed(t.Context(), repo))
		assert.Empty(t, place.Allowed(t.Context(), t.TempDir()), "a repository that is no project has no workspace to ask")

		require.NoError(t, store.SetWorkspacePrompt(t.Context(), ws.ID, workspaces.AgentAllowedKind, ""))
		assert.Empty(t, place.Allowed(t.Context(), repo))
	})

	// TASK-044: how the workspace's agents are held is its own choice, and the default is not the
	// stricter one.
	t.Run("how the workspace holds its agents reaches its turns", func(t *testing.T) {
		place := taskWorkplace{projects: store}
		assert.True(t, place.Auto(t.Context(), repo), "a workspace that never chose")
		assert.True(t, place.Auto(t.Context(), t.TempDir()), "a repository that is no project has nobody's choice to read")

		for _, tc := range []struct {
			stored string
			auto   bool
		}{
			{"rules", false},
			{"  Rules\n", false},
			{"auto", true},
			{"something a later version wrote", true},
			{"", true},
		} {
			require.NoError(t, store.SetWorkspacePrompt(t.Context(), ws.ID, workspaces.AgentPermissionsKind, tc.stored))
			assert.Equal(t, tc.auto, place.Auto(t.Context(), repo), "stored %q", tc.stored)

			// Read back as it was written, never as the review methodology an unknown kind answers.
			text, err := store.GetWorkspacePrompt(t.Context(), ws.ID, workspaces.AgentPermissionsKind)
			require.NoError(t, err)
			assert.Equal(t, tc.stored, text)
		}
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
		none, err := agentContext{store: store}.Folders(t.Context(), repo, "", nil)
		require.NoError(t, err)
		assert.NotNil(t, none.Dirs)
		assert.Empty(t, none.Dirs)
		assert.Empty(t, none.Note)
	})
}

// AGT-044: a console's own folders come after the workspace's, under the same rules.
func TestAConsolesOwnFoldersJoinTheWorkspaces(t *testing.T) {
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "codeflow.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := workspaces.NewStore(db, storage.SystemClock{})
	ws, err := store.CreateWorkspace(t.Context(), "Flow", "folder", "teal", nil)
	require.NoError(t, err)

	repo, shared, mine, written := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	_, err = store.UpsertContextFolder(t.Context(), nil, workspaces.ContextFolder{WorkspaceID: ws.ID, Path: shared, Purpose: "Architecture", Enabled: true})
	require.NoError(t, err)
	gone := filepath.Join(t.TempDir(), "gone")
	own := []extradirs.Dir{
		{Path: mine},
		{Path: written, Writable: true},
		{Path: shared, Writable: true}, // the workspace's already: it stays as the workspace has it
		{Path: mine},                   // twice
		{Path: gone},
		{Path: filepath.Join(repo, "sub")},
	}
	require.NoError(t, os.Mkdir(filepath.Join(repo, "sub"), 0o700))

	grant, err := agentContext{store: store}.Folders(t.Context(), repo, ws.ID, own)
	require.NoError(t, err)
	assert.Equal(t, []extradirs.Dir{{Path: shared}, {Path: mine}, {Path: written, Writable: true}}, grant.Dirs)
	assert.ElementsMatch(t, []terminal.SkippedFolder{
		{Path: gone, Reason: "missing"}, {Path: filepath.Join(repo, "sub"), Reason: "inside"},
	}, grant.Skipped)
	assert.Contains(t, grant.Note, mine+" — added for this console (read only")
	assert.Contains(t, grant.Note, written+" — added for this console (you may change files in it)")

	t.Run("with no workspace they are all there is", func(t *testing.T) {
		grant, err := agentContext{store: store}.Folders(t.Context(), repo, "", own[:1])
		require.NoError(t, err)
		assert.Equal(t, []extradirs.Dir{{Path: mine}}, grant.Dirs)
		assert.Empty(t, grant.Protected)
	})

	t.Run("an unattended turn is handed none of them", func(t *testing.T) {
		grant, err := grantFolders(t.Context(), store, ws.ID, repo, nil)
		require.NoError(t, err)
		assert.Equal(t, []extradirs.Dir{{Path: shared}}, grant.Dirs)
	})

	t.Run("a folder no agent may be handed is refused, and says which", func(t *testing.T) {
		home, err := os.UserHomeDir()
		require.NoError(t, err)
		for name, test := range map[string]struct {
			path string
			want error
		}{
			"the home":    {home, workspaces.ErrContextFolderTooWide},
			"credentials": {filepath.Join(home, ".ssh"), workspaces.ErrContextFolderCredentials},
			"not a path":  {"docs", workspaces.ErrContextFolderPath},
		} {
			t.Run(name, func(t *testing.T) {
				if _, statErr := os.Stat(test.path); errors.Is(test.want, workspaces.ErrContextFolderCredentials) && statErr != nil {
					t.Skip("no such folder on this machine")
				}
				_, err := agentContext{store: store}.Folders(t.Context(), repo, ws.ID, []extradirs.Dir{{Path: test.path}})
				require.ErrorIs(t, err, test.want)
				assert.Contains(t, err.Error(), test.path)
			})
		}
	})
}
