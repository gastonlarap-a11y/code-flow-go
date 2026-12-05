package agenttasks_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
)

// TASK-016: a pipeline whose engine ran out of quota waits for it.

var errQuota = errors.New("QUOTA_EXCEEDED::You've hit your limit · resets in 45 minutes")

// held is a clock the test holds: it records every wait and lets it end when told.
type held struct {
	mu     sync.Mutex
	now    time.Time
	waits  []time.Time
	answer bool
	// block, when set, keeps a wait from ending until its context does.
	block bool
}

func (h *held) Now() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.now
}

func (h *held) Wait(ctx context.Context, until time.Time) bool {
	h.mu.Lock()
	h.waits = append(h.waits, until)
	block, answer := h.block, h.answer
	if !block {
		h.now = until // the wait is over: that is what time it is
	}
	h.mu.Unlock()
	if block {
		<-ctx.Done()
		return false
	}
	return answer
}

func (h *held) waited() []time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]time.Time(nil), h.waits...)
}

// since is each wait's end, as how long after start it was.
func (h *held) since(start time.Time) []time.Duration {
	waits := h.waited()
	out := make([]time.Duration, 0, len(waits))
	for _, until := range waits {
		out = append(out, until.Sub(start))
	}
	return out
}

func isQuota(message string) bool { return strings.HasPrefix(message, "QUOTA_EXCEEDED::") }

func pausing(b *bench, clock *held, auto bool) {
	b.runner.Configure(agenttasks.Policy{
		QuotaSignal: isQuota, AutoResume: func(context.Context) bool { return auto },
		Now: clock.Now, Wait: clock.Wait,
	})
}

func TestAPipelineOutOfQuotaWaitsAndGoesOnWithTheSameStep(t *testing.T) {
	b := newBench(t)
	start := time.Date(2026, 12, 5, 10, 0, 0, 0, time.Local)
	clock := &held{now: start, answer: true}
	pausing(b, clock, true)
	b.engine.failAt = map[int]error{0: errQuota}
	b.engine.script = said("Added the export.")

	b.startPipeline(t, repair)
	task := b.finished(t)

	assert.Equal(t, agenttasks.ProgressDone, task.Progress.State)
	assert.Nil(t, task.Progress.ResumeAt, "nothing is waited for once it went on")
	assert.Equal(t, agenttasks.StatusReview, task.Status)
	assert.Equal(t, []time.Duration{46 * time.Minute}, clock.since(start), "the time the engine named, and a minute")

	turns := b.engine.asked()
	require.Len(t, turns, 2)
	assert.Equal(t, turns[0].Prompt, turns[1].Prompt, "the same step, told the same thing")
	assert.Equal(t, "conv-failed", turns[1].SessionID, "in the conversation the turn that ran out left")

	paused := false
	for _, seen := range b.events.all() {
		if seen.Progress != nil && seen.Progress.State == agenttasks.ProgressPaused {
			paused = true
			require.NotNil(t, seen.Progress.ResumeAt)
			assert.Equal(t, start.Add(46*time.Minute).Unix(), seen.Progress.ResumeAt.Unix())
			assert.Contains(t, seen.Progress.Note, "quota")
		}
	}
	assert.True(t, paused, "the card said it was waiting, and until when")
}

func TestAPipelineSwitchedOffHaltsAndSaysWhenTheQuotaIsBack(t *testing.T) {
	b := newBench(t)
	clock := &held{now: time.Date(2026, 12, 5, 10, 0, 0, 0, time.Local), answer: true}
	pausing(b, clock, false)
	b.engine.failAt = map[int]error{0: errQuota}

	b.startPipeline(t, repair)
	task := b.finished(t)

	assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Contains(t, task.Progress.Note, "back around 10:46")
	assert.Empty(t, clock.waited(), "nothing waits when waiting is switched off")
	assert.Len(t, b.engine.asked(), 1)
}

func TestAPipelineStillOutOfQuotaAfterThreeWaitsAsksThePerson(t *testing.T) {
	b := newBench(t)
	start := time.Date(2026, 12, 5, 10, 0, 0, 0, time.Local)
	clock := &held{now: start, answer: true}
	pausing(b, clock, true)
	out := errors.New("QUOTA_EXCEEDED::rate limit reached") // names no time: the waits double
	b.engine.failAt = map[int]error{0: out, 1: out, 2: out, 3: out}

	b.startPipeline(t, repair)
	task := b.finished(t)

	assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Contains(t, task.Progress.Note, "still out of quota after 3 waits")
	assert.Len(t, b.engine.asked(), 4)
	assert.Equal(t, []time.Duration{30 * time.Minute, 90 * time.Minute, 210 * time.Minute}, clock.since(start),
		"30 minutes, then an hour, then two")
}

