package ai

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// AI-065: an unattended turn's MCP servers reach Claude Code — started on the turn's own file and
// no other server, each server's tools allowed by name — and no other engine.
func TestAnAgentTurnIsStartedOnItsOwnServersWhereTheEngineTakesThem(t *testing.T) {
	servers := []string{"codemap", "tickets"}
	tests := []struct {
		name     string
		provider string
		turn     AgentTurn
		tools    []string
		config   string
	}{
		{
			"a turn that writes, on Claude", "claude",
			AgentTurn{MCPConfig: "/tmp/turn.json", MCPServers: servers},
			[]string{"Read", "Edit", "Write", "Bash", "Grep", "Glob", "mcp__codemap", "mcp__tickets"}, "/tmp/turn.json",
		},
		{
			"a turn that only reads, on Claude", "claude",
			AgentTurn{ReadOnly: true, MCPConfig: "/tmp/turn.json", MCPServers: servers[:1]},
			[]string{"Read", "Grep", "Glob", "mcp__codemap"}, "/tmp/turn.json",
		},
		{
			"no servers written for it", "claude",
			AgentTurn{MCPServers: servers},
			[]string{"Read", "Edit", "Write", "Bash", "Grep", "Glob"}, "",
		},
		{
			"Codex is not handed them", "codex",
			AgentTurn{MCPConfig: "/tmp/turn.json", MCPServers: servers},
			[]string{"Read", "Edit", "Write", "Bash", "Grep", "Glob"}, "",
		},
		{
			"nor is opencode", "opencode",
			AgentTurn{MCPConfig: "/tmp/turn.json", MCPServers: servers},
			[]string{"read", "edit", "write", "bash", "grep", "glob"}, "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inv := agentInvocation(tt.provider, tt.turn, "high")

			assert.Equal(t, tt.tools, inv.AllowedTools)
			assert.Equal(t, tt.config, inv.MCPConfig)
			assert.Equal(t, tt.turn.ReadOnly, inv.ReadOnly)
			assert.Equal(t, !tt.turn.ReadOnly, inv.AutoApproveEdits)
			assert.Equal(t, "high", inv.Effort)
		})
	}

	t.Run("a read-only turn with the map is still one the engine holds to reading", func(t *testing.T) {
		inv := agentInvocation("claude", AgentTurn{ReadOnly: true, MCPConfig: "/tmp/turn.json", MCPServers: servers[:1]}, "")
		require.NoError(t, checkReadOnly(EngineFor("claude"), inv))
	})

	t.Run("the reading tools every read-only turn shares are not grown by one turn's servers", func(t *testing.T) {
		before := append([]string(nil), defaultJudgingTools...)
		agentInvocation("claude", AgentTurn{ReadOnly: true, MCPConfig: "/tmp/turn.json", MCPServers: servers}, "")
		assert.Equal(t, before, defaultJudgingTools)
	})

	t.Run("on the command line: the file, and nothing of the person's own servers", func(t *testing.T) {
		inv := agentInvocation("claude", AgentTurn{Prompt: "do it", MCPConfig: "/tmp/turn.json", MCPServers: servers}, "")
		args := strings.Join(ClaudeCommands{}.BuildCommand(inv), " ")

		assert.Contains(t, args, "--mcp-config /tmp/turn.json --strict-mcp-config")
		list := "Read,Edit,Write,Bash,Grep,Glob,mcp__codemap,mcp__tickets"
		assert.Contains(t, args, "--tools "+list+",WebFetch,WebSearch --allowedTools Edit,Write,Bash,mcp__codemap,mcp__tickets ")
	})
}

