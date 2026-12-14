package app

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/codemap"
	"github.com/gastonlarap-a11y/coraflow/backend/terminal"
)

// The servers an Antigravity console is handed: the map, and a workspace server without an
// environment — the console has already left out the ones with one.
var agyHanded = []terminal.MCPServer{
	{Name: codemap.MCPServerName, Command: "/bin/coraflow", Args: []string{"codemap-mcp", "--root", "/w"}},
	{Name: "docs", Command: "docs-mcp", Args: []string{"--readonly"}},
}

func pluginFile(root, name string) string {
	return filepath.Join(root, filepath.FromSlash(terminal.AgyPluginDir), name)
}

// AGT-018: an Antigravity console is handed its servers as a plugin of CoraFlow's own in its
// folder, which `git status` does not see, and which is rewritten at every launch.
func TestAnAntigravityConsoleGetsAPluginGitStatusDoesNotSee(t *testing.T) {
	source, _ := consoleFixture(t)
	root := gitRepo(t)

	// Asked without writing — the preview — it answers the same and leaves the folder alone.
	allow, blocked, err := source.AntigravityPlugin(t.Context(), root, agyHanded, false)
	require.NoError(t, err)
	assert.Empty(t, blocked)
	assert.Equal(t, terminal.AgyServerRules(codemap.MCPServerName), allow, "the map's tools, and only the map's")
	assert.NoDirExists(t, filepath.Join(root, ".agents"))

	for range 2 { // twice: rewritten, and excluded once
		allow, blocked, err = source.AntigravityPlugin(t.Context(), root, agyHanded, true)
		require.NoError(t, err)
		assert.Empty(t, blocked)
		assert.Equal(t, terminal.AgyServerRules(codemap.MCPServerName), allow)
	}

	manifest, err := os.ReadFile(pluginFile(root, "plugin.json"))
	require.NoError(t, err)
	assert.True(t, terminal.IsCoraFlowPlugin(manifest))
	raw, err := os.ReadFile(pluginFile(root, "mcp_config.json"))
	require.NoError(t, err)
	var config struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	require.NoError(t, json.Unmarshal(raw, &config))
	assert.Equal(t, []string{"codemap-mcp", "--root", "/w"}, config.MCPServers[codemap.MCPServerName].Args)
	assert.Equal(t, "docs-mcp", config.MCPServers["docs"].Command)

	exclude, err := os.ReadFile(filepath.Join(root, ".git", "info", "exclude"))
	require.NoError(t, err)
	assert.Equal(t, 1, countLines(string(exclude), "/"+terminal.AgyPluginDir+"/"))
	status, err := exec.CommandContext(t.Context(), "git", "-C", root, "status", "--porcelain", "--untracked-files=all").Output()
	require.NoError(t, err)
	assert.Empty(t, string(status), "the plugin does not show up as a change")

	// What the workspace holds now: a server switched off is gone from the file at the next launch.
	_, _, err = source.AntigravityPlugin(t.Context(), root, agyHanded[:1], true)
	require.NoError(t, err)
	raw, err = os.ReadFile(pluginFile(root, "mcp_config.json"))
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "docs-mcp")
}