func TestStoppingAPausedPipelineLeavesItHalted(t *testing.T) {
	b := newBench(t)
	clock := &held{now: time.Now(), block: true}
	pausing(b, clock, true)
	b.engine.failAt = map[int]error{0: errQuota}

	b.startPipeline(t, repair)
	require.Eventually(t, func() bool { return len(clock.waited()) == 1 }, 5*time.Second, 5*time.Millisecond)
	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID})
	require.ErrorIs(t, err, agenttasks.ErrBusy, "a paused pipeline is still this run's")

	require.True(t, b.runner.Stop(b.task.ID))
	task := b.finished(t)

	assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Equal(t, "stopped", task.Progress.Note)
	assert.Nil(t, task.Progress.ResumeAt)
}

// A pipeline left waiting by a run of the application that ended is taken up by the next one.
func TestAPipelineLeftWaitingIsTakenUpAtStartUp(t *testing.T) {
	b := newBench(t)
	clock := &held{now: time.Now(), block: true}
	pausing(b, clock, true)
	b.engine.failAt = map[int]error{0: errQuota}
	b.startPipeline(t, repair)
	require.Eventually(t, func() bool { return len(clock.waited()) == 1 }, 5*time.Second, 5*time.Millisecond)

	// The next run of the application: the same store, a runner that knows nothing of the wait.
	engine := &fakeEngine{script: said("Added the export.")}
	events := &changes{}
	next := agenttasks.NewRunner(b.store, engine, b.place, events)
	nextClock := &held{now: time.Now(), answer: true}
	next.Configure(agenttasks.Policy{QuotaSignal: isQuota, Now: nextClock.Now, Wait: nextClock.Wait})

	next.ResumePaused()

	require.Eventually(t, func() bool {
		last, ok := events.last()
		return ok && last.Progress != nil && last.Progress.State == agenttasks.ProgressDone
	}, 5*time.Second, 5*time.Millisecond)
	require.Len(t, nextClock.waited(), 1)
	assert.Equal(t, clock.waited()[0].Unix(), nextClock.waited()[0].Unix(), "until the time it was waiting for")
	turns := engine.asked()
	require.Len(t, turns, 1)
	assert.Equal(t, "conv-failed", turns[0].SessionID, "where the step left off")
	b.runner.Stop(b.task.ID)
}

func TestAWaitingPipelineIsNotTakenUpWhenWaitingIsSwitchedOff(t *testing.T) {
	b := newBench(t)
	clock := &held{now: time.Now(), block: true}
	pausing(b, clock, true)
	b.engine.failAt = map[int]error{0: errQuota}
	b.startPipeline(t, repair)
	require.Eventually(t, func() bool { return len(clock.waited()) == 1 }, 5*time.Second, 5*time.Millisecond)

	engine := &fakeEngine{}
	next := agenttasks.NewRunner(b.store, engine, b.place, &changes{})
	next.Configure(agenttasks.Policy{QuotaSignal: isQuota, AutoResume: func(context.Context) bool { return false }})

	next.ResumePaused()

	task, err := b.store.Get(t.Context(), b.task.ID)
	require.NoError(t, err)
	assert.Equal(t, agenttasks.ProgressHalted, task.Progress.State)
	assert.Contains(t, task.Progress.Note, "waited for the engine's quota")
	assert.Empty(t, engine.asked())
	b.runner.Stop(b.task.ID)
}

func TestHowLongAQuotaIsWaitedFor(t *testing.T) {
	now := time.Date(2026, 12, 5, 14, 30, 0, 0, time.Local)
	cases := map[string]struct {
		message string
		attempt int
		want    time.Duration
	}{
		"minutes named":             {"try again in 45 minutes", 1, 46 * time.Minute},
		"hours and minutes":         {"rate limited, retry in 2h 30m", 1, 151 * time.Minute},
		"seconds":                   {"Try again in 90 seconds.", 1, 150 * time.Second},
		"a time this afternoon":     {"5-hour limit reached ∙ resets 6pm", 1, 211 * time.Minute},
		"a time with minutes":       {"resets at 15:15", 1, 46 * time.Minute},
		"a time already past":       {"resets 2pm", 2, time.Hour},         // tomorrow: further than is believed
		"noon and midnight":         {"resets at 12am", 3, 2 * time.Hour}, // 9h30 away
		"a bare number is no time":  {"resets 5 hour window", 1, 30 * time.Minute},
		"nothing named":             {"insufficient balance", 1, 30 * time.Minute},
		"nothing named, again":      {"insufficient balance", 2, time.Hour},
		"nothing named, third time": {"insufficient balance", 3, 2 * time.Hour},
		"a week away":               {"weekly limit, try again in 100 hours", 1, 30 * time.Minute},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, test.want, agenttasks.QuotaWait(test.message, now, test.attempt))
		})
	}
}
