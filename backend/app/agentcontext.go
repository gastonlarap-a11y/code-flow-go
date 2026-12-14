package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/gastonlarap-a11y/coraflow/backend/codemap"
	"github.com/gastonlarap-a11y/coraflow/backend/git"
	"github.com/gastonlarap-a11y/coraflow/backend/platform"
	"github.com/gastonlarap-a11y/coraflow/backend/shared/extradirs"
	"github.com/gastonlarap-a11y/coraflow/backend/shared/protected"
	"github.com/gastonlarap-a11y/coraflow/backend/terminal"
	"github.com/gastonlarap-a11y/coraflow/backend/workspaces"
)

// agentContext is what an agent console is handed to ask about its repository (AGT-018): this
// binary as the code map's MCP server for the console's folder, then the workspace's enabled MCP
// servers. It lives in composition because it joins three features that do not know each other.
type agentContext struct {
	executable string // "" when this binary's path is unknown: no code map then
	store      *workspaces.Store
	paths      platform.Paths
}

func (a agentContext) Servers(ctx context.Context, root, workspaceID string) ([]terminal.MCPServer, error) {
	servers := make([]terminal.MCPServer, 0, 4)
	if a.executable != "" {
		servers = append(servers, terminal.MCPServer{
			Name:    codemap.MCPServerName,
			Command: a.executable,
			Args:    []string{codemap.MCPCommand, "--root", root},
		})
	}
	if a.store == nil || workspaceID == "" {
		return servers, nil
	}
	mcps, err := a.store.ListMCPs(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("listing the workspace's MCP servers: %w", err)
	}
	for _, mcp := range mcps {
		// The code map keeps its name: a workspace server called the same would replace it unseen.
		if !mcp.Enabled || mcp.Name == codemap.MCPServerName {
			continue
		}
		servers = append(servers, terminal.MCPServer{
			Name:    mcp.Name,
			Command: mcp.Command,
			Args:    workspaces.SplitArgs(mcp.Args),
			Env:     workspaces.ParseEnvLines(mcp.Env),
		})
	}
	return servers, nil
}

// ConfigPath is one file per console folder, overwritten on each launch: a folder's servers are
// the same whichever console opens it, and a file a user can open when a server misbehaves.
func (a agentContext) ConfigPath(root string) string {
	return filepath.Join(a.paths.Base(), "agents", "mcp-"+shortHash(root)+".json")
}

// Instructions are the workspace's `agent_instructions` (AGT-019).
func (a agentContext) Instructions(ctx context.Context, workspaceID string) (string, error) {
	if a.store == nil || workspaceID == "" {
		return "", nil
	}
	text, err := a.store.GetWorkspacePrompt(ctx, workspaceID, workspaces.AgentInstructionsKind)
	if err != nil {
		return "", fmt.Errorf("reading the workspace's agent instructions: %w", err)
	}
	return strings.TrimSpace(text), nil
}

// AgentPrompt is the prompt of one of the workspace's enabled agents (AGT-031).
func (a agentContext) AgentPrompt(ctx context.Context, workspaceID, agentID string) (string, error) {
	if a.store == nil || workspaceID == "" || agentID == "" {
		return "", nil
	}
	agents, err := a.store.ListAgents(ctx, workspaceID)
	if err != nil {
		return "", fmt.Errorf("listing the workspace's agents: %w", err)
	}
	for _, agent := range agents {
		if agent.ID == agentID && agent.Enabled {
			return strings.TrimSpace(agent.Prompt), nil
		}
	}
	return "", nil
}

// InstructionsPath is per console folder, like the MCP file and for the same reasons.
func (a agentContext) InstructionsPath(root string) string {
	return filepath.Join(a.paths.Base(), "agents", "instructions-"+shortHash(root))
}

// WorktreeBase is the branch the agent worktree at root was made from (AGT-041).
func (a agentContext) WorktreeBase(ctx context.Context, root string) string {
	return git.WorktreeBase(ctx, root)
}