// Nothing that is not CoraFlow's is written over: the console is then handed nothing, and the
// preview says which folder stood in the way.
func TestAnAntigravityPluginFolderThatIsNotCoraFlowsIsLeftAlone(t *testing.T) {
	source, _ := consoleFixture(t)
	tests := []struct {
		name  string
		setUp func(t *testing.T, root string)
	}{
		{"a plugin of that name the person wrote", func(t *testing.T, root string) {
			require.NoError(t, os.MkdirAll(pluginFile(root, ""), 0o700))
			require.NoError(t, os.WriteFile(pluginFile(root, "plugin.json"), []byte(`{"name":"coraflow"}`), 0o600))
		}},
		{"a folder of that name with no manifest", func(t *testing.T, root string) {
			require.NoError(t, os.MkdirAll(pluginFile(root, ""), 0o700))
			require.NoError(t, os.WriteFile(pluginFile(root, "notes.md"), []byte("mine"), 0o600))
		}},
		{"a link on the way, which could lead out of the folder", func(t *testing.T, root string) {
			require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(root, ".agents")))
		}},
		{"a file where a folder goes", func(t *testing.T, root string) {
			require.NoError(t, os.WriteFile(filepath.Join(root, ".agents"), []byte("x"), 0o600))
		}},
		{"CoraFlow's own manifest, committed to the repository", func(t *testing.T, root string) {
			manifest, _, err := terminal.AgyPluginFiles(agyHanded)
			require.NoError(t, err)
			require.NoError(t, os.MkdirAll(pluginFile(root, ""), 0o700))
			require.NoError(t, os.WriteFile(pluginFile(root, "plugin.json"), manifest, 0o600))
			out, err := exec.CommandContext(t.Context(), "git", "-C", root, "add", "--force", ".agents").CombinedOutput()
			require.NoError(t, err, string(out))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := gitRepo(t)
			tt.setUp(t, root)
			before := snapshot(t, root)

			for _, write := range []bool{false, true} {
				allow, blocked, err := source.AntigravityPlugin(t.Context(), root, agyHanded, write)
				require.NoError(t, err)
				assert.Equal(t, terminal.AgyPluginDir, blocked)
				assert.Empty(t, allow, "nothing handed, nothing allowed")
			}
			assert.Equal(t, before, snapshot(t, root), "not a byte written")
		})
	}
}

// A folder that is not a repository is handed the plugin too: there is no `git status` to keep it
// out of, and nothing tracked to respect. No server, nothing written.
func TestAnAntigravityPluginOutsideARepositoryAndWithNoServers(t *testing.T) {
	source, _ := consoleFixture(t)

	plain := t.TempDir()
	_, blocked, err := source.AntigravityPlugin(t.Context(), plain, agyHanded, true)
	require.NoError(t, err)
	assert.Empty(t, blocked)
	assert.FileExists(t, pluginFile(plain, "mcp_config.json"))

	root := gitRepo(t)
	allow, blocked, err := source.AntigravityPlugin(t.Context(), root, nil, true)
	require.NoError(t, err)
	assert.Empty(t, blocked)
	assert.Equal(t, []string{}, allow)
	assert.NoDirExists(t, filepath.Join(root, ".agents"))
}

// A console opened in a folder below the checkout's top: git reads `info/exclude` from the top, so
// the line names the folder from there. Anchored at the top alone, it would not match and the
// plugin would show in `git status`.
func TestAnAntigravityPluginBelowTheCheckoutsTopStaysOutOfGitStatus(t *testing.T) {
	source, _ := consoleFixture(t)
	tests := []struct {
		name   string
		folder string
		line   string
	}{
		{"a folder below the top", "services/api", "/services/api/" + terminal.AgyPluginDir + "/"},
		// The folder's own name is not a pattern: unescaped, `[web]` would match `w`, `e` or `b`.
		{"a folder named with a wildcard", "apps/[web]", `/apps/\[web]/` + terminal.AgyPluginDir + "/"},
		{"a folder whose name starts with a space", "services/ api", "/services/ api/" + terminal.AgyPluginDir + "/"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			top := gitRepo(t)
			root := filepath.Join(top, filepath.FromSlash(tt.folder))
			require.NoError(t, os.MkdirAll(root, 0o700))

			for range 2 { // twice: excluded once
				_, blocked, err := source.AntigravityPlugin(t.Context(), root, agyHanded, true)
				require.NoError(t, err)
				assert.Empty(t, blocked)
			}
			assert.FileExists(t, pluginFile(root, "plugin.json"))

			exclude, err := os.ReadFile(filepath.Join(top, ".git", "info", "exclude"))
			require.NoError(t, err)
			assert.Equal(t, 1, countLines(string(exclude), tt.line))
			status, err := exec.CommandContext(t.Context(), "git", "-C", top, "status", "--porcelain", "--untracked-files=all").Output()
			require.NoError(t, err)
			assert.Empty(t, string(status), "the plugin does not show up as a change")
		})
	}
}

