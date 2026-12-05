package app

import (
	"context"
	"strings"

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
	// verifyCommand is a project's verification command, "" when it has none.
	verifyCommand func(ctx context.Context, projectID string) string
}

func (w taskWorkplace) ProjectPath(ctx context.Context, projectID string) (string, error) {
	project, err := w.projects.GetProject(ctx, projectID)
	if err != nil {
		return "", err
	}
	return project.LocalPath, nil
}

func (w taskWorkplace) Open(ctx context.Context, repo, name, from string) (path, branch, base string, err error) {
	worktree, err := git.AddWorktree(ctx, repo, w.root, name, from)
	if err != nil {
		return "", "", "", err
	}
	// A worktree just made stands on the commit it was made from.
	return worktree.Path, worktree.Branch, worktree.Head, nil
}

func (taskWorkplace) Fork(ctx context.Context, repo, name string) (string, error) {
	return git.ForkAgentBranch(ctx, repo, name)
}

// Merge goes through the merge that never touches a checkout (GIT-053): target is a team's
// integration branch, which nobody has checked out. The commit is the repository's own identity's.
func (w taskWorkplace) Merge(ctx context.Context, repo, branch, target string) ([]string, error) {
	outcome, err := git.MergeWorktree(ctx, repo, w.root, branch, target, nil, nil)
	if err != nil {
		return nil, err
	}
	if outcome.Status == git.MergeConflicts {
		return outcome.Conflicts, nil
	}
	return nil, nil
}

// MergeInto merges a team's integration branch into a part's own checkout, leaving what
// conflicts in the files for the part's agent (TASK-019).
func (taskWorkplace) MergeInto(ctx context.Context, path, target string) ([]string, error) {
	return git.MergeIntoWorktree(ctx, path, target)
}

func (taskWorkplace) Unresolved(_ context.Context, path string, files []string) []string {
	return git.ConflictMarkersIn(path, files)
}

// Abandon puts a part's checkout back at its last commit: the merge that was not settled is gone
// and the part's own work, which is committed, is not.
func (taskWorkplace) Abandon(ctx context.Context, path string) error {
	return git.AbortMerge(ctx, path)
}

// Verify runs the command the project's fixes are checked with (AI-062), the same way.
func (w taskWorkplace) Verify(ctx context.Context, projectID, dir string) (agenttasks.Check, bool) {
	command := strings.TrimSpace(w.verifyCommand(ctx, projectID))
	if command == "" {
		return agenttasks.Check{}, false
	}
	passed, output := ai.RunVerification(ctx, dir, command)
	return agenttasks.Check{Command: command, Passed: passed, Output: output}, true
}

// Changes is the diff a review step judges, cut to the budget every prompt's diff is (GIT-031).
func (taskWorkplace) Changes(ctx context.Context, dir, base string, budget int) (string, error) {
	files, err := git.ChangesSince(ctx, dir, base)
	if err != nil {
		return "", err
	}
	return git.RenderForPrompt(files, budget), nil
}

// Measure counts the files a checkout changed since base, and the lines added and removed.
func (taskWorkplace) Measure(ctx context.Context, dir, base string) (agenttasks.Size, error) {
	files, err := git.ChangesSince(ctx, dir, base)
	if err != nil {
		return agenttasks.Size{}, err
	}
	size := agenttasks.Size{Files: len(files)}
	for _, file := range files {
		for _, hunk := range file.Hunks {
			for _, line := range hunk.Lines {
				switch line.Origin {
				case "+":
					size.Added++
				case "-":
					size.Removed++
				}
			}
		}
	}
	return size, nil
}

// Discard removes a worktree with whatever it holds, and its agent branch (GIT-052): the losing
// side of a race is thrown away on the person's word.
func (w taskWorkplace) Discard(ctx context.Context, repo, path string) error {
	return git.RemoveWorktree(ctx, repo, w.root, path, true, true)
}

// Role is the workspace's enabled agent whose role is the one asked for, the first in its order.
func (w taskWorkplace) Role(ctx context.Context, workspaceID, role string) (agenttasks.Role, bool) {
	agents, err := w.projects.ListAgents(ctx, workspaceID)
	if err != nil {
		// A workspace whose agents cannot be read is one without its own: the built-in role does.
		return agenttasks.Role{}, false
	}
	for _, agent := range agents {
		if agent.Enabled && strings.EqualFold(strings.TrimSpace(agent.Role), role) && strings.TrimSpace(agent.Prompt) != "" {
			return agenttasks.Role{ID: role, Prompt: agent.Prompt, Provider: agent.Provider, Model: agent.Model}, true
		}
	}
	return agenttasks.Role{}, false
}

func (taskWorkplace) Commit(ctx context.Context, path, message string) (bool, error) {
	return git.CommitWorktree(ctx, path, message)
}
