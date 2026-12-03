package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// AgentBranchPrefix names the branches CodeFlow creates for agent worktrees (GIT-050).
//
// A prefix of its own so they are recognisable in any branch list, and so removing a worktree may
// delete its branch without ever touching one the user made.
const AgentBranchPrefix = "agent/"

// worktreeName is what a worktree's name may be: it becomes both a directory and the last part of
// a branch name, so it is held to what is safe as either on every platform.
var worktreeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)

// Worktree is one entry of `git worktree list`, with what the agents view shows about it.
type Worktree struct {
	Path string `json:"path"`
	// Branch is the short name, "" for a detached worktree.
	Branch string `json:"branch"`
	Head   string `json:"head"`
	// Main is the repository's own checkout, always first.
	Main bool `json:"main"`
	// Managed is a worktree CodeFlow created, under its own directory.
	Managed bool `json:"managed"`
	// Ahead and Behind compare the branch with the main checkout's HEAD: commits the agent made
	// that are not merged, and commits the main checkout gained since.
	Ahead  int `json:"ahead"`
	Behind int `json:"behind"`
	// Changed counts uncommitted paths, untracked included.
	Changed int `json:"changed"`
	// Prunable is a worktree whose directory is gone.
	Prunable bool `json:"prunable"`
}

// WorktreeDir is where CodeFlow puts a repository's worktrees: one directory per repository under
// root, named after it and a hash of its path so two checkouts both called `api` do not collide.
//
// Outside the repository on purpose. A worktree inside it would show up in its own status as an
// untracked directory, and every file search would walk the agent's copy too.
func WorktreeDir(root, repo string) string {
	abs, err := filepath.Abs(repo)
	if err != nil {
		abs = repo
	}
	sum := sha256.Sum256([]byte(abs))
	return filepath.Join(root, filepath.Base(abs)+"-"+hex.EncodeToString(sum[:4]))
}

// AddWorktree creates a worktree for an agent on a new branch `agent/<name>` from base (GIT-050).
func AddWorktree(ctx context.Context, repo, root, name, base string) (Worktree, error) {
	if !worktreeName.MatchString(name) {
		return Worktree{}, fmt.Errorf("invalid worktree name %q: letters, digits, '.', '_' and '-' only", name)
	}
	if strings.TrimSpace(base) == "" {
		base = "HEAD"
	}
	runner := NewRunner(repo)
	if _, err := headCommit(ctx, runner); err != nil {
		return Worktree{}, errors.New("the repository has no commits yet")
	}

	dir := filepath.Join(WorktreeDir(root, repo), name)
	if _, err := os.Stat(dir); err == nil {
		return Worktree{}, fmt.Errorf("a worktree named %q already exists", name)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o750); err != nil {
		return Worktree{}, fmt.Errorf("create %s: %w", filepath.Dir(dir), err)
	}

	branch := AgentBranchPrefix + name
	// `--` would end the options, but `worktree add` takes the path and the commit positionally
	// after it; neither can start with '-' here (the name is validated, the path is absolute).
	result, err := runner.RunWrite(ctx, "worktree", "add", "-b", branch, dir, base)
	if err != nil {
		return Worktree{}, err
	}
	if result.Failed() {
		return Worktree{}, fmt.Errorf("git worktree add failed: %s", result.Detail())
	}

	all, err := ListWorktrees(ctx, repo, root)
	if err != nil {
		return Worktree{}, err
	}
	for _, wt := range all {
		if samePath(wt.Path, dir) {
			return wt, nil
		}
	}
	return Worktree{}, fmt.Errorf("git created the worktree but does not list it at %s", dir)
}

