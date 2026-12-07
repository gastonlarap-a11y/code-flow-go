package agenttasks

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
)

// Running a pipeline (TASK-009, TASK-010): one step after another in the task's worktree, each an
// unattended turn with its own row, until the last one passes or something stops it.

// ReadOnlySystemPrompt is what a step that only reads is told besides its task.
var ReadOnlySystemPrompt = brief("system-readonly")

// ContextStepSystemPrompt is what a step that updates a context folder is told besides its task
// (TASK-020). The turn runs in the folder, not in the task's checkout.
var ContextStepSystemPrompt = brief("system-context")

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
	// fresh is a worktree this very start made: one to remove if the start then fails.
	fresh bool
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
	// summary is the last work step's own account; accounts is each work step's latest, by step,
	// for a pipeline where more than one writes (TASK-035).
	summary  string
	accounts map[string]string
	// required is what the last review required, to tell a round that repeats it; demanded is what
	// each review step required in its last round and has not yet seen made, which its next round
	// is reminded of (TASK-038). By step, because a pipeline may have two reviewers.
	required string
	demanded map[string]string
	// repaired is the review steps asked once already to answer again because their verdict could
	// not be read, until one is; repairing is that asking under way, read by the step's prompt.
	repaired  map[string]bool
	repairing bool
	// updated is what the context steps left uncommitted in their folders, in the order they ran.
	updated []FolderUpdate
	// review is how the last review step read (TASK-024); nil until one has answered.
	review *ReviewTally
	// asks counts how many times each step stopped to ask the person (TASK-022); questions is what
	// the step this run halted on asked, kept for the person to answer by choosing (TASK-041).
	asks      map[string]int
	questions []Question
	// objections are the ones raised in this run, in order (TASK-023); answering is the index of
	// the one whose objected step has not answered yet, -1 when there is none.
	objections []Objection
	answering  int
	// approvePlan stops the run after each plan for the person to approve it (TASK-028); awaiting
	// is what it is halted for, "" while it runs.
	approvePlan bool
	awaiting    string
	// said is what the person wrote on going on with the run, until the turn it begins is recorded
	// with it (TASK-041).
	said string
	// holdClosing ends the run before the pipeline's closing — the context steps it ends with —
	// because the task is one of a race or a team, which runs them once (TASK-020).
	holdClosing bool
	// redo is the step being repeated because it was refused something the person has since
	// allowed (TASK-044), until its turn is begun: what its folder holds uncommitted is its own.
	redo string
}

// refusedTo is what a step that has just passed was refused and the person is to decide on
// (TASK-044); none for a step that only reads — it is judged by its answer, and a reviewer that
// could not run something says so there — and for a task of a race or a team, whose card stands
// for the group and has no turn of its own to repeat.
func (j *job) refusedTo(step Step, run Run) []Refused {
	if j.holdClosing || (step.Kind != StepWork && step.Kind != StepContext) {
		return nil
	}
	return decidable(run.Activity)
}

// end is the index the run stops before: the pipeline's closing while it is held, its end otherwise.
func (j *job) end() int {
	if j.holdClosing {
		return j.pipeline.closingAt()
	}
	return len(j.pipeline.Steps)
}

// heeding is what a step's signal means for the pipeline.
type heeding struct {
	// halt, when not empty, stops the pipeline for the person.
	halt string
	// index is the step that runs next and feedback what it is told.
	index    int
	feedback string
}

