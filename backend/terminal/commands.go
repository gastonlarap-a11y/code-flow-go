package terminal

import (
	"context"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
)

// Register adds the terminal commands: the four ported ones and the four the agents view added.
//
// They take a registry rather than building one, because a terminal outlives the command that
// opened it: the registry belongs to the application's lifetime, and its shutdown is what kills
// the shells.
//
// sources is where an agent console's MCP servers come from (AGT-018); nil turns that off.
func Register(r *bridge.Registry, registry *Registry, sources ContextSource) {
	r.Add("open_terminal", func(ctx context.Context, p bridge.Params) (any, error) {
		cwd, err := bridge.Arg[string](p, "cwd")
		if err != nil {
			return nil, err
		}
		return registry.Open(ctx, cwd)
	})

	r.Add("write_terminal", func(_ context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "id")
		if err != nil {
			return nil, err
		}
		data, err := bridge.Arg[string](p, "data")
		if err != nil {
			return nil, err
		}
		return nil, registry.Write(id, data)
	})

	// The parameters are (cols, rows) and stay in that order all the way down: named on the wire,
	// named at the call site, never positional in between.
	r.Add("resize_terminal", func(_ context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "id")
		if err != nil {
			return nil, err
		}
		cols, err := bridge.Arg[int](p, "cols")
		if err != nil {
			return nil, err
		}
		rows, err := bridge.Arg[int](p, "rows")
		if err != nil {
			return nil, err
		}
		return nil, registry.Resize(id, cols, rows)
	})

	// New since the port (AGT-006): a session opened to run something, with the shell integration
	// on request and the PTY sized from the start, so an agent's first screen is drawn at the
	// pane's real width instead of reflowing.
	r.Add("open_agent_terminal", func(ctx context.Context, p bridge.Params) (any, error) {
		cwd, err := bridge.Arg[string](p, "cwd")
		if err != nil {
			return nil, err
		}
		command, err := bridge.ArgOr(p, "command", "")
		if err != nil {
			return nil, err
		}
		integration, err := bridge.ArgOr(p, "shell_integration", false)
		if err != nil {
			return nil, err
		}
		cols, err := bridge.ArgOr(p, "cols", 0)
		if err != nil {
			return nil, err
		}
		rows, err := bridge.ArgOr(p, "rows", 0)
		if err != nil {
			return nil, err
		}
		repoContext, err := bridge.ArgOr(p, "repo_context", false)
		if err != nil {
			return nil, err
		}
		workspaceID, err := bridge.ArgOr(p, "workspace_id", "")
		if err != nil {
			return nil, err
		}
		// The workspace's agent the console works as (AGT-031); "" for none.
		agentID, err := bridge.ArgOr(p, "agent_id", "")
		if err != nil {
			return nil, err
		}
		// What the console's program is first told, "" for nothing (AGT-034). The renderer sends
		// it only for a command that reads a positional word as its prompt.
		task, err := bridge.ArgOr(p, "task", "")
		if err != nil {
			return nil, err
		}
		// The model and the effort chosen for this console (AGT-036); "" for the program's own.
		// With or without the workspace's context: they are the person's choice, not part of it.
		model, err := bridge.ArgOr(p, "model", "")
		if err != nil {
			return nil, err
		}
		effort, err := bridge.ArgOr(p, "effort", "")
		if err != nil {
			return nil, err
		}
		command = withEngine(registry.resumed(command, cwd), model, effort)

		var extras ConsoleExtras
		if repoContext && sources != nil && agentCLI(command) != "" {
			if command, extras, err = withContext(ctx, sources, command, cwd, workspaceID, agentID); err != nil {
				return nil, err
			}
		}
		return registry.OpenWith(ctx, Options{
			Cwd: cwd, Command: command, Task: task, Preamble: extras.openingFor(task), ShellIntegration: integration, Cols: cols, Rows: rows, Agent: true,
			Folders: extras.Folders, Protected: extras.Protected, Allow: extras.Allow,
		})
	})

	// New since the port (AGT-020): what open_agent_terminal would type with the context on, for
	// the launch dialog to show before anything is written.
	r.Add("plan_agent_command", func(ctx context.Context, p bridge.Params) (any, error) {
		cwd, err := bridge.Arg[string](p, "cwd")
		if err != nil {
			return nil, err
		}
		command, err := bridge.ArgOr(p, "command", "")
		if err != nil {
			return nil, err
		}
		workspaceID, err := bridge.ArgOr(p, "workspace_id", "")
		if err != nil {
			return nil, err
		}
		// As open_agent_terminal would be asked (AGT-036), so the preview is the line it types.
		model, err := bridge.ArgOr(p, "model", "")
		if err != nil {
			return nil, err
		}
		effort, err := bridge.ArgOr(p, "effort", "")
		if err != nil {
			return nil, err
		}
		command = withEngine(registry.resumed(command, cwd), model, effort)
		// Without the context the line is still the one typed: the command on its model and effort.
		// On for a caller that does not say — every one written before there was anything to preview
		// without it.
		repoContext, err := bridge.ArgOr(p, "repo_context", true)
		if err != nil {
			return nil, err
		}
		source := sources
		if !repoContext {
			source = nil
		}
		return previewContext(ctx, source, command, cwd, workspaceID, registry.protects(command))
	})

	// A pane saying it drew the batch starting at offset, or -1 when it unmounts (AGT-007).
	r.Add("terminal_ack", func(_ context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "id")
		if err != nil {
			return nil, err
		}
		offset, err := bridge.Arg[int](p, "offset")
		if err != nil {
			return nil, err
		}
		return nil, registry.Ack(id, int64(offset))
	})

	// The retained output a pane is rebuilt from after being unmounted (AGT-002).
	r.Add("terminal_snapshot", func(_ context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "id")
		if err != nil {
			return nil, err
		}
		return registry.Snapshot(id)
	})

	// Every running session, so a reloaded renderer can reconcile with what is still alive.
	r.Add("list_terminals", func(context.Context, bridge.Params) (any, error) {
		return registry.List(), nil
	})

	// Closing an id that is not there is a no-op, not an error.
	r.Add("close_terminal", func(_ context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "id")
		if err != nil {
			return nil, err
		}
		registry.Close(id)
		return nil, nil
	})
}
