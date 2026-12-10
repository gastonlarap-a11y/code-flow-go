package terminal

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A Claude console picks up its own conversation, not its folder's latest (AGT-043).
//
// `claude --continue` resumes the most recent conversation of the folder it is typed in. Two
// consoles in one folder — no worktree — are then one conversation after a restart, and the other's
// is left behind. Claude's hooks say which conversation a console is in (TerminalStatus.AgentSession);
// the renderer keeps that id with the console and hands it back, and `--continue` becomes
// `--resume <id>`.

const claudeCLI = "claude"

var (
	// claudeContinueFlags pick up the folder's most recent conversation, claudeResumeFlags one by
	// its id or from a picker.
	claudeContinueFlags = []string{"--continue", "-c"}
	claudeResumeFlags   = []string{"--resume", "-r", "--session-id"}
	// claudeSessionID is what a conversation's id looks like; anything else is not typed into a shell.
	claudeSessionID = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)
	// claudeSlugOther is every character Claude Code replaces with "-" in a folder's name under
	// its projects folder (read from the names it wrote, 2.1.341).
	claudeSlugOther = regexp.MustCompile(`[^A-Za-z0-9]`)
)

// ClaudeProjects is where Claude Code keeps its conversations under a user's home, one folder per
// working directory.
func ClaudeProjects(home string) string {
	return filepath.Join(home, ".claude", "projects")
}

// claudeResume answers command with its `--continue` replaced by `--resume <session>`, when that
// conversation is still on disk for cwd under projects.
//
// Anything else is answered as written, and Claude decides: a command that is not Claude's, one
// with no `--continue` or that names its conversation itself, no id, or a conversation that is no
// longer there — `--resume` on one Claude cannot find ends the console instead of opening it.
func claudeResume(command, cwd, session, projects string) string {
	if agentCLI(command) != claudeCLI || projects == "" || !claudeSessionID.MatchString(session) {
		return command
	}
	program, rest := splitProgram(command)
	if !carries(rest, claudeContinueFlags...) || carries(rest, claudeResumeFlags...) {
		return command
	}
	if !claudeHolds(projects, cwd, session) {
		return command
	}
	words := []string{"--resume", shellQuote(session)}
	for word := range strings.FieldsSeq(rest) {
		if !slices.Contains(claudeContinueFlags, word) {
			words = append(words, word)
		}
	}
	return program + " " + strings.Join(words, " ")
}

// claudeHolds reports whether Claude Code has session's conversation for cwd. The folder is looked
// for under the name of cwd as written and as it resolves, since Claude names it after the latter
// (`/tmp` is `/private/tmp` on macOS).
func claudeHolds(projects, cwd, session string) bool {
	folders := []string{cwd}
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil && resolved != cwd {
		folders = append(folders, resolved)
	}
	for _, folder := range folders {
		transcript := filepath.Join(projects, claudeSlugOther.ReplaceAllString(folder, "-"), session+".jsonl")
		if info, err := os.Stat(transcript); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}
