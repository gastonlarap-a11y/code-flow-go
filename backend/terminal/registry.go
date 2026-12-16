package terminal

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/xpty"
	"github.com/gastonlarap-a11y/coraflow/backend/bridge"
	"github.com/gastonlarap-a11y/coraflow/backend/shared/extradirs"
	"github.com/gastonlarap-a11y/coraflow/backend/shared/proc"
	"github.com/gastonlarap-a11y/coraflow/backend/shared/protected"
	"github.com/gastonlarap-a11y/coraflow/backend/shared/safego"
	"github.com/google/uuid"
)

const (
	// The PTY's initial size when the caller gives none. The renderer resizes it as soon as the
	// pane is measured, so these only govern the first moments — long enough for a shell's startup
	// banner to wrap badly if they were wrong.
	initialCols = 100
	initialRows = 30

	// commandFallback is how long a session's command waits for the integration's first prompt
	// before it is typed anyway (AGT-006). Long enough for heavy rc files; a command that waits it
	// out is one whose shell never marked a prompt, and it still runs.
	commandFallback = 5 * time.Second
	// commandSettle is how long the output after the first prompt mark must stay quiet before the
	// command is typed: the prompt drawn and the line editor reading.
	commandSettle = 100 * time.Millisecond
	// closeGrace is how long closing a session waits for its loop to end, twice: once after the
	// process is killed, once more after the PTY is closed under it (AGT-035). A healthy session
	// ends in milliseconds; one that does not must never hold the application's shutdown.
	closeGrace = 2 * time.Second

	// readBufferBytes is one read from the PTY.
	//
	// A character landing across two reads is reassembled (wholeRunes): its first bytes wait for
	// the next read, which already holds the rest. 2.x decoded each read on its own
	// (AMBIGUOUS-FILE-c); measured here, a burst of box-drawing lines came out with a replacement
	// character in every few hundred, and Claude Code's permission prompts were redrawn twice.
	readBufferBytes = 4096

	// outputBuffer is how many chunks may wait to be emitted.
	//
	// The channel **blocks** when full rather than dropping. Terminal output is not a progress
	// signal where losing one of a thousand costs nothing — it is the content of the pane, and a
	// dropped chunk is a hole in the middle of a build log. Back-pressure slows the shell down,
	// which is the right trade.
	outputBuffer = 64
)

// errNoSession is what every command answers for an id that is not registered. VERBATIM.
var errNoSession = errors.New("no such terminal session")

// Options describe a session beyond its directory (AGT-006).
type Options struct {
	Cwd string
	// Command is typed into the shell as its first line. Typed rather than exec'd: the program
	// then inherits everything the user's shell sets up (PATH above all, which is where `claude`
	// and `codex` live), and the shell is still there when it exits.
	Command string
	// Task is the opening prompt Command is handed, "" for none (AGT-034). It reaches the program
	// through a file of the session's, not as text typed into the shell.
	Task string
	// Preamble is what the workspace tells its consoles, for a program that can only be told it
	// in its opening message — Antigravity (AGT-019). The others are handed it in a file, on
	// Command, and are not typed it.
	Preamble string
	// ShellIntegration loads the scripts that mark prompts and commands (AGT-005).
	ShellIntegration bool
	// Cols and Rows size the PTY from the start; zero means the defaults.
	Cols, Rows int
	// Agent marks a session of the agents view, which advertises itself as a true-colour terminal
	// of its own (AGT-006). The dock terminal keeps the environment it was ported with.
	Agent bool
	// Folders are the context folders an agent console was granted (AGT-028): its settings keep
	// it from editing the ones it may only read.
	Folders []extradirs.Dir
	// Protected are the workspace's protected commands (AGT-030): the console's settings ask the
	// person before running one — and before a commit or a push, whatever this holds (AGT-039).
	Protected []string
	// Allow are rules the console's settings let through without asking (ConsoleExtras.Allow).
	Allow []string
}

// agentEnvironment is what an agent console adds to the shell's environment (AGT-006).
//
// COLORTERM is what colour libraries (supports-color, termenv, crossterm) read to offer 24-bit
// colour; without it TERM=xterm-256color caps them at 256, and an app opened from the Dock has
// none to inherit. TERM_PROGRAM names this terminal rather than whichever one CoraFlow was started
// from: inherited as iTerm.app, a CLI would send iTerm's private sequences to xterm.js. Appended
// after the inherited environment, so they win — os/exec keeps the last of a duplicated name.
var agentEnvironment = []string{"COLORTERM=truecolor", "TERM_PROGRAM=CoraFlow"}