// stepOutcome is what a finished step means for the pipeline.
type stepOutcome struct {
	passed bool
	// feedback is what the step the work goes back to is told.
	feedback string
	// halt, when not empty, stops the pipeline whatever passed says.
	halt string
	// again, when not empty, is what the same step is told in a turn that is not one of its
	// attempts: its answer could not be read, which says nothing about the work.
	again string
	// required is what a review that did not pass requires, as it stands; unsettled is the same
	// when the halt is a reviewer and an author that did not agree — which for a plan the person
	// approves is theirs to settle (TASK-042).
	required  string
	unsettled string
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
		turn := Turn{Prompt: run.Prompt, WorkDir: j.site.path, SessionID: run.SessionID, SystemPrompt: withRole(SystemPrompt, role)}
		turn.Provider, turn.Model, turn.Effort = castAs(role, j.request)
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

		// A question or an objection is not the step's work: nothing is judged, recorded or
		// committed for it (TASK-022, TASK-023).
		if signal, signalled := parseSignal(run.Text); signalled && step.Kind.heeds() {
			if next, heeded := j.heed(step, index, signal); heeded {
				if next.halt != "" {
					r.halt(ctx, j, step, index, next.halt)
					return
				}
				index, feedback = next.index, next.feedback
				continue
			}
		}
		if j.answering >= 0 && j.objections[j.answering].To == step.ID {
			j.objections[j.answering].Answer = clip(run.Text, maxObjectionAnswer)
			j.answering = -1
		}

		outcome := r.judge(ctx, j, step, run)
		switch {
		case outcome.unsettled != "":
			r.haltUnsettled(ctx, j, step, index, outcome.halt, outcome.unsettled)
			return
		case outcome.halt != "":
			r.halt(ctx, j, step, index, outcome.halt)
			return
		case outcome.again != "":
			feedback, j.repairing = outcome.again, true
		case outcome.passed:
			// A plan the person asked to approve is theirs before anything is built on it
			// (TASK-028), once the checks it has have passed it (TASK-042). A plan with nothing
			// after it has nothing to hold back.
			if plan, waits := j.planToApprove(step, index); waits {
				j.awaiting = AwaitingPlan
				r.halt(ctx, j, j.pipeline.Steps[plan], plan, planAwaits)
				return
			}
			// A step that wrote and was refused something stops here (TASK-044), before anything
			// is built on or judged from work the agent may not have been able to verify: the
			// person allows what it needed and has it repeated, or goes on without it.
			if refused := j.refusedTo(step, run); len(refused) > 0 {
				j.awaiting = AwaitingRefused
				r.halt(ctx, j, step, index, refusedAwaits(step, refused))
				return
			}
			if index++; index >= j.end() {
				r.finish(ctx, j, step, index-1)
				return
			}
			feedback = ""
		default:
			j.fails[step.ID]++
			if j.fails[step.ID] > step.Retries {
				r.haltUnsettled(ctx, j, step, index,
					fmt.Sprintf("step %q did not pass after %d attempts", step.ID, j.fails[step.ID]), outcome.required)
				return
			}
			if step.OnFail != "" {
				index = j.pipeline.index(step.OnFail)
			}
			feedback = outcome.feedback
		}
	}
}

// planToApprove reports whether the step at index, which has just passed, leaves a plan for the
// person to approve, and which step that plan is: the plan itself when nothing checks it, the last
// of its checks otherwise (TASK-042). Never a plan with nothing after it and its checks.
func (j *job) planToApprove(step Step, index int) (int, bool) {
	if !j.approvePlan {
		return 0, false
	}
	plan := index
	if step.Kind != StepPlan {
		checked, checks := j.pipeline.checkedPlan(step)
		if !checks {
			return 0, false
		}
		plan = checked
	}
	next := j.pipeline.afterPlan(plan)
	return plan, index == next-1 && next < len(j.pipeline.Steps)
}

