package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/gastonlarap-a11y/coraflow/backend/shared/extradirs"
)

// An agent console's state is inferred from its output (AGT-004): quiet inside a command reads as
// "its turn is over". For Claude Code there is no need to infer. It runs hooks at each step of its
// own lifecycle, so a console that launches it is told what the agent is doing by the agent itself
// (AGT-021).
//
// The hooks are `command` hooks that run this same binary with HookCommand, which writes the event
// into a folder of the session's; the session's emit loop reads the folder. No socket and no port:
// measured 2026-12-04 with Claude Code 2.1.336, an `http` hook to 127.0.0.1 was answered 403 and
// never reached its listener on a machine whose Claude Code sandboxes network access, while a
// `command` hook ran. A folder is also the one transport that is the same on every platform.

// HookCommand is the argument that makes this binary record one hook event and exit, before
// anything else of the application starts.
const HookCommand = "--agent-hook"

const (
	// hookInputLimit caps what one event may be on stdin. A `Stop` event carries the assistant's
	// last message and a tool event its whole response; none of that is kept, but it has to be
	// read to be parsed.
	hookInputLimit = 8 << 20
	// hookPoll is how often a session's folder is read. An event is a file a process the agent
	// started has finished writing, so there is nothing to wait on but the directory itself.
	hookPoll = 200 * time.Millisecond
	// hookTimeoutSeconds is what Claude Code waits for the hook before going on without it.
	hookTimeoutSeconds = 5

	hookSettingsFile = "settings.json"
	hookEventSuffix  = ".json"
)

// hookEvents are the events a console asks for. The tool events are left out on purpose: each hook
// is a process, and two per tool call would be paid by every command the agent runs for nothing the
// other events do not already say.
var hookEvents = []string{"SessionStart", "UserPromptSubmit", "PermissionRequest", "Notification", "Stop", "SessionEnd"}

// hookEvent is what is kept of an event: which one, and the few fields the state needs. The prompt,
// the tool's input and the assistant's message are never written to disk.
type hookEvent struct {
	Name string `json:"hook_event_name"`
	// Session is Claude Code's own id for the conversation, which `--resume` takes.
	Session string `json:"session_id"`
	// Kind is a Notification's `notification_type`.
	Kind string `json:"notification_type,omitempty"`
	// Tool is the tool a PermissionRequest asks about.
	Tool string `json:"tool_name,omitempty"`
	// Note is what the agent said when it declared something about itself (AGT-022): the summary
	// of a finished task, the question it needs answered, the message it wants seen.
	Note string `json:"note,omitempty"`
	// PermissionMode is the mode the agent is in at this event (AGT-050): every Claude Code hook
	// carries it.
	PermissionMode string `json:"permission_mode,omitempty"`
	// Context is how full the conversation is, from a status line update (AGT-049).
	Context *AgentContext `json:"context,omitempty"`
}

// SessionEnv names the variable an agent console's shell carries: the folder its agent reports
// into. The agent's CLI inherits it and so does every tool server that CLI starts, which is how a
// tool called from a console finds that console.
const SessionEnv = "CORAFLOW_AGENT_DIR"

// What an agent can declare about itself through its tools (AGT-022). They travel as events of the
// same folder the hooks write into, under names no CLI's hooks use.
const (
	eventTaskDone = "CoraFlowTaskDone"
	eventAskUser  = "CoraFlowAskUser"
	eventNotify   = "CoraFlowNotify"

	// noteLimit bounds what an agent may say in one declaration, in bytes. It is shown in a list
	// row and a tooltip; an agent that has more to say says it in its console.
	noteLimit = 600
)

// Declaration is one thing an agent says about itself through a tool.
type Declaration string

// The three declarations.
const (
	DeclareDone   Declaration = eventTaskDone
	DeclareAsk    Declaration = eventAskUser
	DeclareNotify Declaration = eventNotify
)

// Declare records a declaration for the console whose folder is dir.
func Declare(dir string, what Declaration, note string) error {
	if dir == "" {
		return errNoConsole
	}
	note = strings.TrimSpace(note)
	if len(note) > noteLimit {
		note = strings.ToValidUTF8(note[:noteLimit], "") + "…"
	}
	return writeHookEvent(dir, hookEvent{Name: string(what), Note: note}, time.Now(), os.Getpid())
}

// errNoConsole is what a declaration answers outside an agent console.
var errNoConsole = errors.New("not running in a CoraFlow agent console")

// BaseFollower keeps the worktree a console runs in up with the branch it was made from, and
// returns what the agent should be told about it — "" when nothing (AGT-041).
type BaseFollower func(ctx context.Context, cwd string) string