const (
	// highWater and lowWater bound what a pane has been sent but not yet drawn (AGT-007). Above
	// highWater the emit loop stops reading the PTY until the pane's acknowledgements bring it under
	// lowWater; the gap keeps it from toggling on every batch.
	highWater = 512 << 10
	lowWater  = 128 << 10
	// ackStall is how long a paused session waits for an acknowledgement before it stops waiting
	// for them at all: a renderer that reloaded, or a pane unmounted without saying so, must not
	// leave a session frozen.
	ackStall = time.Second
)

// Registry owns the running terminal sessions.
//
// One registry for the application's lifetime rather than one per call: a terminal outlives the
// command that opened it by definition, so nothing here may be governed by a call's context.
type Registry struct {
	emitter     bridge.Emitter
	integration integrationDir
	// hooks is where agent consoles report their state from (AGT-021); the zero value is off.
	hooks hookTransport
	// onTurn is told the folder of a console whose agent began a turn (AGT-027); nil is off.
	onTurn func(cwd string)
	// follow keeps an agent console's worktree up with its base when the console starts
	// (AGT-041); nil is off.
	follow BaseFollower
	// antigravityHome is agy's own folder — its saved settings and its history — which an
	// Antigravity console is resumed and held by; "" reads neither.
	antigravityHome string
	// claudeProjects is where Claude Code keeps its conversations, which a Claude console is
	// resumed from by id (AGT-043); "" leaves `--continue` as typed.
	claudeProjects string

	mu       sync.Mutex
	sessions map[string]*session
}

// hookTransport is what a console needs to be told its agent's state: the binary the agent's
// hooks run, and the folder each session gets a folder of its own under.
type hookTransport struct {
	executable string
	root       string
}

func (h hookTransport) enabled() bool { return h.executable != "" && h.root != "" }

// EnableAgentHooks turns on the exact state of agent consoles (AGT-021): executable is this
// binary, root a folder of its own. Call it once, before any session is opened.
//
// What a previous run left under root is removed: no session outlives the application, so
// anything there belongs to an agent that is gone.
func (r *Registry) EnableAgentHooks(executable, root string) {
	if executable == "" || root == "" {
		return
	}
	_ = os.RemoveAll(root)
	r.hooks = hookTransport{executable: executable, root: root}
}

// protects reports whether a console started with command would have its read-only context
// folders protected against edits (AGT-028): the rules travel in the settings file a console's
// hooks are handed in, so there are none without it — hooks off, a CLI that takes none, or a
// command that brings settings of its own.
func (r *Registry) protects(command string) bool {
	return r.hooks.enabled() && (hookable(command) || agyHoldable(command)) && runtime.GOOS != "windows"
}

// namesFolders reports whether a console started with command is handed its folders in its
// settings rather than on its line (AGT-045): one that carries the settings its hooks come in.
func (r *Registry) namesFolders(command string) bool {
	return r.hooks.enabled() && hookable(command)
}

// UseAntigravityHome names agy's own folder (AntigravityHome). Call it once, before any session is
// opened. Without it an Antigravity console is still started: `--continue` stays as it was typed,
// and its settings carry CoraFlow's rules without the person's saved ones beside them.
func (r *Registry) UseAntigravityHome(dir string) { r.antigravityHome = dir }

// UseClaudeProjects names the folder Claude Code keeps its conversations in (ClaudeProjects). Call
// it once, before any session is opened. Without it a Claude console's `--continue` stays as typed.
func (r *Registry) UseClaudeProjects(dir string) { r.claudeProjects = dir }

// agyFile is the path of one of agy's own files, "" when its folder was not named.
func (r *Registry) agyFile(name string) string {
	if r.antigravityHome == "" {
		return ""
	}
	return filepath.Join(r.antigravityHome, name)
}

// resumed is command as a console in cwd types it when it picks up where it left off: for
// Antigravity, the conversation of that folder rather than agy's most recent one (AGT-010).
func (r *Registry) resumed(command, cwd string) string {
	return agyResume(command, cwd, r.agyFile(agyHistoryFile))
}

// resumedIn is the same for a console that knows which conversation was its own: Claude is told
// that one by id rather than left to take its folder's latest (AGT-043).
func (r *Registry) resumedIn(command, cwd, session string) string {
	return claudeResume(r.resumed(command, cwd), cwd, session, r.claudeProjects)
}