// A folder of that name with nothing in it holds nothing of anyone's: it is what a launch that
// failed before its manifest leaves behind, and taking it for another's would keep every later
// console from its servers.
func TestAnEmptyAntigravityPluginFolderIsCoraFlowsToFill(t *testing.T) {
	source, _ := consoleFixture(t)
	root := gitRepo(t)
	require.NoError(t, os.MkdirAll(pluginFile(root, ""), 0o700))

	for _, write := range []bool{false, true} {
		allow, blocked, err := source.AntigravityPlugin(t.Context(), root, agyHanded, write)
		require.NoError(t, err)
		assert.Empty(t, blocked)
		assert.Equal(t, terminal.AgyServerRules(codemap.MCPServerName), allow)
	}
	manifest, err := os.ReadFile(pluginFile(root, "plugin.json"))
	require.NoError(t, err)
	assert.True(t, terminal.IsCoraFlowPlugin(manifest))
	assert.FileExists(t, pluginFile(root, "mcp_config.json"))
}

func countLines(text, line string) int {
	count := 0
	for current := range strings.SplitSeq(text, "\n") {
		if current == line {
			count++
		}
	}
	return count
}

// snapshot is every path under root but `.git`, with what each file holds.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	require.NoError(t, filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == ".git" {
			return filepath.SkipDir
		}
		content := ""
		if entry.Type().IsRegular() {
			raw, err := os.ReadFile(path) //nolint:gosec // a test's own temporary folder
			if err != nil {
				return err
			}
			content = string(raw)
		}
		files[path] = content
		return nil
	}))
	return files
}

// BOOT-033 / AGT-018: the plugin folder from before 4.0.0 renamed the app goes when the new one is
// written — agy would load both — and only when it is the app's own.
func TestThePluginFromBeforeTheRenameGoesWhenItIsTheAppsOwn(t *testing.T) {
	legacyManifest := `{"name":"codeflow","description":"Written by CodeFlow for its Antigravity consoles: the code map and the workspace's MCP servers. Rewritten at every launch."}`
	legacy := func(root string) string { return filepath.Join(root, filepath.FromSlash(terminal.LegacyAgyPluginDir)) }
	seed := func(t *testing.T, root, manifest string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(legacy(root), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(legacy(root), "plugin.json"), []byte(manifest), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(legacy(root), "mcp_config.json"), []byte(`{}`), 0o600))
	}
	source, _ := consoleFixture(t)

	t.Run("the old version's own folder is removed", func(t *testing.T) {
		root := gitRepo(t)
		seed(t, root, legacyManifest)
		_, blocked, err := source.AntigravityPlugin(t.Context(), root, agyHanded, true)
		require.NoError(t, err)
		assert.Empty(t, blocked)
		assert.NoDirExists(t, legacy(root))
		assert.FileExists(t, pluginFile(root, "plugin.json"))
	})

	t.Run("a folder of that name it did not write stays", func(t *testing.T) {
		root := gitRepo(t)
		seed(t, root, `{"name":"codeflow","description":"someone else's"}`)
		_, _, err := source.AntigravityPlugin(t.Context(), root, agyHanded, true)
		require.NoError(t, err)
		assert.DirExists(t, legacy(root))
	})

	t.Run("one the repository tracks stays", func(t *testing.T) {
		root := gitRepo(t)
		seed(t, root, legacyManifest)
		for _, args := range [][]string{
			{"add", "--force", terminal.LegacyAgyPluginDir},
			{"-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--quiet", "-m", "plugin"},
		} {
			out, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, args...)...).CombinedOutput()
			require.NoError(t, err, string(out))
		}
		_, _, err := source.AntigravityPlugin(t.Context(), root, agyHanded, true)
		require.NoError(t, err)
		assert.DirExists(t, legacy(root))
	})
}
