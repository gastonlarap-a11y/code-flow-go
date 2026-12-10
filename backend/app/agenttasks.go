package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/codemap"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/protected"
	"github.com/gastonlarap-a11y/code-flow/backend/terminal"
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
		Effort:       turn.Effort,
		ReadOnly:     turn.ReadOnly,
		OutputSchema: turn.Schema,
		ExtraDirs:    turn.Folders,
		DenyCommands: turn.Protected,
		MCPConfig:    turn.MCPConfig,
		MCPServers:   turn.MCPServers,
		Shell:        turn.ReadShell,
		Allowed:      turn.Allowed,
		Auto:         turn.Auto,
		SkillsPlugin: turn.SkillsPlugin,
	})
	answer := agenttasks.Outcome{
		Text: outcome.Text, SessionID: outcome.SessionID, Provider: outcome.Provider, Model: outcome.Model,
		Effort: outcome.Effort,
	}
	if did := outcome.Activity; did != nil {
		answer.Seen = &agenttasks.Seen{Tools: did.Tools, Read: did.Read, Refused: make([]agenttasks.Refused, 0, len(did.Refused))}
		for _, refusal := range did.Refused {
			answer.Seen.Refused = append(answer.Seen.Refused, agenttasks.Refused{Tool: refusal.Tool, What: refusal.What, Outside: refusal.Outside})
		}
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
	// servers are the MCP servers an agent working in root is handed (TASK-037): the code map, then
	// the workspace's when one is named. Nil is a build without them.
	servers func(ctx context.Context, root, workspaceID string) ([]terminal.MCPServer, error)
	// skills stages a workspace's enabled skills as a plugin folder and answers it (TASK-046), ""
	// when it has none. Nil is a build without them.
	skills func(ctx context.Context, workspaceID string) (string, error)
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

// Pending counts what the worktree at path holds uncommitted — tracked files that differ from its
// last commit and files git does not know and does not ignore.
func (w taskWorkplace) Pending(ctx context.Context, path string) (int, error) {
	files, err := git.Uncommitted(ctx, path)
	if err != nil {
		return 0, fmt.Errorf("reading what %s holds uncommitted: %w", path, err)
	}
	return len(files), nil
}

// agentSeeds is the roster `seed_workspace_agents` gives a workspace (TASK-036), as the workspaces
// feature takes it: the task engine owns the roles, and neither package imports the other.
func agentSeeds() []workspaces.AgentSeed {
	suggested := agenttasks.SuggestedAgents()
	seeds := make([]workspaces.AgentSeed, 0, len(suggested))
	for _, agent := range suggested {
		seeds = append(seeds, workspaces.AgentSeed{Name: agent.Name, Role: agent.Role, Prompt: agent.Prompt, Effort: agent.Effort})
	}
	return seeds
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
			return agenttasks.Role{ID: role, Prompt: agent.Prompt, Provider: agent.Provider, Model: agent.Model, Effort: agent.Effort}, true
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
	grant, err := grantFolders(ctx, w.projects, workspaceID, dir, nil)
	if err != nil || len(grant.Dirs) == 0 {
		return "", nil
	}
	return grant.Note, grant.Dirs
}

// turnServerName is what an MCP server must be called for an unattended turn to be handed it:
// the name goes into the engine's allow list, a comma-separated command-line value.
var turnServerName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Tools writes the MCP configuration of one unattended turn (TASK-037) — the code map of the
// checkout at root and, for a turn that writes, the enabled MCP servers of the workspace repo is a
// project of: the servers a console of that workspace gets (AGT-018) — and answers it with what
// deletes the file again.
//
// A turn that only reads is handed the map alone: a workspace's servers may write somewhere — a
// ticket, a database — and "read-only" would no longer be true of the turn.
//
// The file is the turn's own and readable by this user alone: a server's `env` can hold its
// credentials. Nothing is an answer too, for the reasons Reach gives — a turn is never held up
// for its tools, and one without them works as every turn did before.
func (w taskWorkplace) Tools(ctx context.Context, repo, root string, readOnly bool) (agenttasks.Toolbox, func()) {
	none := func() {}
	if w.servers == nil {
		return agenttasks.Toolbox{}, none
	}
	workspaceID := ""
	if !readOnly {
		// A repository that is no project, or whose workspace cannot be read, still gets the map.
		if id, err := w.workspaceOf(ctx, repo); err == nil {
			workspaceID = id
		}
	}
	servers, err := w.servers(ctx, root, workspaceID)
	if err != nil && workspaceID != "" {
		// The workspace's servers could not be listed: the map does not depend on them.
		servers, err = w.servers(ctx, root, "")
	}
	if err != nil {
		return agenttasks.Toolbox{}, none
	}

	box := agenttasks.Toolbox{Servers: make([]string, 0, len(servers))}
	handed := make([]terminal.MCPServer, 0, len(servers))
	for _, server := range servers {
		if !turnServerName.MatchString(server.Name) {
			continue
		}
		handed = append(handed, server)
		box.Servers = append(box.Servers, server.Name)
		box.Map = box.Map || server.Name == codemap.MCPServerName
	}
	if len(handed) == 0 {
		return agenttasks.Toolbox{}, none
	}

	raw, err := terminal.ClaudeMCPConfig(handed)
	if err != nil {
		return agenttasks.Toolbox{}, none
	}
	path, remove, err := writeTurnFile(raw)
	if err != nil {
		return agenttasks.Toolbox{}, none
	}
	box.Config = path
	return box, remove
}

// writeTurnFile writes content to a file of its own in the temporary folder, readable by this user
// alone (`os.CreateTemp` makes it 0600), and answers its path and what removes it.
func writeTurnFile(content []byte) (string, func(), error) {
	file, err := os.CreateTemp("", "codeflow-turn-mcp-*.json")
	if err != nil {
		return "", nil, fmt.Errorf("creating the turn's MCP configuration: %w", err)
	}
	path := file.Name()
	remove := func() { _ = os.Remove(path) } // best effort: the OS clears its temp folder too
	if _, err := file.Write(content); err != nil {
		_ = file.Close() // the write error is the one worth reporting
		remove()
		return "", nil, fmt.Errorf("writing the turn's MCP configuration: %w", err)
	}
	if err := file.Close(); err != nil {
		remove()
		return "", nil, fmt.Errorf("writing the turn's MCP configuration: %w", err)
	}
	return path, remove, nil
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

// Allowed are the rules the workspace that repo is a project of allows its agents without asking
// (TASK-040). A list that cannot be read allows nothing: the turn is refused what it would have
// been allowed, which the person sees, rather than allowed something on a guess.
func (w taskWorkplace) Allowed(ctx context.Context, repo string) []string {
	workspaceID, err := w.workspaceOf(ctx, repo)
	if err != nil || workspaceID == "" {
		return nil
	}
	text, err := w.projects.GetWorkspacePrompt(ctx, workspaceID, workspaces.AgentAllowedKind)
	if err != nil {
		return nil
	}
	// The lines left out are Settings' to say, where the person writes them; a turn runs on the rest.
	rules, _ := protected.Allowed(text)
	return rules
}

// Auto reports whether the workspace that repo is a project of leaves what it neither allowed nor
// protected to the engine's classifier (TASK-044) — which it does unless the person chose
// otherwise. A choice that cannot be read is read as the stricter one: a turn refused what it
// would have run is seen and repeated, and one that ran what the person had held it from is not.
func (w taskWorkplace) Auto(ctx context.Context, repo string) bool {
	workspaceID, err := w.workspaceOf(ctx, repo)
	if err != nil {
		return false
	}
	if workspaceID == "" {
		return true // a repository of no workspace has nobody's choice to read
	}
	text, err := w.projects.GetWorkspacePrompt(ctx, workspaceID, workspaces.AgentPermissionsKind)
	if err != nil {
		return false
	}
	return protected.Mode(text) == protected.ModeAuto
}

// Skills stages the enabled skills of the workspace that repo is a project of and answers their
// folder (TASK-046).
//
// Nothing is an answer too, as for Reach: a turn is never held up for its skills, and one that
// runs without them does the work the way it would have before there were any.
func (w taskWorkplace) Skills(ctx context.Context, repo string) string {
	if w.skills == nil {
		return ""
	}
	workspaceID, err := w.workspaceOf(ctx, repo)
	if err != nil || workspaceID == "" {
		return ""
	}
	dir, err := w.skills(ctx, workspaceID)
	if err != nil {
		return ""
	}
	return dir
}

// Restore puts the worktree at path back to its last commit (TASK-039).
func (w taskWorkplace) Restore(ctx context.Context, path string) error {
	return git.RestoreClean(ctx, path)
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
			return agenttasks.Role{
				ID: agent.Role, Prompt: strings.TrimSpace(agent.Prompt),
				Provider: agent.Provider, Model: agent.Model, Effort: agent.Effort,
			}, true
		}
	}
	return agenttasks.Role{}, false
}
