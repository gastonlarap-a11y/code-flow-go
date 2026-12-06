package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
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
		ExtraDirs:    turn.Folders,
		DenyCommands: turn.Protected,
	})
	answer := agenttasks.Outcome{
		Text: outcome.Text, SessionID: outcome.SessionID, Provider: outcome.Provider, Model: outcome.Model,
	}
	if did := outcome.Activity; did != nil {
		answer.Seen = &agenttasks.Seen{Tools: did.Tools, Read: did.Read}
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

// Reach is the context folders of the workspace that repo is a project of, for a turn working in
// dir (AGT-028) — the same folders and the same note a console of that workspace gets.
//
// Nothing is an answer too: a repository that is no project, or folders that cannot be read, leave
// the turn with what it had. A turn is never held up for its context folders.
func (w taskWorkplace) Reach(ctx context.Context, repo, dir string) (string, []extradirs.Dir) {
	workspaceID, err := w.workspaceOf(ctx, repo)
	if err != nil || workspaceID == "" {
		return "", nil
	}
	grant, err := grantFolders(ctx, w.projects, workspaceID, dir)
	if err != nil || len(grant.Dirs) == 0 {
		return "", nil
	}
	return grant.Note, grant.Dirs
}

// Instructions is the `agent_instructions` of the workspace that repo is a project of (AGT-019),
// the text a console of that workspace is launched with (TASK-021).
//
// Nothing is an answer too, for the reasons Reach gives: a turn is never held up for them.
func (w taskWorkplace) Instructions(ctx context.Context, repo string) string {
	workspaceID, err := w.workspaceOf(ctx, repo)
	if err != nil || workspaceID == "" {
		return ""
	}
	text, err := w.projects.GetWorkspacePrompt(ctx, workspaceID, workspaces.AgentInstructionsKind)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(text)
}

// Protected are the protected commands of the workspace that repo is a project of (AGT-030).
//
// None is an answer too, as for Reach — with one difference worth saying: a list that cannot be
// read protects nothing for that turn. The turn is not held up for it, because the list is a
// first line and not the wall (see the protected package).
func (w taskWorkplace) Protected(ctx context.Context, repo string) []string {
	workspaceID, err := w.workspaceOf(ctx, repo)
	if err != nil || workspaceID == "" {
		return nil
	}
	patterns, err := protectedCommands(ctx, w.projects, workspaceID)
	if err != nil {
		return nil
	}
	return patterns
}

// workspaceOf is the workspace repo is a project of, "" when it is a project of none.
func (w taskWorkplace) workspaceOf(ctx context.Context, repo string) (string, error) {
	projects, err := w.projects.ListAllProjects(ctx)
	if err != nil {
		return "", err
	}
	for _, project := range projects {
		if filepath.Clean(project.LocalPath) == filepath.Clean(repo) {
			return project.WorkspaceID, nil
		}
	}
	return "", nil
}

// The reasons a pipeline's step may not update a folder (TASK-020), in words for the person: they
// are the note the halted pipeline shows.
var (
	errNotAContextFolder    = errors.New("it is not one of this workspace's context folders, or it is switched off")
	errContextFolderIsFixed = errors.New("agents may not change this context folder: allow it in Settings → Agent consoles")
	errContextFolderNotGit  = errors.New("it is not a git repository, so what an agent changes there could not be told apart or undone")
)

// ContextFolder answers what folder holds uncommitted, once it is known to be a folder a step of
// a task in repo may update: an enabled, writable context folder of repo's workspace that is a
// git repository. The folder is asked about as it is registered — nothing is resolved or guessed.
func (w taskWorkplace) ContextFolder(ctx context.Context, repo, folder string) ([]agenttasks.FolderFile, error) {
	workspaceID, err := w.workspaceOf(ctx, repo)
	if err != nil {
		return nil, fmt.Errorf("reading the workspace's projects: %w", err)
	}
	folders, err := w.projects.ListContextFolders(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("reading the workspace's context folders: %w", err)
	}
	registered := slices.IndexFunc(folders, func(f workspaces.ContextFolder) bool {
		return f.Enabled && filepath.Clean(f.Path) == filepath.Clean(folder)
	})
	switch {
	case workspaceID == "" || registered < 0:
		return nil, errNotAContextFolder
	case !folders[registered].Writable:
		return nil, errContextFolderIsFixed
	case !git.IsRepo(ctx, folder):
		return nil, errContextFolderNotGit
	}

	uncommitted, err := git.Uncommitted(ctx, folder)
	if err != nil {
		return nil, fmt.Errorf("reading what is uncommitted there: %w", err)
	}
	files := make([]agenttasks.FolderFile, 0, len(uncommitted))
	for _, file := range uncommitted {
		files = append(files, agenttasks.FolderFile{Path: file.Path, Added: file.Added, Removed: file.Removed})
	}
	return files, nil
}

func (taskWorkplace) Commit(ctx context.Context, path, message string) (bool, error) {
	return git.CommitWorktree(ctx, path, message)
}

// Squash hands a task's work over as one commit (TASK-025).
func (taskWorkplace) Squash(ctx context.Context, path, base, message string, paths []string) error {
	_, err := git.SquashOnto(ctx, path, base, message, paths)
	return err
}

// Agent is one of the workspace's agents, by its id, as a role a turn works as (TASK-026).
//
// Unlike Role, an agent with no prompt still counts: the person chose it, and its engine and model
// are a choice too.
func (w taskWorkplace) Agent(ctx context.Context, workspaceID, id string) (agenttasks.Role, bool) {
	agents, err := w.projects.ListAgents(ctx, workspaceID)
	if err != nil {
		return agenttasks.Role{}, false
	}
	for _, agent := range agents {
		if agent.ID == id && agent.Enabled {
			return agenttasks.Role{ID: agent.Role, Prompt: strings.TrimSpace(agent.Prompt), Provider: agent.Provider, Model: agent.Model}, true
		}
	}
	return agenttasks.Role{}, false
}
