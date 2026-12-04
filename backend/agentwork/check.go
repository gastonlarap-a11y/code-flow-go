package agentwork

import (
	"context"
	"errors"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
)

// ErrNoWorktree is returned when the branch a check names has no worktree to check.
var ErrNoWorktree = errors.New("that branch has no worktree")

// Verification is how the project's own command judged the worktree.
type Verification struct {
	Command string `json:"command"`
	Passed  bool   `json:"passed"`
	// Output is the end of what the command printed.
	Output string `json:"output"`
}

// Report is what a check found.
type Report struct {
	// Verification is nil when the project has no verification command.
	Verification *Verification `json:"verification"`
	Flags        []Flag        `json:"flags"`
}

// Deps is what a check needs from the rest of the app. Functions rather than the packages behind
// them: this package then knows neither the AI settings a project's command is kept in nor how a
// shell is run.
type Deps struct {
	// WorktreeRoot is where agent worktrees live (GIT-050).
	WorktreeRoot string
	// VerifyCommand is a project's verification command, "" when it has none (AI-062).
	VerifyCommand func(ctx context.Context, projectID string) string
	// Run runs a command in a directory and answers whether it exited zero, with the end of what
	// it printed.
	Run func(ctx context.Context, dir, command string) (passed bool, output string)
	// Changes and Worktrees default to the git package's; a test replaces them.
	Changes   func(ctx context.Context, worktree, target string) ([]git.FileDiff, error)
	Worktrees func(ctx context.Context, repo, root, against string) ([]git.Worktree, error)
}

// Check reads what the worktree of branch changed against target and runs the project's command in
// it. Nothing is written: no commit, no merge, and the command is the project owner's own.
func Check(ctx context.Context, deps Deps, repo, branch, target, projectID string) (Report, error) {
	list, changes := deps.Worktrees, deps.Changes
	if list == nil {
		list = git.ListWorktrees
	}
	if changes == nil {
		changes = git.WorktreeChanges
	}

	worktrees, err := list(ctx, repo, deps.WorktreeRoot, "")
	if err != nil {
		return Report{}, err
	}
	dir := ""
	for _, wt := range worktrees {
		// Only a worktree CodeFlow made: the command below is run there, and a branch name is not
		// reason enough to run it in the user's own checkout.
		if wt.Branch == branch && wt.Managed && !wt.Prunable {
			dir = wt.Path
			break
		}
	}
	if dir == "" {
		return Report{}, ErrNoWorktree
	}

	files, err := changes(ctx, dir, target)
	if err != nil {
		return Report{}, err
	}
	report := Report{Flags: Flags(files)}

	command := ""
	if projectID != "" && deps.VerifyCommand != nil {
		command = strings.TrimSpace(deps.VerifyCommand(ctx, projectID))
	}
	if command != "" && deps.Run != nil {
		passed, output := deps.Run(ctx, dir, command)
		report.Verification = &Verification{Command: command, Passed: passed, Output: output}
	}
	return report, nil
}

// Register adds `check_agent_work` (AGT-023). It has no 2.x original.
func Register(r *bridge.Registry, deps Deps) {
	r.Add("check_agent_work", func(ctx context.Context, p bridge.Params) (any, error) {
		repo, err := bridge.Arg[string](p, "repoPath")
		if err != nil {
			return nil, err
		}
		branch, err := bridge.Arg[string](p, "branch")
		if err != nil {
			return nil, err
		}
		target, err := bridge.Arg[string](p, "target")
		if err != nil {
			return nil, err
		}
		projectID, err := bridge.ArgOr(p, "projectId", "")
		if err != nil {
			return nil, err
		}
		return Check(ctx, deps, repo, branch, target, projectID)
	})
}
