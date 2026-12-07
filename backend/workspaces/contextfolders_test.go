package workspaces_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/workspaces"
)

func TestCleanContextFolder(t *testing.T) {
	home := t.TempDir()
	docs := filepath.Join(home, "work", "docs")
	require.NoError(t, os.MkdirAll(docs, 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".ssh", "keys"), 0o700))
	file := filepath.Join(home, "work", "note.md")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))

	tests := []struct {
		name string
		path string
		want string
		err  error
	}{
		{name: "a folder under the home", path: docs, want: docs},
		{name: "spaces and a trailing separator are cleaned", path: "  " + docs + string(filepath.Separator), want: docs},
		{name: "blank", path: "  ", err: workspaces.ErrContextFolderPath},
		{name: "relative", path: "work/docs", err: workspaces.ErrContextFolderPath},
		{name: "missing", path: filepath.Join(home, "nowhere"), err: workspaces.ErrContextFolderPath},
		{name: "a file", path: file, err: workspaces.ErrContextFolderPath},
		{name: "the home itself", path: home, err: workspaces.ErrContextFolderTooWide},
		{name: "a folder the home is inside of", path: filepath.Dir(home), err: workspaces.ErrContextFolderTooWide},
		{name: "the root", path: string(filepath.Separator), err: workspaces.ErrContextFolderTooWide},
		{name: "a credential folder", path: filepath.Join(home, ".ssh"), err: workspaces.ErrContextFolderCredentials},
		{name: "inside a credential folder", path: filepath.Join(home, ".ssh", "keys"), err: workspaces.ErrContextFolderCredentials},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := workspaces.CleanContextFolder(test.path, home)
			if test.err != nil {
				require.ErrorIs(t, err, test.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.want, got)
		})
	}

	t.Run("an unknown home skips the checks that need one", func(t *testing.T) {
		got, err := workspaces.CleanContextFolder(home, "")
		require.NoError(t, err)
		assert.Equal(t, home, got)
	})
}

func TestContextNote(t *testing.T) {
	assert.Empty(t, workspaces.ContextNote(nil))

	note := workspaces.ContextNote([]workspaces.ContextFolder{
		{Path: "/work/architecture", Purpose: "Decisions and flows\n of every service"},
		{Path: "/work/notes", Writable: true},
		{Path: "/work/records", Purpose: "What was decided", Writable: true, ClosingOnly: true},
	})

	// WS-013: a folder kept for a pipeline's closing step is read by every other agent.
	assert.Contains(t, note, "- /work/records — What was decided (read only for you: it is brought up to date by a separate step after the work")
	assert.False(t, workspaces.ContextFolder{Writable: true, ClosingOnly: true}.AgentsMayWrite())
	assert.True(t, workspaces.ContextFolder{Writable: true}.AgentsMayWrite())
	assert.False(t, workspaces.ContextFolder{ClosingOnly: true}.AgentsMayWrite())

	assert.Contains(t, note, "- /work/architecture — Decisions and flows of every service (read only")
	assert.Contains(t, note, "- /work/notes — (no description given) (you may change files in it)")
	assert.Contains(t, note, "Before you decide how to do what you were asked, check which of them bear on it")
	assert.Contains(t, note, "say in your answer which ones you consulted")
	assert.Contains(t, note, "read its AGENTS.md, CLAUDE.md or README")
	assert.Contains(t, note, "Run its tools from inside that folder")
}

