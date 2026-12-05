package agenttasks

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
)

// Running a pipeline (TASK-009, TASK-010): one step after another in the task's worktree, each an
// unattended turn with its own row, until the last one passes or something stops it.

// ReadOnlySystemPrompt is what a step that only reads is told besides its task.
const ReadOnlySystemPrompt = `You are working on a task unattended, in the current directory, which is a git checkout made for it. Nobody is watching and nobody can answer a question: decide, and say what you decided.

- You may only read: do not change, create or delete any file.
- Follow the repository's own instructions (AGENTS.md, CLAUDE.md) when judging what belongs in it.
- Ground what you say in the code you read: name files and lines.`

// ContextStepSystemPrompt is what a step that updates a context folder is told besides its task
// (TASK-020). The turn runs in the folder, not in the task's checkout.
const ContextStepSystemPrompt = `You are working unattended in the current directory, which is a folder outside the repository a task was just worked on in. Your job is to bring this folder up to date with that work, as asked below. Nobody is watching and nobody can answer a question: decide, and say what you decided.

- Change only files in the current directory. The task's checkout is there to be read: do not change anything in it.
- Do not commit, push or publish anything. Leave what you change uncommitted: a person reads it before it is kept.
- Follow this folder's own instructions (AGENTS.md, CLAUDE.md, README) and its existing structure and style.
- If nothing here needs to change, change nothing and say so. That is a valid result.
- End with what you changed and why, in a few lines.`

// Check is how the project's verification command judged a checkout.
type Check struct {
	Command string
	Passed  bool
	// Output is the end of what the command printed.
	Output string
}

// site is where a task is worked on.
type site struct {
	repo   string
	path   string
	branch string
	// base is the commit the worktree was made from; empty in the project's own folder.
	base string
	// session is the conversation the task's last turn there left, to go on from.
	session string
}

// job is one run of a pipeline for a task.
type job struct {
	task     Task
	pipeline Pipeline
	site     site
	request  StartRequest
	started  time.Time

	// sessions holds each step's conversation, so a step that is gone back to goes on with what it
	// already knows instead of reading the repository again.
	sessions map[string]string
	// fails counts how many times each step did not pass.
	fails      map[string]int
	dispatches int
	// pauses counts how many times this run waited for the engine's quota (TASK-016).
	pauses   int
	spentUSD float64
	// plan is the last plan step's answer, handed to the work steps.
	plan string
	// notes are what a reviewer said that does not hold the work, kept for the card.
	notes string
	// summary is the last work step's own account.
	summary string
	// required is what the last review required, to tell a round that repeats it.
	required string
	// updated is what the context steps left uncommitted in their folders, in the order they ran.
	updated []FolderUpdate
}

// stepOutcome is what a finished step means for the pipeline.
type stepOutcome struct {
	passed bool
	// feedback is what the step the work goes back to is told.
	feedback string
	// halt, when not empty, stops the pipeline whatever passed says.
	halt string
}

