package git

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// What a checkout looked like when each of an agent's turns began (AGT-027).
//
// The same snapshot an AI run is protected by (GIT-022) — a commit parked outside refs/heads, made
// through a temporary index so HEAD, the branch and the staging area are never touched — kept
// somewhere else and for another reason. A checkpoint undoes one run the app made; these let the
// person walk an agent back to where any of its turns started, one file at a time.

// turnRefPrefix is where they are kept. `refs/worktree/` is git's own per-worktree namespace: each
// checkout has its own refs there, another worktree of the same repository does not see them, and
// `git worktree remove` takes them with the worktree. An agent's turns are about one checkout, so
// they belong to it — under `refs/codeflow/checkpoints/` every worktree's turns would share the
// repository's twenty undo slots with the person's own.
const turnRefPrefix = "refs/worktree/codeflow/turns/"

// maxTurns is how many a checkout keeps. More than checkpoints: a long task is many short turns.
const maxTurns = 30

// ErrNotARepository is returned when turns are asked of a folder git does not know.
var ErrNotARepository = errors.New("not a git repository")

// Turn is one snapshot, and what going back to it would change right now.
type Turn struct {
	ID        string `json:"id"`
	CreatedAt int64  `json:"created_at"`
	// ChangedPaths is computed against the working tree on every call: what restoring would touch
	// now, never a record of what the turn went on to change.
	ChangedPaths []string `json:"changed_paths"`
}

// SnapshotTurn records dir's checkout as a turn begins and returns the snapshot's id — "" when the
// checkout is exactly as the last snapshot left it, which is a turn that followed one that wrote
// nothing.
func SnapshotTurn(ctx context.Context, dir string) (string, error) {
	root, err := checkoutRoot(ctx, dir)
	if err != nil {
		return "", err
	}
	runner := NewRunner(root)

	index, cleanup, err := snapshotIndex(ctx, runner)
	if err != nil {
		return "", err
	}
	defer cleanup()

	tree, err := runGit(ctx, runner, index.env(), "write-tree")
	if err != nil {
		return "", err
	}

	refs, err := turnRefs(ctx, runner)
	if err != nil {
		return "", err
	}
	if len(refs) > 0 {
		last, err := runGit(ctx, runner, nil, "rev-parse", refs[0].commit+"^{tree}")
		if err == nil && last == tree {
			return "", nil
		}
	}

	args := []string{"commit-tree", tree, "-m", "turn"}
	if head, err := headCommit(ctx, runner); err == nil {
		args = append(args, "-p", head)
	}
	identity, err := checkpointIdentity(ctx, runner)
	if err != nil {
		return "", err
	}
	commit, err := runGit(ctx, runner, identity, args...)
	if err != nil {
		return "", err
	}

	// Nanoseconds first, so the ids of one checkout sort in the order they were taken even when two
	// turns begin within a second; the suffix only tells apart what a clock could not.
	id := fmt.Sprintf("%d-%s", time.Now().UnixNano(), strings.ReplaceAll(uuid.NewString(), "-", "")[:8])
	if _, err := runGit(ctx, runner, nil, "update-ref", turnRefPrefix+id, commit); err != nil {
		return "", err
	}

	// Best-effort, as pruning checkpoints is: failing to forget an old turn is no reason to fail
	// the one just taken.
	for _, old := range refs[min(len(refs), maxTurns-1):] {
		_, _ = runGit(ctx, runner, nil, "update-ref", "-d", turnRefPrefix+old.id)
	}
	return id, nil
}

