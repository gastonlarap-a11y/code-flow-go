package app

import (
	"context"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
	"github.com/gastonlarap-a11y/code-flow/backend/workspaces"
)

// taskEngine runs a task's unattended turns on the AI layer (TASK-005): the engine fixes are
// routed to, because it is the one the person chose to let write.
type taskEngine struct{ ai ai.Operations }

func (e taskEngine) Turn(ctx context.Context, runID string, turn agenttasks.Turn) (agenttasks.Outcome, error) {
	outcome, err := e.ai.RunAgentTurn(ctx, runID, ai.AgentTurn{
		Prompt:       turn.Prompt,
		SystemPrompt: turn.SystemPrompt,
		WorkingDir:   turn.WorkDir,
		SessionID:    turn.SessionID,
		Provider:     turn.Provider,
		Model:        turn.Model,
		ReadOnly:     turn.ReadOnly,
		OutputSchema: turn.Schema,
	})
	answer := agenttasks.Outcome{
		Text: outcome.Text, SessionID: outcome.SessionID, Provider: outcome.Provider, Model: outcome.Model,
	}
	if usage := outcome.Usage; usage != nil {
		answer.BilledTokens, answer.CachedTokens, answer.CostUSD = &usage.BilledTokens, &usage.CachedTokens, &usage.CostUSD
	}
	return answer, err
}

func (e taskEngine) Stop(runID string) { e.ai.StopRun(runID) }

// taskWorkplace is where a task is worked on: the agents view's own worktrees, so one made for a
// task is listed, compared and merged there like any other (GIT-050).
type taskWorkplace struct {
	projects *workspaces.Store
	root     string
}

func (w taskWorkplace) ProjectPath(ctx context.Context, projectID string) (string, error) {
	project, err := w.projects.GetProject(ctx, projectID)
	if err != nil {
		return "", err
	}
	return project.LocalPath, nil
}

func (w taskWorkplace) Open(ctx context.Context, repo, name string) (string, string, error) {
	worktree, err := git.AddWorktree(ctx, repo, w.root, name, "")
	if err != nil {
		return "", "", err
	}
	return worktree.Path, worktree.Branch, nil
}

func (taskWorkplace) Commit(ctx context.Context, path, message string) (bool, error) {
	return git.CommitWorktree(ctx, path, message)
}