// Skills hands the workspace's enabled skills to a console (AGT-019).
//
// Claude is granted a staging folder of its own with `--add-dir`, which loads the `.claude/skills`
// inside it: nothing is written into the repository. Codex reads skills only from `.agents/skills`
// between its working directory and the repository root, so they are copied there and kept out of
// `git status` through the repository's own `info/exclude`.
func (a agentContext) Skills(ctx context.Context, root, workspaceID, cli string) (string, error) {
	if a.store == nil || workspaceID == "" {
		return "", nil
	}
	skills, err := a.store.ListSkills(ctx, workspaceID)
	if err != nil {
		return "", fmt.Errorf("listing the workspace's skills: %w", err)
	}
	switch cli {
	case "claude":
		return a.stageForClaude(workspaceID, skills)
	// Antigravity finds a workspace's skills where Codex does — measured with agy 1.5.25
	// (2026-12-07): asked in a folder with `.agents/skills/<name>/SKILL.md`, it named the skill
	// and its description.
	case "codex", "agy":
		return "", a.syncForCodex(ctx, root, workspaceID, skills)
	}
	return "", nil
}

// EnabledSkills names the workspace's enabled skills, for the launch dialog's preview.
func (a agentContext) EnabledSkills(ctx context.Context, workspaceID string) ([]string, error) {
	names := make([]string, 0, 4)
	if a.store == nil || workspaceID == "" {
		return names, nil
	}
	skills, err := a.store.ListSkills(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("listing the workspace's skills: %w", err)
	}
	for _, skill := range skills {
		if skill.Enabled {
			names = append(names, skill.SkillName)
		}
	}
	return names, nil
}

// Folders are the workspace's enabled context folders for a console in root (AGT-028), then the
// console's own (AGT-044).
//
// The grant also carries the workspace's protected commands (AGT-030): with the folders, they are
// what the workspace holds a console to.
func (a agentContext) Folders(ctx context.Context, root, workspaceID string, own []extradirs.Dir) (terminal.FolderGrant, error) {
	grant, err := grantFolders(ctx, a.store, workspaceID, root, own)
	if err != nil {
		return terminal.FolderGrant{}, err
	}
	if grant.Protected, err = protectedCommands(ctx, a.store, workspaceID); err != nil {
		return terminal.FolderGrant{}, err
	}
	return grant, nil
}

// protectedCommands are the commands a workspace's agents may not run on their own (AGT-030), as
// the patterns the person listed. Never nil.
func protectedCommands(ctx context.Context, store *workspaces.Store, workspaceID string) ([]string, error) {
	if store == nil || workspaceID == "" {
		return []string{}, nil
	}
	text, err := store.GetWorkspacePrompt(ctx, workspaceID, workspaces.ProtectedCommandsKind)
	if err != nil {
		return nil, fmt.Errorf("reading the workspace's protected commands: %w", err)
	}
	return protected.Parse(text), nil
}

