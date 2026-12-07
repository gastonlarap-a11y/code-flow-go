package protected

import (
	"regexp"
	"strings"
)

// What a workspace allows its agents without asking (TASK-040) — the list beside the protected
// commands, and its opposite: an unattended turn is refused whatever nobody approved, and a line
// here is the approval, given once and ahead of time.
//
// It is as little a wall as the protected commands are (see the package comment): a rule is matched
// against the text of a command. What it must never do is widen a turn past what the person wrote,
// so everything that is not one of the three forms below is left out rather than guessed at.

// webHost is the host of a `WebFetch(domain:…)` rule: a name, optionally every subdomain of it.
var webHost = regexp.MustCompile(`^(\*\.)?[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$`)

// toolNames are the engine's own tools, spelled as it spells them: a line that is one of them is a
// tool, not a command — `task` runs a Taskfile, `Task` is a tool — and allowing a tool whole is
// not what this list is for.
var toolNames = map[string]bool{
	"Bash": true, "Edit": true, "Write": true, "Read": true, "Grep": true, "Glob": true,
	"NotebookEdit": true, "Task": true, "Agent": true, "MultiEdit": true,
}

// Allowed reads the person's list, one rule a line, blank lines and `#` comments left out, a rule
// said twice kept once, in their order. It answers the rules as Claude Code reads them, and the
// lines it left out because they are none of:
//
//	go test *                  a command, written as a protected command is (also `Bash(go test *)`)
//	WebSearch                  searching the web
//	WebFetch(domain:go.dev)    reading one site; `*.go.dev` for its subdomains; `WebFetch` for any
//
// A whole tool (`Bash`, `Edit`), an MCP server and a command of nothing but wildcards are refused:
// each would allow far more than the line says.
func Allowed(text string) (rules, ignored []string) {
	rules = make([]string, 0, 8)
	ignored = make([]string, 0, 2)
	seen := make(map[string]bool, 8)
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		rule, ok := allowedRule(line)
		switch {
		case !ok:
			ignored = append(ignored, line)
		case seen[rule] || len(rules) == maxPatterns:
		default:
			seen[rule] = true
			rules = append(rules, rule)
		}
	}
	return rules, ignored
}

// allowedRule is one line as a rule, false when it is not one this list takes.
func allowedRule(line string) (string, bool) {
	lower := strings.ToLower(line)
	switch {
	case lower == "websearch":
		return "WebSearch", true
	case lower == "webfetch":
		return "WebFetch", true
	case strings.HasPrefix(lower, "webfetch("):
		host, found := strings.CutPrefix(lower, "webfetch(domain:")
		host, closed := strings.CutSuffix(host, ")")
		if !found || !closed || !webHost.MatchString(host) {
			return "", false
		}
		return "WebFetch(domain:" + host + ")", true
	case toolNames[line] || strings.HasPrefix(line, "mcp__"):
		return "", false
	}

	pattern := line
	if inner, wrapped := strings.CutPrefix(line, "Bash("); wrapped {
		inner, closed := strings.CutSuffix(inner, ")")
		if !closed {
			return "", false
		}
		pattern = strings.TrimSpace(inner)
	}
	if len(pattern) > maxPatternLength || strings.ContainsAny(pattern, "()") || strings.Trim(pattern, "* :") == "" {
		return "", false
	}
	return "Bash(" + pattern + ")", true
}

// AllowedNote is what an agent is told about the rules, "" when there are none: a turn that may
// only read would otherwise never try the test run the person allowed it.
func AllowedNote(rules []string) string {
	if len(rules) == 0 {
		return ""
	}
	var note strings.Builder
	note.WriteString("ALLOWED WITHOUT ASKING\n" +
		"Beyond what this turn can do anyway, the person allows the agents of this workspace the following, " +
		"as their tool rules write them — `Bash(...)` holds a command, with `*` standing for anything:\n\n")
	for _, rule := range rules {
		note.WriteString("- ")
		note.WriteString(rule)
		note.WriteString("\n")
	}
	note.WriteString("\nUse them when the task calls for it. A protected command stays refused even when a line here matches it.")
	return note.String()
}
