package terminal

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	codemapServer = MCPServer{Name: "codemap", Command: "/Apps/Code Flow/CodeFlow", Args: []string{"codemap-mcp", "--root", "/w/it's"}}
	plainServer   = MCPServer{Name: "docs", Command: "npx", Args: []string{"-y", "docs-mcp"}}
	secretServer  = MCPServer{Name: "jira", Command: "jira-mcp", Env: map[string]string{"JIRA_TOKEN": "s3cret"}}
)

func TestPlanContextRewritesOnlyTheCLIsThatTakeServers(t *testing.T) {
	servers := []MCPServer{codemapServer, plainServer, secretServer}
	tests := []struct {
		name     string
		command  string
		servers  []MCPServer
		want     string
		wantFile bool
	}{
		{
			name:     "claude reads a file, flags right after its name",
			command:  "claude --continue",
			servers:  servers,
			want:     "claude --mcp-config '/cfg/mcp.json' --continue",
			wantFile: true,
		},
		{
			name:     "a path to claude is still claude",
			command:  "/usr/local/bin/claude",
			servers:  servers,
			want:     "/usr/local/bin/claude --mcp-config '/cfg/mcp.json'",
			wantFile: true,
		},
		{
			name:    "codex takes -c overrides before its subcommand, never a server with an environment",
			command: "codex resume --last",
			servers: servers,
			want: `codex -c 'mcp_servers.codemap={command="/Apps/Code Flow/CodeFlow",args=["codemap-mcp","--root","/w/it'\''s"]}'` +
				` -c 'mcp_servers.docs={command="npx",args=["-y","docs-mcp"]}' resume --last`,
		},
		{name: "codex with only secret-bearing servers is left alone", command: "codex", servers: []MCPServer{secretServer}, want: "codex"},
		{name: "any other program runs unchanged", command: "opencode --continue", servers: servers, want: "opencode --continue"},
		{name: "no servers, no change", command: "claude", servers: nil, want: "claude"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, err := planContext(tt.command, tt.servers, "/cfg/mcp.json")
			require.NoError(t, err)
			assert.Equal(t, tt.want, plan.Command)
			assert.Equal(t, tt.wantFile, plan.File != nil)
		})
	}
}

func TestClaudesFileCarriesEveryServerWithItsEnvironment(t *testing.T) {
	plan, err := planContext("claude", []MCPServer{codemapServer, secretServer}, "/cfg/mcp.json")
	require.NoError(t, err)

	var got struct {
		MCPServers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	require.NoError(t, json.Unmarshal(plan.File, &got))
	assert.Equal(t, codemapServer.Args, got.MCPServers["codemap"].Args)
	assert.Equal(t, []string{}, got.MCPServers["jira"].Args, "an empty list, never null")
	assert.Equal(t, "s3cret", got.MCPServers["jira"].Env["JIRA_TOKEN"], "the file is where an environment goes")
	assert.NotContains(t, plan.Command, "s3cret")
}

type fakeSource struct{ dir string }

func (f fakeSource) Servers(context.Context, string, string) ([]MCPServer, error) {
	return []MCPServer{secretServer}, nil
}
func (f fakeSource) ConfigPath(string) string { return filepath.Join(f.dir, "agents", "mcp.json") }

func TestTheConfigurationFileIsReadableByItsOwnerOnly(t *testing.T) {
	source := fakeSource{dir: t.TempDir()}
	path := source.ConfigPath("")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("{}"), 0o644)) // left wider by something before

	command, err := withContext(t.Context(), source, "claude", "/w", "")
	require.NoError(t, err)
	assert.Contains(t, command, "--mcp-config")

	info, err := os.Stat(path)
	require.NoError(t, err)
	if runtime.GOOS != "windows" { // Windows has no POSIX modes to assert on
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "JIRA_TOKEN")
}
