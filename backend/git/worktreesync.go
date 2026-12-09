package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The outcomes of keeping a worktree up with the branch it was made from (AGT-041).
const (
	// SyncCurrent: the base has nothing the worktree lacks.
	SyncCurrent = "current"
	// SyncAdvanced: the agent branch had no commits of its own and was fast-forwarded.
	SyncAdvanced = "advanced"
	// SyncBehind: the base moved, and the worktree was only looked at (a check, or a turn running).
	SyncBehind = "behind"
	// SyncBlocked: a fast-forward was refused — an uncommitted file is in the way.
	SyncBlocked = "blocked"
	// SyncDiverged: the agent branch has commits of its own; only a merge can bring the base in,
	// and that is the person's to decide.
	SyncDiverged = "diverged"
	// SyncBusy: a merge or a rebase is half done in the worktree; it is left alone.
	SyncBusy = "busy"
	// SyncUntracked: the worktree has no recorded base branch (made before AGT-041, from a
	// commit, or not an agent worktree).
	SyncUntracked = "untracked"
)

// baseConfigKey is the per-branch git setting AddWorktree records the base in. Repository-wide
// configuration is shared by every worktree, so the hook process, the console and the app all read
// the same answer from the worktree's path alone.
func baseConfigKey(branch string) string { return "branch." + branch + ".codeflowBase" }

// maxSyncCommits caps the commits listed with an outcome; the count says how many there were.
const maxSyncCommits = 20

// WorktreeSync is what keeping a worktree up with its base found or did (AGT-041).
type WorktreeSync struct {
	Status string `json:"status"`
	// Base is the branch the worktree was made from; Target the ref it was compared with — the
	// base, or its upstream when that is further along (a pull request merged on the host).
	Base   string `json:"base"`
	Target string `json:"target"`
	// Behind counts the target's commits the worktree lacks, Ahead the agent branch's own.
	Behind int `json:"behind"`
	Ahead  int `json:"ahead"`
	// Files and Commits are what a fast-forward brought, or what the base holds that the worktree
	// lacks when nothing moved; Commits at most maxSyncCommits, one `<short sha> <subject>` each.
	Files   []string `json:"files"`
	Commits []string `json:"commits"`
	// Message is git's own words when a fast-forward was refused.
	Message *string `json:"message"`
}

// SyncOptions shape one SyncWorktree call.
type SyncOptions struct {
	// FallbackBase is used when the worktree has no recorded base: the base the renderer saved
	// for a console made before AGT-041.
	FallbackBase string
	// CheckOnly reports without moving anything.
	CheckOnly bool
}

// recordWorktreeBase remembers the branch a worktree was made from, when base names one. A
// commit, or HEAD, is not recorded: there is nothing for it to move to later.
func recordWorktreeBase(ctx context.Context, runner Runner, branch, base string) error {
	if !isBranchRef(ctx, runner, base) {
		return nil
	}
	result, err := runner.RunWrite(ctx, "config", baseConfigKey(branch), base)
	if err != nil {
		return err
	}
	if result.Failed() {
		return fmt.Errorf("record the worktree's base: %s", result.Detail())
	}
	return nil
}

// isBranchRef says whether name is a local or a remote-tracking branch, by its own name.
func isBranchRef(ctx context.Context, runner Runner, name string) bool {
	if strings.TrimSpace(name) == "" || strings.HasPrefix(name, "-") {
		return false
	}
	result, err := runner.Run(ctx, "rev-parse", "--verify", "--quiet", "--symbolic-full-name", name)
	if err != nil || result.Failed() {
		return false
	}
	// The name must be the branch itself: HEAD and `@` resolve to the branch they point at, and
	// following "HEAD" from inside a worktree would follow the worktree.
	full := strings.TrimSpace(result.Stdout)
	return full == "refs/heads/"+name || full == "refs/remotes/"+name
}

