package terminal

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/shared/extradirs"
)

func TestTrackerFollowsWhatTheAgentReports(t *testing.T) {
	now := time.UnixMilli(1_000_000)
	started := hookEvent{Name: "SessionStart", Session: "s-1"}
	prompted := hookEvent{Name: "UserPromptSubmit", Session: "s-1"}
	stopped := hookEvent{Name: "Stop", Session: "s-1"}

	t.Run("working lasts from the prompt to the stop, whatever the output does", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", false, now)
		require.True(t, tr.hook(started))
		assert.True(t, tr.status.Exact)
		assert.Equal(t, "s-1", tr.status.AgentSession)
		assert.Equal(t, StateWaitingInput, tr.status.State)

		tr.output("the prompt box redrawn", now)
		assert.Equal(t, StateWaitingInput, tr.status.State, "printing is not working")

		require.True(t, tr.hook(prompted))
		assert.Equal(t, StateRunning, tr.status.State)
		tr.silence()
		assert.Equal(t, StateRunning, tr.status.State, "a silent turn is still a turn")

		require.True(t, tr.hook(stopped))
		assert.Equal(t, StateWaitingInput, tr.status.State)
		assert.False(t, tr.hook(stopped), "nothing new to publish")
	})

	t.Run("a permission is attention, named, until it is answered", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", false, now)
		tr.hook(started)
		tr.hook(prompted)
		require.True(t, tr.hook(hookEvent{Name: "PermissionRequest", Tool: "Bash"}))
		assert.Equal(t, StateAttention, tr.status.State)
		assert.Equal(t, askingPermission, tr.status.Asking)
		assert.Equal(t, "Bash", tr.status.AskingTool)

		assert.False(t, tr.hook(hookEvent{Name: "Notification", Kind: "permission_prompt"}),
			"announced again later: the same question, the tool kept")
		assert.Equal(t, "Bash", tr.status.AskingTool)

		require.True(t, tr.input())
		assert.Equal(t, StateRunning, tr.status.State, "answered, and the turn goes on")
		assert.Empty(t, tr.status.Asking)
	})

	t.Run("a question to the person is a question, not a permission", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", false, now)
		tr.hook(started)
		tr.hook(prompted)
		require.True(t, tr.hook(hookEvent{Name: "PermissionRequest", Tool: "AskUserQuestion"}))
		assert.Equal(t, StateAttention, tr.status.State)
		assert.Equal(t, askingInput, tr.status.Asking)
		assert.Empty(t, tr.status.AskingTool)

		assert.False(t, tr.hook(hookEvent{Name: "Notification", Kind: "permission_prompt"}),
			"the later announcement does not rename it")
		assert.Equal(t, askingInput, tr.status.Asking)
	})

	t.Run("a notification that the agent needs input is attention", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", false, now)
		tr.hook(started)
		require.True(t, tr.hook(hookEvent{Name: "Notification", Kind: "agent_needs_input"}))
		assert.Equal(t, StateAttention, tr.status.State)
		assert.Equal(t, askingInput, tr.status.Asking)

		require.True(t, tr.hook(prompted), "the next prompt answers it")
		assert.Equal(t, StateRunning, tr.status.State)
	})

	t.Run("other notifications change nothing", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", false, now)
		tr.hook(started)
		for _, kind := range []string{"idle_prompt", "auth_success", ""} {
			assert.False(t, tr.hook(hookEvent{Name: "Notification", Kind: kind}), kind)
		}
		assert.Equal(t, StateWaitingInput, tr.status.State)
	})

	t.Run("once the agent ends, the output is all there is again", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", true, now)
		tr.hook(started)
		tr.hook(prompted)
		require.True(t, tr.hook(hookEvent{Name: "SessionEnd", Session: "s-1"}))
		assert.False(t, tr.status.Exact)
		assert.Equal(t, "s-1", tr.status.AgentSession, "what resuming it takes outlives it")

		tr.output("\x1b]133;D;0\x07\x1b]133;A\x07$ ", now)
		tr.silence()
		assert.Equal(t, StateIdle, tr.status.State)
	})

	t.Run("exited still outranks everything", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", false, now)
		tr.hook(prompted)
		tr.exit()
		assert.Equal(t, StateExited, tr.status.State)
	})
}

