package agenttasks

import (
	"context"
	"errors"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
)

// Deps is what the commands need.
type Deps struct {
	Store *Store
	// Runner runs tasks without a console (TASK-005). Nil leaves its commands answering that
	// there is no engine to run on.
	Runner *Runner
}

var errNoRunner = errors.New("unattended runs are not available")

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
		// Its turn, if one is running, would otherwise go on working for a task nobody can see.
		if deps.Runner != nil {
			deps.Runner.Stop(id)
		}
		return nil, deps.Store.Delete(ctx, id)
	})

	// ---- unattended turns (TASK-005, TASK-006) ------------------------------------------------

	// Begins a turn and answers the task as it now stands; the turn outlives the call.
	r.Add("start_agent_task_run", func(ctx context.Context, p bridge.Params) (any, error) {
		if deps.Runner == nil {
			return nil, errNoRunner
		}
		request, err := bridge.Arg[StartRequest](p, "request")
		if err != nil {
			return nil, err
		}
		return deps.Runner.Start(ctx, request)
	})

	// Stopping a task that is not running is not an error: the button and the turn's own end race.
	r.Add("stop_agent_task_run", func(_ context.Context, p bridge.Params) (any, error) {
		taskID, err := bridge.Arg[string](p, "taskId")
		if err != nil {
			return nil, err
		}
		if deps.Runner != nil {
			deps.Runner.Stop(taskID)
		}
		return nil, nil
	})

	// The pipelines a task can be run through (TASK-009). Built in, so there is nothing to read.
	r.Add("list_agent_pipelines", func(context.Context, bridge.Params) (any, error) {
		return Pipelines(), nil
	})

	r.Add("list_agent_task_runs", func(ctx context.Context, p bridge.Params) (any, error) {
		taskID, err := bridge.Arg[string](p, "taskId")
		if err != nil {
			return nil, err
		}
		return deps.Store.Runs(ctx, taskID)
	})
}
