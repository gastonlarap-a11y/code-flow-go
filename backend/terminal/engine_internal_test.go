package terminal

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
)

// The preview is the line a launch types (AGT-020), so it is asked the way a launch is: on the
// console's model and effort, and with or without the workspace's context.
func TestThePreviewIsOnTheModelAndEffortTheConsoleWillBeStartedOn(t *testing.T) {
	dir := t.TempDir()
	r := bridge.NewRegistry()
	Register(r, NewRegistry(nil), fakeSource{dir: dir, skillsDir: filepath.Join(dir, "skills")})
	r.Seal()
	svc := bridge.NewService(r, nil)
	plan := func(params string) AgentPreview {
		t.Helper()
		raw, err := svc.Invoke(t.Context(), "plan_agent_command", json.RawMessage(params))
		require.NoError(t, err)
		encoded, err := json.Marshal(raw)
		require.NoError(t, err)
		var preview AgentPreview
		require.NoError(t, json.Unmarshal(encoded, &preview))
		return preview
	}

	t.Run("without the context it is the command, on them", func(t *testing.T) {
		preview := plan(`{"cwd":"/w","command":"claude","workspace_id":"ws-1","model":"opus","effort":"high","repo_context":false}`)

		assert.Equal(t, "claude --model 'opus' --effort high", preview.Command)
		assert.Empty(t, preview.Servers, "nothing of the workspace's is handed over")
		assert.NotNil(t, preview.Servers, "and the list is still one")
	})

	t.Run("with it, they come first and the context after", func(t *testing.T) {
		preview := plan(`{"cwd":"/w","command":"claude","workspace_id":"ws-1","model":"opus","effort":"high"}`)

		assert.Contains(t, preview.Command, "--model 'opus' --effort high")
		assert.Contains(t, preview.Command, "--mcp-config", "a caller that says nothing about the context gets it, as before")
		assert.Equal(t, []string{secretServer.Name}, preview.Servers)
	})

	t.Run("a caller from before names neither and is answered as before", func(t *testing.T) {
		preview := plan(`{"cwd":"/w","command":"opencode","workspace_id":"ws-1"}`)

		assert.Equal(t, "opencode", preview.Command)
	})
}

// AGT-036: a console's model and effort are flags on the command it types.
func TestAConsoleIsStartedOnTheModelAndEffortChosenForIt(t *testing.T) {
	tests := []struct {
		name                   string
		command, model, effort string
		want                   string
	}{
		{"claude, both", "claude", "opus", "xhigh", "claude --model 'opus' --effort xhigh"},
		{"claude, the model alone", "claude", "sonnet", "", "claude --model 'sonnet'"},
		{"claude, the effort alone", "claude", "", "high", "claude --effort high"},
		{"before whatever the command goes on with", "claude --continue", "opus", "low", "claude --model 'opus' --effort low --continue"},
		{"a model that is not a plain word is one argument", "claude", "claude-opus-5-5[1m]", "", "claude --model 'claude-opus-5-5[1m]'"},
		{"a model the shell would read", "claude", "x'; rm -rf ~; '", "", `claude --model 'x'\''; rm -rf ~; '\'''`},
		{"codex takes them as configuration", "codex", "gpt-5.6", "high", `codex -c 'model="gpt-5.6"' -c 'model_reasoning_effort="high"'`},
		{"codex, before its subcommand", "codex resume --last", "", "max", `codex -c 'model_reasoning_effort="max"' resume --last`},
		{"by its path", "/opt/homebrew/bin/claude", "opus", "", "/opt/homebrew/bin/claude --model 'opus'"},

		{"nothing chosen leaves the command alone", "claude --continue", "", "", "claude --continue"},
		{"blanks are nothing chosen", "claude", "  ", "  ", "claude"},
		{"the command's own model wins", "claude --model haiku", "opus", "high", "claude --effort high --model haiku"},
		{"written with an equals sign too", "claude --model=haiku --effort=low", "opus", "high", "claude --model=haiku --effort=low"},
		{"codex's own model wins", "codex -m gpt-5", "gpt-5.6", "", "codex -m gpt-5"},
		{"codex's own configuration wins", `codex -c model_reasoning_effort="low"`, "", "high", `codex -c model_reasoning_effort="low"`},
		{"an effort that is not a word is not typed", "claude", "", "high; rm -rf ~", "claude"},
		{"nor one in capitals", "claude", "", "HIGH", "claude"},
		{"agy, a family and an effort", "agy", "gemini-4-hydrogen", "low", "agy --model 'gemini-4-hydrogen' --effort low"},
		{"agy, the effort alone", "agy", "", "high", "agy --effort high"},
		{"agy, a model that names its effort keeps it", "agy", "gemini-4-hydrogen-low", "high", "agy --model 'gemini-4-hydrogen-low'"},
		{"agy, a label that names it too", "agy", "Gemini 4 Neon (XHigh)", "low", "agy --model 'Gemini 4 Neon (XHigh)'"},
		{"agy, a listing line is cut to its id", "agy", "gemini-4-neon-high\tGemini 4 Neon (High)", "", "agy --model 'gemini-4-neon-high'"},
		{"agy's own model wins, and is handed no effort", "agy --model gemini-4-carbon", "gemini-4-neon", "high", "agy --model gemini-4-carbon"},
		{"agy, before what it goes on with", "agy --conversation abc12345", "gemini-4-neon", "", "agy --model 'gemini-4-neon' --conversation abc12345"},
		{"a program this package does not know is left as written", "opencode", "opus", "high", "opencode"},
		{"a shell too", "", "opus", "high", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, withEngine(tt.command, tt.model, tt.effort))
		})
	}
}

