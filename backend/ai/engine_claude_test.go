package ai_test

import (
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func claudeArgs(inv ai.Invocation) string {
	return strings.Join(ai.ClaudeCommands{}.BuildCommand(inv), " ")
}

// The two flags are the only combination the CLI accepts alongside -p, and they are chosen rather
// than tolerated: plain json prints nothing until the process exits, so a nine-minute review would
// show an empty log and then fill at once.
func TestClaudeAlwaysStreams(t *testing.T) {
	args := claudeArgs(ai.Invocation{Prompt: "the ask"})

	assert.Contains(t, args, "-p the ask")
	assert.Contains(t, args, "--output-format stream-json --verbose")
}

// Without this the analysed repository's own configuration applied to the run — its hooks, plugins
// and LSP servers. A Stop hook that type-checks and lints ran inside CodeFlow's analysis and held
// the process open long after the review had finished. Observed live 2026-08-02.
func TestClaudeIgnoresTheAnalysedRepositorysSettings(t *testing.T) {
	assert.Contains(t, claudeArgs(ai.Invocation{}), "--setting-sources user")
}

// Two flags, and the difference is the point: --allowedTools names what runs without asking,
// --tools names what exists. Passing only the former changed nothing measurable.
//
// The three tools that read are named in the second only (AI-066): inside the run's folder and its
// context folders they need no approval, and named bare in --allowedTools they opened every file
// on the disk — /etc/hosts from a review's folder, measured.
func TestClaudeNamesWhatExistsAndApprovesAheadOnlyWhatDoesNotJustRead(t *testing.T) {
	reading := claudeArgs(ai.Invocation{AllowedTools: []string{"Read", "Grep", "Glob"}})
	assert.Contains(t, reading, "--tools Read,Grep,Glob")
	assert.NotContains(t, reading, "--allowedTools")

	writing := claudeArgs(ai.Invocation{AllowedTools: []string{"Read", "Edit", "Bash", "Grep"}})
	assert.Contains(t, writing, "--tools Read,Edit,Bash,Grep --allowedTools Edit,Bash")
}

// AI-047's three states. "None" used to send nothing at all, so a review below ultra, a link
// review and the DBML assistant — all asking for no tools — ran with every default tool.
func TestClaudeToolStates(t *testing.T) {
	tests := []struct {
		name  string
		tools []string
		mcp   string
		want  []string // exact argv slice after --setting-sources user
	}{
		{"unset leaves the CLI defaults", nil, "", nil},
		// --tools "" alone left the user's own MCP servers loaded: 47 connector tools, measured.
		{"none disables every tool, ambient MCP servers too", []string{}, "", []string{"--tools", "", "--strict-mcp-config"}},
		{"none keeps the run's own MCP config", []string{}, "/tmp/mcp.json", []string{"--tools", "", "--mcp-config", "/tmp/mcp.json", "--strict-mcp-config"}},
		// A list of built-in tools cannot call the person's own servers, so they are not started:
		// four claude.ai connectors beside six built-in tools, measured 2026-12-06.
		// And a run that only reads names its mode, so that a file outside its folders is refused on
		// a machine whose own mode would have approved it.
		{"a list that only reads exists, with no server beside it", []string{"Read", "Grep"}, "", []string{"--tools", "Read,Grep", "--strict-mcp-config", "--permission-mode", "dontAsk"}},
		{"a list approves ahead what does more than read", []string{"Read", "Bash"}, "", []string{"--tools", "Read,Bash", "--allowedTools", "Bash", "--strict-mcp-config"}},
		{"a list that names a server keeps the person's servers", []string{"Read", "mcp__notes"}, "", []string{"--tools", "Read,mcp__notes", "--allowedTools", "mcp__notes", "--permission-mode", "dontAsk"}},
		{"a list keeps the run's own MCP config", []string{"Read"}, "/tmp/mcp.json", []string{"--tools", "Read", "--permission-mode", "dontAsk", "--mcp-config", "/tmp/mcp.json", "--strict-mcp-config"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := ai.ClaudeCommands{}.BuildCommand(ai.Invocation{Prompt: "ask", AllowedTools: tt.tools, MCPConfig: tt.mcp})
			i := slices.Index(args, "user")
			require.GreaterOrEqual(t, i, 0)
			got := args[i+1:]
			if len(got) == 0 {
				got = nil
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestClaudeOmitsEveryOptionalFlagWhenUnset(t *testing.T) {
	args := claudeArgs(ai.Invocation{Prompt: "ask"})

	for _, absent := range []string{
		"--model", "--append-system-prompt", "--tools", "--allowedTools",
		"--permission-mode", "--mcp-config", "--resume",
	} {
		assert.NotContains(t, args, absent)
	}
}

func TestClaudeCarriesTheOptionalFlagsWhenSet(t *testing.T) {
	args := claudeArgs(ai.Invocation{
		Prompt:           "ask",
		SystemPrompt:     "be brief",
		Model:            "a-model",
		AutoApproveEdits: true,
		MCPConfig:        "/tmp/mcp.json",
		SessionID:        "sess-1",
	})

	assert.Contains(t, args, "--append-system-prompt be brief")
	assert.Contains(t, args, "--model a-model")
	assert.Contains(t, args, "--permission-mode acceptEdits")
	assert.Contains(t, args, "--mcp-config /tmp/mcp.json --strict-mcp-config")
	assert.Contains(t, args, "--resume sess-1")
}

// Context folders (AGT-028): one `--add-dir` naming every folder, ended by the flag after it, and
// a `--settings` whose deny rules keep the run out of the ones it may only read.
func TestClaudeIsGrantedItsContextFolders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no deny rule is written for a drive-letter path")
	}
	args := ai.ClaudeCommands{}.BuildCommand(ai.Invocation{
		Prompt:    "ask",
		ExtraDirs: []extradirs.Dir{{Path: "/work/docs"}, {Path: "/work/notes", Writable: true}},
	})

	i := slices.Index(args, "--add-dir")
	require.GreaterOrEqual(t, i, 0)
	assert.Equal(t, []string{"/work/docs", "/work/notes", "--settings"}, args[i+1:i+4],
		"both folders, then a flag: the prompt is never read as a third")

	var settings struct {
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	require.NoError(t, json.Unmarshal([]byte(args[i+4]), &settings))
	assert.Contains(t, settings.Permissions.Deny, "Edit(//work/docs/**)")
	assert.NotContains(t, settings.Permissions.Deny, "Edit(//work/notes/**)")
	assert.Contains(t, settings.Permissions.Deny, "Read(//work/notes/**/.env)")

	assert.NotContains(t, claudeArgs(ai.Invocation{Prompt: "ask"}), "--add-dir", "no folder, no flag")
	assert.NotContains(t, claudeArgs(ai.Invocation{Prompt: "ask"}), "--settings")
}

// AI-068: a workspace's skills reach a run as a plugin folder of that run alone, and a run that
// names its tools gets the one that opens a skill — listed and never used without it.
func TestClaudeLoadsTheWorkspacesSkillsAsAPlugin(t *testing.T) {
	argsOf := func(inv ai.Invocation) []string { return ai.ClaudeCommands{}.BuildCommand(inv) }
	after := func(t *testing.T, args []string, flag string) string {
		t.Helper()
		i := slices.Index(args, flag)
		require.GreaterOrEqual(t, i, 0, flag)
		return args[i+1]
	}

	t.Run("a run that writes", func(t *testing.T) {
		args := argsOf(ai.Invocation{
			Prompt: "do it", SkillsPlugin: "/data/agents/skills-plugin-ab12",
			AllowedTools: []string{"Read", "Edit", "Bash"}, Tools: []string{"WebFetch"},
		})
		assert.Equal(t, "/data/agents/skills-plugin-ab12", after(t, args, "--plugin-dir"))
		assert.Equal(t, "Read,Edit,Bash,WebFetch,Skill", after(t, args, "--tools"))
		assert.Equal(t, "Edit,Bash,Skill", after(t, args, "--allowedTools"))
	})

	t.Run("a run that only reads stays one", func(t *testing.T) {
		args := argsOf(ai.Invocation{Prompt: "judge", SkillsPlugin: "/p", AllowedTools: []string{"Read", "Grep", "Glob"}})
		assert.Equal(t, "Read,Grep,Glob,Skill", after(t, args, "--tools"))
		assert.Equal(t, "Skill", after(t, args, "--allowedTools"), "the three that read are never named bare")
		assert.Equal(t, "dontAsk", after(t, args, "--permission-mode"), "opening a skill does not make it a run that writes")
	})

	t.Run("a run with every default tool already has it", func(t *testing.T) {
		args := argsOf(ai.Invocation{Prompt: "ask", SkillsPlugin: "/p"})
		assert.Equal(t, "/p", after(t, args, "--plugin-dir"))
		assert.NotContains(t, args, "--tools")
	})

	t.Run("no skills, no flag and no tool", func(t *testing.T) {
		args := argsOf(ai.Invocation{Prompt: "do it", AllowedTools: []string{"Read", "Edit"}})
		assert.NotContains(t, args, "--plugin-dir")
		assert.Equal(t, "Read,Edit", after(t, args, "--tools"))
	})
}

// AGT-030: the workspace's protected commands are denied to the run, with or without folders, in
// the one `--settings` it carries.
func TestClaudeIsRefusedTheProtectedCommands(t *testing.T) {
	deny := func(inv ai.Invocation) []string {
		t.Helper()
		args := ai.ClaudeCommands{}.BuildCommand(inv)
		i := slices.Index(args, "--settings")
		require.GreaterOrEqual(t, i, 0)
		assert.Equal(t, 1, strings.Count(strings.Join(args, "\x00"), "--settings"), "one settings file, not two competing")
		var settings struct {
			Permissions struct {
				Deny []string `json:"deny"`
			} `json:"permissions"`
		}
		require.NoError(t, json.Unmarshal([]byte(args[i+1]), &settings))
		return settings.Permissions.Deny
	}

	alone := deny(ai.Invocation{Prompt: "ask", DenyCommands: []string{"terraform apply *", "az *"}})
	assert.Equal(t, []string{"Bash(terraform apply *)", "Bash(az *)"}, alone)

	if runtime.GOOS != "windows" {
		both := deny(ai.Invocation{
			Prompt: "ask", DenyCommands: []string{"az *"}, ExtraDirs: []extradirs.Dir{{Path: "/work/docs"}},
		})
		assert.Contains(t, both, "Edit(//work/docs/**)")
		assert.Contains(t, both, "Bash(az *)")
	}
}

func TestClaudePipesItsData(t *testing.T) {
	assert.Equal(t, "the diff", ai.ClaudeCommands{}.StdinPayload(ai.Invocation{StdinContent: "the diff"}))
}

// ---- interpreting ---------------------------------------------------------------------------------

const toolUseLine = `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read"}]}}`

func TestClaudeReadsTheLastResultEvent(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init"}`,
		toolUseLine,
		`{"type":"result","is_error":false,"result":"the answer","session_id":"sess-9"}`,
	}, "\n")

	result, err := ai.ClaudeInterpreter{Binary: "claude"}.Interpret(stream, "", 0)

	require.NoError(t, err)
	assert.Equal(t, "the answer", result.Text)
	assert.Equal(t, "sess-9", result.SessionID)
}

// The intermediate lines are valid JSON and are not the reply. A consumer assembling the answer
// from them shows the user the agent's scratchpad and calls it the result.
func TestClaudeNeverMistakesAToolEventForTheReply(t *testing.T) {
	stream := toolUseLine + "\n" +
		`{"type":"result","is_error":false,"result":"final"}`

	result, err := ai.ClaudeInterpreter{Binary: "claude"}.Interpret(stream, "", 0)

	require.NoError(t, err)
	assert.Equal(t, "final", result.Text)
}

// The defect this pins: under this output format the CLI reports its own failures on stdout while
// leaving stderr empty and exiting non-zero. Branching on the exit status first reports an empty
// stderr and throws away the only copy of the reason.
func TestClaudeSurfacesTheReasonJSONCarriesWhenStderrIsEmpty(t *testing.T) {
	stream := `{"type":"result","is_error":true,"result":"Model 'gpt-9' is not available"}`

	_, err := ai.ClaudeInterpreter{Binary: "claude"}.Interpret(stream, "", 1)

	require.Error(t, err)
	assert.Equal(t, "Model 'gpt-9' is not available", err.Error(),
		"the only copy of the reason is on stdout; reading the exit status first loses it")
}

// The dictionary phrases are transcribed from real failing runs, so this uses one of them rather
// than a plausible-sounding paraphrase — an invented wording would pass a test and fail in life.
func TestClaudeTagsALostLoginFromItsOwnJSON(t *testing.T) {
	stream := `{"type":"result","is_error":true,"result":"OAuth session expired, run claude auth login"}`

	_, err := ai.ClaudeInterpreter{Binary: "claude"}.Interpret(stream, "", 1)

	require.Error(t, err)
	assert.Equal(t, "AUTH_EXPIRED::OAuth session expired, run claude auth login", err.Error())
}

func TestClaudeTagsAQuotaRefusal(t *testing.T) {
	stream := `{"type":"result","is_error":true,"result":"Claude usage limit reached"}`

	_, err := ai.ClaudeInterpreter{Binary: "claude"}.Interpret(stream, "", 1)

	require.Error(t, err)
	assert.Equal(t, "QUOTA_EXCEEDED::Claude usage limit reached", err.Error())
}

// A CLI that ignored the flag, or a build that does not stream: the whole buffer is the reply.
func TestClaudeFallsBackToTheWholeBuffer(t *testing.T) {
	result, err := ai.ClaudeInterpreter{Binary: "claude"}.
		Interpret(`{"type":"result","is_error":false,"result":"answered"}`, "", 0)

	require.NoError(t, err)
	assert.Equal(t, "answered", result.Text)
}

func TestClaudeWithNoResultEventAndAZeroExitIsStillASuccess(t *testing.T) {
	result, err := ai.ClaudeInterpreter{Binary: "claude"}.Interpret("plain text reply\n", "", 0)

	require.NoError(t, err)
	assert.Equal(t, "plain text reply", result.Text)
}

func TestClaudeWithNoResultEventAndAFailureReportsTheStreams(t *testing.T) {
	_, err := ai.ClaudeInterpreter{Binary: "claude"}.Interpret("", "command not found\n", 127)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "claude exited with an error (exit status: 127)")
	assert.Contains(t, err.Error(), "command not found")
}

// The result event's own account of the run (measured 2026-12-04, Claude Code 2.1.336): cache
// reads are kept apart from what is billed in full, and a result with no usage reports none.
func TestTheReplyCarriesWhatTheRunSpent(t *testing.T) {
	measured := `{"type":"result","result":"ok","session_id":"s1","total_cost_usd":0.00299656,` +
		`"usage":{"input_tokens":2,"cache_creation_input_tokens":14250,"cache_read_input_tokens":9836,"output_tokens":96}}`
	result, err := ai.ClaudeInterpreter{Binary: "claude"}.Interpret(measured, "", 0)
	require.NoError(t, err)
	require.NotNil(t, result.Usage)
	assert.Equal(t, int64(2+14250+96), result.Usage.BilledTokens)
	assert.Equal(t, int64(9836), result.Usage.CachedTokens)
	assert.InDelta(t, 0.00299656, result.Usage.CostUSD, 1e-12)

	result, err = ai.ClaudeInterpreter{Binary: "claude"}.Interpret(`{"type":"result","result":"ok"}`, "", 0)
	require.NoError(t, err)
	assert.Nil(t, result.Usage, "an unmeasured run must not read as a free one")
}

// A run that fanned out across several models has no single honest answer, and naming one of them
// would be a guess the caller stores as fact.
func TestTheModelUsedIsOnlyReportedWhenThereIsOne(t *testing.T) {
	one := `{"type":"result","result":"x","modelUsage":{"claude-opus-5":{"inputTokens":10}}}`
	assert.Equal(t, "claude-opus-5", ai.ModelUsed(one))

	several := `{"type":"result","result":"x","modelUsage":{"a":{"inputTokens":1},"b":{"inputTokens":2}}}`
	assert.Empty(t, ai.ModelUsed(several), "the caller falls back to the configured setting")

	assert.Empty(t, ai.ModelUsed("not json at all"))
}