// OnAgentTurn has fn told each time an agent says a turn began in one of the consoles (AGT-027),
// with the folder the console was opened in. Call it once, before any session is opened.
//
// fn runs on a goroutine of its own: what it does — a snapshot of that folder — may take longer
// than a console's state can wait.
func (r *Registry) OnAgentTurn(fn func(cwd string)) { r.onTurn = fn }

// FollowBase has an agent console's worktree kept up with the branch it was made from before its
// agent starts (AGT-041). Call it once, before any session is opened.
func (r *Registry) FollowBase(fn BaseFollower) { r.follow = fn }

// followBase keeps an agent console's worktree up before its agent starts, and leaves what that
// did for the agent's first prompt. A failure costs the note, never the console.
func (r *Registry) followBase(ctx context.Context, cwd, hookDir string) {
	if r.follow == nil || cwd == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*followTimeout)
	defer cancel()
	if note := r.follow(ctx, cwd); note != "" {
		_ = leaveNote(hookDir, note) // only a Claude console reads it; the others are told by their instructions
	}
}

func (r *Registry) turnBegan(cwd string) {
	if r.onTurn == nil || cwd == "" {
		return
	}
	notify := r.onTurn
	safego.Go("agent-turn", func() { notify(cwd) })
}

type session struct {
	pty  xpty.Pty
	cmd  *proc.Cmd
	done chan struct{}
	// typed is poked, without blocking, every time the user writes to the session; the emit loop
	// reads it to clear an attention state.
	typed chan struct{}
	// escaped is poked when what the user wrote is a bare Esc: the key that stops an agent's turn,
	// which Claude Code follows with no Stop hook (AGT-056).
	escaped chan struct{}

	// mu guards what is read from outside the emit loop.
	mu         sync.Mutex
	scrollback *ring
	status     Status
	// cols and rows are the PTY's size, which is the width the retained output was laid out at.
	cols, rows int
	// sized is closed once the session has the size of a pane: given when it was opened, or by its
	// first resize. A command waits for it (AGT-006).
	sized     chan struct{}
	sizedOnce sync.Once
	// flowControl is on while a pane acknowledges what it drew, and acked is the offset of the last
	// batch it acknowledged (AGT-007). acks is poked, without blocking, on every acknowledgement.
	flowControl bool
	acked       int64
	acks        chan struct{}
}

// NewRegistry builds the registry.
func NewRegistry(emitter bridge.Emitter) *Registry {
	if emitter == nil {
		emitter = bridge.NopEmitter{}
	}
	return &Registry{emitter: emitter, sessions: make(map[string]*session, 2)}
}

// Open starts a plain shell in cwd and returns the new session's id — `open_terminal`, unchanged
// since the port.
func (r *Registry) Open(ctx context.Context, cwd string) (string, error) {
	return r.OpenWith(ctx, Options{Cwd: cwd})
}

