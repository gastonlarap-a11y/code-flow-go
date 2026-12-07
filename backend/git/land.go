package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/proc"
)

// The outcomes of landing a worktree.
const (
	LandLanded    = "landed"
	LandConflicts = "conflicts"
	LandNothing   = "nothing"
)

// CheckpointKindLand is the kind of the checkpoint taken of the target before a landing: the way
// back, in the checkpoints the user already knows.
const CheckpointKindLand = "land"

// ErrTargetNotCheckedOut is landing onto a branch no working tree has: there is nowhere to leave
// uncommitted changes, so the caller offers the merge instead.
var ErrTargetNotCheckedOut = errors.New("the target branch is not checked out anywhere")

// LandOutcome is what landing a worktree left behind (GIT-057).
type LandOutcome struct {
	Status string `json:"status"`
	// Target is the branch that received the work and Checkout the working tree it is checked out in.
	Target   string `json:"target"`
	Checkout string `json:"checkout"`
	// Files are the paths written or removed in the checkout, conflicted ones included.
	Files []string `json:"files"`
	// Conflicts are the paths left unmerged in the checkout's index, markers in the file.
	Conflicts []string `json:"conflicts"`
	// Removed says the worktree and its agent branch are gone; RemoveError why not.
	Removed     bool    `json:"removed"`
	RemoveError *string `json:"remove_error"`
}

// landing serialises landings: two at once into one checkout would each merge against a snapshot
// the other is about to change.
var landing sync.Mutex

// stageRecord is one `<mode> <oid> <stage>\t<path>` record of `git merge-tree -z`.
var stageRecord = regexp.MustCompile(`^[0-7]{6} [0-9a-f]{40,64} [123]\t`)

