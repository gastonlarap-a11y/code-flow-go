package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/platform"
	"github.com/gastonlarap-a11y/code-flow/backend/storage"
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