// OpenWith starts a session with options and returns its id.
//
// The session is registered **before** the reader starts, so the id the caller receives is always
// one it can immediately write to, resize or close.
func (r *Registry) OpenWith(ctx context.Context, opts Options) (string, error) {
	shell, err := resolveShell(ctx)
	if err != nil {
		return "", err
	}

	cols, rows := opts.Cols, opts.Rows
	if cols <= 0 || rows <= 0 {
		cols, rows = initialCols, initialRows
	}
	pty, err := xpty.NewPty(cols, rows)
	if err != nil {
		return "", err
	}

	// TERM is what makes the shell emit colour and the editor keys work at all. Not a credential,
	// so proc's environment rule is untouched by adding it here.
	env := append([]string{"TERM=xterm-256color"}, localeEnvironment()...)
	if opts.Agent {
		env = append(env, agentEnvironment...)
	}

	id := uuid.NewString()

	// An agent console gets a folder of its own to report into (AGT-021, AGT-022). Failing to set
	// it up costs what the agent would have said about itself, never the console: its state falls
	// back to reading the output.
	typed, hookDir := opts.Command, ""
	if opts.Agent && r.hooks.enabled() {
		dir := filepath.Join(r.hooks.root, id)
		// Held, not the workspace's list alone: a console opened with no workspace context still
		// asks before it records or sends anything (AGT-039).
		ask := protected.ClaudeRules(protected.Held(opts.Protected))
		// The status line is the console's only when nobody else draws one (AGT-049).
		statusLine := r.claudeProjects != "" && !statusLineTaken(filepath.Dir(r.claudeProjects), opts.Cwd)
		if hooked, hookErr := prepareHooks(opts.Command, r.hooks.executable, dir, extradirs.ClaudeDeny(opts.Folders), ask, opts.Folders, statusLine); hookErr == nil {
			typed, hookDir = hooked, dir
			// Names a folder, not a credential (SEC-007): it is how the tools an agent is handed
			// find the console they were called from.
			env = append(env, SessionEnv+"="+dir)
			// Antigravity reports no state, and is held to the same things by settings of its
			// own. Failing to write them costs the rules, like the hooks above, never the console.
			held := protected.AntigravityRules(protected.Held(opts.Protected))
			if settled, settingsErr := prepareAgySettings(typed, dir, extradirs.AntigravityDeny(opts.Folders), held, opts.Allow, r.agyFile(agyUserSettingsFile)); settingsErr == nil {
				typed = settled
			}
		}
	}
	if opts.Agent {
		r.followBase(ctx, opts.Cwd, hookDir)
	}
	// After the hooks: their flag goes right behind the program, the task is its last word.
	if typed != "" {
		typed = withTask(typed, opts.Preamble, opts.Task, hookDir, shell.Path)
	}
	integrated := false
	if opts.ShellIntegration {
		// A failure to write the scripts costs the blocks, not the terminal.
		if dir, dirErr := r.integration.path(); dirErr == nil {
			shell, env, integrated = withIntegration(shell, env, dir)
		}
	}

	// Through proc, like every other child: its own process group, no console window on Windows,
	// and an environment that cannot carry a credential.
	//
	// context.WithoutCancel, and this is the point: the shell outlives the command that opened it,
	// while the context Wails hands a call is cancelled the moment that call returns. Passing it
	// straight through would kill every terminal the instant it opened.
	cmd := proc.Command(context.WithoutCancel(ctx), shell.Path, shell.Args...)
	cmd.Dir = opts.Cwd
	cmd.Env = append(cmd.Env, env...)
	becomeTerminalSession(cmd.Cmd)

	// The PTY owns the spawn — attaching a pseudo-terminal is part of creating the process — so
	// proc's own Start never runs and its Windows Job Object has to be attached afterwards.
	// Without that, closing a terminal kills the shell and orphans whatever it was running.
	if err := pty.Start(cmd.Cmd); err != nil {
		_ = pty.Close()
		if hookDir != "" {
			_ = os.RemoveAll(hookDir)
		}
		return "", err
	}
	cmd.AdoptStarted()

	// With the integration, the command waits for the first prompt (the emit loop types it); without
	// it there is no telling when the shell is ready, so it goes now and the terminal driver holds
	// it until the shell reads its first line. Typed that early the driver also echoes it, and the
	// line shows twice — which is why the integrated path waits.
	//
	// Either way it is written from a goroutine of its own, never from this call nor from the
	// loop that reads the session: a line longer than the PTY holds waits for its echo to be
	// read, and neither of those may be the one waiting.
	deferred, immediate := "", ""
	if typed != "" && integrated {
		deferred = typed
	} else {
		immediate = typed
	}

	// The status keeps the command as it was asked for: the flag added for the hooks is plumbing.
	states := newTracker(id, opts.Cwd, opts.Command, integrated, time.Now())
	current := &session{
		pty: pty, cmd: cmd, done: make(chan struct{}), typed: make(chan struct{}, 1), escaped: make(chan struct{}, 1), acks: make(chan struct{}, 1),
		scrollback: newRing(scrollbackBytes), status: states.status, cols: cols, rows: rows,
		sized: make(chan struct{}),
	}
	if opts.Cols > 0 && opts.Rows > 0 {
		current.markSized()
	}

	r.mu.Lock()
	r.sessions[id] = current
	r.mu.Unlock()

	output := make(chan chunk, outputBuffer)

	// Three goroutines, and the order between them is the whole of FILE-015.
	//
	// Measured on both platforms: the read loop does **not** end when the shell exits — it stays
	// blocked until the PTY is closed. So waiting for the process is what closes the PTY, which is
	// what ends the reader, which is what drains the output and finally reports the exit. Without
	// the first of the three, a shell the user typed `exit` into would look like it was still
	// running.
	safego.Go("terminal-wait", func() {
		_ = xpty.WaitProcess(context.WithoutCancel(ctx), cmd.Cmd)
		_ = pty.Close()
	})

	safego.Go("terminal-read", func() {
		defer close(output)
		// The buffer has room for a held tail in front of a full read.
		buffer := make([]byte, utf8.UTFMax+readBufferBytes)
		held := 0
		for {
			n, err := pty.Read(buffer[held : held+readBufferBytes])
			if n > 0 {
				complete, tail := wholeRunes(buffer[:held+n])
				// Blocks when the consumer is behind, which is the back-pressure above.
				output <- chunk{data: proc.DecodeLossyUTF8(complete), full: n == readBufferBytes}
				held = copy(buffer, tail)
			}
			if err != nil {
				// EOF on Unix, "The handle is invalid." on Windows once the PTY is closed. Both
				// are the normal end of a session, not a failure worth reporting. A character the
				// program never finished is shown as what it is.
				if held > 0 {
					output <- chunk{data: proc.DecodeLossyUTF8(buffer[:held])}
				}
				return
			}
		}
	})

	safego.Go("terminal-emit", func() { r.emitLoop(id, current, states, output, deferred, hookDir, opts.Cwd) })

	if immediate != "" {
		line := []byte(immediate + "\r")
		safego.Go("terminal-type", func() {
			// A failed write means the PTY is closing; the exit that follows says so.
			_, _ = pty.Write(line)
		})
	}

	return id, nil
}

