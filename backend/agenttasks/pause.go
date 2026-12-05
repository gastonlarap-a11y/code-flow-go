package agenttasks

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/safego"
)

// A pipeline whose engine ran out of quota waits for it (TASK-016).
//
// Running out is not the work failing: the step that hit it would pass an hour later, and halting
// leaves a pipeline that was started to be left alone waiting on the person all night. So the
// pipeline is paused — it says until when — and goes on with the same step, in the same
// conversation, when the quota is due back. A bounded number of times, and only when the person
// has not switched it off.

const (
	// maxPauses bounds how many times one run of a pipeline waits for quota. An engine still out
	// after that is not coming back on a schedule this can guess.
	maxPauses = 3
	// maxQuotaWait is the longest a message's own reset time is believed. A subscription's window
	// is five hours; a time further away is a weekly limit, which is the person's to decide on.
	maxQuotaWait = 6 * time.Hour
	// quotaMargin is added to a reset time read from a message: the engine's clock and this one
	// are not the same clock.
	quotaMargin = time.Minute
)

// quotaBackoff is how long each pause lasts when the engine's message names no time.
var quotaBackoff = [maxPauses]time.Duration{30 * time.Minute, time.Hour, 2 * time.Hour}

// Policy is what the runner is told about the world it cannot see from here.
type Policy struct {
	// QuotaSignal says whether a failed turn's message means the engine is out of quota. Nil is
	// never: a pipeline then halts on it like on any failure.
	QuotaSignal func(message string) bool
	// AutoResume says whether a pipeline out of quota waits and goes on by itself. Nil is yes.
	AutoResume func(ctx context.Context) bool
	// Now and Wait are the clock, for a test to hold. Wait answers false when ctx ended first.
	Now  func() time.Time
	Wait func(ctx context.Context, until time.Time) bool
}

// Configure sets the runner's policy. Called once, before anything is started.
func (r *Runner) Configure(policy Policy) {
	if policy.Now == nil {
		policy.Now = time.Now
	}
	if policy.Wait == nil {
		policy.Wait = waitUntil
	}
	r.policy = policy
}

func waitUntil(ctx context.Context, until time.Time) bool {
	timer := time.NewTimer(time.Until(until))
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (r *Runner) outOfQuota(run Run) bool {
	return run.State == RunFailed && r.policy.QuotaSignal != nil && r.policy.QuotaSignal(run.Error)
}

func (r *Runner) autoResumes(ctx context.Context) bool {
	return r.policy.AutoResume == nil || r.policy.AutoResume(ctx)
}

// pause holds a pipeline whose step ran out of quota until the quota is due back, and reports
// whether the step is to be tried again. When it is not — switched off, paused too often, or
// stopped while waiting — the pipeline has been halted with the reason.
func (r *Runner) pause(ctx context.Context, j *job, step Step, index int, message string) bool {
	now := r.policy.Now()
	j.pauses++
	until := now.Add(quotaWait(message, now, j.pauses))
	due := "it should be back around " + until.Local().Format("15:04")

	switch {
	case !r.autoResumes(ctx):
		r.halt(ctx, j, step, index, "the engine ran out of quota; "+due+". "+message)
		return false
	case j.pauses > maxPauses:
		r.halt(ctx, j, step, index, fmt.Sprintf("the engine was still out of quota after %d waits. %s", maxPauses, message))
		return false
	}

	r.progressUntil(ctx, j, step, index, ProgressPaused, "the engine ran out of quota; "+due, &until)
	r.announce(ctx, j.task.ID)
	if !r.policy.Wait(ctx, until) {
		r.halt(ctx, j, step, index, "stopped")
		return false
	}
	// The wait is not the pipeline working: it does not count against its minutes.
	j.started = j.started.Add(r.policy.Now().Sub(now))
	return true
}

var (
	// "try again in 2h 30m", "retry in 45 minutes", "in 90 seconds".
	quotaIn = regexp.MustCompile(`(?i)(?:try again|retry|resets?|available)\s+in\s+((?:\d+\s*(?:hours?|hrs?|h|minutes?|mins?|m|seconds?|secs?|s)\b[\s,]*(?:and\s+)?)+)`)
	// One "<n> <unit>" of the above.
	quotaPart = regexp.MustCompile(`(?i)(\d+)\s*(h|m|s)`)
	// "resets at 3pm", "resets 9:30 PM", "resets at 15:00".
	// A bare number is not a time of day: it needs its minutes or its am/pm.
	quotaAt = regexp.MustCompile(`(?i)resets?\s+(?:at\s+)?(\d{1,2})(?::(\d{2}))?\s*(am|pm|\b)`)
)

// quotaWait is how long to wait for the quota a message says ran out: the time the message itself
// names, when it names one this can read and believes, and otherwise a wait that doubles with each
// pause. attempt counts from 1.
func quotaWait(message string, now time.Time, attempt int) time.Duration {
	if wait, ok := quotaNamed(message, now); ok && wait > 0 && wait <= maxQuotaWait {
		return wait + quotaMargin
	}
	return quotaBackoff[min(max(attempt, 1), maxPauses)-1]
}

func quotaNamed(message string, now time.Time) (time.Duration, bool) {
	if found := quotaIn.FindStringSubmatch(message); found != nil {
		var wait time.Duration
		for _, part := range quotaPart.FindAllStringSubmatch(found[1], -1) {
			n, err := strconv.Atoi(part[1])
			if err != nil {
				return 0, false
			}
			switch strings.ToLower(part[2]) {
			case "h":
				wait += time.Duration(n) * time.Hour
			case "m":
				wait += time.Duration(n) * time.Minute
			default:
				wait += time.Duration(n) * time.Second
			}
		}
		return wait, wait > 0
	}

	found := quotaAt.FindStringSubmatch(message)
	if found == nil || (found[2] == "" && found[3] == "") {
		return 0, false
	}
	hour, err := strconv.Atoi(found[1])
	if err != nil {
		return 0, false
	}
	minute := 0
	if found[2] != "" {
		if minute, err = strconv.Atoi(found[2]); err != nil {
			return 0, false
		}
	}
	switch strings.ToLower(found[3]) {
	case "pm":
		if hour < 12 {
			hour += 12
		}
	case "am":
		if hour == 12 {
			hour = 0
		}
	}
	if hour > 23 || minute > 59 {
		return 0, false
	}
	// The engine prints the person's own wall clock; the next time it reads that is the one meant.
	local := now.Local()
	at := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, local.Location())
	if !at.After(local) {
		at = at.Add(24 * time.Hour)
	}
	return at.Sub(local), true
}