// haltUnsettled stops a pipeline at a step that will not pass by itself. For a check of a plan the
// person asked to approve that is the approval itself (TASK-042): the plan reaches them as it
// stands, with what its check still requires said beside it, and going on, changing it or
// rejecting it is theirs — an agent's objection does not get to hold a plan from the one who
// decides on it. Anything else is an ordinary halt.
func (r *Runner) haltUnsettled(ctx context.Context, j *job, step Step, index int, why, required string) {
	plan, checks := j.pipeline.checkedPlan(step)
	if !checks || !j.approvePlan || required == "" || j.pipeline.afterPlan(plan) >= len(j.pipeline.Steps) {
		r.halt(ctx, j, step, index, why)
		return
	}
	j.awaiting = AwaitingPlan
	r.halt(ctx, j, j.pipeline.Steps[plan], plan,
		planAwaits+fmt.Sprintf("\n\nStep %q checked it and still requires:\n%s", step.ID, required))
}

// heed decides what a step's signal means, reporting false for one the step was not offered — which
// is then its ordinary answer.
func (j *job) heed(step Step, index int, signal Signal) (heeding, bool) {
	switch signal.Signal {
	case SignalAsk:
		if !j.mayAsk(step) {
			return heeding{}, false
		}
		if j.asks[step.ID] >= maxAsks {
			return heeding{halt: fmt.Sprintf("step %q asked again after its %d rounds of questions: answer it, or resume telling it to decide", step.ID, maxAsks)}, true
		}
		j.asks[step.ID]++
		j.questions = signal.Questions
		return heeding{halt: asked(step, signal.Questions)}, true

	case SignalObject:
		if step.ObjectTo == "" {
			return heeding{}, false
		}
		if signal.Evidence == "" {
			// It does not count, and saying so costs the step one of its attempts.
			j.fails[step.ID]++
			if j.fails[step.ID] > step.Retries {
				return heeding{halt: fmt.Sprintf("step %q objected to step %q without evidence: %s", step.ID, step.ObjectTo, signal.Claim)}, true
			}
			return heeding{index: index, feedback: "Your objection gave no evidence, so it does not count. Either do the step as it was given to you, " +
				"or object again with what shows it: a file and line, a command's output, an error."}, true
		}

		raised := Objection{From: step.ID, To: step.ObjectTo, Claim: signal.Claim, Evidence: signal.Evidence}
		rounds := 0
		for _, past := range j.objections {
			if past.From == raised.From && past.To == raised.To {
				rounds++
			}
		}
		if rounds >= maxObjectionRounds {
			return heeding{halt: fmt.Sprintf("steps %q and %q did not settle it in %d rounds — it is yours to decide. Resume saying which stands.\n\n%s\n\nAnd now:\n%s",
				raised.From, raised.To, maxObjectionRounds, j.objected(), raised.account())}, true
		}
		j.objections = append(j.objections, raised)
		j.answering = len(j.objections) - 1
		// The objector goes on from what stands after the answer, not from the turn that got stuck.
		delete(j.sessions, step.ID)
		return heeding{index: j.pipeline.index(step.ObjectTo), feedback: objectionFor(raised)}, true
	}
	return heeding{}, false
}

// objected is every objection of the run and its answer, for a card.
func (j *job) objected() string {
	accounts := make([]string, 0, len(j.objections))
	for _, objection := range j.objections {
		accounts = append(accounts, objection.account())
	}
	return strings.Join(accounts, "\n\n")
}

