package agenttasks_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/storage"
)

// tickingClock answers a later second on every call, so "oldest first" has something to order by.
// Locked: a race's contenders stamp their rows from goroutines of their own.
type tickingClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *tickingClock) Now() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(time.Second)
	return c.at.UTC().Format(storage.TimestampLayout)
}

func newStore(t *testing.T) (*agenttasks.Store, *storage.DB) {
	t.Helper()
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "codeflow.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	require.NoError(t, db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for _, statement := range []string{
			`INSERT INTO workspaces (id, name, created_at) VALUES ('w1', 'Work', 'now'), ('w2', 'Other', 'now')`,
			`INSERT INTO projects (id, workspace_id, name, local_path, created_at) VALUES ('p1', 'w1', 'code-flow', '/tmp/repo', 'now')`,
		} {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		return nil
	}))
	return agenttasks.NewStore(db, &tickingClock{at: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}), db
}

func TestATaskIsCreatedThenReplaced(t *testing.T) {
	store, _ := newStore(t)
	ctx := t.Context()

	created, err := store.Save(ctx, agenttasks.Task{WorkspaceID: "w1", ProjectID: new("p1"), Title: "  Export CSV  ", Goal: " Add the export. "})
	require.NoError(t, err)
	assert.NotEmpty(t, created.ID)
	assert.Equal(t, "Export CSV", created.Title)
	assert.Equal(t, "Add the export.", created.Goal)
	assert.Equal(t, agenttasks.StatusPending, created.Status, "a new task waits to be started")
	assert.Equal(t, created.CreatedAt, created.UpdatedAt)

	changed := created
	changed.Status = agenttasks.StatusReview
	changed.ConsoleKey = "agent-1"
	changed.Result = "Exported, with a test."
	// What is set once is not the caller's to rewrite.
	changed.WorkspaceID = "w2"
	changed.CreatedAt = "1999-01-01T00:00:00Z"
	saved, err := store.Save(ctx, changed)
	require.NoError(t, err)
	assert.Equal(t, "w1", saved.WorkspaceID)
	assert.Equal(t, created.CreatedAt, saved.CreatedAt)
	assert.Greater(t, saved.UpdatedAt, created.UpdatedAt)

	listed, err := store.List(ctx, "w1")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, saved, listed[0])

	other, err := store.List(ctx, "w2")
	require.NoError(t, err)
	assert.Empty(t, other, "a workspace sees only its own")

	// TASK-024: sent back to wait, it names no console — whoever sends it.
	saved.Status = agenttasks.StatusPending
	waiting, err := store.Save(ctx, saved)
	require.NoError(t, err)
	assert.Empty(t, waiting.ConsoleKey, "a task that waits to be started names no console")
	held, err := store.Get(ctx, saved.ID)
	require.NoError(t, err)
	assert.Empty(t, held.ConsoleKey)
}

func TestSaveRefusesWhatTheBoardCannotShow(t *testing.T) {
	store, _ := newStore(t)

	tests := []struct {
		name string
		task agenttasks.Task
		want error
	}{
		{"no title", agenttasks.Task{WorkspaceID: "w1", Title: "   "}, agenttasks.ErrNoTitle},
		{"a status with no column", agenttasks.Task{WorkspaceID: "w1", Title: "x", Status: "running"}, agenttasks.ErrBadStatus},
		{"a title past its limit", agenttasks.Task{WorkspaceID: "w1", Title: strings.Repeat("x", 201)}, agenttasks.ErrTooLong},
		{"a goal past its limit", agenttasks.Task{WorkspaceID: "w1", Title: "x", Goal: strings.Repeat("x", 8001)}, agenttasks.ErrTooLong},
		{"an id that is not there", agenttasks.Task{ID: "missing", WorkspaceID: "w1", Title: "x"}, agenttasks.ErrNotFound},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := store.Save(t.Context(), test.task)
			require.ErrorIs(t, err, test.want)
		})
	}

	listed, err := store.List(t.Context(), "w1")
	require.NoError(t, err)
	assert.Empty(t, listed, "nothing refused was written")
}