// WorktreeBase is the branch recorded for the worktree at path, "" when none is.
func WorktreeBase(ctx context.Context, path string) string {
	runner := NewRunner(path)
	branch := checkedOutBranch(ctx, runner)
	if branch == "" {
		return ""
	}
	result, err := runner.Run(ctx, "config", "--get", baseConfigKey(branch))
	if err != nil || result.Failed() {
		return ""
	}
	return strings.TrimSpace(result.Stdout)
}

// SyncWorktree keeps the worktree at path up with the branch it was made from (AGT-041).
//
// Only a fast-forward is ever made, and only when the agent branch has no commits of its own: it
// creates no commit, and git refuses it rather than overwrite an uncommitted file. A branch with
// commits of its own is reported as diverged, for the person to merge or not.
func SyncWorktree(ctx context.Context, path string, opts SyncOptions) (WorktreeSync, error) {
	out := WorktreeSync{Status: SyncUntracked, Files: make([]string, 0), Commits: make([]string, 0)}
	runner := NewRunner(path)
	// Only an agent's branch follows a base: a detached HEAD, or a console opened in the person's
	// own checkout, is never moved.
	branch := checkedOutBranch(ctx, runner)
	if !strings.HasPrefix(branch, AgentBranchPrefix) {
		return out, nil
	}

	base := WorktreeBase(ctx, path)
	if base == "" {
		// A worktree made before the base was recorded: what the renderer saved is recorded now,
		// so the console's hook and the next start find it in git like any other.
		base = strings.TrimSpace(opts.FallbackBase)
		if base == "" || !isBranchRef(ctx, runner, base) {
			return out, nil
		}
		if err := recordWorktreeBase(ctx, runner, branch, base); err != nil {
			return out, err
		}
	}
	if !isBranchRef(ctx, runner, base) {
		return out, nil // the base branch was deleted
	}
	out.Base = base
	out.Target = syncTarget(ctx, runner, base)

	if busy, err := midOperation(ctx, runner); err != nil {
		return out, err
	} else if busy {
		out.Status = SyncBusy
		return out, nil
	}

	out.Ahead, out.Behind = aheadBehind(ctx, runner, out.Target, "HEAD")
	if out.Behind == 0 {
		out.Status = SyncCurrent
		return out, nil
	}
	if out.Ahead > 0 || opts.CheckOnly {
		out.Status = SyncBehind
		if out.Ahead > 0 {
			out.Status = SyncDiverged
		}
		out.Commits = commitsBetween(ctx, runner, "HEAD", out.Target)
		out.Files = filesBetween(ctx, runner, "HEAD", out.Target)
		return out, nil
	}

	before, err := headCommit(ctx, runner)
	if err != nil {
		return out, err
	}
	result, err := runner.RunWrite(ctx, "merge", "--ff-only", "--quiet", out.Target)
	if err != nil {
		return out, err
	}
	if result.Failed() {
		out.Status = SyncBlocked
		detail := result.Detail()
		out.Message = &detail
		out.Commits = commitsBetween(ctx, runner, "HEAD", out.Target)
		out.Files = filesBetween(ctx, runner, "HEAD", out.Target)
		return out, nil
	}
	out.Status = SyncAdvanced
	out.Commits = commitsBetween(ctx, runner, before, "HEAD")
	out.Files = filesBetween(ctx, runner, before, "HEAD")
	return out, nil
}