// runPipeline runs the steps from index on. first is the turn already recorded for that step;
// feedback is what it is told instead of its usual prompt, when the pipeline is being resumed.
func (r *Runner) runPipeline(ctx context.Context, j *job, index int, first Run) {
	run := first
	feedback := ""
	begun := true

	for {
		step := j.pipeline.Steps[index]
		if !begun {
			var halt string
			if run, halt = r.beginStep(ctx, j, step, feedback); halt != "" {
				r.halt(ctx, j, step, index, halt)
				return
			}
		}
		begun = false
		j.dispatches++
		r.progress(ctx, j, step, index, ProgressRunning, "")

		who := step.Role
		if step.Kind == StepWork && j.request.Role != "" {
			who = j.request.Role // a team's item is written by the role its lead gave it
		}
		role := r.roleOf(ctx, j.task.WorkspaceID, who)
		turn := Turn{
			Prompt: run.Prompt, WorkDir: j.site.path, SessionID: run.SessionID,
			Provider: firstOf(role.Provider, j.request.Provider), Model: firstOf(role.Model, j.request.Model),
			SystemPrompt: withRole(SystemPrompt, role),
		}
		switch step.Kind {
		case StepWork:
		case StepContext:
			// In the folder it updates, with the task's checkout handed over to be read and no
			// more: the folder's own rules are the ones in force there (TASK-020).
			turn.WorkDir, turn.SystemPrompt = step.Folder, withRole(ContextStepSystemPrompt, role)
			turn.Folders = []extradirs.Dir{{Path: j.site.path}}
		case StepReview:
			turn.ReadOnly, turn.SystemPrompt, turn.Schema = true, withRole(ReadOnlySystemPrompt, role), VerdictSchema
		default:
			turn.ReadOnly, turn.SystemPrompt = true, withRole(ReadOnlySystemPrompt, role)
		}

		run = r.turn(ctx, run, turn)
		if run.SessionID != "" {
			j.sessions[step.ID] = run.SessionID
		}
		if run.CostUSD != nil {
			j.spentUSD += *run.CostUSD
		}
		if r.outOfQuota(run) {
			// Not the work failing (TASK-016): the same step, told the same thing, in the same
			// conversation, once the quota is due back.
			if !r.pause(ctx, j, step, index, run.Error) {
				return
			}
			continue
		}
		if run.State != RunDone {
			r.halt(ctx, j, step, index, turnEnd(run))
			return
		}

		outcome := r.judge(ctx, j, step, run)
		switch {
		case outcome.halt != "":
			r.halt(ctx, j, step, index, outcome.halt)
			return
		case outcome.passed:
			if index++; index == len(j.pipeline.Steps) {
				r.finish(ctx, j, step, index-1)
				return
			}
			feedback = ""
		default:
			j.fails[step.ID]++
			if j.fails[step.ID] > step.Retries {
				r.halt(ctx, j, step, index, fmt.Sprintf("step %q did not pass after %d attempts", step.ID, j.fails[step.ID]))
				return
			}
			if step.OnFail != "" {
				index = j.pipeline.index(step.OnFail)
			}
			feedback = outcome.feedback
		}
	}
}

// beginStep records the turn a step is about to take, or says why it may not take one.
func (r *Runner) beginStep(ctx context.Context, j *job, step Step, feedback string) (Run, string) {
	switch {
	case ctx.Err() != nil:
		return Run{}, "stopped"
	case j.dispatches >= maxDispatches:
		return Run{}, fmt.Sprintf("the pipeline started %d turns without finishing", maxDispatches)
	case j.pipeline.MaxMinutes > 0 && time.Since(j.started) > time.Duration(j.pipeline.MaxMinutes)*time.Minute:
		return Run{}, fmt.Sprintf("the pipeline ran past its %d minutes", j.pipeline.MaxMinutes)
	case j.pipeline.MaxUSD > 0 && j.spentUSD >= j.pipeline.MaxUSD:
		return Run{}, fmt.Sprintf("the pipeline spent its budget of USD %.2f", j.pipeline.MaxUSD)
	}

	prompt, halt := r.stepPrompt(ctx, j, step, feedback)
	if halt != "" {
		return Run{}, halt
	}
	saveCtx, cancel := after(ctx, 10*time.Second)
	defer cancel()
	run, err := r.store.BeginRun(saveCtx, Run{
		TaskID: j.task.ID, State: RunQueued, Step: step.ID, SessionID: j.sessions[step.ID],
		RepoPath: j.site.repo, WorkPath: j.site.path, Branch: j.site.branch, Base: j.site.base, Prompt: prompt,
	})
	if err != nil {
		return Run{}, "the step could not be recorded: " + err.Error()
	}
	return run, ""
}