// LandWorktree brings everything the worktree at path holds — its commits and what it has not
// committed, untracked files included — into the working tree where target is checked out, as
// uncommitted changes, and then removes the worktree and its agent branch (GIT-057).
//
// Nothing is committed and no branch moves. Both working trees are photographed into commits no
// ref names, through temporary indexes; `git merge-tree --write-tree` merges the two in the object
// store, with the commit they forked from as the base; and only the paths that differ from the
// target's photograph are written into its working tree. The target's HEAD and index stay as the
// user had them, so what arrives shows up as unstaged changes and untracked files next to
// whatever was already there — including what an earlier landing left, which is how the work of
// two agents on one branch is combined.
//
// A conflict leaves the file with its markers and its three stages in the target's index, exactly
// what a `git merge` leaves, so the conflict panel resolves it. The worktree is removed all the
// same: both sides are in the target by then. A checkpoint of the target is taken first, the way
// back.
func LandWorktree(ctx context.Context, repo, root, path, target string) (LandOutcome, error) {
	landing.Lock()
	defer landing.Unlock()

	worktrees, err := ListWorktrees(ctx, repo, root, "")
	if err != nil {
		return LandOutcome{}, err
	}
	var source, checkout *Worktree
	for i := range worktrees {
		wt := &worktrees[i]
		if samePath(wt.Path, path) {
			source = wt
		}
		if wt.Branch == target && !wt.Prunable {
			checkout = wt
		}
	}
	switch {
	case source == nil:
		return LandOutcome{}, fmt.Errorf("no worktree at %s", path)
	case source.Main || !source.Managed:
		return LandOutcome{}, errors.New("only a worktree CodeFlow created can be landed")
	case source.Prunable:
		return LandOutcome{}, fmt.Errorf("the worktree at %s is gone from disk", path)
	case checkout == nil:
		return LandOutcome{}, fmt.Errorf("branch '%s': %w", target, ErrTargetNotCheckedOut)
	case samePath(checkout.Path, source.Path):
		return LandOutcome{}, errors.New("a worktree cannot be landed onto its own branch")
	}

	into := NewRunner(checkout.Path)
	pending, err := conflictPaths(ctx, into)
	if err != nil {
		return LandOutcome{}, err
	}
	if len(pending) > 0 {
		return LandOutcome{}, fmt.Errorf("branch '%s' has %d unresolved conflict(s); resolve them before bringing more work in", target, len(pending))
	}

	theirs, err := snapshotCommit(ctx, NewRunner(source.Path))
	if err != nil {
		return LandOutcome{}, err
	}
	checkpoint, err := CreateCheckpoint(ctx, checkout.Path, CheckpointKindLand)
	if err != nil {
		return LandOutcome{}, err
	}
	ours, err := readCheckpoint(ctx, into, checkpoint)
	if err != nil {
		return LandOutcome{}, err
	}

	merged, stages, err := mergeTrees(ctx, into, ours, theirs)
	if err != nil {
		return LandOutcome{}, err
	}
	written, removed, err := treeDifference(ctx, into, ours, merged)
	if err != nil {
		return LandOutcome{}, err
	}
	if err := writeTreePaths(ctx, into, checkout.Path, merged, written, removed); err != nil {
		return LandOutcome{}, err
	}

	outcome := LandOutcome{
		Status:    LandLanded,
		Target:    target,
		Checkout:  checkout.Path,
		Files:     append(append(make([]string, 0, len(written)+len(removed)), written...), removed...),
		Conflicts: make([]string, 0, len(stages)),
	}
	if len(outcome.Files) == 0 {
		outcome.Status = LandNothing
	}
	if len(stages) > 0 {
		conflicts, err := registerConflicts(ctx, into, stages)
		if err != nil {
			return LandOutcome{}, err
		}
		label := source.Branch
		if label == "" {
			label = filepath.Base(source.Path)
		}
		nameConflictSides(checkout.Path, conflicts, ours, target, theirs, label)
		outcome.Status, outcome.Conflicts = LandConflicts, conflicts
		// Best effort: without the note the conflicts are still there to resolve; what is lost is
		// the panel knowing which road they came by (LandedConflicts).
		_ = noteLanding(ctx, into, label)
	}

	// Forced: what the worktree had uncommitted is in the target now, and git would refuse it.
	if err := RemoveWorktree(ctx, repo, root, source.Path, true, true); err != nil {
		reason := err.Error()
		outcome.RemoveError = &reason
		return outcome, nil
	}
	outcome.Removed = true
	return outcome, nil
}

// landedNote is the file, in a checkout's own git directory, that says its unresolved conflicts
// were left by a landing. Its content is the branch the work came from.
const landedNote = "CODEFLOW_LANDED"

// Landing is whether a checkout's unresolved conflicts were left by a landing, and from which
// branch (GIT-057).
type Landing struct {
	Pending bool   `json:"pending"`
	Branch  string `json:"branch"`
}

// LandedConflicts reports whether the conflicts repo holds came from a landing.
//
// Conflicts with no merge in progress used to mean one thing — a stash that would not apply — and
// the conflict panel offers to discard them on the strength of it: the stash is still in the
// list. After a landing there is no stash, and the same discard would take the agent's work and
// everything else uncommitted with it. The note a conflicted landing leaves is what tells the two
// apart; it is removed here once nothing is unresolved, so it never outlives its conflicts.
func LandedConflicts(ctx context.Context, repo string) (Landing, error) {
	runner := NewRunner(repo)
	file, err := landedNotePath(ctx, runner)
	if errors.Is(err, errNoGitDir) {
		// A folder that is no repository holds no landing; the caller reads its conflicts — and
		// reports what is wrong with it — through the commands that always did.
		return Landing{}, nil
	}
	if err != nil {
		return Landing{}, err
	}
	raw, err := os.ReadFile(file) // #nosec G304 -- a fixed name inside the git directory git itself reported
	if errors.Is(err, os.ErrNotExist) {
		return Landing{}, nil
	}
	if err != nil {
		return Landing{}, fmt.Errorf("reading the landing's note: %w", err)
	}
	pending, err := conflictPaths(ctx, runner)
	if err != nil {
		return Landing{}, err
	}
	if len(pending) == 0 {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return Landing{}, fmt.Errorf("removing the landing's note: %w", err)
		}
		return Landing{}, nil
	}
	return Landing{Pending: true, Branch: strings.TrimSpace(string(raw))}, nil
}

