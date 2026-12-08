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
	// Review has the AI review what a worktree changed over a target and answers the review's
	// markdown (AGT-025). Its errors arrive ready for the renderer, sentinel first.
	Review func(ctx context.Context, work Work) (string, error)
}

// Work names one worktree's changes for a review.
type Work struct {
	ProjectID string
	// RunID is the id the run streams under and is stopped by.
	RunID  string
	Branch string
	Target string
	// Worktree is the branch's checkout, resolved here and never taken from the caller.
	Worktree string
	// StoryURL is the user story the person attached; blank for none (STORY-004).
	StoryURL string
}

// worktreeOf finds the checkout of an agent's branch.
//
// Only a worktree CodeFlow made: a command is run there and an engine is pointed at it, and a
// branch name is not reason enough to do either in the user's own checkout.
func worktreeOf(ctx context.Context, deps Deps, repo, branch string) (string, error) {
	list := deps.Worktrees
	if list == nil {
		list = git.ListWorktrees
	}
	worktrees, err := list(ctx, repo, deps.WorktreeRoot, "")
	if err != nil {
		return "", err
	}
	for _, wt := range worktrees {
		if wt.Branch == branch && wt.Managed && !wt.Prunable {
			return wt.Path, nil
		}
	}
	return "", ErrNoWorktree
}

// Review has the AI review the worktree of branch over target (AGT-025).
func Review(ctx context.Context, deps Deps, repo string, work Work) (string, error) {
	dir, err := worktreeOf(ctx, deps, repo, work.Branch)
	if err != nil {
		return "", err
	}
	work.Worktree = dir
	return deps.Review(ctx, work)
}

// changesAgainst is what the worktree at dir changed against target: a local branch, as a console's
// dialog names it, or the commit the worktree was made from, which is what a task with no console
// knows (TASK-024). The branch is tried first; its refusal is the one answered when target is
// neither.
func changesAgainst(ctx context.Context, dir, target string) ([]git.FileDiff, error) {
	files, err := git.WorktreeChanges(ctx, dir, target)
	if err == nil {
		return files, nil
	}
	if since, sinceErr := git.ChangesSince(ctx, dir, target); sinceErr == nil {
		return since, nil
	}
	return nil, err
}

// Check reads what the worktree of branch changed against target and runs the project's command in
// it. Nothing is written: no commit, no merge, and the command is the project owner's own.
func Check(ctx context.Context, deps Deps, repo, branch, target, projectID string) (Report, error) {
	changes := deps.Changes
	if changes == nil {
		changes = changesAgainst
	}

	dir, err := worktreeOf(ctx, deps, repo, branch)
	if err != nil {
		return Report{}, err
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

// RegisterReview adds `review_agent_work` (AGT-025). Apart from Register because it needs the
// stores a review reads its methodology from, which a build without a database does not have.
func RegisterReview(r *bridge.Registry, deps Deps) {
	r.Add("review_agent_work", func(ctx context.Context, p bridge.Params) (any, error) {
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
		projectID, err := bridge.Arg[string](p, "projectId")
		if err != nil {
			return nil, err
		}
		runID, err := bridge.Arg[string](p, "runId")
		if err != nil {
			return nil, err
		}
		storyURL, err := bridge.ArgOr(p, "storyUrl", "")
		if err != nil {
			return nil, err
		}
		// Unwrapped: a refusal carries its sentinel at position 0.
		return Review(ctx, deps, repo, Work{
			ProjectID: projectID, RunID: runID, Branch: branch, Target: target, StoryURL: storyURL,
		})
	})
}