// emitLoop is the one goroutine that owns a session's tracker: output, the quiet timer and the
// user's typing all arrive here, so the state needs no lock of its own (AGT-004).
//
// command, when not empty, is typed at the first prompt the integration marks — or after
// commandFallback, should the user's rc files never let a prompt through.
//
// hookDir, when not empty, is the folder the session's agent reports its state into (AGT-021). It
// is read here, on a ticker, for the same reason everything else arrives here: one owner.
//
// cwd is the folder the session was opened in, for whoever is told its agent began a turn.
func (r *Registry) emitLoop(id string, current *session, states *tracker, output <-chan chunk, command, hookDir, cwd string) {
	defer close(current.done)

	var hookTick <-chan time.Time
	if hookDir != "" {
		ticker := time.NewTicker(hookPoll)
		defer ticker.Stop()
		defer func() { _ = os.RemoveAll(hookDir) }()
		hookTick = ticker.C
	}

	quiet := time.NewTimer(quietAfter)
	quiet.Stop()
	defer quiet.Stop()

	var fallback <-chan time.Time
	if command != "" {
		timer := time.NewTimer(commandFallback)
		defer timer.Stop()
		fallback = timer.C
	}
	// The prompt mark comes from precmd, before the prompt is drawn and the line editor takes the
	// terminal; typed at the mark, the driver still echoes the line. So the command waits for the
	// output after the first mark to settle as well. Measured with Powerlevel10k: typed at the mark,
	// the line showed twice.
	settle := time.NewTimer(commandSettle)
	settle.Stop()
	defer settle.Stop()
	// The command also waits for the pane's size: typed at the default size, an agent draws its
	// first screen for a width the pane does not have, and xterm reflowing it under the agent left
	// lines out of place. sized is nil once the size came; prompted records a prompt that settled
	// before it did. The fallback above still types it when no pane ever sizes the session.
	sized := current.sized
	prompted := false
	typeCommand := func() {
		if command == "" {
			return
		}
		// Never from this loop: the shell echoes what it is typed, this loop is what drains that
		// echo, and a line longer than the PTY holds (measured on macOS: 1 500 characters hang,
		// 600 do not) would wait for a reader that is itself waiting — the console then shows
		// nothing and reports nothing, for good.
		line := []byte(command + "\r")
		safego.Go("terminal-type", func() {
			// A failed write means the PTY is closing; the exit that follows says so.
			_, _ = current.pty.Write(line)
		})
		command, fallback = "", nil
		settle.Stop()
	}

	publish := func() {
		current.mu.Lock()
		current.status = states.status
		current.mu.Unlock()
		r.emitter.Emit("terminal:state", states.status)
	}

	// Flow control (AGT-007): while paused the output channel is not read, so the reader blocks,
	// the kernel's PTY buffer fills and the program writing to it waits. Everything else — the
	// quiet timer, typing, the command — keeps being served.
	paused := false
	stall := time.NewTimer(ackStall)
	stall.Stop()
	defer stall.Stop()
	// inFlight reports what the pane has been sent and not yet acknowledged, or -1 when no pane is
	// acknowledging.
	inFlight := func() int64 {
		current.mu.Lock()
		defer current.mu.Unlock()
		if !current.flowControl {
			return -1
		}
		return current.scrollback.total - current.acked
	}

loop:
	for {
		incoming := output
		if paused {
			incoming = nil
		}
		select {
		case first, open := <-incoming:
			if !open {
				break loop
			}
			data, closed := coalesce(first, output, coalesceWait)

			current.mu.Lock()
			offset := current.scrollback.total
			current.scrollback.write(data)
			current.mu.Unlock()

			// Offset first, then the event: a snapshot taken between the two already holds this
			// batch, and the renderer drops an event whose offset is behind its snapshot's end.
			r.emitter.Emit("terminal:output", outputEvent{ID: id, Data: data, Offset: offset})
			statusChanged, printed := states.output(data, time.Now())
			if statusChanged {
				publish()
			}
			if command != "" && states.prompts > 0 {
				settle.Reset(commandSettle)
			}
			if printed {
				quiet.Reset(quietAfter)
			}
			if closed {
				break loop
			}
			if inFlight() > highWater {
				paused = true
				stall.Reset(ackStall)
			}
		case <-current.acks:
			if !paused {
				continue
			}
			if pending := inFlight(); pending < lowWater {
				paused = false
				stall.Stop()
			} else {
				stall.Reset(ackStall) // progress: the pane is drawing, just behind
			}
		case <-stall.C:
			// Nobody acknowledged for ackStall: the pane is gone or the renderer reloaded. Stop
			// waiting for it until a pane acknowledges again.
			current.mu.Lock()
			current.flowControl = false
			current.mu.Unlock()
			paused = false
		case <-quiet.C:
			if states.silence() {
				publish()
			}
		case <-fallback:
			typeCommand()
		case <-settle.C:
			if sized == nil {
				typeCommand()
			} else {
				prompted = true
			}
		case <-sized:
			sized = nil
			if prompted {
				typeCommand()
			}
		case <-current.typed:
			if states.input() {
				publish()
			}
		case <-current.escaped:
			if states.interrupted() {
				publish()
			}
		case <-hookTick:
			reported := false
			for _, event := range drainHookEvents(hookDir) {
				reported = states.hook(event) || reported
				if event.Name == "UserPromptSubmit" {
					r.turnBegan(cwd)
				}
			}
			if reported {
				publish()
			}
		}
	}

	// Only once the output has drained: an exit reported ahead of the last chunk would have the
	// pane close over text the user never saw.
	r.emitter.Emit("terminal:exit", map[string]string{"id": id})
	states.exit()
	publish()

	r.mu.Lock()
	delete(r.sessions, id)
	r.mu.Unlock()
}

