package terminal

import (
	"strings"
	"time"
)

const (
	// maxBatchBytes caps one `terminal:output` event (AGT-001).
	maxBatchBytes = 64 << 10

	// coalesceWait is how long the emitter waits for more output after a read that filled the
	// buffer. A full read means the shell had more to say than one read could take, so more is
	// almost certainly on its way; a short read means the shell is done for now, and waiting
	// would only delay an echoed keystroke.
	coalesceWait = 4 * time.Millisecond
)

// chunk is one read from the PTY.
type chunk struct {
	data string
	// full is true when the read filled its buffer — the signal that more output is pending.
	full bool
}

// outputEvent is the `terminal:output` payload.
//
// Offset is new since the port and additive: the renderer that predates it reads id and data
// only. It is the position of Data's first byte in the session's whole output, and what lets a
// pane rebuilt from a snapshot skip the events the snapshot already contains.
type outputEvent struct {
	ID     string `json:"id"`
	Data   string `json:"data"`
	Offset int64  `json:"offset"`
}

// coalesce joins first with whatever else is waiting on output, up to maxBatchBytes (AGT-001).
//
// Thousands of small events a second are what makes a busy terminal expensive — each one crosses
// the bridge, wakes the renderer and costs xterm a parse — while the bytes themselves are cheap.
// So a burst becomes one event, and a lone keystroke echo still goes out the moment it arrives.
//
// After a full read it waits up to wait for more (coalesceWait in the emitter; a test passes its
// own, so that whether the rest arrives in time does not race the machine's scheduler).
//
// It reports whether output was closed while it read, so the caller can finish after emitting
// what was gathered.
func coalesce(first chunk, output <-chan chunk, wait time.Duration) (string, bool) {
	if !first.full && len(output) == 0 {
		return first.data, false // the common interactive case: nothing to join, no builder
	}

	var batch strings.Builder
	batch.WriteString(first.data)
	full := first.full
	var deadline <-chan time.Time

	for batch.Len() < maxBatchBytes {
		select {
		case next, open := <-output:
			if !open {
				return batch.String(), true
			}
			batch.WriteString(next.data)
			full = next.full
			continue
		default:
		}

		if !full {
			break
		}
		if deadline == nil {
			timer := time.NewTimer(wait)
			defer timer.Stop()
			deadline = timer.C
		}
		select {
		case next, open := <-output:
			if !open {
				return batch.String(), true
			}
			batch.WriteString(next.data)
			full = next.full
		case <-deadline:
			return batch.String(), false
		}
	}
	return batch.String(), false
}
