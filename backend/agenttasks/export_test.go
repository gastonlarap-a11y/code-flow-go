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

// SetTurnLimit shortens how long a turn may run once it has its slot. Call it before anything is
// started: the runner reads it without a lock.
func (r *Runner) SetTurnLimit(limit time.Duration) { r.turnLimit = limit }

// MaxAsks and MaxObjectionRounds expose the bounds a step's signals run within.
const (
	MaxAsks            = maxAsks
	MaxObjectionRounds = maxObjectionRounds
)