// grantFolders sorts a workspace's enabled context folders into the ones an agent working in
// root can be handed and the ones it cannot, and writes the note on the first.
//
// One function for a console and for an unattended turn, so both are handed the same folders and
// told the same thing. It reads the disk and writes nothing.
//
// own are the folders of a console itself (AGT-044), after the workspace's and under the same
// rules: one that is gone or already reached is left out and said so, one the workspace already
// hands over stays as the workspace has it, and one no agent may be handed — the home, a folder of
// credentials — is refused, with the reason a context folder is refused for.
func grantFolders(ctx context.Context, store *workspaces.Store, workspaceID, root string, own []extradirs.Dir) (terminal.FolderGrant, error) {
	grant := terminal.FolderGrant{Dirs: []extradirs.Dir{}, Skipped: []terminal.SkippedFolder{}}
	folders := make([]workspaces.ContextFolder, 0, len(own))
	if store != nil && workspaceID != "" {
		listed, err := store.ListContextFolders(ctx, workspaceID)
		if err != nil {
			return terminal.FolderGrant{}, fmt.Errorf("listing the workspace's context folders: %w", err)
		}
		folders = append(folders, listed...)
	}
	theirs, err := ownContextFolders(own, folders)
	if err != nil {
		return terminal.FolderGrant{}, err
	}
	folders = append(folders, theirs...)

	root = filepath.Clean(root)
	told := make([]workspaces.ContextFolder, 0, len(folders))
	for _, folder := range folders {
		if !folder.Enabled {
			continue
		}
		info, statErr := os.Stat(folder.Path)
		switch {
		case statErr != nil || !info.IsDir():
			grant.Skipped = append(grant.Skipped, terminal.SkippedFolder{Path: folder.Path, Reason: "missing"})
		case folder.Path == root || strings.HasPrefix(folder.Path, root+string(filepath.Separator)):
			// The agent's own folder, or one inside it: it is reached already.
			grant.Skipped = append(grant.Skipped, terminal.SkippedFolder{Path: folder.Path, Reason: "inside"})
		default:
			grant.Dirs = append(grant.Dirs, extradirs.Dir{Path: folder.Path, Writable: folder.AgentsMayWrite()})
			told = append(told, folder)
		}
	}
	grant.Note = workspaces.ContextNote(told)
	return grant, nil
}

// ownFolderPurpose is what an agent is told a folder of its console's own is for: the person gave
// no line for it, only the folder.
const ownFolderPurpose = "added for this console"

