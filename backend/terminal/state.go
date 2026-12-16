package terminal

import (
	"strings"
	"time"
)

// State is what a session is doing: as far as its output tells (AGT-004), or as the agent in it
// reports when it can (AGT-021).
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
	// Exact says the state is what the agent itself reported, not what its output suggests
	// (AGT-021). False for a plain shell, for a CLI that reports nothing, and once the agent ends.
	Exact bool `json:"exact"`
	// Asking is why an agent that reports its state needs the person: `permission` or `input`.
	// Empty when it does not, or when attention came from a bell.
	Asking string `json:"asking"`
	// AskingTool is the tool a permission is asked for; empty when the agent did not say.
	AskingTool string `json:"asking_tool"`
	// AgentSession is the agent's own id for its conversation, which resuming it takes; empty
	// until the agent reports one.
	AgentSession string `json:"agent_session"`
	// Declared is what the agent said of its task through its tools (AGT-022): `done`, or empty.
	Declared string `json:"declared"`
	// Note is what it said along with a declaration: the summary of a finished task, the question
	// it needs answered, the message it wants seen. Empty when it said nothing.
	Note string `json:"note"`
	// PermissionMode is the permission mode the agent last reported being in (AGT-050): `default`,
	// `acceptEdits`, `plan`, `auto`, `bypassPermissions`…; empty for a CLI that reports none.
	PermissionMode string `json:"permission_mode"`
	// Context is how full its conversation is (AGT-049); null until its agent reports it.
	Context *AgentContext `json:"context"`
	// Dialog: what the agent asks is on its screen as a menu — a permission, its question tool, an
	// MCP form — inside a turn still open, so a prompt typed now would land in it (AGT-056). False
	// for a question asked through CoraFlow's tool, which ends the turn and leaves its box free.
	Dialog bool `json:"dialog"`
}

// What an agent can be waiting on the person for (AGT-021).
const (
	askingPermission = "permission"
	askingInput      = "input"

	// declaredDone is the one thing an agent declares of its task (AGT-022).
	declaredDone = "done"

	// questionTool is the tool Claude Code asks the person a question with.
	questionTool = "AskUserQuestion"
)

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
	// working is the agent's own word for being in a turn; read only while status.Exact.
	working bool
	// asked: what status.Asking holds is a question the agent put through its tool (AGT-022),
	// which outlives the end of its turn.
	asked bool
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
	// An agent that reports its turns says when it was given something new; one that does not is
	// taken to have been as soon as the person types.
	stale := t.status.Declared != "" && !t.status.Exact
	if !t.attention && t.status.Asking == "" && t.status.Note == "" && !stale {
		return false
	}
	before := t.status
	t.attention = false
	t.answered()
	if stale {
		t.undeclare()
	}
	t.derive()
	return changed(before, t.status)
}

