package terminal

import (
	"path/filepath"
	"strings"
)

// taskFile is the opening task of a console, in the folder the session reports into.
const taskFile = "task.md"

// withTask answers command with task handed to it as its opening prompt (AGT-034).
//
// The task is a card's goal: thousands of characters over dozens of lines, with whatever quotes
// its author used. Typed into the shell it depended on the line editor, the echo and the user's
// rc files, and filled the console with the goal as if it were a command. So it is written to a
// file in dir — the session's own folder, removed with it — and what is typed is one short line
// whose length does not depend on the task: the shell reads the file into a single argument, and
// the CLI receives exactly the word it would have been typed.
//
// `--` ends the options: Claude's `--add-dir` and `--mcp-config` take several values, and a bare
// prompt after them was read as one more of those (Claude Code 2.1.336). Both CLIs read the word
// after it as their prompt (Claude Code 2.1.336, Codex 0.153.2).
//
// Antigravity takes no positional prompt: its opening goes with `--prompt-interactive` — "Run an
// initial prompt interactively and continue the session" (agy 1.5.25) — and is more than the task.
// preamble is what the workspace tells its consoles, which agy has no other place for
// (agyOpening); the two CLIs above are handed it in a file and it is not typed for them. A session
// that picks up a conversation is told nothing again.
//
// A shell that does not read `"$(cat file)"` as one word, a session with no folder, or a file
// that could not be written gets the task quoted on the line itself — whole, since the line is no
// longer written by the loop that reads its echo. The console starts either way.
func withTask(command, preamble, task, dir, shellPath string) string {
	flag, text := "--", strings.TrimSpace(task)
	if agentCLI(command) == agyCLI {
		if !agyTakesOpening(command) {
			return command
		}
		flag, text = "--prompt-interactive", agyOpening(preamble, task)
	}
	if text == "" {
		return command
	}
	line := strings.TrimRight(command, " \t") + " " + flag + " "
	quoted := line + shellQuote(text)
	if dir == "" || !substitutesCommands(shellPath) {
		return quoted
	}
	path := filepath.Join(dir, taskFile)
	if err := writePrivate(path, []byte(text)); err != nil {
		return quoted
	}
	return line + `"$(cat ` + shellQuote(path) + `)"`
}

// substitutesCommands reports whether the shell at path expands `"$(command)"` to one word with
// its newlines kept: the POSIX shells, and fish since 3.4. Git Bash, the only shell a console has
// on Windows, is bash.
func substitutesCommands(path string) bool {
	// By hand rather than filepath.Base: a Windows path names its shell the same way wherever
	// this is compiled.
	name := strings.ToLower(path[strings.LastIndexAny(path, `/\`)+1:])
	switch strings.TrimSuffix(name, ".exe") {
	case "zsh", "bash", "sh", "dash", "ksh", "fish":
		return true
	default:
		return false
	}
}
