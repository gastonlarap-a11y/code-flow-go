package terminal

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/bridge"
)

// AGT-048: how much a console's agent may do without asking, as each CLI is told it.
func TestAConsoleIsStartedAtTheAutonomyChosen(t *testing.T) {
	tests := []struct {
		name, command, autonomy string
		plan                    bool
		want                    string
	}{
		{"the person's own configuration", "claude", "", false, "claude"},
		{"claude asks", "claude", AutonomyAsk, false, "claude --permission-mode default"},
		{"claude edits", "claude --continue", AutonomyEdits, false, "claude --permission-mode acceptEdits --continue"},
		{"claude asks about nothing", "claude", AutonomyFree, false, "claude --dangerously-skip-permissions"},
		{"a mode is left to plan mode, which adds its own", "claude", AutonomyEdits, true, "claude"},
		{"and keeps skipping available beside it", "claude", AutonomyFree, true, "claude --permission-mode plan --allow-dangerously-skip-permissions"},
		{"the command's own mode wins", "claude --permission-mode auto", AutonomyFree, false, "claude --permission-mode auto"},
		{"codex asks", "codex", AutonomyAsk, false, "codex --sandbox read-only --ask-for-approval on-request"},
		{"codex edits, before a subcommand", "codex resume --last", AutonomyEdits, false, "codex --sandbox workspace-write --ask-for-approval on-request resume --last"},
		{"codex is never offered free", "codex", AutonomyFree, false, "codex"},
		{"codex's own sandbox wins", "codex -s read-only", AutonomyEdits, false, "codex -s read-only"},
		{"agy edits", "agy", AutonomyEdits, false, "agy --mode accept-edits"},
		{"agy in plan mode keeps it", "agy", AutonomyEdits, true, "agy"},
		{"agy has no asking mode", "agy", AutonomyAsk, false, "agy"},
		{"a shell", "", AutonomyFree, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, withAutonomy(tt.command, tt.autonomy, tt.plan))
		})
	}

	t.Run("previewed as it is typed, plan mode included", func(t *testing.T) {
		r := bridge.NewRegistry()
		Register(r, NewRegistry(nil), fakeSource{dir: t.TempDir()})
		r.Seal()
		raw, err := bridge.NewService(r, nil).Invoke(t.Context(), "plan_agent_command",
			json.RawMessage(`{"cwd":"/w","command":"claude","autonomy":"free","plan_mode":true,"repo_context":false}`))
		require.NoError(t, err)
		encoded, err := json.Marshal(raw)
		require.NoError(t, err)
		var preview AgentPreview
		require.NoError(t, json.Unmarshal(encoded, &preview))
		assert.Equal(t, "claude --permission-mode plan --allow-dangerously-skip-permissions", preview.Command)
	})
}

// The shape measured from Claude Code 2.1.348's status line, trimmed to what is read.
const measuredStatus = `{"session_id":"s1","model":{"id":"claude-opus-5-5","display_name":"Opus 5.5"},
"context_window":{"total_input_tokens":0,"total_output_tokens":0,"context_window_size":1000000,
"current_usage":{"input_tokens":2,"cache_creation_input_tokens":4299,"cache_read_input_tokens":115977},
"used_percentage":12,"remaining_percentage":88}}`

// AGT-049: a status line update becomes the console's context, once per change.
func TestTheStatusLineRecordsHowFullTheContextIs(t *testing.T) {
	t.Run("read as measured", func(t *testing.T) {
		context, ok := readStatus([]byte(measuredStatus))
		require.True(t, ok)
		assert.Equal(t, AgentContext{Window: 1_000_000, Used: 120_278, Percent: 12, Model: "Opus 5.5", ModelID: "claude-opus-5-5"}, context)
	})
	t.Run("before the first message there is a window and nothing in it", func(t *testing.T) {
		context, ok := readStatus([]byte(`{"model":{"id":"m","display_name":"M"},"context_window":{"context_window_size":200000,"current_usage":null,"used_percentage":null}}`))
		require.True(t, ok)
		assert.Equal(t, AgentContext{Window: 200_000, Model: "M", ModelID: "m"}, context)
	})
	t.Run("without a percentage it is worked out", func(t *testing.T) {
		context, ok := readStatus([]byte(`{"context_window":{"context_window_size":200000,"current_usage":{"input_tokens":50000}}}`))
		require.True(t, ok)
		assert.InDelta(t, 25.0, context.Percent, 0.001)
	})
	t.Run("an update with no window says nothing", func(t *testing.T) {
		_, ok := readStatus([]byte(`{"model":{"id":"m"}}`))
		assert.False(t, ok)
		_, ok = readStatus([]byte(`not json`))
		assert.False(t, ok)
	})
	t.Run("recorded once per change, as an event of the console's folder", func(t *testing.T) {
		dir := t.TempDir()
		assert.Equal(t, 0, RunStatus([]string{dir}, strings.NewReader(measuredStatus)))
		assert.Equal(t, 0, RunStatus([]string{dir}, strings.NewReader(measuredStatus)))
		events := drainHookEvents(dir)
		require.Len(t, events, 1)
		assert.Equal(t, eventStatus, events[0].Name)
		require.NotNil(t, events[0].Context)
		assert.Equal(t, int64(120_278), events[0].Context.Used)
	})
	t.Run("never fails Claude", func(t *testing.T) {
		assert.Equal(t, 0, RunStatus(nil, strings.NewReader(measuredStatus)))
		assert.Equal(t, 0, RunStatus([]string{filepath.Join(t.TempDir(), "gone")}, strings.NewReader(measuredStatus)))
	})
}