// hook records an event the agent reported about itself (AGT-021).
//
// From the first one on, the agent's word replaces what its output suggests: it is working from
// the prompt it was given until it says it stopped, however long it prints nothing, and it is not
// working merely because the terminal redrew.
func (t *tracker) hook(event hookEvent) bool {
	before := t.status
	if event.Session != "" {
		t.status.AgentSession = event.Session
	}
	if event.PermissionMode != "" {
		t.status.PermissionMode = event.PermissionMode
	}

	switch event.Name {
	case "SessionStart":
		t.status.Exact = true
		t.working = false
		t.answered()
	case "UserPromptSubmit":
		t.status.Exact = true
		t.working = true
		t.answered()
		t.undeclare()
	case "PermissionRequest":
		t.status.Exact = true
		if event.Tool == questionTool {
			// The agent's question to the person arrives as a permission for the tool that asks
			// it (measured 2026-12-04, Claude Code 2.1.336). It is a question, and is named one.
			t.status.Asking, t.status.AskingTool = askingInput, ""
		} else {
			t.status.Asking, t.status.AskingTool = askingPermission, event.Tool
		}
	case "Notification":
		// The two kinds that mean "waiting on the person". A permission prompt is announced again
		// here some seconds after PermissionRequest; the tool named then is kept.
		switch event.Kind {
		case "permission_prompt":
			if t.status.Asking == "" {
				t.status.Asking = askingPermission
			}
		case "agent_needs_input", "elicitation_dialog":
			t.status.Asking, t.status.AskingTool = askingInput, ""
		}
	case "Stop":
		t.status.Exact = true
		t.working = false
		// A permission left open when the turn ends was refused or withdrawn. A question the agent
		// asked through its tool is the reason the turn ended, and stands until it is answered.
		if !t.asked {
			t.status.Asking, t.status.AskingTool = "", ""
		}
	case "SessionEnd":
		// The agent is gone and the shell is back: its output is all there is to go by again.
		t.status.Exact = false
		t.working = false
		t.answered()
		t.status.PermissionMode, t.status.Context = "", nil

	case eventStatus:
		t.status.Context = event.Context

	// What the agent declared through its tools (AGT-022). None of them makes the state exact:
	// a CLI with no hooks can declare too, and the rest of its state is still inferred.
	case eventTaskDone:
		t.status.Declared, t.status.Note = declaredDone, event.Note
		t.status.Asking, t.status.AskingTool = "", ""
	case eventAskUser:
		t.status.Asking, t.status.AskingTool, t.status.Note = askingInput, "", event.Note
		t.status.Declared = ""
		t.asked = true
	case eventNotify:
		t.attention = true
		if t.status.Declared == "" && t.status.Asking == "" {
			t.status.Note = event.Note
		}
	}

	t.derive()
	return changed(before, t.status)
}

// pressedEsc reports whether a write holds the Esc key itself: an Esc that ends it or is followed by
// another. The renderer joins keys typed while a write is in flight (AGT-014), so the key may come
// after the terminal's own focus report (`ESC [ I`); an arrow key, Alt+key, a focus report or a
// bracketed paste is a sequence that starts with Esc and never ends with one.
func pressedEsc(data string) bool {
	for i := strings.IndexByte(data, 0x1b); i >= 0; {
		if i == len(data)-1 || data[i+1] == 0x1b {
			return true
		}
		next := strings.IndexByte(data[i+1:], 0x1b)
		if next < 0 {
			return false
		}
		i += 1 + next
	}
	return false
}

// interrupted records that the person pressed Esc. For an agent that reports its turns, Esc during
// one stops it — a menu open in it included — and Claude Code then sends no Stop (measured
// 2026-12-15, 2.1.348), so the turn ends here; otherwise its console would read as working, and
// its queue wait, until the next prompt (AGT-056).
func (t *tracker) interrupted() bool {
	if !t.status.Exact || !t.working {
		return false
	}
	before := t.status
	t.working = false
	t.answered()
	t.derive()
	return changed(before, t.status)
}

// answered clears what the agent was asking the person for, and what it said when it asked.
func (t *tracker) answered() {
	t.asked = false
	t.status.Asking, t.status.AskingTool = "", ""
	if t.status.Declared == "" {
		t.status.Note = ""
	}
}

// undeclare forgets that the agent called its task done: it has been given something new.
func (t *tracker) undeclare() {
	if t.status.Declared != "" {
		t.status.Declared, t.status.Note = "", ""
	}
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
	t.status.Dialog = t.status.Exact && t.working && t.status.Asking != ""
	switch {
	case t.exited:
		t.status.State = StateExited
	case t.attention || t.status.Asking != "":
		t.status.State = StateAttention
	case t.status.Exact && t.working:
		t.status.State = StateRunning
	case t.status.Exact:
		t.status.State = StateWaitingInput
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
	if a.Exact != b.Exact || a.Asking != b.Asking || a.AskingTool != b.AskingTool || a.AgentSession != b.AgentSession || a.Dialog != b.Dialog {
		return true
	}
	if a.Declared != b.Declared || a.Note != b.Note || a.PermissionMode != b.PermissionMode {
		return true
	}
	if (a.Context == nil) != (b.Context == nil) || (a.Context != nil && *a.Context != *b.Context) {
		return true
	}
	if (a.ExitCode == nil) != (b.ExitCode == nil) {
		return true
	}
	return a.ExitCode != nil && *a.ExitCode != *b.ExitCode
}