// stepPrompt is what a step's turn is told.
func (r *Runner) stepPrompt(ctx context.Context, j *job, step Step, feedback string) (prompt, halt string) {
	goal := goalOf(j.task)
	switch step.Kind {
	case StepPlan:
		return "Write an implementation plan for the task below. Do not change any file.\n\n" +
			"State the files to touch, the order of the work, how it will be verified, and what is out of scope.\n\n" +
			"Task:\n" + goal, ""

	case StepReview:
		diffCtx, cancel := after(ctx, time.Minute)
		defer cancel()
		changes, err := r.place.Changes(diffCtx, j.site.path, j.site.base, 0)
		if err != nil {
			return "", "the change could not be read for review: " + err.Error()
		}
		if strings.TrimSpace(changes) == "" {
			return "", "there is no change to review: the work left the checkout as it was"
		}
		return "Review the change below, made in this checkout for the task that follows. Open the files it touches " +
			"and whatever calls them before you judge.\n\n" +
			"Answer \"fix\" only if something must change before this can be merged, and put each such thing in `must` " +
			"with its file and line. What would improve it without holding it goes in `should`; taste goes in `nit`. " +
			"A change with nothing to require is \"ok\" — that is a valid result, not a failure to look. " +
			"Leave a list empty when you have nothing for it: never fill one with praise or with a statement that something is fine.\n\n" +
			"Task:\n" + goal + "\n\nChange:\n" + changes + answerShape(VerdictShape), ""

	case StepContext:
		checkCtx, cancel := after(ctx, time.Minute)
		defer cancel()
		pending, err := r.place.ContextFolder(checkCtx, j.site.repo, step.Folder)
		if err != nil {
			return "", fmt.Sprintf("step %q cannot update %s: %s", step.ID, step.Folder, err.Error())
		}
		if len(pending) > 0 {
			// What the step leaves is told apart from what was there by there being nothing there.
			return "", fmt.Sprintf("step %q found %d uncommitted file(s) in %s: commit or discard them there, then resume",
				step.ID, len(pending), step.Folder)
		}

		var prompt strings.Builder
		prompt.WriteString(strings.TrimSpace(step.Prompt))
		prompt.WriteString("\n\nThe task that was just worked on:\n")
		prompt.WriteString(goal)
		fmt.Fprintf(&prompt, "\n\nIts checkout is %s — read it for anything the summary below leaves out.", j.site.path)
		if j.summary != "" {
			prompt.WriteString("\n\nThe work's own account:\n")
			prompt.WriteString(j.summary)
		}
		// Best effort: in the project's own folder there is no starting commit to compare with,
		// and the checkout itself is there to be read.
		if changes, err := r.place.Changes(checkCtx, j.site.path, j.site.base, 0); err == nil && strings.TrimSpace(changes) != "" {
			prompt.WriteString("\n\nWhat it changed:\n")
			prompt.WriteString(changes)
		}
		if feedback != "" {
			prompt.WriteString("\n\nThe person adds:\n")
			prompt.WriteString(feedback)
		}
		return prompt.String(), ""

	default:
		if feedback != "" {
			return feedback, ""
		}
		if j.plan != "" {
			return goal + "\n\nFollow this plan. Where the code contradicts it, the code wins — say what you did instead.\n\n" + j.plan, ""
		}
		return goal, ""
	}
}

// judge decides whether a finished step passed, and what the step the work goes back to is told.
func (r *Runner) judge(ctx context.Context, j *job, step Step, run Run) stepOutcome {
	switch step.Kind {
	case StepPlan:
		j.plan = run.Text
		return stepOutcome{passed: true}

	case StepReview:
		verdict, ok := parseVerdict(run.Text)
		if !ok {
			return stepOutcome{halt: "the reviewer's answer could not be read as a verdict"}
		}
		j.notes = remarks(append(verdict.Should, verdict.Nit...))
		if verdict.Verdict == "ok" {
			return stepOutcome{passed: true}
		}
		required := remarks(verdict.Must)
		if required == "" {
			// "fix" with nothing named is not something anyone can act on.
			return stepOutcome{halt: "the reviewer asked for a fix without saying what"}
		}
		// The same requirements twice running is two agents that will not agree: another round
		// would spend a turn each to say it again.
		if required == j.required {
			return stepOutcome{halt: "the reviewer required the same fixes twice and the work did not make them:\n" + required}
		}
		j.required = required
		return stepOutcome{feedback: "A reviewer read your change for this task and requires the fixes below before it can be merged. " +
			"Make them, verify, and say what you changed. If one of them is wrong, say why instead of making it.\n\n" + required}

	case StepContext:
		// Nothing is committed in the folder, here or anywhere: what the step left is listed for
		// the person, who decides what becomes of it.
		listCtx, cancel := after(ctx, time.Minute)
		defer cancel()
		files, err := r.place.ContextFolder(listCtx, j.site.repo, step.Folder)
		if err != nil {
			return stepOutcome{halt: fmt.Sprintf("what step %q changed in %s could not be read: %s", step.ID, step.Folder, err.Error())}
		}
		j.updated = append(j.updated, FolderUpdate{Step: step.ID, Folder: step.Folder, Files: files, Summary: run.Text})
		return stepOutcome{passed: true}

	default:
		j.summary = run.Text
		r.record(ctx, run, j.task.Title)
		if !step.Check || j.task.ProjectID == nil {
			return stepOutcome{passed: true}
		}
		check, has := r.place.Verify(ctx, *j.task.ProjectID, j.site.path)
		if !has || check.Passed {
			return stepOutcome{passed: true}
		}
		if ctx.Err() != nil {
			return stepOutcome{halt: "stopped"}
		}
		return stepOutcome{feedback: fmt.Sprintf("The project's verification command was run on your change and FAILED:\n\n$ %s\n%s\n\n"+
			"Correct your change so that it passes. Fix the code, not the check: do not delete, skip or weaken a test.",
			check.Command, check.Output)}
	}
}

