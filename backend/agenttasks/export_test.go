package agenttasks

import "time"

// QuotaWait exposes quotaWait to the package's tests.
var QuotaWait = quotaWait

// ParseSignal exposes parseSignal to the package's tests.
var ParseSignal = parseSignal

// ParseVerdict exposes parseVerdict to the package's tests.
var ParseVerdict = parseVerdict

// DecodeActivity exposes decodeActivity to the package's tests.
var DecodeActivity = decodeActivity

// Decidable exposes decidable to the package's tests.
var Decidable = decidable

// SetTurnLimit shortens how long a turn may run once it has its slot. Call it before anything is
// started: the runner reads it without a lock.
func (r *Runner) SetTurnLimit(limit time.Duration) { r.turnLimit = limit }

// Busy reports whether the runner still holds a task: what it stored may say the work has ended
// a moment before the goroutine that did it lets the task go.
func (r *Runner) Busy(taskID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, busy := r.stops[taskID]
	return busy
}

// MaxAsks and MaxObjectionRounds expose the bounds a step's signals run within.
const (
	MaxAsks            = maxAsks
	MaxObjectionRounds = maxObjectionRounds
)