// AI-066: what exists for a turn and what runs in it without asking are two lists. A turn that only
// reads gets a shell held to reading; every Claude turn can be refused the web and be allowed it by
// a rule of the workspace's; no other engine is handed any of it.
func TestAnAgentTurnIsHeldToWhatWasApproved(t *testing.T) {
	protectedCommands := []string{"terraform apply *"}
	allowed := []string{"Bash(go test *)", "WebFetch(domain:go.dev)"}

	t.Run("a turn that only reads, in a checkout made for it, runs reading commands and nothing else", func(t *testing.T) {
		turn := AgentTurn{Prompt: "plan it", ReadOnly: true, Shell: true, DenyCommands: protectedCommands, Allowed: allowed}
		inv := agentInvocation("claude", turn, "")

		assert.Equal(t, []string{"Read", "Grep", "Glob"}, inv.AllowedTools)
		assert.Equal(t, []string{"Bash", "WebFetch", "WebSearch"}, inv.Tools)
		assert.True(t, inv.DenyUnapproved)
		assert.False(t, inv.AutoApproveEdits)
		assert.True(t, inv.ReadOnly)
		assert.Equal(t, []string{"terraform apply *", "git * --output*", "git branch *"}, inv.DenyCommands)
		assert.Equal(t, allowed, inv.AllowRules)
		assert.Equal(t, []string{"terraform apply *"}, protectedCommands, "the workspace's own list is not grown by one turn")

		args := ClaudeCommands{}.BuildCommand(inv)
		joined := strings.Join(args, " ")
		assert.Contains(t, joined, "--tools Read,Grep,Glob,Bash,WebFetch,WebSearch --strict-mcp-config --permission-mode dontAsk")
		assert.NotContains(t, joined, "--allowedTools", "reading in its own folders needs no approval, and nothing else it has is approved ahead")
		settings := argAfter(t, args, "--settings")
		assert.JSONEq(t, `{"permissions":{
			"deny":["Bash(terraform apply *)","Bash(git * --output*)","Bash(git branch *)"],
			"allow":["Bash(go test *)","WebFetch(domain:go.dev)"]}}`, settings)
	})

	t.Run("one that reads the person's own checkout stays without a shell", func(t *testing.T) {
		inv := agentInvocation("claude", AgentTurn{Prompt: "judge", ReadOnly: true, Allowed: allowed}, "")

		assert.Equal(t, []string{"Read", "Grep", "Glob"}, inv.AllowedTools)
		assert.Empty(t, inv.Tools)
		assert.Empty(t, inv.AllowRules, "a rule allows a command, and this turn has no shell to run one in")
		assert.False(t, inv.DenyUnapproved)

		// It names its mode all the same: what it may read is its folders, on any machine.
		joined := strings.Join(ClaudeCommands{}.BuildCommand(inv), " ")
		assert.Contains(t, joined, "--tools Read,Grep,Glob --strict-mcp-config --permission-mode dontAsk")
		assert.NotContains(t, joined, "--allowedTools")
		assert.NotContains(t, joined, "--settings")
	})

	t.Run("a turn that writes can be refused the web, and allowed it", func(t *testing.T) {
		inv := agentInvocation("claude", AgentTurn{Prompt: "do it", Allowed: allowed}, "")

		assert.Equal(t, []string{"WebFetch", "WebSearch"}, inv.Tools)
		assert.Equal(t, allowed, inv.AllowRules)
		assert.False(t, inv.DenyUnapproved, "its mode is the one that approves its edits")

		args := ClaudeCommands{}.BuildCommand(inv)
		joined := strings.Join(args, " ")
		assert.Contains(t, joined, "--tools Read,Edit,Write,Bash,Grep,Glob,WebFetch,WebSearch --allowedTools Edit,Write,Bash --strict-mcp-config --permission-mode acceptEdits")
		assert.JSONEq(t, `{"permissions":{"allow":["Bash(go test *)","WebFetch(domain:go.dev)"]}}`, argAfter(t, args, "--settings"))
	})

	for _, provider := range []string{"codex", "opencode", "gemini"} {
		t.Run(provider+" is handed none of it", func(t *testing.T) {
			for _, turn := range []AgentTurn{
				{ReadOnly: true, Shell: true, Allowed: allowed, DenyCommands: protectedCommands},
				{Allowed: allowed, DenyCommands: protectedCommands},
			} {
				inv := agentInvocation(provider, turn, "")
				assert.Empty(t, inv.Tools)
				assert.Empty(t, inv.AllowRules)
				assert.False(t, inv.DenyUnapproved)
				assert.Equal(t, protectedCommands, inv.DenyCommands)
			}
		})
	}
}