// noteLanding leaves the note LandedConflicts reads.
func noteLanding(ctx context.Context, runner Runner, branch string) error {
	file, err := landedNotePath(ctx, runner)
	if err != nil {
		return err
	}
	// #nosec G306 G703 -- a branch name, in the git directory git itself reported; nothing private
	return os.WriteFile(file, []byte(branch+"\n"), 0o644)
}

// landedNotePath is the note's place: the checkout's own git directory, which for a linked
// worktree is not the repository's — each checkout has its own index, and so its own conflicts.
func landedNotePath(ctx context.Context, runner Runner) (string, error) {
	result, err := runner.Run(ctx, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	if result.Failed() {
		return "", fmt.Errorf("%w: %s", errNoGitDir, result.Detail())
	}
	return filepath.Join(strings.TrimSpace(result.Stdout), landedNote), nil
}

// errNoGitDir is a folder git finds no repository for.
var errNoGitDir = errors.New("no git directory")

// snapshotCommit photographs a working tree — tracked, changed and untracked alike, ignored files
// left out — as a commit on top of its HEAD that no ref names.
func snapshotCommit(ctx context.Context, runner Runner) (string, error) {
	head, err := headCommit(ctx, runner)
	if err != nil {
		return "", err
	}
	index, cleanup, err := snapshotIndex(ctx, runner)
	if err != nil {
		return "", err
	}
	defer cleanup()

	tree, err := runGit(ctx, runner, index.env(), "write-tree")
	if err != nil {
		return "", err
	}
	identity, err := checkpointIdentity(ctx, runner)
	if err != nil {
		return "", err
	}
	return runGit(ctx, runner, identity, "commit-tree", tree, "-p", head, "-m", "worktree snapshot")
}

// mergeTrees merges two commits in the object store and reports the resulting tree and, for a
// conflicted merge, the stage records of every conflicted path.
//
// Exit 0 is a clean merge and 1 a conflicted one, whose tree holds the files with their markers;
// anything else is git failing. `-z` so a path survives whatever it contains.
func mergeTrees(ctx context.Context, runner Runner, ours, theirs string) (string, []string, error) {
	result, err := runner.Run(ctx, "merge-tree", "--write-tree", "--no-messages", "-z", ours, theirs)
	if err != nil {
		return "", nil, err
	}
	if result.ExitCode != 0 && result.ExitCode != 1 {
		return "", nil, fmt.Errorf("git merge-tree failed (git 2.38 or later is needed): %s", result.Detail())
	}
	records := splitNUL(result.Stdout)
	if len(records) == 0 {
		return "", nil, errors.New("git merge-tree printed no tree")
	}
	stages := make([]string, 0, len(records))
	for _, record := range records[1:] {
		if stageRecord.MatchString(record) {
			stages = append(stages, record)
		}
	}
	return records[0], stages, nil
}

// treeDifference lists the paths to write and the paths to remove to turn one tree into another.
// `--no-renames` for the reason changedPaths gives: a rename is a removal and a write.
func treeDifference(ctx context.Context, runner Runner, from, to string) (written, removed []string, err error) {
	out, err := runGitRecord(ctx, runner, nil, "diff-tree", "-r", "-z", "--no-renames", "--name-status", from, to)
	if err != nil {
		return nil, nil, err
	}
	fields := splitNUL(out)
	written, removed = make([]string, 0, len(fields)/2), make([]string, 0, 4)
	for i := 0; i+1 < len(fields); i += 2 {
		if strings.HasPrefix(fields[i], "D") {
			removed = append(removed, fields[i+1])
			continue
		}
		written = append(written, fields[i+1])
	}
	return written, removed, nil
}

// writeTreePaths puts the named paths of a tree into a working tree and removes the others,
// without going near that working tree's own index: the tree is read into a temporary one and
// `checkout-index` writes from it, so modes, symlinks and line-ending conversion are git's.
func writeTreePaths(ctx context.Context, runner Runner, dir, tree string, written, removed []string) error {
	// Removals first: a file that became a directory has to be out of the way.
	for _, path := range removed {
		full := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("removing %s: %w", path, err)
		}
		removeEmptyParents(dir, filepath.Dir(full))
	}
	if len(written) == 0 {
		return nil
	}

	scratch, err := os.MkdirTemp("", "codeflow-land-")
	if err != nil {
		return fmt.Errorf("land index: %w", err)
	}
	defer func() { _ = os.RemoveAll(scratch) }() // a leftover temp directory is not worth failing a landing over
	index := tempIndex{path: filepath.Join(scratch, "index")}
	if _, err := runGit(ctx, runner, index.env(), "read-tree", tree); err != nil {
		return err
	}
	return runGitInput(ctx, runner, index.env(), strings.Join(written, "\x00")+"\x00",
		"checkout-index", "-f", "-z", "--stdin")
}

