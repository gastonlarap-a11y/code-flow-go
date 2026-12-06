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

	// The pipelines a workspace's tasks can be run through (TASK-009): the built-in ones, then its
	// own (TASK-017).
	r.Add("list_agent_pipelines", func(ctx context.Context, p bridge.Params) (any, error) {
		workspaceID, err := bridge.Arg[string](p, "workspaceId")
		if err != nil {
			return nil, err
		}
		return deps.Store.Pipelines(ctx, workspaceID)
	})

	// Creates when `id` is empty, replaces otherwise; answers the pipeline as stored. Refuses a
	// built-in one and anything that could not run.
	r.Add("save_agent_pipeline", func(ctx context.Context, p bridge.Params) (any, error) {
		workspaceID, err := bridge.Arg[string](p, "workspaceId")
		if err != nil {
			return nil, err
		}
		pipeline, err := bridge.Arg[Pipeline](p, "pipeline")
		if err != nil {
			return nil, err
		}
		return deps.Store.SavePipeline(ctx, workspaceID, pipeline)
	})

	r.Add("delete_agent_pipeline", func(ctx context.Context, p bridge.Params) (any, error) {
		workspaceID, err := bridge.Arg[string](p, "workspaceId")
		if err != nil {
			return nil, err
		}
		id, err := bridge.Arg[string](p, "id")
		if err != nil {
			return nil, err
		}
		return nil, deps.Store.DeletePipeline(ctx, workspaceID, id)
	})

	// ---- launch templates (TASK-033) ----------------------------------------------------------

	r.Add("list_agent_launch_templates", func(ctx context.Context, p bridge.Params) (any, error) {
		workspaceID, err := bridge.Arg[string](p, "workspaceId")
		if err != nil {
			return nil, err
		}
		return deps.Store.LaunchTemplates(ctx, workspaceID)
	})

	// Creates when `id` is empty, replaces otherwise; answers the template as stored.
	r.Add("save_agent_launch_template", func(ctx context.Context, p bridge.Params) (any, error) {
		workspaceID, err := bridge.Arg[string](p, "workspaceId")
		if err != nil {
			return nil, err
		}
		template, err := bridge.Arg[LaunchTemplate](p, "template")
		if err != nil {
			return nil, err
		}
		return deps.Store.SaveLaunchTemplate(ctx, workspaceID, template)
	})

	r.Add("delete_agent_launch_template", func(ctx context.Context, p bridge.Params) (any, error) {
		workspaceID, err := bridge.Arg[string](p, "workspaceId")
		if err != nil {
			return nil, err
		}
		id, err := bridge.Arg[string](p, "id")
		if err != nil {
			return nil, err
		}
		return nil, deps.Store.DeleteLaunchTemplate(ctx, workspaceID, id)
	})

	// ---- races (TASK-012, TASK-013) -----------------------------------------------------------

	// Answers the contenders, and an error when one of them could not be started.
	r.Add("start_agent_race", func(ctx context.Context, p bridge.Params) (any, error) {
		if deps.Runner == nil {
			return nil, errNoRunner
		}
		request, err := bridge.Arg[RaceRequest](p, "request")
		if err != nil {
			return nil, err
		}
		return deps.Runner.StartRace(ctx, request)
	})

	// The last comparison made of a race; null when none was.
	r.Add("get_agent_race", func(ctx context.Context, p bridge.Params) (any, error) {
		if deps.Runner == nil {
			return nil, errNoRunner
		}
		groupID, err := bridge.Arg[string](p, "groupId")
		if err != nil {
			return nil, err
		}
		return deps.Runner.Race(ctx, groupID)
	})

	// Measures the contenders and waits for the judge.
	r.Add("compare_agent_race", func(ctx context.Context, p bridge.Params) (any, error) {
		if deps.Runner == nil {
			return nil, errNoRunner
		}
		groupID, err := bridge.Arg[string](p, "groupId")
		if err != nil {
			return nil, err
		}
		return deps.Runner.Compare(ctx, groupID)
	})

	// Discards every other contender's worktree and task; answers the one kept.
	r.Add("keep_agent_race_contender", func(ctx context.Context, p bridge.Params) (any, error) {
		if deps.Runner == nil {
			return nil, errNoRunner
		}
		taskID, err := bridge.Arg[string](p, "taskId")
		if err != nil {
			return nil, err
		}
		return deps.Runner.Keep(ctx, taskID)
	})

	// ---- teams (TASK-014, TASK-015) -----------------------------------------------------------

	// Starts a team from a task, or goes on with one that halted; the team outlives the call.
	// It is stopped like a turn: `stop_agent_task_run` on the task it was started from.
	r.Add("start_agent_team", func(ctx context.Context, p bridge.Params) (any, error) {
		if deps.Runner == nil {
			return nil, errNoRunner
		}
		request, err := bridge.Arg[TeamRequest](p, "request")
		if err != nil {
			return nil, err
		}
		return deps.Runner.StartTeam(ctx, request)
	})

	// The team's plan and where each part stands; null for a group that is not a team.
	r.Add("get_agent_team", func(ctx context.Context, p bridge.Params) (any, error) {
		if deps.Runner == nil {
			return nil, errNoRunner
		}
		groupID, err := bridge.Arg[string](p, "groupId")
		if err != nil {
			return nil, err
		}
		return deps.Runner.Team(ctx, groupID)
	})

	// Replaces the plan of a team that waits for it to be reviewed (TASK-018); answers the team.
	r.Add("save_agent_team_plan", func(ctx context.Context, p bridge.Params) (any, error) {
		if deps.Runner == nil {
			return nil, errNoRunner
		}
		groupID, err := bridge.Arg[string](p, "groupId")
		if err != nil {
			return nil, err
		}
		plan, err := bridge.Arg[Plan](p, "plan")
		if err != nil {
			return nil, err
		}
		return deps.Runner.SavePlan(ctx, groupID, plan)
	})

	// A task's work as one commit, of the files and under the message the person chose (TASK-025).
	r.Add("deliver_agent_task", func(ctx context.Context, p bridge.Params) (any, error) {
		if deps.Runner == nil {
			return nil, errNoRunner
		}
		taskID, err := bridge.Arg[string](p, "taskId")
		if err != nil {
			return nil, err
		}
		message, err := bridge.Arg[string](p, "message")
		if err != nil {
			return nil, err
		}
		paths, err := bridge.Arg[[]string](p, "paths")
		if err != nil {
			return nil, err
		}
		return deps.Runner.Deliver(ctx, taskID, message, paths)
	})

	r.Add("list_agent_task_runs", func(ctx context.Context, p bridge.Params) (any, error) {
		taskID, err := bridge.Arg[string](p, "taskId")
		if err != nil {
			return nil, err
		}
		return deps.Store.Runs(ctx, taskID)
	})
}