func TestRunHookKeepsOnlyWhatTheStateNeeds(t *testing.T) {
	dir := t.TempDir()
	input := `{"hook_event_name":"PermissionRequest","session_id":"s-1","tool_name":"Bash",` +
		`"tool_input":{"command":"rm -rf node_modules"},"prompt":"a secret plan","cwd":"/w"}`

	require.Equal(t, 0, RunHook([]string{dir}, strings.NewReader(input), io.Discard, nil))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	raw, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	require.NoError(t, err)
	assert.JSONEq(t, `{"hook_event_name":"PermissionRequest","session_id":"s-1","tool_name":"Bash"}`, string(raw))

	events := drainHookEvents(dir)
	require.Len(t, events, 1)
	assert.Equal(t, hookEvent{Name: "PermissionRequest", Session: "s-1", Tool: "Bash"}, events[0])
	assert.Empty(t, drainHookEvents(dir), "an event is read once")
}

func TestRunHookNeverFailsTheAgent(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		input string
	}{
		{"no folder", nil, `{"hook_event_name":"Stop"}`},
		{"a folder that is not there", []string{filepath.Join(t.TempDir(), "gone")}, `{"hook_event_name":"Stop"}`},
		{"not JSON", []string{t.TempDir()}, `not json`},
		{"no event name", []string{t.TempDir()}, `{"session_id":"s"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, 0, RunHook(test.args, strings.NewReader(test.input), io.Discard, nil))
			if len(test.args) > 0 {
				assert.Empty(t, drainHookEvents(test.args[0]))
			}
		})
	}
}

// AGT-041: at a prompt the hook keeps the worktree up and tells the agent what that did, before the
// event is written; a note left when the console started is told once, at the next of the two.
func TestRunHookTellsTheAgentWhatItsWorktreeGained(t *testing.T) {
	dir := t.TempDir()
	var calledWith string
	written := -1
	follow := func(_ context.Context, cwd string) string {
		calledWith = cwd
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		written = len(entries)
		return "CoraFlow: `main` moved."
	}
	require.NoError(t, leaveNote(dir, "CoraFlow: at start."))

	var out strings.Builder
	input := `{"hook_event_name":"UserPromptSubmit","session_id":"s-1","cwd":"/w/agent","prompt":"go on"}`
	require.Equal(t, 0, RunHook([]string{dir}, strings.NewReader(input), &out, follow))

	assert.Equal(t, "/w/agent", calledWith)
	assert.Equal(t, 0, written, "the worktree is kept up before the event, which the turn's snapshot follows")
	assert.Equal(t, "CoraFlow: at start.\nCoraFlow: `main` moved.\n", out.String())
	assert.NoFileExists(t, filepath.Join(dir, pendingNoteFile), "a note is told once")
	require.Len(t, drainHookEvents(dir), 1)
}

func TestRunHookSaysNothingWhenNothingMoved(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"a prompt in a worktree that is current", `{"hook_event_name":"UserPromptSubmit","cwd":"/w"}`},
		{"another event", `{"hook_event_name":"Stop","cwd":"/w"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var out strings.Builder
			follow := func(context.Context, string) string { return "" }
			require.Equal(t, 0, RunHook([]string{t.TempDir()}, strings.NewReader(test.input), &out, follow))
			assert.Empty(t, out.String())
		})
	}
}

func TestRunHookTellsAStartNoteAtSessionStartWithoutFollowing(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, leaveNote(dir, "CoraFlow: at start."))
	follow := func(context.Context, string) string {
		t.Fatal("a session's start is kept up by the console, not again by the hook")
		return ""
	}
	var out strings.Builder
	require.Equal(t, 0, RunHook([]string{dir}, strings.NewReader(`{"hook_event_name":"SessionStart","cwd":"/w"}`), &out, follow))
	assert.Equal(t, "CoraFlow: at start.\n", out.String())
}