// AGT-049: the console draws the status line only when nobody else does.
func TestTheStatusLineIsTheConsolesOnlyWhenNobodyElseDrawsOne(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	assert.False(t, statusLineTaken(home, cwd))

	require.NoError(t, os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"model":"opus","statusLine":null}`), 0o600))
	assert.False(t, statusLineTaken(home, cwd), "a null one is none")

	require.NoError(t, os.MkdirAll(filepath.Join(cwd, ".claude"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(cwd, ".claude", "settings.local.json"), []byte(`{"statusLine":{"type":"command","command":"x"}}`), 0o600))
	assert.True(t, statusLineTaken(home, cwd), "the project's local one")

	other := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"statusLine":{"type":"command","command":"mine"}}`), 0o600))
	assert.True(t, statusLineTaken(home, other), "the person's own")

	t.Run("named in the settings beside the hooks", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "session")
		_, err := prepareHooks("claude", "/app/CoraFlow", dir, nil, nil, nil, true)
		require.NoError(t, err)
		raw, err := os.ReadFile(filepath.Join(dir, hookSettingsFile))
		require.NoError(t, err)
		var settings struct {
			StatusLine struct {
				Type    string `json:"type"`
				Command string `json:"command"`
			} `json:"statusLine"`
		}
		require.NoError(t, json.Unmarshal(raw, &settings))
		assert.Equal(t, "command", settings.StatusLine.Type)
		assert.Equal(t, withArgument("/app/CoraFlow", StatusCommand, dir), settings.StatusLine.Command)
	})
	t.Run("and left out when it is someone else's", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "session")
		_, err := prepareHooks("claude", "/app/CoraFlow", dir, nil, nil, nil, false)
		require.NoError(t, err)
		raw, err := os.ReadFile(filepath.Join(dir, hookSettingsFile))
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "statusLine")
	})
}

// AGT-049, AGT-050: the permission mode and the context reach the console's status, and go with
// the agent.
func TestTheStatusCarriesTheModeAndTheContext(t *testing.T) {
	states := newTracker("t1", "/w", "claude", true, time.UnixMilli(1_000_000))
	assert.True(t, states.hook(hookEvent{Name: "SessionStart", Session: "s1", PermissionMode: "plan"}))
	assert.Equal(t, "plan", states.status.PermissionMode)

	context := AgentContext{Window: 200_000, Used: 1000, Percent: 0.5, Model: "Opus", ModelID: "opus"}
	assert.True(t, states.hook(hookEvent{Name: eventStatus, Context: &context}))
	require.NotNil(t, states.status.Context)
	assert.Equal(t, context, *states.status.Context)
	same := context
	assert.False(t, states.hook(hookEvent{Name: eventStatus, Context: &same}), "the same context is no change")

	assert.True(t, states.hook(hookEvent{Name: "UserPromptSubmit", PermissionMode: "acceptEdits"}))
	assert.Equal(t, "acceptEdits", states.status.PermissionMode)

	assert.True(t, states.hook(hookEvent{Name: "SessionEnd"}))
	assert.Empty(t, states.status.PermissionMode)
	assert.Nil(t, states.status.Context)
}