// finish closes a pipeline whose last step passed: the card goes to Review with the work's own
// account, and what the reviewer noted without requiring.
func (r *Runner) finish(ctx context.Context, j *job, step Step, index int) {
	r.progress(ctx, j, step, index, ProgressDone, "")
	result := j.summary
	if j.notes != "" {
		result = strings.TrimSpace(result + "\n\nReviewer's notes:\n" + j.notes)
	}
	for _, update := range j.updated {
		result = strings.TrimSpace(result + "\n\n" + update.account())
	}
	r.settle(ctx, j.task.ID, StatusReview, result)
	r.announce(ctx, j.task.ID)
}

// halt stops a pipeline short: the task stays active — the board's "Needs you" — and says why.
func (r *Runner) halt(ctx context.Context, j *job, step Step, index int, note string) {
	r.progress(ctx, j, step, index, ProgressHalted, note)
	r.announce(ctx, j.task.ID)
}

func (r *Runner) progress(ctx context.Context, j *job, step Step, index int, state, note string) {
	r.progressUntil(ctx, j, step, index, state, note, nil)
}

// progressUntil is progress for a state that ends by itself at a known time.
func (r *Runner) progressUntil(ctx context.Context, j *job, step Step, index int, state, note string, resumeAt *time.Time) {
	saveCtx, cancel := after(ctx, 10*time.Second)
	defer cancel()
	// A state that cannot be written is one the card does not show; the pipeline goes on.
	_ = r.store.SetPipeline(saveCtx, j.task.ID, j.pipeline.ID, &Progress{
		Step: step.ID, StepIndex: index + 1, Steps: len(j.pipeline.Steps),
		Attempt: j.fails[step.ID] + 1, Dispatches: j.dispatches, State: state, Note: note, ResumeAt: resumeAt,
		Updated: append(make([]FolderUpdate, 0, len(j.updated)), j.updated...),
	})
}

// roleOf is who does a step: the workspace's own agent of that role when it has one, else the
// built-in role, else nobody in particular.
func (r *Runner) roleOf(ctx context.Context, workspaceID, id string) Role {
	if id == "" {
		return Role{}
	}
	lookup, cancel := after(ctx, 10*time.Second)
	defer cancel()
	if role, found := r.place.Role(lookup, workspaceID, id); found {
		return role
	}
	role, _ := builtinRole(id)
	return role
}

func withRole(system string, role Role) string {
	if role.Prompt == "" {
		return system
	}
	return system + "\n\n" + role.Prompt
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// turnEnd says why a turn that did not finish stopped the pipeline.
func turnEnd(run Run) string {
	if run.State == RunStopped {
		return "stopped"
	}
	return run.Error
}

// parseVerdict reads a review step's answer. An engine held to the schema answers the object
// alone; one that is not may wrap it in prose or a fence, so the outermost object is what is read.
func parseVerdict(text string) (Verdict, bool) {
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return Verdict{}, false
	}
	var verdict Verdict
	if json.Unmarshal([]byte(text[start:end+1]), &verdict) != nil {
		return Verdict{}, false
	}
	if verdict.Verdict != "ok" && verdict.Verdict != "fix" {
		return Verdict{}, false
	}
	return verdict, true
}