func TestHookEventsAreReadInTheOrderTheyHappened(t *testing.T) {
	dir := t.TempDir()
	at := time.Unix(1_800_000_000, 0)
	// Written out of order, and by processes whose ids do not sort the way their times do.
	require.NoError(t, writeHookEvent(dir, hookEvent{Name: "Stop"}, at.Add(2*time.Second), 9))
	require.NoError(t, writeHookEvent(dir, hookEvent{Name: "SessionStart"}, at, 500))
	require.NoError(t, writeHookEvent(dir, hookEvent{Name: "UserPromptSubmit"}, at.Add(time.Second), 70))
	// What is not an event is left alone or skipped.
	require.NoError(t, os.WriteFile(filepath.Join(dir, hookSettingsFile), []byte(`{"hooks":{}}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, agySettingsFile), []byte(`{"permissions":{}}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "0001-1.tmp"), []byte(`{"hook_event_name":"Half"}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "0002-1.json"), []byte(`{broken`), 0o600))

	names := make([]string, 0, 3)
	for _, event := range drainHookEvents(dir) {
		names = append(names, event.Name)
	}
	assert.Equal(t, []string{"SessionStart", "UserPromptSubmit", "Stop"}, names)

	_, err := os.Stat(filepath.Join(dir, hookSettingsFile))
	require.NoError(t, err, "the settings file is the agent's, not an event")
	// Read as an event it was removed before agy opened it, and agy did not start.
	_, err = os.Stat(filepath.Join(dir, agySettingsFile))
	require.NoError(t, err, "nor are Antigravity's")
	_, err = os.Stat(filepath.Join(dir, "0002-1.json"))
	assert.True(t, os.IsNotExist(err), "an unreadable event is not read again on every poll")
}

func TestPrepareHooksWritesTheSettingsAndHandsThemOver(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "session")

	command, err := prepareHooks("claude --model opus 'fix it'", "/Applications/Code Flow/CoraFlow", dir, nil, nil, nil, false)
	require.NoError(t, err)
	settingsPath := filepath.Join(dir, hookSettingsFile)
	assert.Equal(t, "claude --settings "+shellQuote(settingsPath)+" --model opus 'fix it'", command)

	raw, err := os.ReadFile(settingsPath)
	require.NoError(t, err)
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Type    string `json:"type"`
				Command string `json:"command"`
				Timeout int    `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	require.NoError(t, json.Unmarshal(raw, &settings))
	require.Len(t, settings.Hooks, len(hookEvents))
	for _, event := range hookEvents {
		require.Len(t, settings.Hooks[event], 1, event)
		require.Len(t, settings.Hooks[event][0].Hooks, 1, event)
		handler := settings.Hooks[event][0].Hooks[0]
		assert.Equal(t, "command", handler.Type)
		assert.Equal(t, hookCommandLine("/Applications/Code Flow/CoraFlow", dir), handler.Command)
		assert.Equal(t, hookTimeoutSeconds, handler.Timeout)
	}

	info, err := os.Stat(settingsPath)
	require.NoError(t, err)
	if info.Mode().Perm() != 0o600 && os.PathSeparator == '/' {
		t.Errorf("settings mode = %v, want 0600", info.Mode().Perm())
	}
	assert.NotContains(t, string(raw), "permissions", "no rule to add, no key written")
}

// The rules that keep an agent from editing a read-only context folder travel in the same file as
// the hooks (AGT-028): a console carries one `--settings`.
func TestPrepareHooksCarriesTheDenyRules(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "session")
	deny := []string{"Edit(//work/docs/**)", "Read(//work/docs/**/.env)"}

	// AGT-030: the workspace's protected commands ride beside them, as rules the person is asked about.
	ask := []string{"Bash(terraform apply *)"}

	_, err := prepareHooks("claude", "/Applications/Code Flow/CoraFlow", dir, deny, ask, nil, false)
	require.NoError(t, err)

	raw, err := os.ReadFile(filepath.Join(dir, hookSettingsFile))
	require.NoError(t, err)
	var settings struct {
		Hooks       map[string]json.RawMessage `json:"hooks"`
		Permissions struct {
			Deny []string `json:"deny"`
			Ask  []string `json:"ask"`
		} `json:"permissions"`
	}
	require.NoError(t, json.Unmarshal(raw, &settings))
	assert.Equal(t, deny, settings.Permissions.Deny)
	assert.Equal(t, ask, settings.Permissions.Ask)
	assert.Len(t, settings.Hooks, len(hookEvents), "beside the hooks, not instead of them")
}

func TestHookable(t *testing.T) {
	tests := []struct {
		command string
		want    bool
	}{
		{"claude", true},
		{"claude --continue", true},
		{"/opt/homebrew/bin/claude 'do it'", true},
		{"claude --settings '/mine.json'", false},
		{"codex", false},
		{"npm test", false},
		{"", false},
	}
	for _, test := range tests {
		t.Run(test.command, func(t *testing.T) {
			assert.Equal(t, test.want, hookable(test.command))
		})
	}
}

// AGT-041: a console's worktree is kept up when it starts, and what that did waits for the agent.
func TestAConsoleStartLeavesWhatItsWorktreeGainedForTheAgent(t *testing.T) {
	r := &Registry{}
	dir := t.TempDir()
	r.followBase(t.Context(), "/w", dir) // no follower: nothing happens
	assert.NoFileExists(t, filepath.Join(dir, pendingNoteFile))

	var followed string
	r.FollowBase(func(_ context.Context, cwd string) string { followed = cwd; return "CoraFlow: moved." })
	r.followBase(t.Context(), "/w/agent", dir)
	assert.Equal(t, "/w/agent", followed)
	held, err := os.ReadFile(filepath.Join(dir, pendingNoteFile))
	require.NoError(t, err)
	assert.Equal(t, "CoraFlow: moved.\n", string(held))

	r.followBase(t.Context(), "/w/agent", "") // a console with no folder of its own: kept up, nothing left
}

// AGT-045: a console that carries CoraFlow's settings is handed its folders there, where Claude
// Code adds them without asking; the flag that has it ask comes off the line.
func TestAClaudeConsolesFoldersGoInItsSettings(t *testing.T) {
	folders := []extradirs.Dir{{Path: "/work/docs"}, {Path: "/work/it's notes", Writable: true}}
	read := func(t *testing.T, dir string) []string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, hookSettingsFile))
		require.NoError(t, err)
		var settings struct {
			Permissions struct {
				AdditionalDirectories []string `json:"additionalDirectories"`
			} `json:"permissions"`
		}
		require.NoError(t, json.Unmarshal(raw, &settings))
		return settings.Permissions.AdditionalDirectories
	}

	t.Run("off the line and into the settings, the rest of the line as it was", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "s1")
		plan, err := planContext("claude --continue", nil, "", ConsoleExtras{Folders: folders, SkillsDir: "/a/skills", InstructionsFile: "/a/instr.md"})
		require.NoError(t, err)
		require.Contains(t, plan.Command, "--add-dir '/work/docs'")

		command, err := prepareHooks(plan.Command, "/app/CoraFlow", dir, nil, nil, folders, false)
		require.NoError(t, err)
		assert.Equal(t, "claude --settings '"+filepath.Join(dir, hookSettingsFile)+
			"' --append-system-prompt-file '/a/instr.md' --plugin-dir '/a/skills' --continue", command)
		assert.Equal(t, []string{"/work/docs", "/work/it's notes"}, read(t, dir))
	})

	t.Run("a command with settings of its own keeps them on its line", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "s1")
		plan, err := planContext("claude --settings mine.json", nil, "", ConsoleExtras{Folders: folders})
		require.NoError(t, err)

		command, err := prepareHooks(plan.Command, "/app/CoraFlow", dir, nil, nil, folders, false)
		require.NoError(t, err)
		assert.Equal(t, plan.Command, command)
		assert.Contains(t, command, `--add-dir '/work/docs' '/work/it'\''s notes'`)
		assert.NoFileExists(t, filepath.Join(dir, hookSettingsFile))
	})

	t.Run("folders that were never on the line are not named", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "s1")
		command, err := prepareHooks("claude", "/app/CoraFlow", dir, nil, nil, folders, false)
		require.NoError(t, err)
		assert.NotContains(t, command, "--add-dir")
		assert.Empty(t, read(t, dir))
	})

	t.Run("no folders, no entry", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "s1")
		_, err := prepareHooks("claude", "/app/CoraFlow", dir, nil, nil, nil, false)
		require.NoError(t, err)
		raw, err := os.ReadFile(filepath.Join(dir, hookSettingsFile))
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "additionalDirectories")
	})
}
