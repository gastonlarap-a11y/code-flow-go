package terminal

// How much a console's agent may do without asking (AGT-048): chosen per console, typed as the
// flags of its CLI right after the program's name, on every start of it.
const (
	// AutonomyAsk asks before anything that changes something.
	AutonomyAsk = "ask"
	// AutonomyEdits edits files on its own and asks before anything else.
	AutonomyEdits = "edits"
	// AutonomyFree asks about nothing — but a workspace's protected commands (AGT-030), which are
	// `permissions.ask` rules, and its deny rules hold in every permission mode of Claude Code.
	AutonomyFree = "free"

	codexCLI = "codex"
)

// withAutonomy answers command with the flags that start its agent at autonomy. "" — the person's
// own configuration — and a level the CLI is not offered at leave it as written; so does a command
// that already names its permissions, since what the command says wins (as for plan mode, AGT-046).
//
// It runs before withPlanMode. With plan set, a level that is only a permission mode is left to
// plan mode, which the agent leaves by itself once its plan is approved; the one that is more than
// a mode, AutonomyFree, keeps skipping permissions available beside plan mode.
//
// Offered, per CLI:
//   - Claude Code: all three. AutonomyFree is `--dangerously-skip-permissions`, the one level whose
//     protected commands are held by rules the CLI reads in that mode too.
//   - Codex: AutonomyAsk and AutonomyEdits, as a sandbox and an approval policy. Not AutonomyFree:
//     a workspace's protected commands reach Codex only as words in what it is told.
//   - agy: AutonomyEdits, its `accept-edits` mode. It has no mode that asks about every edit, and
//     whether its `permissions.ask` rules hold once it skips permissions was not measured.
func withAutonomy(command, autonomy string, plan bool) string {
	if autonomy == "" {
		return command
	}
	program, rest := splitProgram(command)
	switch agentCLI(command) {
	case claudeCLI:
		if carries(rest, "--permission-mode", "--dangerously-skip-permissions", "--allow-dangerously-skip-permissions") {
			return command
		}
		switch autonomy {
		case AutonomyFree:
			if plan {
				return program + " --permission-mode plan --allow-dangerously-skip-permissions" + rest
			}
			return program + " --dangerously-skip-permissions" + rest
		case AutonomyAsk, AutonomyEdits:
			if plan {
				return command
			}
			mode := "default"
			if autonomy == AutonomyEdits {
				mode = "acceptEdits"
			}
			return program + " --permission-mode " + mode + rest
		}
	case codexCLI:
		if carries(rest, "--sandbox", "-s", "--ask-for-approval", "-a", "--full-auto",
			"--dangerously-bypass-approvals-and-sandbox", "--approve-for-me") {
			return command
		}
		switch autonomy {
		case AutonomyAsk:
			return program + " --sandbox read-only --ask-for-approval on-request" + rest
		case AutonomyEdits:
			return program + " --sandbox workspace-write --ask-for-approval on-request" + rest
		}
	case agyCLI:
		if autonomy != AutonomyEdits || plan || carries(rest, "--mode", "--dangerously-skip-permissions") {
			return command
		}
		return program + " --mode accept-edits" + rest
	}
	return command
}