// AGT-046: a console started in plan mode has its CLI's own flag for it, right after its name.
func TestAConsoleIsStartedInPlanModeWhenAskedTo(t *testing.T) {
	tests := []struct {
		name, command, want string
	}{
		{"claude", "claude", "claude --permission-mode plan"},
		{"claude, resuming its conversation", "claude --continue", "claude --permission-mode plan --continue"},
		{"claude, resuming one by id", "claude --resume 'abc12345'", "claude --permission-mode plan --resume 'abc12345'"},
		{"claude by its path", "/opt/homebrew/bin/claude", "/opt/homebrew/bin/claude --permission-mode plan"},
		{"agy", "agy", "agy --mode plan"},
		{"agy, resuming", "agy --continue", "agy --mode plan --continue"},
		{"the command's own mode wins", "claude --permission-mode acceptEdits", "claude --permission-mode acceptEdits"},
		{"written with an equals sign too", "claude --permission-mode=auto", "claude --permission-mode=auto"},
		{"a command that skips permissions keeps doing so", "claude --dangerously-skip-permissions", "claude --dangerously-skip-permissions"},
		{"agy's own mode wins", "agy --mode auto", "agy --mode auto"},
		{"codex has no way to start in it", "codex", "codex"},
		{"opencode documents none", "opencode", "opencode"},
		{"a shell", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, withPlanMode(tt.command, true))
		})
	}

	t.Run("not asked, nothing changes", func(t *testing.T) {
		assert.Equal(t, "claude --continue", withPlanMode("claude --continue", false))
	})

	t.Run("beside the model and the effort, in the preview as in the launch", func(t *testing.T) {
		r := bridge.NewRegistry()
		Register(r, NewRegistry(nil), fakeSource{dir: t.TempDir()})
		r.Seal()
		raw, err := bridge.NewService(r, nil).Invoke(t.Context(), "plan_agent_command",
			json.RawMessage(`{"cwd":"/w","command":"claude","model":"opus","plan_mode":true,"repo_context":false}`))
		require.NoError(t, err)
		encoded, err := json.Marshal(raw)
		require.NoError(t, err)
		var preview AgentPreview
		require.NoError(t, json.Unmarshal(encoded, &preview))
		assert.Equal(t, "claude --permission-mode plan --model 'opus'", preview.Command)
	})
}

// AGT-044, AGT-045: the preview takes the console's own folders, and types the line the console
// will — with its folders named in its settings when it carries them, on the line when it does not.
func TestThePreviewTypesTheFoldersWhereTheConsoleWillGetThem(t *testing.T) {
	dir := t.TempDir()
	plan := func(t *testing.T, registry *Registry, params string) AgentPreview {
		t.Helper()
		r := bridge.NewRegistry()
		Register(r, registry, fakeSource{dir: dir, folders: FolderGrant{Dirs: []extradirs.Dir{{Path: "/work/docs"}}}})
		r.Seal()
		raw, err := bridge.NewService(r, nil).Invoke(t.Context(), "plan_agent_command", json.RawMessage(params))
		require.NoError(t, err)
		encoded, err := json.Marshal(raw)
		require.NoError(t, err)
		var preview AgentPreview
		require.NoError(t, json.Unmarshal(encoded, &preview))
		return preview
	}
	const own = `"extra_folders":[{"path":"/work/mine","writable":true}]`
	listed := []PreviewFolder{{Path: "/work/docs"}, {Path: "/work/mine", Writable: true}}

	t.Run("a console without CodeFlow's settings has them on its line", func(t *testing.T) {
		preview := plan(t, NewRegistry(nil), `{"cwd":"/w","command":"claude","workspace_id":"ws-1",`+own+`}`)

		assert.Contains(t, preview.Command, "--add-dir '/work/docs' '/work/mine'")
		assert.Equal(t, listed, preview.ContextFolders)
	})

	t.Run("one that carries them has none on its line, and is still told which it gets", func(t *testing.T) {
		registry := NewRegistry(nil)
		registry.EnableAgentHooks("/app/CodeFlow", filepath.Join(t.TempDir(), "hooks"))

		preview := plan(t, registry, `{"cwd":"/w","command":"claude","workspace_id":"ws-1",`+own+`}`)

		assert.NotContains(t, preview.Command, "--add-dir")
		assert.Contains(t, preview.Command, "--mcp-config", "the rest of the line is as it was")
		require.Len(t, preview.ContextFolders, 2)
		assert.Equal(t, "/work/mine", preview.ContextFolders[1].Path)
	})

	t.Run("its own folders alone, with the context left out", func(t *testing.T) {
		preview := plan(t, NewRegistry(nil), `{"cwd":"/w","command":"claude","workspace_id":"ws-1","repo_context":false,`+own+`}`)

		assert.Contains(t, preview.Command, "claude --append-system-prompt-file")
		assert.Contains(t, preview.Command, "--add-dir '/work/mine'")
		assert.NotContains(t, preview.Command, "--mcp-config")
		assert.Equal(t, listed[1:], preview.ContextFolders)
	})

	t.Run("Codex and Antigravity keep theirs on the line, settings or not", func(t *testing.T) {
		registry := NewRegistry(nil)
		registry.EnableAgentHooks("/app/CodeFlow", filepath.Join(t.TempDir(), "hooks"))

		assert.Contains(t, plan(t, registry, `{"cwd":"/w","command":"codex","workspace_id":"ws-1",`+own+`}`).Command, "--add-dir '/work/mine'")
		assert.Contains(t, plan(t, registry, `{"cwd":"/w","command":"agy","workspace_id":"ws-1",`+own+`}`).Command, "--add-dir '/work/mine'")
	})
}
