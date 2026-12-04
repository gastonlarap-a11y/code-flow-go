package terminal

import (
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The three tools over an in-memory connection, as an agent's CLI would call them.
func TestAnAgentDeclaresThroughItsTools(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()

	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	AgentTools(dir)(server)
	serverSide, clientSide := mcp.NewInMemoryTransports()
	_, err := server.Connect(ctx, serverSide, nil)
	require.NoError(t, err)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, clientSide, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })

	tools, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	require.NoError(t, err)
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		assert.False(t, tool.Annotations.ReadOnlyHint, "%s changes what the person sees", tool.Name)
	}
	assert.ElementsMatch(t, []string{"task_done", "ask_user", "notify"}, names)

	call := func(name string, args map[string]any) (string, bool) {
		t.Helper()
		result, callErr := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		require.NoError(t, callErr)
		var b strings.Builder
		for _, content := range result.Content {
			if c, ok := content.(*mcp.TextContent); ok {
				b.WriteString(c.Text)
			}
		}
		return b.String(), result.IsError
	}

	text, failed := call("ask_user", map[string]any{"question": "  Postgres or SQLite?  "})
	require.False(t, failed, text)
	assert.Contains(t, text, "wait for the answer")
	assert.Equal(t, []hookEvent{{Name: eventAskUser, Note: "Postgres or SQLite?"}}, drainHookEvents(dir))

	text, failed = call("task_done", map[string]any{"summary": "Added the export and its test."})
	require.False(t, failed, text)
	assert.Equal(t, []hookEvent{{Name: eventTaskDone, Note: "Added the export and its test."}}, drainHookEvents(dir))

	_, failed = call("notify", map[string]any{"message": "The migration is destructive."})
	require.False(t, failed)
	assert.Equal(t, []hookEvent{{Name: eventNotify, Note: "The migration is destructive."}}, drainHookEvents(dir))

	text, failed = call("task_done", map[string]any{"summary": "   "})
	assert.True(t, failed, "a blank summary says nothing")
	assert.Contains(t, text, "empty message")
	assert.Empty(t, drainHookEvents(dir))
}

func TestThereAreNoAgentToolsOutsideAConsole(t *testing.T) {
	assert.Nil(t, AgentTools(""))
	require.ErrorIs(t, Declare("", DeclareDone, "x"), errNoConsole)
}

func TestADeclarationIsBounded(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("ñ", noteLimit) // two bytes each: the cut must not split one
	require.NoError(t, Declare(dir, DeclareNotify, long))

	events := drainHookEvents(dir)
	require.Len(t, events, 1)
	note := events[0].Note
	assert.True(t, strings.HasSuffix(note, "…"))
	assert.LessOrEqual(t, len(note), noteLimit+len("…"))
	assert.Equal(t, strings.ToValidUTF8(note, "?"), note, "cut on a character boundary")
}

func TestTrackerKeepsWhatTheAgentDeclared(t *testing.T) {
	now := time.UnixMilli(1_000_000)
	started := hookEvent{Name: "SessionStart", Session: "s-1"}
	prompted := hookEvent{Name: "UserPromptSubmit", Session: "s-1"}
	stopped := hookEvent{Name: "Stop", Session: "s-1"}

	t.Run("done survives the end of the turn and goes with the next prompt", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", false, now)
		tr.hook(started)
		tr.hook(prompted)
		require.True(t, tr.hook(hookEvent{Name: eventTaskDone, Note: "Exported."}))
		assert.Equal(t, StateRunning, tr.status.State, "the turn is not over until the agent stops")
		tr.hook(stopped)
		assert.Equal(t, StateWaitingInput, tr.status.State)
		assert.Equal(t, declaredDone, tr.status.Declared)
		assert.Equal(t, "Exported.", tr.status.Note)

		tr.input()
		assert.Equal(t, declaredDone, tr.status.Declared, "typing is not yet a new task for an agent that reports its turns")

		require.True(t, tr.hook(prompted))
		assert.Empty(t, tr.status.Declared)
		assert.Empty(t, tr.status.Note)
	})

	t.Run("a question stands after the turn ends, until it is answered", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", false, now)
		tr.hook(started)
		tr.hook(prompted)
		require.True(t, tr.hook(hookEvent{Name: eventAskUser, Note: "Postgres or SQLite?"}))
		tr.hook(stopped)
		assert.Equal(t, StateAttention, tr.status.State)
		assert.Equal(t, askingInput, tr.status.Asking)
		assert.Equal(t, "Postgres or SQLite?", tr.status.Note)

		require.True(t, tr.input())
		assert.Equal(t, StateWaitingInput, tr.status.State)
		assert.Empty(t, tr.status.Asking)
		assert.Empty(t, tr.status.Note)
	})

	t.Run("a permission left open is dropped when the turn ends", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", false, now)
		tr.hook(started)
		tr.hook(prompted)
		tr.hook(hookEvent{Name: "PermissionRequest", Tool: "Bash"})
		tr.hook(stopped)
		assert.Equal(t, StateWaitingInput, tr.status.State)
		assert.Empty(t, tr.status.Asking)
	})

	t.Run("a notice asks for attention and keeps its message until the person types", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", false, now)
		tr.hook(started)
		tr.hook(prompted)
		require.True(t, tr.hook(hookEvent{Name: eventNotify, Note: "Destructive migration."}))
		assert.Equal(t, StateAttention, tr.status.State)
		assert.Equal(t, "Destructive migration.", tr.status.Note)
		tr.hook(stopped)
		assert.Equal(t, StateAttention, tr.status.State)

		require.True(t, tr.input())
		assert.Equal(t, StateWaitingInput, tr.status.State)
		assert.Empty(t, tr.status.Note)
	})

	t.Run("a CLI with no hooks declares too, and typing is its next task", func(t *testing.T) {
		tr := newTracker("id", "/w", "codex", false, now)
		tr.output("working", now)
		require.True(t, tr.hook(hookEvent{Name: eventTaskDone, Note: "Done."}))
		assert.False(t, tr.status.Exact, "a declaration says nothing of the turns")
		tr.silence()
		assert.Equal(t, StateWaitingInput, tr.status.State)
		assert.Equal(t, declaredDone, tr.status.Declared)

		require.True(t, tr.input())
		assert.Empty(t, tr.status.Declared)
		assert.Empty(t, tr.status.Note)
	})
}