// checkedOutBranch is the short name of the branch checked out, "" when HEAD is detached.
func checkedOutBranch(ctx context.Context, runner Runner) string {
	result, err := runner.Run(ctx, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || result.Failed() {
		return ""
	}
	return strings.TrimSpace(result.Stdout)
}

// syncTarget is the ref a worktree is compared with: its base, or the base's upstream when the
// upstream already holds everything the base does — a pull request merged on the host moves
// `origin/main` at the next fetch while the local `main` waits for a pull.
func syncTarget(ctx context.Context, runner Runner, base string) string {
	upstream, err := runner.Run(ctx, "rev-parse", "--abbrev-ref", "--symbolic-full-name", base+"@{upstream}")
	if err != nil || upstream.Failed() {
		return base
	}
	up := strings.TrimSpace(upstream.Stdout)
	if up == "" || up == base {
		return base
	}
	contained, err := runner.Run(ctx, "merge-base", "--is-ancestor", base, up)
	if err != nil || contained.Failed() {
		return base
	}
	return up
}

// midOperation says whether a merge, rebase, cherry-pick or revert is half done in the checkout.
func midOperation(ctx context.Context, runner Runner) (bool, error) {
	for _, name := range []string{"MERGE_HEAD", "rebase-merge", "rebase-apply", "CHERRY_PICK_HEAD", "REVERT_HEAD"} {
		result, err := runner.Run(ctx, "rev-parse", "--git-path", name)
		if err != nil {
			return false, err
		}
		if result.Failed() {
			return false, fmt.Errorf("locate %s: %s", name, result.Detail())
		}
		p := strings.TrimSpace(result.Stdout)
		if !filepath.IsAbs(p) {
			p = filepath.Join(runner.Repo(), p) // relative to the checkout `-C` named
		}
		if _, err := os.Stat(p); err == nil {
			return true, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, fmt.Errorf("check %s: %w", name, err)
		}
	}
	return false, nil
}

// commitsBetween lists what `to` has that `from` lacks, newest first, at most maxSyncCommits.
func commitsBetween(ctx context.Context, runner Runner, from, to string) []string {
	out := make([]string, 0)
	result, err := runner.Run(ctx, "log", "--format=%h %s", "-n", strconv.Itoa(maxSyncCommits), from+".."+to)
	if err != nil || result.Failed() {
		return out
	}
	for line := range strings.SplitSeq(strings.TrimSpace(result.Stdout), "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// filesBetween lists the paths that differ between two commits.
func filesBetween(ctx context.Context, runner Runner, from, to string) []string {
	out := make([]string, 0)
	result, err := runner.Run(ctx, "diff", "--name-only", from, to)
	if err != nil || result.Failed() {
		return out
	}
	for line := range strings.SplitSeq(strings.TrimSpace(result.Stdout), "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// maxNoteFiles caps the paths named in a note to an agent; the rest are counted.
const maxNoteFiles = 15

// FollowBaseForAgent keeps the worktree an agent console runs in up with its base and says, in a
// line the agent reads, what that changed (AGT-041). "" when there is nothing to say: no recorded
// base, nothing moved, or git could not tell — a console is never held up over this.
func FollowBaseForAgent(ctx context.Context, cwd string) string {
	got, err := SyncWorktree(ctx, cwd, SyncOptions{})
	if err != nil {
		return ""
	}
	return got.AgentNote()
}

// AgentNote is what an agent is told about its worktree and its base, "" when nothing moved.
func (s WorktreeSync) AgentNote() string {
	from := "`" + s.Base + "`"
	if s.Target != "" && s.Target != s.Base {
		from += " (as `" + s.Target + "`)"
	}
	files := noteFiles(s.Files)
	switch s.Status {
	case SyncAdvanced:
		return fmt.Sprintf("CodeFlow: %s moved since this worktree last followed it, and the worktree was fast-forwarded "+
			"to it (%s). Files changed: %s. Read them again before relying on anything you saw of them earlier.",
			from, plural(s.Behind, "commit"), files)
	case SyncDiverged:
		return fmt.Sprintf("CodeFlow: %s has %s this worktree lacks, and this branch has commits of its own, so it was "+
			"not updated. Files that differ: %s. Tell the person before relying on them; whether to merge %s in is "+
			"theirs to decide.", from, plural(s.Behind, "commit"), files, s.Target)
	case SyncBlocked:
		return fmt.Sprintf("CodeFlow: %s has %s this worktree lacks; fast-forwarding was refused because uncommitted "+
			"changes here touch the same files: %s. Tell the person before relying on those files.",
			from, plural(s.Behind, "commit"), files)
	default:
		return ""
	}
}

func noteFiles(files []string) string {
	if len(files) == 0 {
		return "none listed"
	}
	if len(files) <= maxNoteFiles {
		return strings.Join(files, ", ")
	}
	return strings.Join(files[:maxNoteFiles], ", ") + fmt.Sprintf(" and %d more", len(files)-maxNoteFiles)
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}