// AGT-056: a menu the agent shows inside its turn is a dialog a prompt must not land in; a question
// asked through CoraFlow's tool ends the turn and is not.
func TestTheStatusSaysWhenAMenuIsOpen(t *testing.T) {
	cases := []struct {
		name   string
		events []hookEvent
		dialog bool
	}{
		{"a permission inside the turn", []hookEvent{{Name: "UserPromptSubmit"}, {Name: "PermissionRequest", Tool: "Bash"}}, true},
		{"the plan to approve", []hookEvent{{Name: "UserPromptSubmit"}, {Name: "PermissionRequest", Tool: "ExitPlanMode"}}, true},
		{"its own question tool", []hookEvent{{Name: "UserPromptSubmit"}, {Name: "PermissionRequest", Tool: questionTool}}, true},
		{"an MCP form", []hookEvent{{Name: "UserPromptSubmit"}, {Name: "Notification", Kind: "elicitation_dialog"}}, true},
		{"CoraFlow's question, after the turn", []hookEvent{{Name: "UserPromptSubmit"}, {Name: eventAskUser, Note: "which?"}, {Name: "Stop"}}, false},
		{"a turn under way", []hookEvent{{Name: "UserPromptSubmit"}}, false},
		{"waiting for a prompt", []hookEvent{{Name: "UserPromptSubmit"}, {Name: "Stop"}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			states := newTracker("t1", "/w", "claude", true, time.UnixMilli(1_000_000))
			states.hook(hookEvent{Name: "SessionStart", Session: "s1"})
			for _, event := range tc.events {
				states.hook(event)
			}
			assert.Equal(t, tc.dialog, states.status.Dialog)
		})
	}

	t.Run("answering it in the console closes it", func(t *testing.T) {
		states := newTracker("t1", "/w", "claude", true, time.UnixMilli(1_000_000))
		states.hook(hookEvent{Name: "SessionStart", Session: "s1"})
		states.hook(hookEvent{Name: "UserPromptSubmit"})
		require.True(t, states.hook(hookEvent{Name: "PermissionRequest", Tool: "Bash"}))
		require.True(t, states.status.Dialog)
		assert.True(t, states.input())
		assert.False(t, states.status.Dialog)
		assert.Equal(t, StateRunning, states.status.State)
	})
}

// AGT-056: Esc stops an agent's turn, and Claude Code sends no Stop for it.
func TestEscEndsTheTurn(t *testing.T) {
	t.Run("in a turn, a menu open in it included", func(t *testing.T) {
		states := newTracker("t1", "/w", "claude", true, time.UnixMilli(1_000_000))
		states.hook(hookEvent{Name: "SessionStart", Session: "s1"})
		states.hook(hookEvent{Name: "UserPromptSubmit"})
		states.hook(hookEvent{Name: "PermissionRequest", Tool: "Bash"})
		require.True(t, states.status.Dialog)

		assert.True(t, states.interrupted())
		assert.Equal(t, StateWaitingInput, states.status.State)
		assert.False(t, states.status.Dialog)
		assert.Empty(t, states.status.Asking)
	})
	t.Run("not in a turn, nothing changes", func(t *testing.T) {
		states := newTracker("t1", "/w", "claude", true, time.UnixMilli(1_000_000))
		states.hook(hookEvent{Name: "SessionStart", Session: "s1"})
		states.hook(hookEvent{Name: "UserPromptSubmit"})
		states.hook(hookEvent{Name: eventAskUser, Note: "which?"})
		states.hook(hookEvent{Name: "Stop"})
		assert.False(t, states.interrupted())
		assert.Equal(t, askingInput, states.status.Asking, "CoraFlow's question still stands")
	})
	t.Run("an agent that reports nothing is left to its output", func(t *testing.T) {
		states := newTracker("t1", "/w", "codex", true, time.UnixMilli(1_000_000))
		assert.False(t, states.interrupted())
	})
}

// AGT-056: the Esc key is recognised in a write the renderer joined, and not in a sequence.
func TestPressedEsc(t *testing.T) {
	cases := []struct {
		data string
		want bool
	}{
		{"\x1b", true},
		{"\x1b[I\x1b", true},
		{"\x1b\x1b[I", true},
		{"ab\x1b", true},
		{"\x1b[A", false},
		{"\x1bb", false},
		{"\x1b[I", false},
		{"\x1b[200~text\x1b[201~", false},
		{"plain", false},
		{"", false},
	}
	for _, tc := range cases {
		t.Run(strings.ReplaceAll(tc.data, "\x1b", "ESC"), func(t *testing.T) {
			assert.Equal(t, tc.want, pressedEsc(tc.data))
		})
	}
}

