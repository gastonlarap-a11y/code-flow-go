package terminal

import (
	"regexp"
	"strings"
)

// The model and the effort a console's agent is started on (AGT-036).
//
// A preset says which program runs; these say what it thinks with, chosen per console. They are
// flags on the command the console types, like the workspace's context (planContext), and for the
// same three programs: a command this package does not know is left exactly as it was written.

// effortWord is what an effort may be: one lower-case word. The line is typed into a shell, and an
// effort is never anything else — `low`, `xhigh`, `max`.
var effortWord = regexp.MustCompile(`^[a-z]{1,16}$`)

// withEngine inserts the model and the effort right after the program's name, so they reach it
// whatever subcommand follows (`claude --continue`, `codex resume --last`). Either may be blank,
// which is the program's own default.
//
// Claude Code takes `--model` and `--effort`. Codex takes both as configuration overrides — `-c
// model=…`, `-c model_reasoning_effort=…` — because `-c` is the one form its every subcommand
// reads (measured: codex-cli 0.153.2, `codex --help` and `codex resume --help`). Antigravity takes
// `--model` and, beside a model that does not already name one, `--effort` (agyEngineFlags).
//
// What the command already says wins: a preset written as `claude --model opus` keeps its model,
// and is not handed a second one for the program to choose between.
func withEngine(command, model, effort string) string {
	cli := agentCLI(command)
	if cli == "" {
		return command
	}
	model = strings.TrimSpace(model)
	if effort = strings.TrimSpace(effort); !effortWord.MatchString(effort) {
		effort = ""
	}
	program, rest := splitProgram(command)
	flags := make([]string, 0, 2)

	switch cli {
	case "claude":
		if model != "" && !carries(rest, "--model") {
			flags = append(flags, "--model "+shellQuote(model))
		}
		if effort != "" && !carries(rest, "--effort") {
			flags = append(flags, "--effort "+effort)
		}
	case "codex":
		if model != "" && !carries(rest, "--model", "-m") && !strings.Contains(rest, "model=") {
			flags = append(flags, "-c "+shellQuote("model="+tomlString(model)))
		}
		if effort != "" && !strings.Contains(rest, "model_reasoning_effort") {
			flags = append(flags, "-c "+shellQuote("model_reasoning_effort="+tomlString(effort)))
		}
	case agyCLI:
		flags = agyEngineFlags(rest, model, effort)
	}
	if len(flags) == 0 {
		return command
	}
	return program + " " + strings.Join(flags, " ") + rest
}

// withPlanMode starts a console's agent in its plan mode when plan is set (AGT-046): it reads and
// proposes before it changes anything. The flag goes right after the program's name, like the
// engine's, so it holds on a resumed conversation too (`claude --continue`, `--resume <id>`).
//
// Claude Code takes `--permission-mode plan`, which wins over the person's own `defaultMode`;
// Antigravity takes `--mode plan` (measured: Claude Code 2.1.341 and agy 1.5.28 in a pty, each
// showing its plan mode on the first screen). Codex has a plan mode but no way to start in it, and
// opencode documents none for its interactive screen: both are left as they were written.
//
// What the command already says wins: a preset that names a mode, or skips permissions, keeps it.
func withPlanMode(command string, plan bool) string {
	if !plan {
		return command
	}
	program, rest := splitProgram(command)
	switch agentCLI(command) {
	case "claude":
		if carries(rest, "--permission-mode", "--dangerously-skip-permissions", "--allow-dangerously-skip-permissions") {
			return command
		}
		return program + " --permission-mode plan" + rest
	case agyCLI:
		if carries(rest, "--mode", "--dangerously-skip-permissions") {
			return command
		}
		return program + " --mode plan" + rest
	}
	return command
}

// carries reports whether a command's arguments name one of flags: as a word of its own, or as
// `--flag=value`.
func carries(arguments string, flags ...string) bool {
	for word := range strings.FieldsSeq(arguments) {
		for _, flag := range flags {
			if word == flag || strings.HasPrefix(word, flag+"=") {
				return true
			}
		}
	}
	return false
}