// argAfter is the value of a flag in args.
func argAfter(t *testing.T, args []string, flag string) string {
	t.Helper()
	for i, arg := range args {
		if arg == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	require.Failf(t, "flag not passed", "%s is not among %v", flag, args)
	return ""
}

// AI-066: what the engine refused is read from its last event and kept with what the run did.
func TestWhatARunWasRefusedIsKept(t *testing.T) {
	stream := `{"type":"assistant","message":{"content":[]}}
{"type":"result","is_error":false,"result":"done","session_id":"s1","permission_denials":[
{"tool_name":"Bash","tool_use_id":"t1","tool_input":{"command":"go test ./...","description":"Run the tests"}},
{"tool_name":"WebFetch","tool_use_id":"t2","tool_input":{"url":"https://go.dev/doc","prompt":"title"}},
{"tool_name":"WebSearch","tool_use_id":"t3","tool_input":{"query":"go 1.27 release notes"}},
{"tool_name":"Edit","tool_use_id":"t4","tool_input":{"file_path":"/etc/hosts","old_string":"a","new_string":"b"}},
{"tool_name":"Bash","tool_use_id":"t5","tool_input":{"command":"go test ./...","description":"Again"}}]}`
	stream = strings.ReplaceAll(stream, "[\n", "[")
	stream = strings.ReplaceAll(stream, "},\n", "},")

	result, err := ClaudeInterpreter{Binary: "claude"}.Interpret(stream, "", 0)
	require.NoError(t, err)
	assert.Equal(t, "done", result.Text)
	assert.Equal(t, []Refusal{
		{Tool: "Bash", What: "go test ./..."},
		{Tool: "WebFetch", What: "https://go.dev/doc"},
		{Tool: "WebSearch", What: "go 1.27 release notes"},
		{Tool: "Edit", What: "/etc/hosts"},
		{Tool: "Bash", What: "go test ./..."},
	}, result.Refused)

	t.Run("each once, with what the run called", func(t *testing.T) {
		activity := withRefused(&Activity{Tools: map[string]int{"Bash": 3}}, result.Refused)
		assert.Equal(t, map[string]int{"Bash": 3}, activity.Tools)
		assert.Len(t, activity.Refused, 4)
		assert.Equal(t, Refusal{Tool: "Bash", What: "go test ./..."}, activity.Refused[0])
	})

	t.Run("a run that called nothing it was allowed still shows what it was refused", func(t *testing.T) {
		activity := withRefused(nil, result.Refused[:1])
		require.NotNil(t, activity)
		assert.Empty(t, activity.Tools)
		assert.Len(t, activity.Refused, 1)
	})

	t.Run("refused nothing: what it did is left as it was", func(t *testing.T) {
		assert.Nil(t, withRefused(nil, nil))
		did := &Activity{Tools: map[string]int{"Read": 1}}
		assert.Same(t, did, withRefused(did, nil))
	})

	t.Run("bounded: a turn refused the same thing in a loop is twenty lines at most, each of a line", func(t *testing.T) {
		many := make([]Refusal, 0, 50)
		for i := range 50 {
			many = append(many, Refusal{Tool: "Bash", What: strings.Repeat("x", 400) + string(rune('a'+i%26)) + strings.Repeat("y", i)})
		}
		activity := withRefused(nil, many)
		assert.LessOrEqual(t, len(activity.Refused), maxRefusals)
		for _, refusal := range activity.Refused {
			assert.LessOrEqual(t, len([]rune(refusal.What)), maxRefusalText)
		}
	})

	t.Run("a result that lists none answers none", func(t *testing.T) {
		result, err := ClaudeInterpreter{Binary: "claude"}.Interpret(`{"type":"result","is_error":false,"result":"ok"}`, "", 0)
		require.NoError(t, err)
		assert.Nil(t, result.Refused)
	})
}