func TestTasksAreListedInTheOrderTheyWereAskedFor(t *testing.T) {
	store, _ := newStore(t)
	for _, title := range []string{"first", "second", "third"} {
		_, err := store.Save(t.Context(), agenttasks.Task{WorkspaceID: "w1", Title: title})
		require.NoError(t, err)
	}

	listed, err := store.List(t.Context(), "w1")
	require.NoError(t, err)
	titles := make([]string, 0, len(listed))
	for _, task := range listed {
		titles = append(titles, task.Title)
	}
	assert.Equal(t, []string{"first", "second", "third"}, titles)
}

func TestATaskOutlivesItsProjectAndGoesWithItsWorkspace(t *testing.T) {
	store, db := newStore(t)
	ctx := t.Context()
	_, err := store.Save(ctx, agenttasks.Task{WorkspaceID: "w1", ProjectID: new("p1"), Title: "x"})
	require.NoError(t, err)

	exec := func(statement string) {
		t.Helper()
		require.NoError(t, db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, statement)
			return err
		}))
	}

	exec(`DELETE FROM projects WHERE id = 'p1'`)
	listed, err := store.List(ctx, "w1")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Nil(t, listed[0].ProjectID, "the task stays and says its project is gone")

	exec(`DELETE FROM workspaces WHERE id = 'w1'`)
	listed, err = store.List(ctx, "w1")
	require.NoError(t, err)
	assert.Empty(t, listed)
}

func TestDeletingATaskTwiceIsNotAnError(t *testing.T) {
	store, _ := newStore(t)
	task, err := store.Save(t.Context(), agenttasks.Task{WorkspaceID: "w1", Title: "x"})
	require.NoError(t, err)

	require.NoError(t, store.Delete(t.Context(), task.ID))
	require.NoError(t, store.Delete(t.Context(), task.ID))
	listed, err := store.List(t.Context(), "w1")
	require.NoError(t, err)
	assert.Empty(t, listed)
}

// The commands, through the registry and the wire: the names and shapes the renderer depends on.
func TestTheCommandsSpeakTheRenderersShape(t *testing.T) {
	store, _ := newStore(t)
	registry := bridge.NewRegistry()
	agenttasks.Register(registry, agenttasks.Deps{Store: store})
	service := bridge.NewService(registry, nil)

	invoke := func(method string, params map[string]any) json.RawMessage {
		t.Helper()
		raw, err := json.Marshal(params)
		require.NoError(t, err)
		out, err := service.Invoke(t.Context(), method, raw)
		require.NoError(t, err)
		return out
	}

	empty := invoke("list_agent_tasks", map[string]any{"workspaceId": "w1"})
	assert.JSONEq(t, `[]`, string(empty), "an empty board is a list, never null")

	saved := invoke("save_agent_task", map[string]any{"task": map[string]any{
		"id": "", "workspace_id": "w1", "project_id": nil, "title": "Export CSV", "goal": "", "status": "pending",
		"console_key": "", "result": "", "created_at": "", "updated_at": "",
	}})
	var task map[string]any
	require.NoError(t, json.Unmarshal(saved, &task))
	keys := make([]string, 0, len(task))
	for key := range task {
		keys = append(keys, key)
	}
	assert.ElementsMatch(t, []string{
		"id", "workspace_id", "project_id", "title", "goal", "status", "console_key", "result", "created_at", "updated_at",
		// What a save never writes: the task's unattended turns (TASK-005).
		"run", "spent_tokens", "spent_usd",
		// Nor these: the pipeline it is run through, where that stands, and its group (TASK-009).
		"pipeline", "progress", "group_id",
		// How the person chose to start it (TASK-033).
		"launch",
	}, keys)
	assert.Nil(t, task["progress"])
	assert.Nil(t, task["project_id"])

	listed := invoke("list_agent_tasks", map[string]any{"workspaceId": "w1"})
	assert.Contains(t, string(listed), `"title":"Export CSV"`)
	rows, err := store.List(t.Context(), "w1")
	require.NoError(t, err)
	require.NoError(t, jsonwire.AssertNoNilSlices(rows))

	assert.JSONEq(t, `null`, string(invoke("delete_agent_task", map[string]any{"id": task["id"]})))
	assert.JSONEq(t, `[]`, string(invoke("list_agent_tasks", map[string]any{"workspaceId": "w1"})))
}