// ListTurns returns dir's turns, newest first.
func ListTurns(ctx context.Context, dir string) ([]Turn, error) {
	root, err := checkoutRoot(ctx, dir)
	if err != nil {
		return nil, err
	}
	runner := NewRunner(root)

	refs, err := turnRefs(ctx, runner)
	if err != nil {
		return nil, err
	}
	turns := make([]Turn, 0, len(refs))
	if len(refs) == 0 {
		return turns, nil
	}

	// One index for the whole list: it describes the working tree, not any one turn.
	index, cleanup, err := snapshotIndex(ctx, runner)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	for _, ref := range refs {
		changed, err := changedPaths(ctx, runner, index, ref.commit)
		if err != nil {
			return nil, err
		}
		turns = append(turns, Turn{ID: ref.id, CreatedAt: ref.createdAt, ChangedPaths: changed})
	}
	return turns, nil
}

// RestoreTurn puts files back as they were when a turn began and returns the paths it touched.
//
// only narrows it to those paths; empty means every path that differs. A path that does not differ
// from the snapshot is ignored rather than refused — which is also what keeps a caller from naming
// a file outside the checkout: nothing is written that git did not list.
//
// As with a checkpoint (GIT-024), blobs are written straight into the working tree: no checkout, no
// reset, HEAD and the index untouched. What the agent committed since stays committed; the files
// simply read as they did then, as an uncommitted change on top.
func RestoreTurn(ctx context.Context, dir, id string, only []string) ([]string, error) {
	root, err := checkoutRoot(ctx, dir)
	if err != nil {
		return nil, err
	}
	runner := NewRunner(root)

	result, err := runner.Run(ctx, "rev-parse", "--verify", "--quiet", turnRefPrefix+id+"^{commit}")
	if err != nil {
		return nil, err
	}
	if result.Failed() || strings.ContainsAny(id, "/\\ ") {
		return nil, fmt.Errorf("turn '%s' no longer exists", id)
	}
	commit := strings.TrimSpace(result.Stdout)

	index, cleanup, err := snapshotIndex(ctx, runner)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	paths, err := changedPaths(ctx, runner, index, commit)
	if err != nil {
		return nil, err
	}
	if len(only) > 0 {
		wanted := make(map[string]bool, len(only))
		for _, path := range only {
			wanted[path] = true
		}
		kept := make([]string, 0, len(only))
		for _, path := range paths {
			if wanted[path] {
				kept = append(kept, path)
			}
		}
		paths = kept
	}
	return paths, writeBack(ctx, runner, root, commit, paths)
}

// checkoutRoot is the top of the checkout dir is in: a snapshot's paths are relative to it, and an
// agent may have been started in a folder below.
func checkoutRoot(ctx context.Context, dir string) (string, error) {
	result, err := NewRunner(dir).Run(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	root := strings.TrimSpace(result.Stdout)
	if result.Failed() || root == "" {
		return "", ErrNotARepository
	}
	return root, nil
}

type turnRef struct {
	id        string
	commit    string
	createdAt int64
}

// turnRefs enumerates the checkout's turns, newest first. A ref that does not parse is left out,
// as a broken checkpoint is: one bad ref must not cost the rest.
func turnRefs(ctx context.Context, runner Runner) ([]turnRef, error) {
	const format = "%(refname)%00%(objectname)%00%(committerdate:unix)"

	result, err := runner.Run(ctx, "for-each-ref", "--format="+format, turnRefPrefix)
	if err != nil {
		return nil, err
	}
	if result.Failed() {
		return nil, fmt.Errorf("git for-each-ref failed: %s", result.Detail())
	}

	refs := make([]turnRef, 0, maxTurns)
	for line := range strings.SplitSeq(result.Stdout, "\n") {
		fields := strings.Split(line, "\x00")
		if len(fields) < 3 {
			continue
		}
		createdAt, err := strconv.ParseInt(strings.TrimSpace(fields[2]), 10, 64)
		if err != nil {
			continue
		}
		refs = append(refs, turnRef{
			id:        strings.TrimPrefix(fields[0], turnRefPrefix),
			commit:    fields[1],
			createdAt: createdAt,
		})
	}
	// By id, which begins with the nanosecond it was taken at: the commit date is whole seconds.
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].id > refs[j].id })
	return refs, nil
}
