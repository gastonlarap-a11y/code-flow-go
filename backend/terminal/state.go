package terminal

import "time"

// State is what a session is doing, as far as its output tells (AGT-004).
type State string

const (
	// StateRunning: output arrived within the last quietAfter.
	StateRunning State = "running"
	// StateWaitingInput: a command — typically an agent's TUI — is still running but has gone
	// quiet. For an agent that almost always means it finished its turn and waits for the user.
	StateWaitingInput State = "waiting_input"
	// StateIdle: quiet, at the shell's prompt.
	StateIdle State = "idle"
	// StateAttention: the program rang the bell or asked for a notification, and the user has
	// not typed into the session since. Outranks every state but exited.
	StateAttention State = "attention"
	// StateExited: the shell is gone.
	StateExited State = "exited"
)

// quietAfter is how long a session must print nothing before it stops counting as running.
//
// Long enough that a build pausing between steps does not flicker, short enough that an agent
// finishing its turn shows up as waiting while the user is still looking at the grid.
const quietAfter = 1500 * time.Millisecond

// Status is a session as `list_terminals` and the `terminal:state` event report it.
type Status struct {
	ID    string `json:"id"`
	State State  `json:"state"`
	// Title is what the program set with OSC 0/2; empty until one does.
	Title string `json:"title"`
	// Cwd starts as the directory the session opened in and follows OSC 7 from then on.
	Cwd string `json:"cwd"`
	// Command is what the session was opened to run; empty for a plain shell.
	Command string `json:"command"`
	// ExitCode is the last command's, when the shell integration reported one.
	ExitCode         *int  `json:"exit_code"`
	ShellIntegration bool  `json:"shell_integration"`
	StartedAt        int64 `json:"started_at"`     // Unix milliseconds
	LastOutputAt     int64 `json:"last_output_at"` // Unix milliseconds; 0 before any output
}

// tracker derives a session's State from what the scanner sees and when.
//
// Owned by one goroutine — the session's emit loop — so it holds no lock; the loop publishes a
// copy whenever it changes. Time is passed in rather than read, which is what makes it testable.
type tracker struct {
	status    Status
	scan      scanner
	inCommand bool
	attention bool
	quiet     bool
	exited    bool
	// prompts counts the prompts the shell integration has marked: the first one is the shell
	// ready to read a line (AGT-006).
	prompts int
}

func newTracker(id, cwd, command string, integration bool, now time.Time) *tracker {
	return &tracker{
		status: Status{
			ID: id, State: StateIdle, Cwd: cwd, Command: command,
			ShellIntegration: integration, StartedAt: now.UnixMilli(),
		},
		// A session opened to run a command is inside that command until the shell integration,
		// if any, says otherwise. Without it there is no other way to tell an agent waiting for
		// input from a shell waiting at its prompt.
		inCommand: command != "",
		quiet:     true,
	}
}

// output records a chunk of output and reports whether the status changed.
//
// It reports whether the status changed and whether the chunk printed anything: only printed
// output makes the session busy and restarts the quiet timer — escape sequences alone, such as a
// program asking for the cursor position while it waits, do not (AGT-004).
func (t *tracker) output(chunk string, now time.Time) (statusChanged, printed bool) {
	before := t.status
	printed = t.scan.feed(chunk, t.apply)
	if printed {
		t.quiet = false
		t.status.LastOutputAt = now.UnixMilli()
	}
	t.derive()
	return changed(before, t.status), printed
}

// input records that the user typed into the session: whatever asked for attention has had it.
func (t *tracker) input() bool {
	if !t.attention {
		return false
	}
	before := t.status
	t.attention = false
	t.derive()
	return changed(before, t.status)
}

// silence records that quietAfter passed with no output.
func (t *tracker) silence() bool {
	before := t.status
	t.quiet = true
	t.derive()
	return changed(before, t.status)
}

func (t *tracker) exit() {
	t.exited = true
	t.derive()
}

func (t *tracker) apply(s signal) {
	switch s.kind {
	case signalBell, signalNotify:
		t.attention = true
	case signalTitle:
		t.status.Title = s.text
	case signalCwd:
		t.status.Cwd = s.text
	case signalPromptStart:
		t.inCommand = false
		t.prompts++
	case signalCommandStart:
		t.inCommand = true
		t.status.ExitCode = nil
	case signalCommandDone:
		t.inCommand = false
		t.status.ExitCode = s.exitCode
	}
}

func (t *tracker) derive() {
	switch {
	case t.exited:
		t.status.State = StateExited
	case t.attention:
		t.status.State = StateAttention
	case !t.quiet:
		t.status.State = StateRunning
	case t.inCommand:
		t.status.State = StateWaitingInput
	default:
		t.status.State = StateIdle
	}
}

// changed compares what the renderer shows. LastOutputAt is left out on purpose: it moves with
// every chunk, and publishing on it would turn one event per transition into one per chunk.
func changed(a, b Status) bool {
	if a.State != b.State || a.Title != b.Title || a.Cwd != b.Cwd {
		return true
	}
	if (a.ExitCode == nil) != (b.ExitCode == nil) {
		return true
	}
	return a.ExitCode != nil && *a.ExitCode != *b.ExitCode
}
