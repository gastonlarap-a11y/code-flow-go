package terminal

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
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