// settled is what the step is told about an objection of its own that its author has answered,
// "" when it raised none.
func (j *job) settled(step Step) string {
	for _, objection := range slices.Backward(j.objections) {
		if objection.From != step.ID || objection.Answer == "" {
			continue
		}
		note := fmt.Sprintf("\n\nAn earlier turn of this step objected to step %q: %s\nIts author has answered, and what you are given here is what stands now.",
			objection.To, objection.Claim)
		// A plan's answer is the plan itself, which the step is handed anyway.
		if to := j.pipeline.index(objection.To); to >= 0 && j.pipeline.Steps[to].Kind != StepPlan {
			note += "\n\nThe answer:\n" + objection.Answer
		}
		return note
	}
	return ""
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
	if step.Kind.heeds() {
		prompt += signalsNote(step, j.mayAsk(step), j.asks[step.ID])
	}
	saveCtx, cancel := after(ctx, 10*time.Second)
	defer cancel()
	// What the person said belongs to the turn it began, and to no turn after it.
	said := j.said
	j.said = ""
	run, err := r.store.BeginRun(saveCtx, Run{
		TaskID: j.task.ID, State: RunQueued, Step: step.ID, SessionID: j.sessions[step.ID],
		RepoPath: j.site.repo, WorkPath: j.site.path, Branch: j.site.branch, Base: j.site.base, Prompt: prompt, Message: said,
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
		// A step with an instruction of its own answers with what that asks for — a diagnosis, a
		// report — instead of an implementation plan (TASK-035). It still only reads.
		own := strings.TrimSpace(step.Prompt)
		if feedback != "" && own != "" {
			return feedback + "\n\nThen answer in full again, as your answer now stands — it replaces the earlier one. Do not change any file.\n\n" +
				"What this step is for:\n" + own + "\n\nTask:\n" + goal, ""
		}
		if feedback != "" {
			// The person's answer to its questions, or a later step's objection (TASK-022, TASK-023):
			// the plan that comes back is the whole plan, because it replaces the one before.
			return feedback + "\n\nThen answer with the complete plan as it now stands, under the same headings — it replaces the earlier one. Do not change any file.\n\n" +
				"Task:\n" + goal, ""
		}
		if own != "" {
			return own + "\n\nDo not change any file.\n\nTask:\n" + goal, ""
		}
		return brief("step-plan") + "\n\nTask:\n" + goal, ""

	case StepReview:
		if j.repairing {
			// Asked again in its own conversation, which holds the change: only why, and the shape.
			j.repairing = false
			return feedback, ""
		}
		if plan, checks := j.pipeline.checkedPlan(step); checks {
			return j.planCheck(step, j.pipeline.Steps[plan], goal)
		}
		diffCtx, cancel := after(ctx, time.Minute)
		defer cancel()
		changes, err := r.place.Changes(diffCtx, j.site.path, j.site.base, 0)
		if err != nil {
			return "", "the change could not be read for review: " + err.Error()
		}
		if strings.TrimSpace(changes) == "" {
			return "", nothingToReview(j.summary)
		}
		return j.reviewBrief(step) + "\n\nTask:\n" + goal + "\n\nChange:\n" + changes + answerShape(VerdictShape), ""

	case StepContext:
		redoing := j.redo == step.ID
		j.redo = ""
		return r.contextPrompt(ctx, step, j.site, goal, j.summary, feedback, redoing)

	default:
		if feedback != "" {
			return feedback, ""
		}
		var text strings.Builder
		text.WriteString(goal)
		if j.plan != "" {
			text.WriteString("\n\nFollow this plan. Where the code contradicts it, the code wins — say what you did instead.\n\n")
			text.WriteString(j.plan)
		}
		if own := strings.TrimSpace(step.Prompt); own != "" {
			text.WriteString(j.workSoFar())
			text.WriteString("\n\nFor this step:\n")
			text.WriteString(own)
		}
		text.WriteString(j.settled(step))
		return text.String(), ""
	}
}

// reviewBrief is how a review step is told to review (TASK-038). From its second round on it is
// first reminded what it required the round before: it reads the whole change again, and a
// reviewer that does not know what it asked for either lets an unmade fix through or asks for
// something else each time.
//
// It is also handed what the work answered — the account of the step it sends the work back to —
// because that is where a requirement the author refused is argued, and the change alone does not
// say why something was left as it was.
func (j *job) reviewBrief(step Step) string {
	before := strings.TrimSpace(j.demanded[step.ID])
	if before == "" {
		return brief("step-review")
	}
	answer := clip(firstOf(j.accounts[step.OnFail], j.summary), maxHaltAnswer)
	if answer == "" {
		answer = "(it left no account)"
	}
	reminder := strings.NewReplacer("{{required}}", before, "{{answer}}", answer).Replace(brief("step-review-again"))
	return reminder + "\n\n" + brief("step-review")
}

// planCheck is what a review step that checks a plan is told (TASK-042), or why it may not take
// its turn: how to check, the task, and the plan as its step last answered it — there is no change
// to hand it yet. From its second round on it is first reminded what it required, as a review of a
// change is (TASK-038); what the author did about it is the plan itself.
//
// A plan step with an instruction of its own answered with what that asks for — a diagnosis, a
// report (TASK-035) — so the check is told what was asked, or it would judge a report as a plan.
func (j *job) planCheck(step, planned Step, goal string) (prompt, halt string) {
	plan := strings.TrimSpace(j.plan)
	if plan == "" {
		return "", fmt.Sprintf("there is no plan to check: step %q left no answer", planned.ID)
	}
	var text strings.Builder
	if before := strings.TrimSpace(j.demanded[step.ID]); before != "" {
		text.WriteString(strings.ReplaceAll(brief("step-review-plan-again"), "{{required}}", before))
		text.WriteString("\n\n")
	}
	text.WriteString(brief("step-review-plan"))
	text.WriteString("\n\nTask:\n")
	text.WriteString(goal)
	if own := strings.TrimSpace(planned.Prompt); own != "" {
		text.WriteString("\n\nWhat its author was asked to answer with, instead of an implementation plan:\n")
		text.WriteString(own)
	}
	text.WriteString("\n\nPlan:\n")
	text.WriteString(plan)
	text.WriteString(answerShape(VerdictShape))
	return text.String(), ""
}

// workSoFar is what a work step with an instruction of its own is told of the step that wrote
// before it (TASK-035), "" when none has: it works in the same checkout but not in the same
// conversation, and would otherwise have to find out that the task is already done.
func (j *job) workSoFar() string {
	if strings.TrimSpace(j.summary) == "" {
		return ""
	}
	note := "\n\nAn earlier step has already worked on this task in this checkout, and its work is committed on this branch."
	if j.site.base != "" {
		note += " `git diff " + j.site.base + "` shows all of it."
	}
	return note + " Its own account:\n" + clip(j.summary, maxHaltAnswer)
}

// maxHaltAnswer bounds what a halt quotes of a step's answer, in bytes: a card's note, not a log.
const maxHaltAnswer = 1500

// nothingToReview is why a review step may not take its turn, with what the work said of itself:
// "left the checkout as it was" alone sends the person to the run's detail to learn that the agent
// decided nothing needed changing, or said why it could not.
func nothingToReview(summary string) string {
	const why = "there is no change to review: the work left the checkout as it was"
	if summary = strings.TrimSpace(summary); summary == "" {
		return why
	}
	return why + ". What it answered:\n\n" + clip(summary, maxHaltAnswer)
}

// contextPrompt is what a context step's turn is told about the work in the checkout at where, or
// why it may not take one: the folder is not the workspace's to update, or holds something
// uncommitted already. It is a task's own step's and a team's closing's alike (TASK-020).
//
// redoing is the step taking its turn again after being refused something (TASK-044): what the
// folder holds uncommitted is then what its own first turn left, and it goes on from it.
func (r *Runner) contextPrompt(ctx context.Context, step Step, where site, goal, summary, feedback string, redoing bool) (prompt, halt string) {
	checkCtx, cancel := after(ctx, time.Minute)
	defer cancel()
	pending, err := r.place.ContextFolder(checkCtx, where.repo, step.Folder)
	if err != nil {
		return "", fmt.Sprintf("step %q cannot update %s: %s", step.ID, step.Folder, err.Error())
	}
	if len(pending) > 0 && !redoing {
		// What the step leaves is told apart from what was there by there being nothing there.
		return "", fmt.Sprintf("step %q found %d uncommitted file(s) in %s: commit or discard them there, then resume",
			step.ID, len(pending), step.Folder)
	}

	var text strings.Builder
	text.WriteString(strings.TrimSpace(step.Prompt))
	text.WriteString("\n\nThe task that was just worked on:\n")
	text.WriteString(goal)
	fmt.Fprintf(&text, "\n\nIts checkout is %s — read it for anything the summary below leaves out.", where.path)
	if summary != "" {
		text.WriteString("\n\nThe work's own account:\n")
		text.WriteString(summary)
	}
	// Best effort: in the project's own folder there is no starting commit to compare with,
	// and the checkout itself is there to be read.
	if changes, err := r.place.Changes(checkCtx, where.path, where.base, 0); err == nil && strings.TrimSpace(changes) != "" {
		text.WriteString("\n\nWhat it changed:\n")
		text.WriteString(changes)
	}
	if redoing {
		text.WriteString("\n\n")
		text.WriteString(brief("step-redo"))
	}
	if feedback != "" {
		text.WriteString("\n\nThe person adds:\n")
		text.WriteString(feedback)
	}
	return text.String(), ""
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
			// One more turn in the reviewer's own conversation, once: the review is done and only
			// its answer is missing. Without a conversation to go on in there is nobody to ask.
			if !j.repaired[step.ID] && run.SessionID != "" {
				j.repaired[step.ID] = true
				return stepOutcome{again: repair("it could not be read as a verdict", VerdictShape)}
			}
			return stepOutcome{halt: "the reviewer's answer could not be read as a verdict"}
		}
		delete(j.repaired, step.ID)
		_, ofPlan := j.pipeline.checkedPlan(step)
		if !ofPlan {
			// The card's tally and the result's notes are about the change (TASK-024): a check of
			// the plan is read in the journey, beside the plan it is about.
			j.review = &ReviewTally{Verdict: verdict.Verdict, Must: len(verdict.Must), Should: len(verdict.Should), Nit: len(verdict.Nit)}
			j.notes = remarks(append(verdict.Should, verdict.Nit...))
		}
		if verdict.Verdict == "ok" {
			// Nothing stands from this reviewer: a later round of it starts as a first one.
			delete(j.demanded, step.ID)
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
			return stepOutcome{
				halt:      "the reviewer required the same fixes twice and the work did not make them:\n" + required,
				unsettled: required,
			}
		}
		j.required = required
		j.demanded[step.ID] = required
		if ofPlan {
			// The plan step is then told to answer with the whole plan again (stepPrompt).
			return stepOutcome{required: required, feedback: "Another agent checked your plan against the code and the documents it rests on, " +
				"before anything is built on it, and requires the corrections below. Open what each one names before you act on it. " +
				"Correct the plan for each. If one of them is wrong, keep what you had and say why where the plan deals with it — " +
				"the check reads the plan again.\n\n" + required}
		}
		return stepOutcome{required: required, feedback: "A reviewer read your change for this task and requires the fixes below before it can be merged. " +
			"Open the code each one names before you act on it. Make each fix, verify, and answer under your five headings, " +
			"saying for each requirement what you changed. If one of them is wrong, say why instead of making it — " +
			"the reviewer reads your answer.\n\n" + required}

	case StepContext:
		// Nothing is committed in the folder, here or anywhere: what the step left is listed for
		// the person, who decides what becomes of it.
		listCtx, cancel := after(ctx, time.Minute)
		defer cancel()
		files, err := r.place.ContextFolder(listCtx, j.site.repo, step.Folder)
		if err != nil {
			return stepOutcome{halt: fmt.Sprintf("what step %q changed in %s could not be read: %s", step.ID, step.Folder, err.Error())}
		}
		update := FolderUpdate{Step: step.ID, Folder: step.Folder, Files: files, Summary: run.Text}
		// A step that took its turn again (TASK-044) says once what it left, as it stands now.
		if at := slices.IndexFunc(j.updated, func(past FolderUpdate) bool { return past.Step == step.ID }); at >= 0 {
			j.updated[at] = update
		} else {
			j.updated = append(j.updated, update)
		}
		return stepOutcome{passed: true}

	default:
		j.summary = run.Text
		j.accounts[step.ID] = run.Text
		if err := r.record(ctx, run, j.task.Title); err != nil {
			// Whatever comes next reads the commit: a review would judge a change that is not in
			// it, and a team would merge a branch without the work. The step is not repeated — the
			// work is done and in the worktree; what refused the commit is the person's to settle.
			return stepOutcome{halt: uncommitted(err)}
		}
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
	// A pipeline that only reads — one whose single step is a plan — has written nothing to give
	// an account of: what it found is the plan, and that is its result.
	result := firstOf(j.account(), j.plan)
	if j.notes != "" {
		result = strings.TrimSpace(result + "\n\nReviewer's notes:\n" + j.notes)
	}
	if len(j.objections) > 0 {
		result = strings.TrimSpace(result + "\n\nObjections between steps:\n" + j.objected())
	}
	for _, update := range j.updated {
		result = strings.TrimSpace(result + "\n\n" + update.account())
	}
	r.settle(ctx, j.task.ID, StatusReview, result)
	r.announce(ctx, j.task.ID)
}