// followTimeout bounds keeping a worktree up within a hook: Claude Code waits hookTimeoutSeconds
// for the whole hook, and the event still has to be written after it.
const followTimeout = 4 * time.Second

// pendingNoteFile holds what the agent is to be told at its next prompt: what keeping its worktree
// up did when the console started, before the agent was there to hear it.
const pendingNoteFile = "pending-note.txt"

// RunHook records the hook event on stdin into the folder named by the first argument.
//
// At a session's start and at each prompt it also keeps the console's worktree up with its base
// (AGT-041) and writes what the agent should know on stdout, which Claude Code adds to what the
// agent sees for those two events. That runs before the event is written, so the turn's snapshot
// (AGT-027) is taken of the worktree as the turn found it.
//
// It answers 0 whatever happens. A hook's exit code is read by the agent — 2 blocks a prompt or
// keeps a turn from ending — and a console's state dot is never worth interfering with the agent
// for; a failure here costs the exactness of the dot and nothing else.
func RunHook(args []string, stdin io.Reader, stdout io.Writer, follow BaseFollower) int {
	if len(args) == 0 {
		return 0
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, hookInputLimit))
	if err != nil {
		return 0
	}
	var event hookEvent
	if json.Unmarshal(raw, &event) != nil || event.Name == "" {
		return 0
	}
	if event.Name == "SessionStart" || event.Name == "UserPromptSubmit" {
		if note := hookNote(args[0], raw, event.Name, follow); note != "" {
			_, _ = io.WriteString(stdout, note+"\n") // unseen if it fails; the agent goes on without it
		}
	}
	_ = writeHookEvent(args[0], event, time.Now(), os.Getpid())
	return 0
}

// hookNote is what the agent is told at this event: a note left when its console started, and, at
// a prompt, what keeping its worktree up did just now.
func hookNote(dir string, raw []byte, name string, follow BaseFollower) string {
	notes := make([]string, 0, 2)
	pending := filepath.Join(dir, pendingNoteFile)
	if held, err := os.ReadFile(pending); err == nil { //nolint:gosec // G304: a fixed name in the session's own folder
		if note := strings.TrimSpace(string(held)); note != "" {
			notes = append(notes, note)
		}
		_ = os.Remove(pending) // told once; a note left behind is only told again
	}
	if name == "UserPromptSubmit" && follow != nil {
		var where struct {
			Cwd string `json:"cwd"`
		}
		if json.Unmarshal(raw, &where) == nil && where.Cwd != "" {
			ctx, cancel := context.WithTimeout(context.Background(), followTimeout)
			defer cancel()
			if note := follow(ctx, where.Cwd); note != "" {
				notes = append(notes, note)
			}
		}
	}
	return strings.Join(notes, "\n")
}

// leaveNote keeps what the agent is to be told at its first prompt in the console's folder.
func leaveNote(dir, note string) error {
	if dir == "" || note == "" {
		return nil
	}
	if err := os.WriteFile(filepath.Join(dir, pendingNoteFile), []byte(note+"\n"), 0o600); err != nil {
		return fmt.Errorf("leaving a note for the agent: %w", err)
	}
	return nil
}

// writeHookEvent writes one event as a file whose name sorts by when it happened.
//
// Written under another name and renamed, so the reader never sees half a file.
func writeHookEvent(dir string, event hookEvent, now time.Time, pid int) error {
	raw, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encoding the hook event: %w", err)
	}
	name := fmt.Sprintf("%020d-%d", now.UnixNano(), pid)
	partial := filepath.Join(dir, name+".tmp")
	if err := os.WriteFile(partial, raw, 0o600); err != nil {
		return fmt.Errorf("writing the hook event: %w", err)
	}
	if err := os.Rename(partial, filepath.Join(dir, name+hookEventSuffix)); err != nil {
		_ = os.Remove(partial)
		return fmt.Errorf("publishing the hook event: %w", err)
	}
	return nil
}