// AGT-050: a hook keeps the mode it was told.
func TestRunHookKeepsThePermissionMode(t *testing.T) {
	dir := t.TempDir()
	RunHook([]string{dir}, strings.NewReader(`{"hook_event_name":"Stop","session_id":"s1","permission_mode":"auto","prompt":"secret"}`), &strings.Builder{}, nil)
	events := drainHookEvents(dir)
	require.Len(t, events, 1)
	assert.Equal(t, "auto", events[0].PermissionMode)
}

func writeTranscript(t *testing.T, dir, id string, lines ...string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600))
}

// AGT-051: a folder's conversations, latest first, titled as Claude titled them.
func TestAFoldersConversationsAreListed(t *testing.T) {
	projects, cwd := t.TempDir(), "/work/repo"
	dir := filepath.Join(projects, "-work-repo")
	writeTranscript(t, dir, "aaaaaaaa-1111",
		`{"type":"user","isMeta":true,"message":{"content":"<system-reminder>x</system-reminder>"}}`,
		`{"type":"user","message":{"content":"fix the login\nit fails on Safari"}}`,
		`{"type":"assistant","message":{"content":[]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"ok"}]}}`,
		`{"type":"ai-title","aiTitle":"Login fails"}`,
		`{"type":"user","message":{"content":[{"type":"text","text":"and the logout"}]}}`,
		`{"type":"ai-title","aiTitle":"Login and logout on Safari"}`,
		`{"type":"user","message":{"content":"<command-name>/compact</command-name>"}}`)
	writeTranscript(t, dir, "bbbbbbbb-2222", `{"type":"user","message":{"content":"untitled question"}}`)
	writeTranscript(t, dir, "cccccccc-3333", `{"type":"summary"}`)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "not a session.jsonl"), []byte("{}"), 0o600))
	old := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(dir, "aaaaaaaa-1111.jsonl"), old, old))

	got := Conversations(projects, cwd)
	require.Len(t, got, 2, "one with no prompt, and a file that is not a conversation, are left out")
	assert.Equal(t, "bbbbbbbb-2222", got[0].ID, "latest first")
	assert.Equal(t, "untitled question", got[0].Title, "no title: its first prompt")
	assert.Equal(t, Conversation{ID: "aaaaaaaa-1111", Title: "Login and logout on Safari", FirstPrompt: "fix the login", Prompts: 2, UpdatedAt: old.UnixMilli()}, got[1])

	assert.NotNil(t, Conversations(projects, "/elsewhere"))
	assert.Empty(t, Conversations("", cwd))

	t.Run("a record too long to be a prompt is skipped, not the file", func(t *testing.T) {
		writeTranscript(t, dir, "dddddddd-4444",
			`{"type":"user","message":{"content":"`+strings.Repeat("x", conversationLineLimit+10)+`"}}`,
			`{"type":"user","message":{"content":"short one"}}`)
		var found *Conversation
		for _, c := range Conversations(projects, cwd) {
			if c.ID == "dddddddd-4444" {
				found = &c
			}
		}
		require.NotNil(t, found)
		assert.Equal(t, "short one", found.FirstPrompt)
		assert.Equal(t, 1, found.Prompts)
	})
}

// AGT-052: an image is kept in the console's folder, for a live console only.
func TestAnImageIsKeptInTheConsolesFolder(t *testing.T) {
	registry := NewRegistry(nil)
	root := filepath.Join(t.TempDir(), "hooks")
	registry.EnableAgentHooks("/app/CoraFlow", root)
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nfake"))

	_, err := registry.SaveAttachment("aaaaaaaa-0000-0000-0000-000000000000", png, "png")
	require.ErrorIs(t, err, errNoSession, "no such console")

	id := "bbbbbbbb-0000-0000-0000-000000000000"
	require.NoError(t, os.MkdirAll(filepath.Join(root, id), 0o700))
	registry.mu.Lock()
	registry.sessions[id] = &session{done: make(chan struct{})}
	registry.mu.Unlock()

	path, err := registry.SaveAttachment(id, png, "png")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(root, id, "attachments"), filepath.Dir(path))
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "\x89PNG\r\n\x1a\nfake", string(raw))
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	assert.Empty(t, drainHookEvents(filepath.Join(root, id)), "the folder of images is not read as events")

	_, err = registry.SaveAttachment(id, png, "svg")
	require.ErrorIs(t, err, errAttachmentKind)
	_, err = registry.SaveAttachment(id, "%%%", "png")
	require.Error(t, err)
	_, err = registry.SaveAttachment("../escape", png, "png")
	require.ErrorIs(t, err, errNoAttachmentFolder)
}
