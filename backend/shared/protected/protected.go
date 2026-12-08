// Package protected is a workspace's protected commands (AGT-030): shell commands its agents may
// not run on their own — a deploy to a shared environment, a push of secrets, a cloud CLI.
//
// What it gives is a first line, not a wall. The rules it writes are matched against the text of
// the command an agent asks its shell tool to run, and Claude Code's own documentation says such a
// rule "isn't a security boundary around the program": an absolute path, `sh -c '…'`, a script
// that calls the program, or an option placed before the matched words all get past it. What keeps
// an agent out of a system is its having no credential for it.
package protected

import (
	"slices"
	"strings"
)

const (
	// maxPatterns and maxPatternLength bound what one workspace may list: every pattern is a rule
	// in a settings file and a line in what each agent is told.
	maxPatterns      = 64
	maxPatternLength = 200
)

// Parse reads the person's list: one pattern a line, blank lines and `#` comments left out, a
// pattern said twice kept once. Order is the person's.
//
// A pattern is written as Claude Code reads the inside of a `Bash(...)` rule: the command's first
// words, with `*` for "anything" — `terraform apply *`, `kubectl * --context prod*`. A space
// before a trailing `*` makes it a word boundary, and such a pattern also matches the bare command.
func Parse(text string) []string {
	patterns := make([]string, 0, 8)
	seen := make(map[string]bool, 8)
	for line := range strings.SplitSeq(text, "\n") {
		pattern := strings.Join(strings.Fields(line), " ")
		switch {
		case pattern == "" || strings.HasPrefix(pattern, "#"):
			continue
		case len(pattern) > maxPatternLength || seen[pattern]:
			continue
		// A parenthesis would close the rule it is written into, and a pattern of nothing but
		// wildcards would protect every command there is.
		case strings.ContainsAny(pattern, "()") || strings.Trim(pattern, "* :") == "":
			continue
		}
		seen[pattern] = true
		patterns = append(patterns, pattern)
		if len(patterns) == maxPatterns {
			break
		}
	}
	return patterns
}

// RecordAndSend are the two commands no agent runs unasked, in any workspace (AGT-039): what the
// work is recorded as and whether it leaves the machine are the person's to decide. A fresh slice
// each call, so no caller's append reaches another's list.
func RecordAndSend() []string {
	return []string{"git commit *", "git push *"}
}

// Held is what a console is held to: recording and sending first, then the workspace's own
// patterns, each once. Never nil.
func Held(patterns []string) []string {
	held := RecordAndSend()
	for _, pattern := range patterns {
		if !slices.Contains(held, pattern) {
			held = append(held, pattern)
		}
	}
	return held
}

// ClaudeRules are the patterns as Claude Code permission rules, for `permissions.ask` in a console
// — where the person is there to approve — and `permissions.deny` in an unattended turn.
//
// Both hold in every permission mode, the one that skips prompts included, and both match any
// part of a compound command — read in the documentation (code.claude.com/docs/en/permissions and
// /permission-modes, 2026-12-05). The deny was measured with Claude Code 2.1.337 the same day:
// under `--dangerously-skip-permissions`, with `Bash(printf beta-protected*)` denied through
// `--settings`, `printf beta-protected` and `true && printf beta-protected` were both refused
// while `printf alpha-ok` ran. The ask was measured where nobody can answer it, 2026-12-07 with
// the same version: in print mode under `--permission-mode auto`, with `Bash` approved in
// `--allowedTools` and `Bash(git commit *)` asked through `--settings`, `git commit` did not run —
// "Claude requested permissions to use Bash, but you haven't granted it yet". The rule is read
// before the allow and before the mode; in a console that is the prompt the person answers.
func ClaudeRules(patterns []string) []string {
	rules := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		rules = append(rules, "Bash("+pattern+")")
	}
	return rules
}

// AntigravityRules are the patterns as Antigravity permission rules, for `permissions.ask` in the
// settings a console's agy is started with. Never nil.
//
// agy matches a `command(…)` rule's words against the first words of a command, literally — its
// documentation: "Matches command prefixes word-by-word literally by default on POSIX shells"
// (antigravity.google/docs/permissions, 2026-12-07) — and has no wildcard inside a rule. So a
// pattern becomes its words up to the first one holding a `*`: `git commit *` is
// `command(git commit)`, and `kubectl * --context prod*` is `command(kubectl)`, which asks about
// more than the pattern does and never about less. A pattern that starts with a wildcard has no
// such words and is left to what the agent is told (Note).
//
// Measured with agy 1.5.25 the same day, the rule handed with `--settings`: in a console,
// `command(touch)` asked — "1. Yes, run command … 4. No, cancel" — before `touch` ran; in print
// mode, where nobody can answer, the command did not run.
func AntigravityRules(patterns []string) []string {
	rules := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		words := make([]string, 0, 4)
		for word := range strings.FieldsSeq(pattern) {
			if strings.Contains(word, "*") {
				break
			}
			words = append(words, word)
		}
		if len(words) == 0 {
			continue
		}
		if rule := "command(" + strings.Join(words, " ") + ")"; !slices.Contains(rules, rule) {
			rules = append(rules, rule)
		}
	}
	return rules
}

// Note is what an agent is told about the patterns, whichever engine it is and whether or not the
// engine can be held to them; "" when there are none.
func Note(patterns []string) string {
	if len(patterns) == 0 {
		return ""
	}
	var note strings.Builder
	note.WriteString("PROTECTED COMMANDS\n" +
		"The person keeps the commands below to themselves. Each line is a pattern, `*` standing for anything:\n\n")
	for _, pattern := range patterns {
		note.WriteString("- ")
		note.WriteString(pattern)
		note.WriteString("\n")
	}
	note.WriteString("\nRules for them:\n" +
		"- Never run one on your own, and never reach the same effect another way: not through a script, a wrapper, " +
		"another shell, an absolute path or a different tool.\n" +
		"- If the task needs one, stop and say exactly which command, against what, and why. The person decides: " +
		"in a console they are asked to approve it; in an unattended turn it is refused, and they run it themselves.\n" +
		"- A refusal is the answer, not an obstacle to work around. Go on with whatever does not depend on it.")
	return note.String()
}
