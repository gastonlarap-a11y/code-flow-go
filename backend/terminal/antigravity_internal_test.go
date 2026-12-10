package terminal

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// historyOf writes agy's history as agy writes it: one object a line.
func historyOf(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), agyHistoryFile)
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600))
	return path
}

// `agy --continue` resumes agy's most recent conversation of any folder — measured in an empty
// folder, which was handed another repository's conversation. A console means its own.
func TestAnAntigravityConsoleResumesItsOwnFoldersConversation(t *testing.T) {
	history := historyOf(t,
		`{"display":"hi","timestamp":1,"workspace":"/repo/a","conversationId":"aaaaaaaa-0000-4000-8000-000000000001"}`,
		`{"display":"hi","timestamp":2,"workspace":"/repo/b","conversationId":"bbbbbbbb-0000-4000-8000-000000000002"}`,
		`{"display":"/model","timestamp":3,"workspace":"/repo/a","type":"slash_command"}`,
		`{"display":"again","timestamp":4,"workspace":"/repo/a/","conversationId":"aaaaaaaa-0000-4000-8000-000000000003"}`,
		`not json at all`,
		`{"display":"x","timestamp":5,"workspace":"/repo/c","conversationId":"x'; rm -rf ~; '"}`,
	)
	missing := filepath.Join(t.TempDir(), "none.jsonl")

	tests := []struct {
		name, command, cwd, history string
		want                        string
	}{
		{"the folder's last conversation", "agy --continue", "/repo/a", history, "agy --conversation 'aaaaaaaa-0000-4000-8000-000000000003'"},
		{"another folder's own", "agy -c", "/repo/b", history, "agy --conversation 'bbbbbbbb-0000-4000-8000-000000000002'"},
		{"what else the command says stays", "agy --model x --continue --sandbox", "/repo/b", history,
			"agy --conversation 'bbbbbbbb-0000-4000-8000-000000000002' --model x --sandbox"},
		{"a folder with none starts a new session", "agy --continue", "/repo/new-worktree", history, "agy"},
		{"an id that is not one is not typed", "agy --continue", "/repo/c", history, "agy"},
		{"no history yet is a new session", "agy --continue", "/repo/a", missing, "agy"},
		{"a conversation named by the command is the command's", "agy --continue --conversation abc12345", "/repo/a", history, "agy --continue --conversation abc12345"},
		{"a new session is left alone", "agy --model x", "/repo/a", history, "agy --model x"},
		{"so is another program", "claude --continue", "/repo/a", history, "claude --continue"},
		{"with no history named the flag stays, and agy decides", "agy --continue", "/repo/a", "", "agy --continue"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, agyResume(tt.command, tt.cwd, tt.history))
		})
	}

	t.Run("a history that cannot be read leaves the flag", func(t *testing.T) {
		assert.Equal(t, "agy --continue", agyResume("agy --continue", "/repo/a", t.TempDir()))
	})

	t.Run("through the registry, by agy's own folder", func(t *testing.T) {
		registry := NewRegistry(nil)
		assert.Equal(t, "agy --continue", registry.resumed("agy --continue", "/repo/a"), "not named: as typed")

		registry.UseAntigravityHome(filepath.Dir(history))
		assert.Equal(t, "agy --conversation 'aaaaaaaa-0000-4000-8000-000000000003'", registry.resumed("agy --continue", "/repo/a"))
	})
}