// ListWorktrees reports the repository's worktrees, its own checkout first (GIT-051).
func ListWorktrees(ctx context.Context, repo, root string) ([]Worktree, error) {
	runner := NewRunner(repo)
	result, err := runner.Run(ctx, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	if result.Failed() {
		return nil, fmt.Errorf("git worktree list failed: %s", result.Detail())
	}

	worktrees := parseWorktreeList(result.Stdout)
	managedRoot := WorktreeDir(root, repo)
	for i := range worktrees {
		wt := &worktrees[i]
		wt.Main = i == 0
		wt.Managed = isUnder(wt.Path, managedRoot)
		if wt.Main || wt.Prunable {
			continue
		}
		if wt.Branch != "" {
			wt.Ahead, wt.Behind = aheadBehind(ctx, runner, wt.Branch)
		}
		wt.Changed = changedCount(ctx, wt.Path)
	}
	return worktrees, nil
}

// RemoveWorktree deletes a worktree and, when asked, its agent branch (GIT-052).
//
// Without force, git refuses a worktree with uncommitted changes — the agent's unsaved work — and
// that refusal is passed on as it is. The branch is only ever deleted when it is an agent branch,
// whatever the caller asks.
func RemoveWorktree(ctx context.Context, repo, root, path string, force, deleteBranch bool) error {
	all, err := ListWorktrees(ctx, repo, root)
	if err != nil {
		return err
	}
	var target *Worktree
	for i := range all {
		if samePath(all[i].Path, path) {
			target = &all[i]
		}
	}
	if target == nil {
		return fmt.Errorf("no worktree at %s", path)
	}
	if target.Main {
		return errors.New("the repository's own checkout is not a worktree to remove")
	}

	runner := NewRunner(repo)
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	if target.Prunable {
		args = []string{"worktree", "prune"}
	} else {
		args = append(args, target.Path)
	}
	result, err := runner.RunWrite(ctx, args...)
	if err != nil {
		return err
	}
	if result.Failed() {
		return fmt.Errorf("git worktree remove failed: %s", result.Detail())
	}

	if deleteBranch && strings.HasPrefix(target.Branch, AgentBranchPrefix) {
		// -D: the user chose to throw the agent's work away; an unmerged branch is the point.
		result, err := runner.RunWrite(ctx, "branch", "-D", target.Branch)
		if err != nil {
			return err
		}
		if result.Failed() {
			return fmt.Errorf("git branch -D failed: %s", result.Detail())
		}
	}
	return nil
}

// parseWorktreeList reads `git worktree list --porcelain`: blocks separated by blank lines, one
// attribute per line.
func parseWorktreeList(out string) []Worktree {
	worktrees := make([]Worktree, 0, 4)
	var current *Worktree
	for line := range strings.Lines(out) {
		line = strings.TrimRight(line, "\r\n")
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "worktree":
			worktrees = append(worktrees, Worktree{Path: filepath.FromSlash(value)})
			current = &worktrees[len(worktrees)-1]
		case "HEAD":
			if current != nil {
				current.Head = value
			}
		case "branch":
			if current != nil {
				current.Branch = strings.TrimPrefix(value, "refs/heads/")
			}
		case "prunable":
			if current != nil {
				current.Prunable = true
			}
		}
	}
	return worktrees
}

// aheadBehind counts commits on branch not on HEAD, and on HEAD not on branch. Zeroes when git
// cannot say — a list is not worth failing over one count.
func aheadBehind(ctx context.Context, runner Runner, branch string) (int, int) {
	result, err := runner.Run(ctx, "rev-list", "--left-right", "--count", "HEAD..."+branch)
	if err != nil || result.Failed() {
		return 0, 0
	}
	fields := strings.Fields(result.Stdout)
	if len(fields) != 2 {
		return 0, 0
	}
	behind, _ := strconv.Atoi(fields[0]) // on HEAD only
	ahead, _ := strconv.Atoi(fields[1])  // on the branch only
	return ahead, behind
}

func changedCount(ctx context.Context, path string) int {
	result, err := NewRunner(path).Run(ctx, "status", "--porcelain", "--untracked-files=all")
	if err != nil || result.Failed() {
		return 0
	}
	count := 0
	for line := range strings.Lines(result.Stdout) {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return count
}

// samePath compares two paths the way the filesystem would: macOS reports /private/var for
// /var, and git prints forward slashes on Windows.
func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(resolved(a), resolved(b)) // NTFS is case-insensitive
	}
	return resolved(a) == resolved(b)
}

func isUnder(path, root string) bool {
	rel, err := filepath.Rel(resolved(root), resolved(path))
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..")
}

func resolved(path string) string {
	clean := filepath.Clean(filepath.FromSlash(path))
	if real, err := filepath.EvalSymlinks(clean); err == nil {
		return real
	}
	// A path that no longer exists (a prunable worktree): resolve its parent instead, which is
	// enough to undo /var → /private/var.
	if parent, err := filepath.EvalSymlinks(filepath.Dir(clean)); err == nil {
		return filepath.Join(parent, filepath.Base(clean))
	}
	return clean
}