// drainHookEvents reads and removes the events waiting in dir, oldest first.
//
// A file that cannot be parsed is removed like any other: it would otherwise be read again on
// every poll for as long as the session lives.
func drainHookEvents(dir string) []hookEvent {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if name := entry.Name(); !entry.IsDir() && !sessionSettings(name) && strings.HasSuffix(name, hookEventSuffix) {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	events := make([]hookEvent, 0, len(names))
	for _, name := range names {
		path := filepath.Join(dir, name)
		raw, readErr := os.ReadFile(path) //nolint:gosec // G304: a name ReadDir just listed in the session's own folder
		_ = os.Remove(path)
		var event hookEvent
		if readErr == nil && json.Unmarshal(raw, &event) == nil && event.Name != "" {
			events = append(events, event)
		}
	}
	return events
}

// sessionSettings reports whether name, a file of a session's folder, is the settings its program
// was started with rather than an event to read and remove: both end in `.json`, and a program
// that finds its settings gone does not start — agy answered "reading --settings file: no such
// file or directory" the first time a console of its was opened.
func sessionSettings(name string) bool {
	return name == hookSettingsFile || name == agySettingsFile
}

// hookSettings is the settings file a console's Claude Code is started with: one `command` hook
// per event, all running this binary.
//
// `--settings` adds to the user's own settings rather than replacing them, so their hooks keep
// running beside these, and nothing is written into `~/.claude` or the repository.
//
// deny are permission rules added beside them (AGT-028): what keeps the agent from editing a
// context folder it may only read. They merge with the user's own rules, and a deny wins.
//
// ask are the workspace's protected commands (AGT-030): the person is asked before one runs,
// whatever the console's permission mode and whatever an allow rule says — an ask is read before
// any allow, and no mode approves it by itself.
//
// folders are the folders the console reaches beside its own, as `permissions.additionalDirectories`
// (AGT-045): named here Claude Code adds them without a word, where `--add-dir` has it ask about
// each one it was never started in, on every start.
//
// statusLine names this binary as the status line too (AGT-049), for a console nobody else draws
// one for.
func hookSettings(executable, dir string, deny, ask, folders []string, statusLine bool) ([]byte, error) {
	handler := map[string]any{
		"type":    "command",
		"command": hookCommandLine(executable, dir),
		"timeout": hookTimeoutSeconds,
	}
	hooks := make(map[string]any, len(hookEvents))
	for _, event := range hookEvents {
		hooks[event] = []any{map[string]any{"hooks": []any{handler}}}
	}
	settings := map[string]any{"hooks": hooks}
	if statusLine {
		settings["statusLine"] = map[string]any{"type": "command", "command": statusCommandLine(executable, dir)}
	}
	permissions := make(map[string]any, 3)
	if len(folders) > 0 {
		permissions["additionalDirectories"] = folders
	}
	if len(deny) > 0 {
		permissions["deny"] = deny
	}
	if len(ask) > 0 {
		permissions["ask"] = ask
	}
	if len(permissions) > 0 {
		settings["permissions"] = permissions
	}
	raw, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encoding the console's hook settings: %w", err)
	}
	return raw, nil
}

// hookCommandLine is the line Claude Code hands to a shell for each event.
//
// Single quotes for a POSIX shell. On Windows the shell may be cmd or Git Bash, and double quotes
// are the one form both read as a single argument; a Windows path holds no character that means
// anything inside them to either.
func hookCommandLine(executable, dir string) string {
	return withArgument(executable, HookCommand, dir)
}

// withArgument is the line a shell runs this binary with: one of its own commands, and a folder.
func withArgument(executable, command, dir string) string {
	if runtime.GOOS == "windows" {
		return `"` + executable + `" ` + command + ` "` + dir + `"`
	}
	return shellQuote(executable) + " " + command + " " + shellQuote(dir)
}

// hookable reports whether command starts a CLI whose hooks a console can ask for, and does not
// already bring settings of its own: a second `--settings` would compete with the user's.
func hookable(command string) bool {
	return agentCLI(command) == "claude" && !slices.Contains(strings.Fields(command), "--settings")
}

// withHooks answers command with the session's hook settings handed to it.
func withHooks(command, settingsPath string) string {
	program, rest := splitProgram(command)
	return program + " --settings " + shellQuote(settingsPath) + rest
}

// prepareHooks creates a session's folder and answers the command to type: with the hook settings
// handed over when the command starts a CLI that takes them, untouched otherwise — the folder is
// still what the agent's tools report into (AGT-022).
//
// folders are the ones command was handed on its line (planContext). A command that takes the
// settings is handed them there instead, and the flag comes off the line (AGT-045); any other keeps
// the line it has.
func prepareHooks(command, executable, dir string, deny, ask []string, folders []extradirs.Dir, statusLine bool) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("creating the console's folder: %w", err)
	}
	if !hookable(command) {
		return command, nil
	}
	// Only folders that were on the line are moved: the line is what says the console has them.
	var named []string
	if flag := claudeFolderFlag(folders); flag != "" && strings.Contains(command, " "+flag) {
		command = strings.Replace(command, " "+flag, "", 1)
		named = extradirs.Paths(folders)
	}
	settings, err := hookSettings(executable, dir, deny, ask, named, statusLine)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, hookSettingsFile)
	if err := writePrivate(path, settings); err != nil {
		return "", err
	}
	return withHooks(command, path), nil
}