// AGT-028, AGT-030, AGT-039: an Antigravity console is held by settings of its session, which
// `--settings` reads "for this session only, never saved".
func TestAnAntigravityConsoleIsHeldByItsSessionsSettings(t *testing.T) {
	read := func(t *testing.T, dir string) agyPermissions {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, agySettingsFile))
		require.NoError(t, err)
		var settings struct {
			Permissions agyPermissions `json:"permissions"`
		}
		require.NoError(t, json.Unmarshal(raw, &settings))
		return settings.Permissions
	}
	ask := []string{"command(git commit)", "command(git push)"}
	deny := []string{"write_file(/docs)"}

	t.Run("the rules are written and handed over right behind the program", func(t *testing.T) {
		dir := t.TempDir()

		command, err := prepareAgySettings("agy --model 'x'", dir, deny, ask, nil, "")

		require.NoError(t, err)
		assert.Equal(t, "agy --settings '"+filepath.Join(dir, agySettingsFile)+"' --model 'x'", command)
		assert.Equal(t, agyPermissions{Ask: ask, Deny: deny}, read(t, dir))
		info, err := os.Stat(filepath.Join(dir, agySettingsFile))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})

	// agy does not say whether a session's rules are added to the saved ones or replace them.
	t.Run("the person's saved rules go along, each once", func(t *testing.T) {
		dir := t.TempDir()
		saved := filepath.Join(t.TempDir(), agyUserSettingsFile)
		require.NoError(t, os.WriteFile(saved, []byte(`{"agentMode":"plan","permissions":{
			"allow":["command(git status)"],"ask":["command(git push)","command(npm publish)"],"deny":["command(sudo)"]}}`), 0o600))

		_, err := prepareAgySettings("agy", dir, deny, ask, nil, saved)

		require.NoError(t, err)
		assert.Equal(t, agyPermissions{
			Allow: []string{"command(git status)"},
			Ask:   []string{"command(git push)", "command(npm publish)", "command(git commit)"},
			Deny:  []string{"command(sudo)", "write_file(/docs)"},
		}, read(t, dir))
	})

	t.Run("saved settings that cannot be read cost nothing of CodeFlow's", func(t *testing.T) {
		dir := t.TempDir()
		broken := filepath.Join(t.TempDir(), agyUserSettingsFile)
		require.NoError(t, os.WriteFile(broken, []byte(`{"permissions": [`), 0o600))

		_, err := prepareAgySettings("agy", dir, nil, ask, nil, broken)

		require.NoError(t, err)
		assert.Equal(t, agyPermissions{Ask: ask}, read(t, dir))
	})

	untouched := []struct{ name, command string }{
		{"a command with settings of its own", "agy --settings /mine.json"},
		{"another program", "claude"},
		{"a shell", ""},
	}
	for _, tt := range untouched {
		t.Run(tt.name+" is left as written", func(t *testing.T) {
			dir := t.TempDir()

			command, err := prepareAgySettings(tt.command, dir, deny, ask, nil, "")

			require.NoError(t, err)
			assert.Equal(t, tt.command, command)
			assert.NoFileExists(t, filepath.Join(dir, agySettingsFile))
		})
	}

	// The alternate screen has no scrollback: a console scrolled up showed only agy's last screen.
	screenOf := func(t *testing.T, dir string) map[string]json.RawMessage {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, agySettingsFile))
		require.NoError(t, err)
		var settings map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &settings))
		return settings
	}

	// AGT-018: the code map's tools are let through, beside the person's own allowed rules.
	t.Run("the allowed rules join the person's own", func(t *testing.T) {
		dir := t.TempDir()
		saved := filepath.Join(t.TempDir(), agyUserSettingsFile)
		require.NoError(t, os.WriteFile(saved, []byte(`{"permissions":{"allow":["command(git status)","mcp(codemap/*)"]}}`), 0o600))

		_, err := prepareAgySettings("agy", dir, nil, nil, AgyServerRules("codemap"), saved)

		require.NoError(t, err)
		raw, err := os.ReadFile(filepath.Join(dir, agySettingsFile))
		require.NoError(t, err)
		var settings struct {
			Permissions agyPermissions `json:"permissions"`
		}
		require.NoError(t, json.Unmarshal(raw, &settings))
		assert.Equal(t, agyPermissions{Allow: []string{"command(git status)", "mcp(codemap/*)", "mcp(codeflow_codemap/*)"}}, settings.Permissions)
	})

	t.Run("with no rules to hold, agy is still kept out of the alternate screen", func(t *testing.T) {
		dir := t.TempDir()

		command, err := prepareAgySettings("agy", dir, nil, nil, nil, "")

		require.NoError(t, err)
		assert.Equal(t, "agy --settings '"+filepath.Join(dir, agySettingsFile)+"'", command)
		assert.Equal(t, map[string]json.RawMessage{"altScreenMode": json.RawMessage(`"never"`)}, screenOf(t, dir))
	})

	t.Run("the screen setting rides beside the rules", func(t *testing.T) {
		dir := t.TempDir()

		_, err := prepareAgySettings("agy", dir, deny, ask, nil, "")

		require.NoError(t, err)
		settings := screenOf(t, dir)
		assert.JSONEq(t, `"never"`, string(settings["altScreenMode"]))
		assert.Contains(t, settings, "permissions")
	})

	t.Run("a screen the person chose in agy is left to stand", func(t *testing.T) {
		saved := filepath.Join(t.TempDir(), agyUserSettingsFile)
		require.NoError(t, os.WriteFile(saved, []byte(`{"altScreenMode":"always"}`), 0o600))

		t.Run("with nothing else to say, nothing is written", func(t *testing.T) {
			dir := t.TempDir()

			command, err := prepareAgySettings("agy", dir, nil, nil, nil, saved)

			require.NoError(t, err)
			assert.Equal(t, "agy", command)
			assert.NoFileExists(t, filepath.Join(dir, agySettingsFile))
		})

		t.Run("beside rules, the file does not name a screen", func(t *testing.T) {
			dir := t.TempDir()

			_, err := prepareAgySettings("agy", dir, deny, ask, nil, saved)

			require.NoError(t, err)
			assert.NotContains(t, screenOf(t, dir), "altScreenMode")
		})
	})
}

// The renderer keeps the same list (`acceptsInitialTask` in `frontend/src/lib/agents/context.ts`).
func TestWhichAntigravityCommandsStartANewSession(t *testing.T) {
	tests := []struct {
		command string
		want    bool
	}{
		{"agy", true},
		{"/Users/me/.local/bin/agy --model x --sandbox", true},
		{"agy --continue", false},
		{"agy -c", false},
		{"agy --conversation abc12345", false},
		{"agy --resume=abc12345", false},
		{"agy -p hello", false},
		{"agy --prompt-interactive hello", false},
		{"agy models", false},
		{"agy mcp list", false},
		{"claude", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			assert.Equal(t, tt.want, agyTakesOpening(tt.command))
		})
	}
}
