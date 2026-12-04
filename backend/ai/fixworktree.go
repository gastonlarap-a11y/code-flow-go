package ai

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/proc"
)

// Fixing a finding somewhere apart (AI-062).
//
// "Fix with AI" edits the working tree, which is right when the person is on the branch the
// finding is about and wrong when they are not: the fix for a pull request's branch used to need
// their checkout moved there first, and was refused outright if they had work in progress. Here
// the fix happens in a worktree of that branch. Their checkout is never touched, the change can be
// checked by the project's own command before anyone reads it, and it ends as one commit on a
// branch of its own — to merge or to throw away.

const (
	// verifyTimeout bounds the project's verification command. A suite that takes longer than this
	// is not one to wait on inside a click.
	verifyTimeout = 10 * time.Minute
	// verifyOutputChars is how much of the command's output is kept, from the end: where a test
	// runner says what failed.
	verifyOutputChars = 4000

	// settingFixVerifyCommand is the per-project key, completed with the project's id.
	settingFixVerifyCommand = "fix_verify_command:"
)

// FixWorktrees is the place apart. Declared here, at the consumer: this package asks for a
// directory to work in and for the result to be recorded, and knows nothing else about git.
type FixWorktrees interface {
	// Open creates a worktree of repo on a new branch from base and answers where it is.
	Open(ctx context.Context, repo, name, base string) (path, branch string, err error)
	// Commit records everything changed in the worktree and reports whether anything was.
	Commit(ctx context.Context, path, message string) (bool, error)
	// Discard removes a worktree nothing came of, and its branch.
	Discard(ctx context.Context, repo, path string) error
}

// WorktreeFix is what a fix made apart came to.
type WorktreeFix struct {
	// Text is the engine's own one or two lines on what it did.
	Text string `json:"text"`
	// Branch and Path are empty when nothing was changed and the worktree was removed.
	Branch string `json:"branch"`
	Path   string `json:"path"`
	// Committed is whether the change is recorded on Branch. False with a Path means the commit
	// itself failed and the change is still there, uncommitted; CommitError says why.
	Committed   bool   `json:"committed"`
	CommitError string `json:"commit_error"`
	// Verification is nil when the project has no verification command.
	Verification *FixVerification `json:"verification"`
}

// FixVerification is how the project's own command judged the fix.
type FixVerification struct {
	Command string `json:"command"`
	Passed  bool   `json:"passed"`
	// Repaired: the first attempt failed the command and the engine was given one turn to correct it.
	Repaired bool `json:"repaired"`
	// Output is the end of the command's last output. Empty when it passed.
	Output string `json:"output"`
}

// WorktreeFixRequest names the fix and where it belongs.
type WorktreeFixRequest struct {
	RunID         string
	ProjectID     string
	Repo          string
	FindingPrompt string
	// Branch is the branch the finding is about — a pull request's source branch.
	Branch string
	// Label is a few words naming the finding, for the commit's subject.
	Label string
}

// verifier runs the project's command in a directory. A seam so a test does not need a shell.
type verifier func(ctx context.Context, dir, command string) (passed bool, output string)

// FixVerifyCommand is the command a project's fixes are checked with, "" when it has none.
func (r Router) FixVerifyCommand(ctx context.Context, projectID string) string {
	return r.setting(ctx, settingFixVerifyCommand+projectID)
}

// FixInWorktree applies a finding's fix in a worktree of its branch.
//
// In order: the worktree is opened from the branch as the remote has it, falling back to the local
// one; the engine applies the fix there; the project's verification command, when it has one, is
// run, and a failure buys the engine exactly one turn to correct its own change before the command
// is run again; then whatever changed is committed. A fix that still fails its check is committed
// all the same and reported as failing — it is on a branch of its own, where reading it costs
// nothing and losing it would cost the run. A fix that changed nothing leaves no worktree behind.
func (o Operations) FixInWorktree(ctx context.Context, worktrees FixWorktrees, request WorktreeFixRequest) (WorktreeFix, error) {
	return o.fixInWorktree(ctx, worktrees, request, RunVerification)
}

