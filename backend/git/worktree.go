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
	"slices"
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
	if err := recordWorktreeBase(ctx, runner, branch, base); err != nil {
		return Worktree{}, err
	}

	all, err := ListWorktrees(ctx, repo, root, "")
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

// ListWorktrees reports the repository's worktrees, its own checkout first (GIT-051). Ahead and
// behind are counted against `against`, a local branch, or the main checkout's HEAD when empty.
func ListWorktrees(ctx context.Context, repo, root, against string) ([]Worktree, error) {
	if against == "" {
		against = "HEAD"
	} else {
		against = "refs/heads/" + against
	}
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
			wt.Ahead, wt.Behind = aheadBehind(ctx, runner, against, wt.Branch)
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
	all, err := ListWorktrees(ctx, repo, root, "")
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

// MergeWorktree merges an agent's branch into target, which need not be the branch the user has
// checked out (GIT-053).
//
// Into the checked-out branch it is `MergeBranch`, unchanged: the working tree follows and a
// conflict leaves the repository mid-merge for the conflict panel. Into any other branch no
// working tree is involved at all — `git merge-tree --write-tree` computes the result in the
// object store, `commit-tree` records it and `update-ref` moves the branch, compare-and-swap on
// its old value so a concurrent move fails instead of being overwritten. The user's checkout is
// never touched; a conflict writes nothing and comes back as the list of paths, to be resolved by
// checking target out and merging there.
func MergeWorktree(ctx context.Context, repo, root, branch, target string, authorName, authorEmail *string) (MergeOutcome, error) {
	runner := NewRunner(repo)
	ours, err := localBranchCommit(ctx, runner, target)
	if err != nil {
		return MergeOutcome{}, err
	}

	current, err := runner.Run(ctx, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return MergeOutcome{}, err
	}
	if !current.Failed() && strings.TrimSpace(current.Stdout) == target {
		return MergeBranch(ctx, repo, branch, authorName, authorEmail)
	}

	// A branch checked out in another worktree has a working tree that would silently fall behind
	// its ref; git itself refuses to move one under a checkout.
	worktrees, err := ListWorktrees(ctx, repo, root, "")
	if err != nil {
		return MergeOutcome{}, err
	}
	for _, wt := range worktrees {
		if !wt.Main && wt.Branch == target {
			return MergeOutcome{}, fmt.Errorf("branch '%s' is checked out in the worktree at %s; merge it from there", target, wt.Path)
		}
	}

	theirs, err := resolveMergeSource(ctx, runner, branch)
	if err != nil {
		return MergeOutcome{}, err
	}
	base, err := mergeBase(ctx, runner, ours, theirs)
	if err != nil {
		return MergeOutcome{}, err
	}
	switch base {
	case theirs:
		return noConflicts(MergeUpToDate), nil
	case ours:
		if err := moveBranch(ctx, runner, target, theirs, ours); err != nil {
			return MergeOutcome{}, err
		}
		return noConflicts(MergeFastForward), nil
	}

	// Exit 0 is a clean merge, 1 a conflicted one; anything else is git failing (an old git without
	// --write-tree among them). The output is the tree, then with --name-only one conflicted path
	// per line; --no-messages drops the informational section.
	merged, err := runner.Run(ctx, "merge-tree", "--write-tree", "--name-only", "--no-messages", ours, theirs)
	if err != nil {
		return MergeOutcome{}, err
	}
	lines := strings.Split(strings.TrimSpace(merged.Stdout), "\n")
	switch merged.ExitCode {
	case 0:
	case 1:
		conflicts := make([]string, 0, len(lines))
		for _, path := range lines[1:] {
			if path = strings.TrimSpace(path); path != "" && !slices.Contains(conflicts, path) {
				conflicts = append(conflicts, path)
			}
		}
		return MergeOutcome{Status: MergeConflicts, Conflicts: conflicts}, nil
	default:
		return MergeOutcome{}, fmt.Errorf("git merge-tree failed (git 2.38 or later is needed): %s", merged.Detail())
	}

	// The same message MergeBranch writes, naming the target since it is not the checked-out one.
	message := fmt.Sprintf("Merge branch '%s' into %s", branch, target)
	commit, err := runner.RunWithEnv(ctx, identityEnv(authorName, authorEmail),
		"commit-tree", lines[0], "-p", ours, "-p", theirs, "-m", message)
	if err != nil {
		return MergeOutcome{}, err
	}
	if commit.Failed() {
		return MergeOutcome{}, fmt.Errorf("git commit-tree failed: %s", commit.Detail())
	}
	if err := moveBranch(ctx, runner, target, strings.TrimSpace(commit.Stdout), ours); err != nil {
		return MergeOutcome{}, err
	}
	return noConflicts(MergeMerged), nil
}

// WorktreeDiff is what merging branch into target would bring in (GIT-054): `git diff
// <target>...<branch>`, the branch against its merge base with target — the agent's own changes,
// not the ones target gained since.
func WorktreeDiff(ctx context.Context, repo, branch, target string) ([]FileDiff, error) {
	runner := NewRunner(repo)
	if _, err := localBranchCommit(ctx, runner, target); err != nil {
		return nil, err
	}
	theirs, err := resolveMergeSource(ctx, runner, branch)
	if err != nil {
		return nil, err
	}
	args := append([]string{"diff"}, fullFileArgs...)
	args = append(args, "refs/heads/"+target+"..."+theirs)
	result, err := runner.Run(ctx, args...)
	if err != nil {
		return nil, err
	}
	if result.Failed() {
		return nil, fmt.Errorf("git diff failed: %s", result.Detail())
	}
	return parseUnifiedDiff(result.Stdout), nil
}

// WorktreeChanges is everything a worktree holds that target does not (AGT-023): its commits since
// the merge base with target *and* what is still uncommitted in its tracked files — `git diff
// <merge base>` run in the worktree itself.
//
// Wider than WorktreeDiff on purpose. That one answers "what would the merge bring in"; this one
// answers "what did the agent do", and an agent that has not committed yet did it all the same.
// Untracked files are not in it: git has no diff for a file it does not track.
func WorktreeChanges(ctx context.Context, worktree, target string) ([]FileDiff, error) {
	runner := NewRunner(worktree)
	if _, err := localBranchCommit(ctx, runner, target); err != nil {
		return nil, err
	}
	base, err := runner.Run(ctx, "merge-base", "refs/heads/"+target, "HEAD")
	if err != nil {
		return nil, err
	}
	if base.Failed() {
		return nil, fmt.Errorf("git merge-base failed: %s", base.Detail())
	}
	args := append([]string{"diff"}, fullFileArgs...)
	args = append(args, strings.TrimSpace(base.Stdout))
	result, err := runner.Run(ctx, args...)
	if err != nil {
		return nil, err
	}
	if result.Failed() {
		return nil, fmt.Errorf("git diff failed: %s", result.Detail())
	}
	return parseUnifiedDiff(result.Stdout), nil
}

// SquashOnto replaces what a working tree's branch holds since base by one commit of paths, with
// message (TASK-025), and reports the commit it stood on before — the way back.
//
// The branch is moved back to base keeping every file as it is; only paths are staged and
// committed, so whatever else was changed stays in the tree, uncommitted. Untracked files among
// paths are taken; a path that is no change is ignored by git. When the commit cannot be made the
// branch is put back where it stood, with the tree untouched.
//
// The author is git's own configuration for that tree, and its hooks run, as for any commit made
// there (GIT-055).
func SquashOnto(ctx context.Context, dir, base, message string, paths []string) (string, error) {
	if strings.TrimSpace(message) == "" {
		return "", errors.New("a commit needs a message")
	}
	if len(paths) == 0 {
		return "", errors.New("nothing was chosen to commit")
	}
	runner := NewRunner(dir)
	head, err := runner.Run(ctx, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil {
		return "", err
	}
	before := strings.TrimSpace(head.Stdout)
	if head.Failed() || before == "" {
		return "", errors.New("the worktree has no commit to stand on")
	}
	ancestor, err := runner.Run(ctx, "merge-base", "--is-ancestor", "--end-of-options", base, "HEAD")
	if err != nil {
		return "", err
	}
	if ancestor.Failed() {
		return "", fmt.Errorf("%q is not a commit this branch was made from", base)
	}

	restore := func() {
		// Mixed, not soft: the index goes back with the branch, and the files were never touched.
		_ = ResetToCommit(ctx, dir, before, "mixed")
	}
	if err := ResetToCommit(ctx, dir, base, "mixed"); err != nil {
		return "", err
	}
	if err := StagePaths(ctx, dir, paths); err != nil {
		restore()
		return "", err
	}
	result, err := runner.RunWrite(ctx, "commit", "--quiet", "-m", message)
	if err != nil {
		restore()
		return "", err
	}
	if result.Failed() {
		restore()
		return "", fmt.Errorf("git commit failed: %s", result.Detail())
	}
	return before, nil
}

// ForkAgentBranch creates the branch `agent/<name>` where repo stands, with no worktree of its own
// (TASK-014): somewhere for several agents' branches to be merged into without anyone's checkout
// moving. It answers the branch's name.
func ForkAgentBranch(ctx context.Context, repo, name string) (string, error) {
	if !worktreeName.MatchString(name) {
		return "", fmt.Errorf("invalid branch name %q: letters, digits, '.', '_' and '-' only", name)
	}
	runner := NewRunner(repo)
	if _, err := headCommit(ctx, runner); err != nil {
		return "", errors.New("the repository has no commits yet")
	}
	branch := AgentBranchPrefix + name
	result, err := runner.RunWrite(ctx, "branch", branch, "HEAD")
	if err != nil {
		return "", err
	}
	if result.Failed() {
		return "", fmt.Errorf("git branch failed: %s", result.Detail())
	}
	return branch, nil
}

// MergeIntoWorktree merges the branch target into the checkout at worktree and answers the paths
// that conflicted (TASK-019) — an empty list when it merged clean or had nothing to merge. On a
// conflict the merge is left unfinished on purpose, markers in the files: CommitWorktree concludes
// it once they are settled, AbortMerge undoes it.
func MergeIntoWorktree(ctx context.Context, worktree, target string) ([]string, error) {
	outcome, err := MergeBranch(ctx, worktree, target, nil, nil)
	if err != nil {
		return nil, err
	}
	if outcome.Status == MergeConflicts {
		return outcome.Conflicts, nil
	}
	return make([]string, 0), nil
}

// conflictMarker is a line git writes around the two sides of a conflict. The middle one
// (`=======`) is left out: a line of equals signs is ordinary in Markdown and reStructuredText.
var conflictMarker = regexp.MustCompile(`(?m)^(<{7}|>{7}) `)

// ConflictMarkersIn answers which of paths, relative to worktree, still carry a conflict marker.
// A path that cannot be read — deleted as the way of settling it, or a directory — carries none.
func ConflictMarkersIn(worktree string, paths []string) []string {
	left := make([]string, 0, len(paths))
	for _, path := range paths {
		//nolint:gosec // G304: a path git itself listed as conflicted, inside the agent's worktree
		content, err := os.ReadFile(filepath.Join(worktree, filepath.FromSlash(path)))
		if err == nil && conflictMarker.Match(content) {
			left = append(left, path)
		}
	}
	return left
}

// ChangesSince is what a checkout holds that commit does not: its commits since, and what is still
// uncommitted in its tracked files (TASK-010). For a worktree whose starting commit is known, which
// needs no branch to compare with.
func ChangesSince(ctx context.Context, worktree, commit string) ([]FileDiff, error) {
	runner := NewRunner(worktree)
	verified, err := runner.Run(ctx, "rev-parse", "--verify", "--quiet", commit+"^{commit}")
	if err != nil {
		return nil, err
	}
	if verified.Failed() {
		return nil, fmt.Errorf("commit %q not found", commit)
	}
	args := append([]string{"diff"}, fullFileArgs...)
	args = append(args, strings.TrimSpace(verified.Stdout))
	result, err := runner.Run(ctx, args...)
	if err != nil {
		return nil, err
	}
	if result.Failed() {
		return nil, fmt.Errorf("git diff failed: %s", result.Detail())
	}
	return parseUnifiedDiff(result.Stdout), nil
}

// localBranchCommit resolves a local branch, refusing anything else: a merge target is a branch the
// user owns, never a remote-tracking ref or a commit.
func localBranchCommit(ctx context.Context, runner Runner, branch string) (string, error) {
	result, err := runner.Run(ctx, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch+"^{commit}")
	if err != nil {
		return "", err
	}
	if result.Failed() {
		return "", fmt.Errorf("no local branch '%s' to merge into", branch)
	}
	return strings.TrimSpace(result.Stdout), nil
}

// moveBranch points branch at to, only if it still points at from.
func moveBranch(ctx context.Context, runner Runner, branch, to, from string) error {
	result, err := runner.RunWrite(ctx, "update-ref", "-m", "merge (CodeFlow worktree)", "refs/heads/"+branch, to, from)
	if err != nil {
		return err
	}
	if result.Failed() {
		return fmt.Errorf("branch '%s' moved while merging; try again: %s", branch, result.Detail())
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

// aheadBehind counts commits on branch not on against, and on against not on branch. Zeroes when
// git cannot say — a list is not worth failing over one count.
func aheadBehind(ctx context.Context, runner Runner, against, branch string) (int, int) {
	result, err := runner.Run(ctx, "rev-list", "--left-right", "--count", against+"..."+branch)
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

// CommitWorktree records everything changed in a worktree as one commit on its branch, and reports
// whether there was anything to record (GIT-055).
//
// The whole tree, untracked files included: the worktree exists for one piece of work, so whatever
// is in it is that work. The author is whoever git's own configuration says — the same identity a
// commit typed in a terminal there would carry — and the repository's hooks run as they would.
func CommitWorktree(ctx context.Context, dir, message string) (bool, error) {
	if changedCount(ctx, dir) == 0 {
		return false, nil
	}
	runner := NewRunner(dir)
	for _, args := range [][]string{{"add", "--all"}, {"commit", "--quiet", "-m", message}} {
		result, err := runner.RunWrite(ctx, args...)
		if err != nil {
			return false, err
		}
		if result.Failed() {
			return false, fmt.Errorf("git %s failed: %s", args[0], result.Detail())
		}
	}
	return true, nil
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