// ownContextFolders are a console's own folders as context folders, less the ones held already.
//
// A folder that no longer exists is kept — grantFolders leaves it out and says so, as it does for
// one of the workspace's — but any other reason a folder cannot be a context folder is an error:
// the person chose it for this console and should hear why it is not handed over.
func ownContextFolders(own []extradirs.Dir, held []workspaces.ContextFolder) ([]workspaces.ContextFolder, error) {
	if len(own) == 0 {
		return nil, nil
	}
	// Unknown home: the checks that need it are skipped, as CleanContextFolder says.
	home, _ := os.UserHomeDir() //nolint:errcheck // "" is the documented fallback
	seen := make(map[string]bool, len(held)+len(own))
	for _, folder := range held {
		seen[folder.Path] = true
	}
	theirs := make([]workspaces.ContextFolder, 0, len(own))
	for _, folder := range own {
		path := filepath.Clean(strings.TrimSpace(folder.Path))
		if clean, err := workspaces.CleanContextFolder(folder.Path, home); err == nil {
			path = clean
		} else if !errors.Is(err, workspaces.ErrContextFolderPath) || !filepath.IsAbs(path) {
			return nil, fmt.Errorf("%s: %w", folder.Path, err)
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		theirs = append(theirs, workspaces.ContextFolder{Path: path, Purpose: ownFolderPurpose, Writable: folder.Writable, Enabled: true})
	}
	return theirs, nil
}

// SkillsPath is one plugin folder per workspace for its consoles: its skills are the same
// whichever console launches them. Apart from an unattended turn's (SkillsPluginPath), whose skills
// are staged without what they approve for themselves.
func (a agentContext) SkillsPath(workspaceID string) string {
	return filepath.Join(a.paths.Base(), "agents", "skills-console-"+shortHash(workspaceID))
}

// legacySkillsPath is where a console's skills were staged until 3.49.0, as a folder granted with
// `--add-dir`. No console outlives the app, so nothing reads it once this version runs.
func (a agentContext) legacySkillsPath(workspaceID string) string {
	return filepath.Join(a.paths.Base(), "agents", "skills-"+shortHash(workspaceID))
}

// stageForClaude rebuilds the workspace's plugin folder for its consoles from the enabled skills,
// answering the folder to hand over, or "" when none is enabled (AGT-045).
//
// A plugin and not a folder of `.claude/skills`: Claude Code asks about a folder granted with
// `--add-dir` on every start, and loads a plugin folder without asking. Each skill keeps what it
// approves for itself — the person is at the console — which an unattended turn's does not.
//
// Built aside and then swapped in, so a console already running on the old folder loses it for the
// time of one rename rather than for the whole copy.
func (a agentContext) stageForClaude(workspaceID string, skills []workspaces.Skill) (string, error) {
	// Best effort: a folder left behind costs disk, never the console.
	_ = os.RemoveAll(a.legacySkillsPath(workspaceID))
	dest := a.SkillsPath(workspaceID)
	enabled := make([]string, 0, len(skills))
	for _, skill := range skills {
		if skill.Enabled {
			enabled = append(enabled, skill.SkillName)
		}
	}
	if len(enabled) == 0 {
		if err := os.RemoveAll(dest); err != nil {
			return "", fmt.Errorf("clearing the staged skills: %w", err)
		}
		return "", nil
	}

	staging := dest + ".new-" + uuid.NewString()[:8]
	if err := a.buildSkillsPlugin(workspaceID, enabled, staging, true); err != nil {
		_ = os.RemoveAll(staging) // best effort: the build error is the one to report
		return "", err
	}
	if err := os.RemoveAll(dest); err != nil {
		_ = os.RemoveAll(staging) // best effort, as above
		return "", fmt.Errorf("replacing the staged skills: %w", err)
	}
	if err := os.Rename(staging, dest); err != nil {
		_ = os.RemoveAll(staging) // best effort, as above
		// Another console of this workspace swapped its own copy in between: the same skills.
		if _, statErr := os.Stat(dest); statErr == nil {
			return dest, nil
		}
		return "", fmt.Errorf("installing the staged skills: %w", err)
	}
	return dest, nil
}

// syncForCodex copies the enabled skills into `<root>/.agents/skills` and removes disabled ones,
// with WS-006's two guards: it only ever touches a folder named after one of the workspace's skill
// rows, and never one the repository tracks — that is the project's own skill, not CoraFlow's.
func (a agentContext) syncForCodex(ctx context.Context, root, workspaceID string, skills []workspaces.Skill) error {
	repo := git.NewRunner(root)
	exclude, anchor := excludeFile(ctx, repo), excludeAnchor(ctx, repo)

	for _, skill := range skills {
		rel := path.Join(".agents", "skills", skill.SkillName)
		tracked, err := repo.Run(ctx, "ls-files", "--", rel)
		if err != nil {
			return fmt.Errorf("checking whether %s is tracked: %w", rel, err)
		}
		if strings.TrimSpace(tracked.Stdout) != "" {
			continue
		}
		dest := filepath.Join(root, filepath.FromSlash(rel))
		if !skill.Enabled {
			if err := os.RemoveAll(dest); err != nil {
				return fmt.Errorf("removing the disabled skill %s: %w", skill.SkillName, err)
			}
			continue
		}
		if err := workspaces.CopySkill(a.paths, workspaceID, skill.SkillName, dest); err != nil {
			return fmt.Errorf("copying the skill %s: %w", skill.SkillName, err)
		}
		if exclude != "" {
			if err := ensureLine(exclude, anchor+rel+"/"); err != nil {
				return err
			}
		}
	}
	return nil
}

// AntigravityPlugin writes the plugin that hands servers to an Antigravity console in root
// (AGT-018): `.agents/plugins/codeflow/` with its manifest and its servers, kept out of `git
// status` through the repository's `info/exclude`, and rewritten at every launch so it says what
// the workspace holds now.
//
// It is the folder's, not the console's: every Antigravity console opened there loads it. It is
// never written over something that is not CoraFlow's — a folder of that name the repository
// tracks, one whose manifest CoraFlow did not write, or a path through a link or a file — and that
// is answered as blocked instead, with nothing handed. The code map's tools are allowed without
// asking; the workspace's servers ask as any other server would.
func (a agentContext) AntigravityPlugin(ctx context.Context, root string, servers []terminal.MCPServer, write bool) ([]string, string, error) {
	if len(servers) == 0 {
		return []string{}, "", nil
	}
	if blocked, err := pluginBlocked(ctx, root); err != nil || blocked {
		return []string{}, terminal.AgyPluginDir, err
	}
	allow := make([]string, 0, 2)
	for _, server := range servers {
		if server.Name == codemap.MCPServerName {
			allow = append(allow, terminal.AgyServerRules(server.Name)...)
		}
	}
	if !write {
		return allow, "", nil
	}

	manifest, config, err := terminal.AgyPluginFiles(servers)
	if err != nil {
		return nil, "", err
	}
	folder, err := os.OpenRoot(root)
	if err != nil {
		return nil, "", fmt.Errorf("opening the console's folder: %w", err)
	}
	defer func() { _ = folder.Close() }()
	dir := filepath.FromSlash(terminal.AgyPluginDir)
	if err := folder.MkdirAll(dir, platform.DirPerm); err != nil {
		return nil, "", fmt.Errorf("creating %s: %w", terminal.AgyPluginDir, err)
	}
	// The exclusion first: a plugin that briefly shows in `git status` is a file someone commits.
	repo := git.NewRunner(root)
	if exclude := excludeFile(ctx, repo); exclude != "" {
		if err := ensureLine(exclude, excludeAnchor(ctx, repo)+terminal.AgyPluginDir+"/"); err != nil {
			return nil, "", err
		}
	}
	// The manifest before the servers: it is what says the folder is CoraFlow's, so a launch that
	// fails between the two leaves a folder the next one still takes for its own.
	files := []struct {
		name    string
		content []byte
	}{{"plugin.json", manifest}, {"mcp_config.json", config}}
	for _, file := range files {
		if err := folder.WriteFile(filepath.Join(dir, file.name), file.content, platform.FilePerm); err != nil {
			return nil, "", fmt.Errorf("writing %s/%s: %w", terminal.AgyPluginDir, file.name, err)
		}
	}
	// agy loads every plugin in the folder: the one from before the rename would hand the console
	// a second code map, on a binary that is no longer there.
	if err := removeLegacyPlugin(ctx, root, folder); err != nil {
		return nil, "", err
	}
	return allow, "", nil
}

// removeLegacyPlugin removes the plugin folder written before 4.0.0 renamed the app
// (terminal.LegacyAgyPluginDir), and only when it is the app's own: plain folders all the way down,
// the manifest the old version wrote, nothing in it the repository tracks. Anything else is left.
func removeLegacyPlugin(ctx context.Context, root string, folder *os.Root) error {
	parts := strings.Split(terminal.LegacyAgyPluginDir, "/")
	for i := range parts {
		info, err := folder.Lstat(filepath.Join(parts[:i+1]...))
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading %s: %w", terminal.LegacyAgyPluginDir, err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
	}
	dir := filepath.FromSlash(terminal.LegacyAgyPluginDir)
	manifest, err := folder.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil || !terminal.IsLegacyPlugin(manifest) {
		return nil //nolint:nilerr // no manifest of the old version's: not the app's to remove
	}
	tracked, err := git.NewRunner(root).Run(ctx, "ls-files", "--", terminal.LegacyAgyPluginDir)
	if err != nil {
		return fmt.Errorf("checking whether %s is tracked: %w", terminal.LegacyAgyPluginDir, err)
	}
	if !tracked.Failed() && strings.TrimSpace(tracked.Stdout) != "" {
		return nil
	}
	if err := folder.RemoveAll(dir); err != nil {
		return fmt.Errorf("removing %s: %w", terminal.LegacyAgyPluginDir, err)
	}
	return nil
}

// pluginBlocked reports whether CoraFlow's plugin folder in root is taken by something that is not
// CoraFlow's: anything along its path that is not a plain folder (a link could lead out of root),
// a manifest it did not write, a folder that holds something without its manifest, or files the
// repository tracks.
//
// A folder with nothing in it is nobody's. It is what a launch leaves when it fails after making
// the folder and before writing the manifest, and taking it for another's would keep every later
// console in that folder from its servers.
func pluginBlocked(ctx context.Context, root string) (bool, error) {
	parts := strings.Split(terminal.AgyPluginDir, "/")
	for i := range parts {
		info, err := os.Lstat(filepath.Join(root, filepath.Join(parts[:i+1]...)))
		if os.IsNotExist(err) {
			return false, nil // nothing there yet: CoraFlow's to make
		}
		if err != nil {
			return false, fmt.Errorf("reading %s: %w", terminal.AgyPluginDir, err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return true, nil
		}
	}
	dir := filepath.Join(root, filepath.FromSlash(terminal.AgyPluginDir))
	manifest, err := os.ReadFile(filepath.Join(dir, "plugin.json")) //nolint:gosec // the path is checked above, link by link
	switch {
	case os.IsNotExist(err):
		entries, err := os.ReadDir(dir)
		if err != nil {
			return false, fmt.Errorf("reading %s: %w", terminal.AgyPluginDir, err)
		}
		if len(entries) > 0 {
			return true, nil
		}
	case err != nil:
		return false, fmt.Errorf("reading %s/plugin.json: %w", terminal.AgyPluginDir, err)
	case !terminal.IsCoraFlowPlugin(manifest):
		return true, nil
	}
	// Outside a repository nothing is tracked; ls-files then fails, and that is not a refusal.
	tracked, err := git.NewRunner(root).Run(ctx, "ls-files", "--", terminal.AgyPluginDir)
	if err != nil {
		return false, fmt.Errorf("checking whether %s is tracked: %w", terminal.AgyPluginDir, err)
	}
	return !tracked.Failed() && strings.TrimSpace(tracked.Stdout) != "", nil
}

// excludeFile is the repository's `info/exclude` — the shared one from a worktree, which is what
// `--git-path` resolves to — or "" outside a repository.
func excludeFile(ctx context.Context, repo git.Runner) string {
	result, err := repo.Run(ctx, "rev-parse", "--git-path", "info/exclude")
	if err != nil || result.Failed() {
		return ""
	}
	file := strings.TrimSpace(result.Stdout)
	if file == "" {
		return ""
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(repo.Repo(), file)
	}
	return file
}

// excludeAnchor is what an `info/exclude` line for a path under the runner's folder starts with.
//
// Git reads that file from the checkout's top, so a console's folder below the top is named from
// there (`/services/api/`): anchored at the top alone, the line would match nothing and what
// CoraFlow wrote would show in `git status`. At the top, and outside a repository, it is `/`.
func excludeAnchor(ctx context.Context, repo git.Runner) string {
	result, err := repo.Run(ctx, "rev-parse", "--show-prefix")
	if err != nil || result.Failed() {
		return "/"
	}
	// The folder's own name is not a pattern: `apps/[web]` has to match itself. Only the line's end
	// is git's; a space is part of a name.
	return "/" + excludeLiteral.Replace(strings.TrimRight(result.Stdout, "\r\n"))
}

// excludeLiteral escapes what `gitignore` would read as a wildcard.
var excludeLiteral = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)

// ensureLine appends line to file unless a line already says it.
func ensureLine(file, line string) error {
	existing, err := os.ReadFile(file) //nolint:gosec // the repository's own exclude file
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("reading %s: %w", file, err)
	}
	for current := range strings.SplitSeq(string(existing), "\n") {
		if strings.TrimSpace(current) == line {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(file), platform.DirPerm); err != nil {
		return fmt.Errorf("creating %s: %w", filepath.Dir(file), err)
	}
	prefix := ""
	if len(existing) > 0 && !strings.HasSuffix(string(existing), "\n") {
		prefix = "\n"
	}
	handle, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, platform.FilePerm) //nolint:gosec // as above
	if err != nil {
		return fmt.Errorf("opening %s: %w", file, err)
	}
	if _, err := handle.WriteString(prefix + line + "\n"); err != nil {
		_ = handle.Close() // the write error is the one to report
		return fmt.Errorf("writing %s: %w", file, err)
	}
	if err := handle.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", file, err)
	}
	return nil
}

// shortHash names a per-folder or per-workspace file without putting the path in its name.
func shortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:4])
}