// Write sends input to a session.
func (r *Registry) Write(id, data string) error {
	current, found := r.lookup(id)
	if !found {
		return errNoSession
	}
	select {
	case current.typed <- struct{}{}:
	default: // one pending poke is as good as many
	}
	if pressedEsc(data) {
		select {
		case current.escaped <- struct{}{}:
		default:
		}
	}
	_, err := current.pty.Write([]byte(data))
	return err
}

// Ack records that a pane has drawn the batch starting at offset, and turns flow control on for the
// session; a negative offset turns it off, which is what a pane says when it unmounts (AGT-007).
//
// The pane acknowledges a batch's start offset, not its end: JavaScript measures the data in UTF-16
// units and Go in UTF-8 bytes, and the start offset is the one both already agree on. What it
// costs is at most one batch (maxBatchBytes) counted as still in flight.
func (r *Registry) Ack(id string, offset int64) error {
	current, found := r.lookup(id)
	if !found {
		return errNoSession
	}
	current.mu.Lock()
	if offset < 0 {
		current.flowControl = false
	} else {
		current.flowControl = true
		current.acked = max(current.acked, offset)
	}
	current.mu.Unlock()
	select {
	case current.acks <- struct{}{}:
	default: // one pending poke is as good as many
	}
	return nil
}

