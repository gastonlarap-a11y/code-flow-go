package agenttasks_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
)

// TASK-033: how a task is to be started is kept with it, and under a name for others.

func teamLaunch() agenttasks.Launch {
	return agenttasks.Launch{
		Mode: "background", Pipeline: "plan-implement-review", Who: "race", ApprovePlan: true, Worktree: true,
		Contenders: []agenttasks.Contender{{Provider: "claude", Model: "opus"}, {Provider: "codex"}},
		Agent:      "a1", Model: " sonnet ",
	}
}

func TestATaskKeepsHowItIsToBeStarted(t *testing.T) {
	store, _ := newStore(t)
	ctx := t.Context()

	created, err := store.Save(ctx, agenttasks.Task{WorkspaceID: "w1", Title: "Export CSV", Launch: teamLaunch()})
	require.NoError(t, err)
	want := teamLaunch()
	want.Model = "sonnet"
	assert.Equal(t, want, created.Launch)

	// A move on the board saves the whole task: what was chosen comes back with it.
	created.Status = agenttasks.StatusDone
	moved, err := store.Save(ctx, created)
	require.NoError(t, err)
	assert.Equal(t, want, moved.Launch)

	listed, err := store.List(ctx, "w1")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, want, listed[0].Launch)
}

func TestALaunchIsStoredBoundedAndNeverWithANullList(t *testing.T) {
	store, db := newStore(t)
	ctx := t.Context()

	cases := []struct {
		name   string
		launch agenttasks.Launch
		check  func(t *testing.T, stored agenttasks.Launch)
	}{
		{
			name:   "one never chosen",
			launch: agenttasks.Launch{},
			check: func(t *testing.T, stored agenttasks.Launch) {
				assert.Equal(t, agenttasks.Launch{Contenders: []agenttasks.Contender{}}, stored)
			},
		},
		{
			name: "more contenders than a race takes",
			launch: agenttasks.Launch{Who: "race", Contenders: []agenttasks.Contender{
				{Model: "a"}, {Model: "b"}, {Model: "c"}, {Model: "d"}, {Model: "e"}, {Model: "f"},
			}},
			check: func(t *testing.T, stored agenttasks.Launch) {
				assert.Len(t, stored.Contenders, 4)
			},
		},
		{
			name:   "a model past the limit",
			launch: agenttasks.Launch{Model: strings.Repeat("m", 500)},
			check: func(t *testing.T, stored agenttasks.Launch) {
				assert.Len(t, stored.Model, 200)
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			saved, err := store.Save(ctx, agenttasks.Task{WorkspaceID: "w1", Title: c.name, Launch: c.launch})
			require.NoError(t, err)
			c.check(t, saved.Launch)
			require.NoError(t, jsonwire.AssertNoNilSlices(saved))
		})
	}

	// A row written before the column held anything, or holding what does not parse, reads as a
	// task whose dialog was never filled in.
	for id, stored := range map[string]string{"blank": "", "broken": "{not json"} {
		require.NoError(t, db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `
				INSERT INTO agent_tasks (id, workspace_id, title, created_at, updated_at, launch)
				VALUES (?, 'w1', ?, 'now', 'now', ?)`, id, id, stored)
			return err
		}))
		task, err := store.Get(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, agenttasks.Launch{Contenders: []agenttasks.Contender{}}, task.Launch, id)
	}
}

// ownTemplates lists a workspace's own templates: what LaunchTemplates answers after the built-in ones.
func ownTemplates(t *testing.T, store *agenttasks.Store, workspaceID string) []agenttasks.LaunchTemplate {
	t.Helper()
	all, err := store.LaunchTemplates(t.Context(), workspaceID)
	require.NoError(t, err)
	require.NoError(t, jsonwire.AssertNoNilSlices(all))
	own := make([]agenttasks.LaunchTemplate, 0, len(all))
	for _, template := range all {
		if !template.Builtin {
			own = append(own, template)
		}
	}
	return own
}

func TestAWorkspaceKeepsLaunchTemplatesOfItsOwn(t *testing.T) {
	store, _ := newStore(t)
	ctx := t.Context()

	assert.Empty(t, ownTemplates(t, store, "w1"))

	saved, err := store.SaveLaunchTemplate(ctx, "w1", agenttasks.LaunchTemplate{Name: "  Audit and fix  ", Launch: teamLaunch()})
	require.NoError(t, err)
	assert.NotEmpty(t, saved.ID)
	assert.Equal(t, "Audit and fix", saved.Name)

	saved.Name = "Audit only"
	saved.Launch.Who = "one"
	renamed, err := store.SaveLaunchTemplate(ctx, "w1", saved)
	require.NoError(t, err)
	assert.Equal(t, saved.ID, renamed.ID)

	mine := ownTemplates(t, store, "w1")
	require.Len(t, mine, 1)
	assert.Equal(t, "Audit only", mine[0].Name)
	assert.Equal(t, "one", mine[0].Launch.Who)

	assert.Empty(t, ownTemplates(t, store, "w2"), "another workspace's are not this one's")

	// Another workspace can neither replace it nor remove it.
	_, err = store.SaveLaunchTemplate(ctx, "w2", renamed)
	require.ErrorIs(t, err, agenttasks.ErrTemplateNotFound)
	require.NoError(t, store.DeleteLaunchTemplate(ctx, "w2", renamed.ID))
	require.Len(t, ownTemplates(t, store, "w1"), 1)

	require.NoError(t, store.DeleteLaunchTemplate(ctx, "w1", renamed.ID))
	require.NoError(t, store.DeleteLaunchTemplate(ctx, "w1", renamed.ID), "removing one already gone is not an error")
	assert.Empty(t, ownTemplates(t, store, "w1"))
}

func TestALaunchTemplateIsRefused(t *testing.T) {
	store, _ := newStore(t)
	ctx := t.Context()

	_, err := store.SaveLaunchTemplate(ctx, "w1", agenttasks.LaunchTemplate{Name: "   "})
	require.ErrorIs(t, err, agenttasks.ErrTemplateName)

	for i := range 30 {
		_, err := store.SaveLaunchTemplate(ctx, "w1", agenttasks.LaunchTemplate{Name: fmt.Sprintf("Template %d", i)})
		require.NoError(t, err)
	}
	_, err = store.SaveLaunchTemplate(ctx, "w1", agenttasks.LaunchTemplate{Name: "One too many"})
	require.ErrorIs(t, err, agenttasks.ErrTooManyTemplates)
}
