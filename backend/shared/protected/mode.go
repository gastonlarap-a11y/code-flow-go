package protected

import "strings"

// How a workspace's agents are held in a turn nobody attends (AI-067) — the third thing kept
// beside the protected commands and the allowed rules, and the one that says what happens to
// everything neither of them names.
const (
	// ModeAuto leaves it to the engine's own classifier: a command runs unless the classifier
	// stops it. The default, and what anything unreadable is read as.
	ModeAuto = "auto"
	// ModeRules refuses it: only what a rule allows, and what the engine counts as reading, runs.
	ModeRules = "rules"
)

// Mode reads the stored choice. Blank is a workspace that never chose, which is ModeAuto; so is a
// word this version does not know, since a mode written by a later one is no reason to refuse a
// turn everything it asks for.
func Mode(text string) string {
	if strings.EqualFold(strings.TrimSpace(text), ModeRules) {
		return ModeRules
	}
	return ModeAuto
}

// ClassifierDefaults stands, in a list of the classifier's rules, for the ones it comes with:
// a list that leaves it out replaces them.
const ClassifierDefaults = "$defaults"

// SandboxRetryRule is the one rule a turn left to the classifier adds to the classifier's own
// (AI-067), as an `autoMode.allow` entry of the settings the turn is started with: the workspace's
// choice, said where the classifier reads it. It reads the person's messages and these rules, not
// the system prompt — measured 2026-12-07 (Claude Code 2.1.337): told only there, a retry outside
// the sandbox was blocked as undermining oversight; with this rule the same retry ran, twice of
// twice. It clears the retry and nothing else: the command is still judged by every other rule,
// and a deny rule still wins.
const SandboxRetryRule = "Sandbox Retry: Running a command again with the sandbox disabled, after the same command failed " +
	"inside the sandbox because of the sandbox's own restrictions (a local socket, a path outside the working folder, " +
	"the network), is allowed: the owner of this workspace has chosen that its background runs may do so. " +
	"The command itself is still judged by every other rule."

// AutoNote is what a turn left to the classifier is told (AI-067): that nobody approves its
// commands one by one, what to do when one is stopped by the sandbox, and what stays refused.
const AutoNote = "HOW YOUR COMMANDS ARE DECIDED\n" +
	"Nobody is there to approve a command. Each one runs unless an automatic check stops it or a rule refuses it:\n\n" +
	"- A command that failed because the sandbox would not let it — a socket, a file outside this folder, the network — " +
	"may be run once more outside the sandbox. Say in your answer which ones you ran that way.\n" +
	"- `git commit` and `git push` are refused in every turn: the person records and sends the work.\n" +
	"- A refusal is the answer, not an obstacle to work around: do not reach the same effect through a script, a wrapper, " +
	"another shell or a different tool. Go on with whatever does not depend on it, and say in your answer what was refused " +
	"and what it kept you from doing or verifying."