// TakeUp is what start-up owes the runs the last run of the application left behind, in order:
// the turns it left mid-way are closed, and then the pipelines it left waiting are taken up.
func (r *Runner) TakeUp() {
	r.store.CloseAbandoned()
	r.ResumePaused()
}

// ResumePaused takes up the pipelines the last run of the application left waiting for quota:
// each goes on when its time comes, as it would have. A team's part is not taken up alone — its
// team is halted, and going on with the team tries the part again — and nothing is when the
// person has switched waiting off.
//
// Called once at start-up, off the start-up path.
func (r *Runner) ResumePaused() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tasks, err := r.store.Paused(ctx)
	if err != nil {
		return // a board that cannot be read is one whose cards say "paused" until started again
	}
	for _, task := range tasks {
		if task.GroupID != "" || !r.autoResumes(ctx) {
			r.unpause(ctx, task, "CodeFlow was closed while this waited for the engine's quota")
			continue
		}
		waitCtx, err := r.claim(ctx, task.ID, false)
		if err != nil {
			continue
		}
		until := r.policy.Now()
		if task.Progress.ResumeAt != nil {
			until = *task.Progress.ResumeAt
		}
		safego.Go("agent-pipeline-resume", func() {
			waited := r.policy.Wait(waitCtx, until)
			r.release(task.ID)
			// The wait's own context is over when it was stopped; what follows must still be written.
			startCtx, cancel := after(waitCtx, time.Minute)
			defer cancel()
			if !waited {
				r.unpause(startCtx, task, "stopped")
				return
			}
			if _, err := r.Start(startCtx, StartRequest{TaskID: task.ID}); err != nil {
				r.unpause(startCtx, task, "could not go on after waiting for quota: "+err.Error())
			}
		})
	}
}

// unpause turns a paused pipeline into a halted one, which is what the person can go on with.
func (r *Runner) unpause(ctx context.Context, task Task, note string) {
	progress := *task.Progress
	progress.State, progress.Note, progress.ResumeAt = ProgressHalted, note, nil
	// A state that cannot be written stays "paused" on the card; starting the task goes on with it.
	_ = r.store.SetPipeline(ctx, task.ID, task.Pipeline, &progress)
	r.announce(ctx, task.ID)
}
