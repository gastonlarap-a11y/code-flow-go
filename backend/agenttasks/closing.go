package agenttasks

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
)

// A group's closing (TASK-020). The context steps a pipeline ends with update folders outside the
// repository, so in a race or a team they are not each task's to run: the contenders and the parts
// stop before them (job.holdClosing), and they run once, when it is known which work stays — the
// contender that is kept, or everything the team merged.

// stepClosing is the step a team's card stands on while its closing runs.
const stepClosing = "closing"

// owesClosing answers the step a task's pipeline is to go on at to run its closing, and whether
// it has one to run: the task finished everything before it while it was one of a race, and the
// checkout it worked in is still there to be read.
func (r *Runner) owesClosing(ctx context.Context, task Task) (Step, int, bool) {
	if task.Pipeline == "" || task.Pipeline == pipelineTeam || task.Status != StatusReview || task.Progress == nil {
		return Step{}, 0, false
	}
	pipeline, err := r.store.Pipeline(ctx, task.WorkspaceID, task.Pipeline)
	if err != nil {
		return Step{}, 0, false // a pipeline deleted since has no closing to run
	}
	closing := pipeline.closingAt()
	switch {
	case closing == len(pipeline.Steps):
		return Step{}, 0, false
	case task.Progress.State != ProgressDone || task.Progress.StepIndex != closing:
		return Step{}, 0, false
	case task.Run == nil || !isDir(task.Run.WorkPath):
		return Step{}, 0, false
	}
	return pipeline.Steps[closing], closing, true
}

// runClosing goes on with a kept contender's pipeline at its closing. The run is left as one that
// stopped before that step, which starting the task then goes on from — the way any halted
// pipeline is resumed, so a closing that cannot start, or stops, is resumed the same way and
// retries the closing alone.
func (r *Runner) runClosing(ctx context.Context, task Task, step Step, index int) (Task, error) {
	progress := *task.Progress
	progress.Step, progress.StepIndex, progress.State, progress.Note = step.ID, index+1, ProgressHalted, ""
	if err := r.store.SetPipeline(ctx, task.ID, task.Pipeline, &progress); err != nil {
		return Task{}, err
	}
	if _, err := r.Start(ctx, StartRequest{TaskID: task.ID}); err != nil {
		// The contender is kept all the same: its closing waits on the person, with the reason.
		progress.Note = err.Error()
		if err := r.store.SetPipeline(ctx, task.ID, task.Pipeline, &progress); err != nil {
			return Task{}, err
		}
		r.settle(ctx, task.ID, StatusActive, task.Result)
		r.announce(ctx, task.ID)
	}
	return r.store.Get(ctx, task.ID)
}

// closeTeam runs the closing of a team's pipeline, once, on everything its parts merged: each
// context step as a turn of the lead's task, in its folder, reading a checkout of the integration
// branch that is made for it and removed afterwards. A step that already ran is not run again, so
// going on with a team that halted here retries only what is left. It answers why it stopped.
func (r *Runner) closeTeam(ctx context.Context, team *Team, lead Task) error {
	if team.Pipeline == "" {
		return nil
	}
	readCtx, cancel := after(ctx, 10*time.Second)
	pipeline, err := r.store.Pipeline(readCtx, lead.WorkspaceID, team.Pipeline)
	cancel()
	if err != nil {
		return fmt.Errorf("the team's pipeline could not be read: %w", err)
	}
	closing := pipeline.Steps[pipeline.closingAt():]
	team.ClosingSteps = len(closing)
	ran := make(map[string]bool, len(team.Closing))
	for _, update := range team.Closing {
		ran[update.Step] = true
	}
	left := make([]Step, 0, len(closing))
	for _, step := range closing {
		if !ran[step.ID] {
			left = append(left, step)
		}
	}
	if len(left) == 0 {
		return nil
	}
	r.saveTeam(ctx, team)

	openCtx, cancel := after(ctx, time.Minute)
	name := strings.Replace(worktreeName(lead.Title, time.Now()), "task-", "closing-", 1)
	path, _, _, err := r.place.Open(openCtx, team.Repo, name, team.Branch)
	cancel()
	if err != nil {
		return fmt.Errorf("the team's work could not be checked out to be read: %w", err)
	}
	defer func() {
		// Only read from, so it holds nothing; one left behind is listed with the other worktrees.
		discardCtx, cancel := after(ctx, time.Minute)
		defer cancel()
		_ = r.place.Discard(discardCtx, team.Repo, path)
	}()
	where := site{repo: team.Repo, path: path, base: r.teamBase(ctx, team)}

	parts := make([]string, 0, len(team.Items))
	for _, item := range team.Items {
		parts = append(parts, "- "+item.Title)
	}
	summary := strings.TrimSpace(team.Summary + "\n\nA team did it in these parts, all merged:\n" + strings.Join(parts, "\n"))

	for _, step := range left {
		if ctx.Err() != nil {
			return errors.New("stopped")
		}
		prompt, halt := r.contextPrompt(ctx, step, where, goalOf(lead), summary, "", false)
		if halt != "" {
			return errors.New(halt)
		}
		saveCtx, cancel := after(ctx, 10*time.Second)
		// In the repository, like the lead's own turn: the checkout it reads is gone afterwards.
		run, err := r.store.BeginRun(saveCtx, Run{
			TaskID: lead.ID, State: RunQueued, Step: step.ID, RepoPath: team.Repo, WorkPath: team.Repo, Prompt: prompt,
		})
		cancel()
		if err != nil {
			return fmt.Errorf("step %q could not be recorded: %w", step.ID, err)
		}
		role := r.roleOf(ctx, lead.WorkspaceID, step.Role)
		turn := Turn{
			Prompt: run.Prompt, WorkDir: step.Folder, SystemPrompt: withRole(ContextStepSystemPrompt, role),
			Folders: []extradirs.Dir{{Path: path}},
		}
		turn.Provider, turn.Model, turn.Effort = castAs(role, team.startedWith())
		run = r.turn(ctx, run, turn)
		switch {
		case run.State == RunStopped:
			return errors.New("stopped")
		case run.State != RunDone:
			return fmt.Errorf("step %q: %s", step.ID, turnEnd(run))
		}

		listCtx, cancel := after(ctx, time.Minute)
		files, err := r.place.ContextFolder(listCtx, team.Repo, step.Folder)
		cancel()
		if err != nil {
			return fmt.Errorf("what step %q changed in %s could not be read: %w", step.ID, step.Folder, err)
		}
		team.Closing = append(team.Closing, FolderUpdate{Step: step.ID, Folder: step.Folder, Files: files, Summary: run.Text})
		r.saveTeam(ctx, team)
	}
	return nil
}

// teamBase is the commit the team's integration branch was made from, for its closing to be told
// what the team changed: the one its first part started from, before anything was merged. Blank
// when no part says — the closing then reads the checkout without a diff.
func (r *Runner) teamBase(ctx context.Context, team *Team) string {
	readCtx, cancel := after(ctx, 10*time.Second)
	defer cancel()
	tasks, err := r.store.GroupTasks(readCtx, team.GroupID) // oldest first
	if err != nil {
		return ""
	}
	for _, task := range tasks {
		if task.ID != team.TaskID && task.Run != nil && task.Run.Base != "" {
			return task.Run.Base
		}
	}
	return ""
}
