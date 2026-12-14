package app

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/platform"
	"github.com/gastonlarap-a11y/coraflow/backend/shared/extradirs"
	"github.com/gastonlarap-a11y/coraflow/backend/storage"
	"github.com/gastonlarap-a11y/coraflow/backend/workspaces"
)

// Two workspaces side by side: an agent of one — a console or an unattended turn — is handed what
// its own workspace holds and nothing of the other's (AGT-018/019/028/030/031, TASK-021).
func TestAnAgentIsHandedOnlyItsOwnWorkspace(t *testing.T) {
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := workspaces.NewStore(db, storage.SystemClock{})

	type side struct {
		id, repo, folder, agentID string
	}
	seed := func(name string) side {
		t.Helper()
		ws, err := store.CreateWorkspace(t.Context(), name, "folder", "teal", nil)
		require.NoError(t, err)
		s := side{id: ws.ID, repo: t.TempDir(), folder: t.TempDir()}
		_, err = store.CreateProject(t.Context(), workspaces.NewProject{WorkspaceID: ws.ID, Name: name + "-repo", LocalPath: s.repo})
		require.NoError(t, err)
		_, err = store.UpsertContextFolder(t.Context(), nil, workspaces.ContextFolder{WorkspaceID: ws.ID, Path: s.folder, Purpose: name + " docs", Enabled: true})
		require.NoError(t, err)
		for kind, text := range map[string]string{
			workspaces.AgentInstructionsKind: name + " instructions",
			workspaces.ProtectedCommandsKind: name + "-deploy *",
			workspaces.AgentAllowedKind:      "Bash(" + name + "-tool *)",
		} {
			require.NoError(t, store.SetWorkspacePrompt(t.Context(), ws.ID, kind, text))
		}
		agent, err := store.UpsertAgent(t.Context(), nil, workspaces.Agent{WorkspaceID: ws.ID, Name: name + " lead", Role: "lead", Prompt: name + " role", Enabled: true})
		require.NoError(t, err)
		s.agentID = agent.ID
		_, err = store.UpsertMCP(t.Context(), nil, workspaces.MCP{WorkspaceID: ws.ID, Name: name + "-mcp", Command: name + "-mcp", Enabled: true})
		require.NoError(t, err)
		return s
	}
	flow, other := seed("flow"), seed("other")
	source := agentContext{executable: "/Apps/app", store: store, paths: platform.NewPaths(t.TempDir())}

	t.Run("a console of one workspace", func(t *testing.T) {
		grant, err := source.Folders(t.Context(), flow.repo, flow.id, nil)
		require.NoError(t, err)
		assert.Equal(t, []extradirs.Dir{{Path: flow.folder}}, grant.Dirs)
		assert.NotContains(t, grant.Note, other.folder)
		assert.Equal(t, []string{"flow-deploy *"}, grant.Protected)

		text, err := source.Instructions(t.Context(), flow.id)
		require.NoError(t, err)
		assert.Equal(t, "flow instructions", text)

		servers, err := source.Servers(t.Context(), flow.repo, flow.id)
		require.NoError(t, err)
		names := make([]string, 0, len(servers))
		for _, s := range servers {
			names = append(names, s.Name)
		}
		assert.Equal(t, []string{"codemap", "flow-mcp"}, names)

		prompt, err := source.AgentPrompt(t.Context(), flow.id, flow.agentID)
		require.NoError(t, err)
		assert.Equal(t, "flow role", prompt)
		prompt, err = source.AgentPrompt(t.Context(), flow.id, other.agentID)
		require.NoError(t, err)
		assert.Empty(t, prompt, "another workspace's agent is not one this console can work as")

		assert.NotEqual(t, source.SkillsPath(flow.id), source.SkillsPath(other.id), "each workspace stages its own skills")
	})

	t.Run("an unattended turn finds the workspace from its repository", func(t *testing.T) {
		place := taskWorkplace{projects: store, servers: source.Servers}
		for _, s := range []side{flow, other} {
			got, err := place.workspaceOf(t.Context(), s.repo)
			require.NoError(t, err)
			assert.Equal(t, s.id, got)
		}
		assert.Equal(t, "flow instructions", place.Instructions(t.Context(), flow.repo))
		assert.Equal(t, []string{"flow-deploy *"}, place.Protected(t.Context(), flow.repo))
		assert.Equal(t, []string{"Bash(flow-tool *)"}, place.Allowed(t.Context(), flow.repo))
		_, folders := place.Reach(t.Context(), flow.repo, t.TempDir())
		assert.Contains(t, folders, extradirs.Dir{Path: flow.folder})
		assert.NotContains(t, folders, extradirs.Dir{Path: other.folder})
	})
}
