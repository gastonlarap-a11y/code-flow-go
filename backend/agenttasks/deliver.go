package agenttasks

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// Handing a task's work over as one commit (TASK-025).
//
// Every turn that changes a worktree commits it (`Runner.record`): a pipeline's steps are judged
// against those commits and a step that is gone back to starts from them. They are checkpoints, and
// they read like checkpoints — the same subject once per turn. What the person takes is the work,
// so before it leaves the worktree its commits are replaced by one, of the files they choose, under
// the message they write.

var (
	// ErrNoWorktree refuses to hand over a task that never worked in a worktree of its own: what it
	// changed is in the person's checkout, where committing is theirs to do.
	ErrNoWorktree = errors.New("this task has no worktree of its own to hand over")
	// ErrNothingChosen refuses a commit of no file.
	ErrNothingChosen = errors.New("choose at least one file to commit")
	// ErrNoMessage refuses a commit with no message.
	ErrNoMessage = errors.New("write the commit's message")
)

// Deliver replaces what the task's worktree holds since the commit it was made from by one commit
// of paths, with message. It answers the task as it stands afterwards.
//
// Refused while the task is being worked on: the turn would commit under it.
func (r *Runner) Deliver(ctx context.Context, taskID, message string, paths []string) (Task, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return Task{}, ErrNoMessage
	}
	chosen := make([]string, 0, len(paths))
	for _, path := range paths {
		if path = strings.TrimSpace(path); path != "" {
			chosen = append(chosen, path)
		}
	}
	if len(chosen) == 0 {
		return Task{}, ErrNothingChosen
	}

	task, err := r.store.Get(ctx, taskID)
	if err != nil {
		return Task{}, err
	}
	// Claimed for as long as the commit takes, so a turn cannot start under it.
	if _, err := r.claim(ctx, task.ID, true); err != nil {
		return Task{}, err
	}
	defer r.release(task.ID)

	site, found, err := r.worktreeOf(ctx, task.ID)
	if err != nil {
		return Task{}, err
	}
	if !found {
		return Task{}, ErrNoWorktree
	}
	if err := r.place.Squash(ctx, site.WorkPath, site.Base, message, chosen); err != nil {
		return Task{}, err
	}
	r.announce(ctx, task.ID)
	return r.store.Get(ctx, task.ID)
}

// worktreeOf is the worktree a task's turns worked in, from its latest turn that had one.
func (r *Runner) worktreeOf(ctx context.Context, taskID string) (Run, bool, error) {
	runs, err := r.store.Runs(ctx, taskID)
	if err != nil {
		return Run{}, false, err
	}
	for _, run := range slices.Backward(runs) {
		if run.Branch != "" && run.Base != "" && run.WorkPath != "" {
			return run, true, nil
		}
	}
	return Run{}, false, nil
}