func TestContextFolderCommands(t *testing.T) {
	svc, store := newService(t)
	w := seedWorkspace(t, store)
	docs, notes := t.TempDir(), t.TempDir()
	args := func(fields map[string]any) string {
		raw, err := json.Marshal(fields)
		require.NoError(t, err)
		return string(raw)
	}

	assert.JSONEq(t, `[]`, string(call(t, svc, "list_context_folders", args(map[string]any{"workspaceId": w.ID}))),
		"an empty list is an array")

	var saved workspaces.ContextFolder
	require.NoError(t, json.Unmarshal(call(t, svc, "upsert_context_folder",
		args(map[string]any{"workspaceId": w.ID, "path": docs, "purpose": "  Architecture  "})), &saved))
	assert.Equal(t, docs, saved.Path)
	assert.Equal(t, "Architecture", saved.Purpose)
	assert.False(t, saved.Writable, "read only unless asked")
	assert.True(t, saved.Enabled)
	assert.Equal(t, fixedClock.Now(), saved.CreatedAt)

	t.Run("the same folder twice is refused", func(t *testing.T) {
		_, err := svc.Invoke(t.Context(), "upsert_context_folder",
			json.RawMessage(args(map[string]any{"workspaceId": w.ID, "path": docs})))
		require.ErrorContains(t, err, workspaces.ErrContextFolderDuplicate.Error())
	})

	t.Run("a folder that does not exist is refused", func(t *testing.T) {
		_, err := svc.Invoke(t.Context(), "upsert_context_folder",
			json.RawMessage(args(map[string]any{"workspaceId": w.ID, "path": filepath.Join(docs, "gone")})))
		require.ErrorContains(t, err, workspaces.ErrContextFolderPath.Error())
	})

	t.Run("an update keeps the row and its date", func(t *testing.T) {
		var updated workspaces.ContextFolder
		require.NoError(t, json.Unmarshal(call(t, svc, "upsert_context_folder", args(map[string]any{
			"id": saved.ID, "workspaceId": w.ID, "path": docs, "purpose": "Decisions", "writable": true, "enabled": false,
		})), &updated))
		assert.Equal(t, saved.ID, updated.ID)
		assert.Equal(t, saved.CreatedAt, updated.CreatedAt)
		assert.True(t, updated.Writable)
		assert.False(t, updated.Enabled)

		got, err := store.GetContextFolder(t.Context(), saved.ID)
		require.NoError(t, err)
		assert.Equal(t, updated, got)
	})

	// WS-013: kept for a pipeline's closing step — a narrowing of writable, and nothing without it.
	t.Run("closing only is stored with writable, and dropped without it", func(t *testing.T) {
		save := func(writable bool) workspaces.ContextFolder {
			var out workspaces.ContextFolder
			require.NoError(t, json.Unmarshal(call(t, svc, "upsert_context_folder", args(map[string]any{
				"id": saved.ID, "workspaceId": w.ID, "path": docs, "writable": writable, "closingOnly": true,
			})), &out))
			return out
		}

		kept := save(true)
		assert.True(t, kept.Writable)
		assert.True(t, kept.ClosingOnly)
		got, err := store.GetContextFolder(t.Context(), saved.ID)
		require.NoError(t, err)
		assert.Equal(t, kept, got)

		assert.False(t, save(false).ClosingOnly)
	})

	t.Run("an update may not take another row's folder", func(t *testing.T) {
		var second workspaces.ContextFolder
		require.NoError(t, json.Unmarshal(call(t, svc, "upsert_context_folder",
			args(map[string]any{"workspaceId": w.ID, "path": notes})), &second))
		_, err := svc.Invoke(t.Context(), "upsert_context_folder",
			json.RawMessage(args(map[string]any{"id": second.ID, "workspaceId": w.ID, "path": docs})))
		require.ErrorContains(t, err, workspaces.ErrContextFolderDuplicate.Error())
	})

	t.Run("deleting, and deleting again", func(t *testing.T) {
		call(t, svc, "delete_context_folder", args(map[string]any{"id": saved.ID}))
		_, err := svc.Invoke(t.Context(), "delete_context_folder", json.RawMessage(args(map[string]any{"id": saved.ID})))
		require.ErrorContains(t, err, "no longer exists")

		folders, err := store.ListContextFolders(t.Context(), w.ID)
		require.NoError(t, err)
		require.Len(t, folders, 1)
		assert.Equal(t, notes, folders[0].Path)
	})

	t.Run("a workspace's folders go with it", func(t *testing.T) {
		require.NoError(t, store.DeleteWorkspace(t.Context(), w.ID))
		folders, err := store.ListContextFolders(t.Context(), w.ID)
		require.NoError(t, err)
		assert.Empty(t, folders)
	})
}
