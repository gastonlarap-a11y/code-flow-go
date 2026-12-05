package agenttasks

// QuotaWait exposes quotaWait to the package's tests.
var QuotaWait = quotaWait

// ParseSignal exposes parseSignal to the package's tests.
var ParseSignal = parseSignal

// MaxAsks and MaxObjectionRounds expose the bounds a step's signals run within.
const (
	MaxAsks            = maxAsks
	MaxObjectionRounds = maxObjectionRounds
)