// account is the work's own account for the card. Where one step writes it is that step's; where
// more than one does — the change, then its tests — it is each one's latest under its step's name,
// in the pipeline's order: the last one's alone would say what was tested and not what was built.
func (j *job) account() string {
	parts := make([]string, 0, len(j.accounts))
	for _, step := range j.pipeline.Steps {
		if text := strings.TrimSpace(j.accounts[step.ID]); text != "" {
			parts = append(parts, step.ID+":\n"+text)
		}
	}
	if len(parts) < 2 {
		return j.summary
	}
	return strings.Join(parts, "\n\n")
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
		Asks:    j.asks[step.ID],
		Review:  j.review,
		// Only a halt waits for anything.
		Awaiting: awaitingIn(state, j.awaiting), ApprovePlan: j.approvePlan,
		Questions: questionsIn(state, j.questions),
		Provider:  j.request.Provider, Model: j.request.Model, Effort: j.request.Effort,
	})
}

// questionsIn is what a run in this state waits to be answered: the questions its step asked,
// while it is halted on them, and none otherwise. Never nil — the renderer maps over it.
func questionsIn(state string, questions []Question) []Question {
	if state != ProgressHalted {
		return []Question{}
	}
	return append(make([]Question, 0, len(questions)), questions...)
}

// mayAsk reports whether a step may stop to ask the person (TASK-022): when its pipeline says so,
// and — whatever the pipeline says — when it is a plan the person asked to approve (TASK-028),
// since someone who waits for the plan is there to answer what it cannot decide.
func (j *job) mayAsk(step Step) bool {
	return step.Ask || (step.Kind == StepPlan && j.approvePlan)
}

func awaitingIn(state, awaiting string) string {
	if state != ProgressHalted {
		return ""
	}
	return awaiting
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

// castAs is the engine, model and effort a turn works with when a role does it: the role's own,
// and where it names none, what the task was started with.
//
// A model is an engine's. One the task was started with is for the engine it was started on, so a
// role that names another engine and no model takes that engine's default — handed the request's,
// a reviewer on Codex was started with a Claude model and failed before it read anything. An
// effort has no such tie: one an engine does not take is dropped at its door (AI-064).
func castAs(role Role, request StartRequest) (provider, model, effort string) {
	provider, model, effort = firstOf(role.Provider, request.Provider), role.Model, firstOf(role.Effort, request.Effort)
	if model == "" && (role.Provider == "" || role.Provider == request.Provider) {
		model = request.Model
	}
	return provider, model, effort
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
	return readAnswer(text, func(verdict Verdict) bool {
		return verdict.Verdict == "ok" || verdict.Verdict == "fix"
	})
}