// registerConflicts records the stages of every conflicted path in the index, replacing the entry
// the path had, and reports the paths once each. It is what makes `git status` and the conflict
// panel see a landing's conflict as any other.
func registerConflicts(ctx context.Context, runner Runner, stages []string) ([]string, error) {
	paths := make([]string, 0, len(stages))
	seen := make(map[string]bool, len(stages))
	var input strings.Builder
	for _, record := range stages {
		meta, path, _ := strings.Cut(record, "\t")
		if seen[path] {
			continue
		}
		seen[path] = true
		paths = append(paths, path)
		// Mode 0 drops the path's merged entry; the object id only has to be the right length.
		oid := strings.Fields(meta)[1]
		fmt.Fprintf(&input, "0 %s\t%s\x00", strings.Repeat("0", len(oid)), path)
	}
	for _, record := range stages {
		input.WriteString(record)
		input.WriteByte(0)
	}
	if err := runGitInput(ctx, runner, nil, input.String(), "update-index", "-z", "--index-info"); err != nil {
		return nil, err
	}
	return paths, nil
}

// nameConflictSides rewrites the conflict markers of the landed files to name the two branches:
// merge-tree labels each side with the commit it was given, and those are snapshots nobody knows.
// Best effort — a file that cannot be rewritten keeps git's labels and is still a conflict.
func nameConflictSides(dir string, paths []string, ours, oursName, theirs, theirsName string) {
	for _, path := range paths {
		full := filepath.Join(dir, filepath.FromSlash(path))
		info, err := os.Lstat(full)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		content, err := os.ReadFile(full) // #nosec G304 -- a path git itself wrote inside the checkout
		if err != nil {
			continue
		}
		renamed := bytes.ReplaceAll(content, []byte("<<<<<<< "+ours), []byte("<<<<<<< "+oursName))
		renamed = bytes.ReplaceAll(renamed, []byte(">>>>>>> "+theirs), []byte(">>>>>>> "+theirsName))
		if bytes.Equal(renamed, content) {
			continue
		}
		// Best effort, as the comment above says. gosec G703: the file read just above — a path
		// git itself reported as conflicted inside the checkout.
		_ = os.WriteFile(full, renamed, info.Mode().Perm()) //nolint:gosec
	}
}

// runGitInput runs a writing plumbing command that reads its work from standard input.
func runGitInput(ctx context.Context, runner Runner, env []string, input string, args ...string) error {
	cmd := proc.Command(ctx, "git", runner.baseArgs(args)...)
	cmd.Dir = runner.Repo()
	cmd.Env = append(append(proc.Environment(nil), "LC_ALL=C"), env...)
	cmd.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git %s failed: %s: %w", args[0], strings.TrimSpace(stderr.String()), err)
	}
	return nil
}
