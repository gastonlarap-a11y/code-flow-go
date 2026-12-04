package agenttasks

import (
	"context"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
)

// Deps is what the commands need.
type Deps struct {
	Store *Store
}

// Register adds the three task commands (TASK-002). None has a 2.x original.
func Register(r *bridge.Registry, deps Deps) {
	r.Add("list_agent_tasks", func(ctx context.Context, p bridge.Params) (any, error) {
		workspaceID, err := bridge.Arg[string](p, "workspaceId")
		if err != nil {
			return nil, err
		}
		return deps.Store.List(ctx, workspaceID)
	})

	// Creates when `id` is empty, replaces otherwise; answers the row as stored.
	r.Add("save_agent_task", func(ctx context.Context, p bridge.Params) (any, error) {
		task, err := bridge.Arg[Task](p, "task")
		if err != nil {
			return nil, err
		}
		return deps.Store.Save(ctx, task)
	})

	r.Add("delete_agent_task", func(ctx context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "id")
		if err != nil {
			return nil, err
		}
		return nil, deps.Store.Delete(ctx, id)
	})
}