// Resize changes a session's PTY size (FILE-016).
//
// The parameters arrive as (cols, rows) and the library takes (width, height) — the same pair in
// the same order, which is worth stating because the two names invite swapping them, and a swapped
// pair produces a terminal that wraps at the wrong column rather than an error.
func (r *Registry) Resize(id string, cols, rows int) error {
	current, found := r.lookup(id)
	if !found {
		return errNoSession
	}
	if err := current.pty.Resize(cols, rows); err != nil {
		return err
	}
	current.mu.Lock()
	current.cols, current.rows = cols, rows
	current.mu.Unlock()
	current.markSized()
	return nil
}

// markSized records that the session has a pane's size.
func (s *session) markSized() { s.sizedOnce.Do(func() { close(s.sized) }) }

// Snapshot is a session's retained output, the stream offset it ends at, and the size the PTY has
// (AGT-002). A pane replays the output at that size and only then fits itself: the output was laid
// out for it, and replayed at another width a shell's full-width lines wrap — zsh's end-of-line
// mark among them — where a resize lets the terminal reflow them.
type Snapshot struct {
	Data string `json:"data"`
	End  int64  `json:"end"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// Snapshot returns what a session has printed, up to scrollbackBytes of it.
func (r *Registry) Snapshot(id string) (Snapshot, error) {
	current, found := r.lookup(id)
	if !found {
		return Snapshot{}, errNoSession
	}
	current.mu.Lock()
	data, end := current.scrollback.snapshot()
	cols, rows := current.cols, current.rows
	current.mu.Unlock()
	return Snapshot{Data: string(data), End: end, Cols: cols, Rows: rows}, nil
}

// List reports every running session, oldest first.
func (r *Registry) List() []Status {
	r.mu.Lock()
	sessions := make([]*session, 0, len(r.sessions))
	for _, current := range r.sessions {
		sessions = append(sessions, current)
	}
	r.mu.Unlock()

	out := make([]Status, 0, len(sessions))
	for _, current := range sessions {
		current.mu.Lock()
		out = append(out, current.status)
		current.mu.Unlock()
	}
	slices.SortFunc(out, func(a, b Status) int {
		return cmp.Or(cmp.Compare(a.StartedAt, b.StartedAt), strings.Compare(a.ID, b.ID))
	})
	return out
}

// Close kills a session's shell and everything it spawned.
//
// Closing an unknown id is not an error: the renderer closes a pane it may already have lost, and
// a red banner for a terminal that is already gone helps nobody.
//
// It kills the **tree**, not the process: a shell running a build has children, and killing only
// the shell leaves them orphaned with a CPU pegged.
//
// It returns within two graces whatever the session does (AGT-035): the application's shutdown
// closes every session before it closes the database, and waited here without end once.
func (r *Registry) Close(id string) {
	r.mu.Lock()
	current, found := r.sessions[id]
	r.mu.Unlock()

	if !found {
		return
	}

	// Killing the tree ends the process, which ends the wait, which closes the PTY, which ends the
	// reader — the same path a shell exiting on its own takes, so `terminal:exit` is emitted once
	// either way.
	_ = current.cmd.KillTree()
	if ended(current.done, closeGrace) {
		return
	}

	// The session's loop did not end. A shell cannot finish dying while what it printed sits
	// unread, so a loop that stopped reading keeps the process, the wait and the PTY alive
	// together. Closing the PTY from here breaks that circle: whoever reads or writes it returns.
	_ = current.pty.Close()
	if ended(current.done, closeGrace) {
		return
	}

	// Still not: the loop waits on something that is not this session's — an emitter that does not
	// return. The process has its signal; the registry forgets the session rather than have
	// whoever asked, the application's shutdown above all, wait for it.
	r.mu.Lock()
	delete(r.sessions, id)
	r.mu.Unlock()
}

// ended waits for done up to within and reports whether it came.
func ended(done <-chan struct{}, within time.Duration) bool {
	timer := time.NewTimer(within)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}

// CloseAll ends every session, for shutdown, and removes the shell integration scripts.
//
// All at once: a session that will not end costs the shutdown its own two graces, not those of
// every session after it.
func (r *Registry) CloseAll() {
	r.mu.Lock()
	ids := make([]string, 0, len(r.sessions))
	for id := range r.sessions {
		ids = append(ids, id)
	}
	r.mu.Unlock()

	var closing sync.WaitGroup
	for _, id := range ids {
		closing.Add(1)
		safego.Go("terminal-close", func() {
			defer closing.Done()
			r.Close(id)
		})
	}
	closing.Wait()
	r.integration.remove()
}

func (r *Registry) lookup(id string) (*session, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, found := r.sessions[id]
	return current, found
}