func (o Operations) fixInWorktree(ctx context.Context, worktrees FixWorktrees, request WorktreeFixRequest, verify verifier) (WorktreeFix, error) {
	if worktrees == nil {
		return WorktreeFix{}, errors.New("no worktree support available")
	}
	name := fixWorktreeName(request.Branch, time.Now())
	path, branch, err := worktrees.Open(ctx, request.Repo, name, "origin/"+request.Branch)
	if err != nil {
		// Never pushed, or never fetched: the local branch is the only one there is.
		if path, branch, err = worktrees.Open(ctx, request.Repo, name, request.Branch); err != nil {
			return WorktreeFix{}, err
		}
	}

	text, err := o.ApplyFindingFix(ctx, request.RunID, request.FindingPrompt, path)
	if err != nil {
		// A stopped or failed run: nothing worth keeping is promised, and a worktree per abandoned
		// attempt is clutter the person would have to find and delete.
		_ = worktrees.Discard(ctx, request.Repo, path) // best effort: the run's own error is the one to report
		return WorktreeFix{}, err
	}
	fix := WorktreeFix{Text: text, Branch: branch, Path: path}

	if command := o.router.FixVerifyCommand(ctx, request.ProjectID); command != "" {
		check := &FixVerification{Command: command}
		passed, output := verify(ctx, path, command)
		if !passed {
			check.Repaired = true
			if repaired, err := o.ApplyFindingFix(ctx, request.RunID, repairPrompt(request.FindingPrompt, command, output), path); err == nil {
				fix.Text = repaired
				passed, output = verify(ctx, path, command)
			}
		}
		check.Passed = passed
		if !passed {
			check.Output = output
		}
		fix.Verification = check
	}

	committed, err := worktrees.Commit(ctx, path, "fix(review): "+commitLabel(request.Label))
	switch {
	case err != nil:
		fix.CommitError = err.Error()
	case !committed:
		// The engine found nothing to change — the problem was already gone.
		_ = worktrees.Discard(ctx, request.Repo, path) // best effort: an empty worktree left behind harms nothing
		fix.Branch, fix.Path, fix.Verification = "", "", nil
	default:
		fix.Committed = true
	}
	return fix, nil
}

// repairPrompt is the one extra turn: the same finding, and what the project's command said.
func repairPrompt(findingPrompt, command, output string) string {
	return fmt.Sprintf(`%s

You already applied a fix for this finding in this working directory. The project's verification command was then run and FAILED:

$ %s
%s

Correct your change so that the command passes. Fix the code, not the check: do not delete, skip or weaken a test, and do not touch anything unrelated to this finding.`,
		findingPrompt, command, output)
}

// RunVerification runs the project's command through the platform's shell and answers whether it
// exited zero, with the end of what it printed. Exported for the check of an agent's worktree
// (AGT-023), which runs the same command the same way.
func RunVerification(ctx context.Context, dir, command string) (bool, string) {
	ctx, cancel := context.WithTimeout(ctx, verifyTimeout)
	defer cancel()

	shell, flag := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, flag = "cmd", "/C"
	}
	// The command is the project owner's own, typed into Settings for this repository — the same
	// trust as a script in its package.json. It gets proc's environment, which carries no
	// credential (SEC-007).
	cmd := proc.Command(ctx, shell, flag, command)
	cmd.Dir = dir
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output

	err := cmd.Run()
	if ctx.Err() != nil {
		_ = cmd.KillTree() // the shell's children outlive a cancelled context otherwise
	}
	text := tail(proc.DecodeLossyUTF8(output.Bytes()), verifyOutputChars)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return false, text + fmt.Sprintf("\n(stopped after %s)", verifyTimeout)
	}
	return err == nil, text
}

func tail(text string, limit int) string {
	text = strings.TrimSpace(text)
	if runes := []rune(text); len(runes) > limit {
		return "…" + string(runes[len(runes)-limit:])
	}
	return text
}

var unsafeNameChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// fixWorktreeName is `fix-<branch>-<time>`: readable in the worktree list, unique per attempt, and
// within what a worktree may be called (63 characters, no slashes).
func fixWorktreeName(branch string, now time.Time) string {
	stamp := strconv.FormatInt(now.Unix(), 36)
	slug := strings.Trim(unsafeNameChars.ReplaceAllString(branch, "-"), "-.")
	if room := 63 - len("fix--") - len(stamp); len(slug) > room {
		slug = strings.TrimRight(slug[:room], "-.")
	}
	if slug == "" {
		return "fix-" + stamp
	}
	return "fix-" + slug + "-" + stamp
}

// commitLabel keeps a commit subject to one short line.
func commitLabel(label string) string {
	label = strings.Join(strings.Fields(label), " ")
	if label == "" {
		return "apply a review finding"
	}
	if runes := []rune(label); len(runes) > 60 {
		label = string(runes[:60])
	}
	return label
}
