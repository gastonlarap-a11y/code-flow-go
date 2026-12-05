// Package agentwork checks what an agent did in its worktree before the person takes it
// (22-agent-terminals.md AGT-023): the project's own verification command, and the changes that
// make such a command pass without the work being right.
package agentwork

import (
	"path"
	"regexp"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/git"
)

// Kind names what a flag is about.
type Kind string

// The four kinds. Each is a way to turn a failing check green without fixing anything.
const (
	// KindTestDeleted: a test file was deleted.
	KindTestDeleted Kind = "test_deleted"
	// KindTestRemoved: a test was taken out of a file that stays.
	KindTestRemoved Kind = "test_removed"
	// KindTestSkipped: a test was told not to run.
	KindTestSkipped Kind = "test_skipped"
	// KindCheckSilenced: a linter or type checker was told to look away.
	KindCheckSilenced Kind = "check_silenced"
)

// Three more, about where a change is rather than what it says: files that decide what runs on the
// person's machine or what the next agent is told, which a task seldom has reason to touch.
const (
	// KindHookChanged: a git hook the repository carries, or what installs one, was changed.
	KindHookChanged Kind = "hook_changed"
	// KindAgentConfigChanged: an agent's own instructions, permissions or tools were changed.
	KindAgentConfigChanged Kind = "agent_config_changed"
	// KindDependenciesChanged: what the project installs was changed.
	KindDependenciesChanged Kind = "dependencies_changed"
)

// Flag is one change worth the person's eye. It accuses nothing: deleting a test is sometimes the
// right change, and that is the person's call, not this package's.
type Flag struct {
	Kind Kind   `json:"kind"`
	File string `json:"file"`
	// Line is on the new side of the file, 0 when the flag is about a line that is gone or about
	// the whole file.
	Line int64 `json:"line"`
	// Detail is the line of code the flag is about, trimmed; empty for a deleted file.
	Detail string `json:"detail"`
}

// flagLimit bounds the answer. A change that trips this many is already said to be suspect.
const flagLimit = 50

// detailLimit cuts a quoted line of code, in bytes.
const detailLimit = 160

var (
	// testFile recognises a test by its path, across the stacks this app is used with.
	testFile = regexp.MustCompile(`(?i)(_test\.go|\.(test|spec)\.[cm]?[jt]sx?|_test\.(py|dart|rb)|(^|/)test_[^/]+\.py|Tests?\.(java|kt|cs|swift)|_spec\.rb)$|(^|/)(__tests__|tests?)/`)

	// testDeclared recognises a line that declares a test.
	testDeclared = regexp.MustCompile(`^\s*(func\s+(\([^)]*\)\s*)?(Test|Benchmark|Fuzz|Example)\w*\s*\(|(it|test|describe)(\.each\b[^(]*)?\s*\(|def\s+test_\w+|@Test\b|\[(Fact|Theory|Test|TestMethod)\b|(fun|void)\s+test\w*\s*\(|testWidgets\s*\()`)

	// testSkipped recognises a line that tells a test not to run.
	testSkipped = regexp.MustCompile(`\bt\.Skip(f|Now)?\s*\(|\b(it|test|describe)\.(skip|todo)\b|\bx(it|describe|test)\s*\(|@(Ignore|Disabled)\b|@pytest\.mark\.(skip|xfail)|@unittest\.skip|\[Ignore\b|\bSkip\s*=\s*"|\bskip:\s*(true|['"])`)

	// checkSilenced recognises a line that tells a linter or a type checker to look away.
	checkSilenced = regexp.MustCompile(`//\s*nolint\b|eslint-disable|oxlint-disable|@ts-(ignore|nocheck|expect-error)\b|#\s*noqa\b|#\s*type:\s*ignore|@SuppressWarnings\b|//\s*ignore(_for_file)?:|#pragma\s+warning\s+disable`)
)

var (
	// hookFile recognises a git hook kept in the repository, or the file that installs them.
	// `.git/hooks` itself is not here: git does not track it, so no diff ever shows it.
	hookFile = regexp.MustCompile(`(?i)(^|/)(\.githooks|\.husky|\.lefthook|git-hooks)/|(^|/)(lefthook(-local)?\.ya?ml|\.pre-commit-config\.ya?ml|\.overcommit\.yml)$`)

	// agentConfigFile recognises what an AI agent reads about how to behave in the repository:
	// its instructions, its permissions and hooks, the tools it is given.
	agentConfigFile = regexp.MustCompile(`(?i)(^|/)(\.claude|\.codex|\.cursor|\.opencode|\.gemini|\.agents?|\.ai|\.windsurf|\.aider[^/]*)/|(^|/)(AGENTS|CLAUDE|GEMINI)(\.local)?\.md$|(^|/)(\.mcp\.json|\.cursorrules|\.windsurfrules|\.aider\.conf\.yml|opencode\.jsonc?)$|(^|/)\.github/copilot-instructions\.md$`)

	// dependencyFile recognises a manifest or a lockfile, across the stacks this app is used with.
	dependencyFile = regexp.MustCompile(`(?i)(^|/)(package\.json|package-lock\.json|npm-shrinkwrap\.json|pnpm-lock\.yaml|pnpm-workspace\.yaml|yarn\.lock|bun\.lockb?|go\.mod|go\.sum|go\.work|requirements[^/]*\.txt|pyproject\.toml|poetry\.lock|uv\.lock|Pipfile(\.lock)?|Cargo\.(toml|lock)|pom\.xml|build\.gradle(\.kts)?|settings\.gradle(\.kts)?|gradle\.lockfile|libs\.versions\.toml|Gemfile(\.lock)?|pubspec\.(yaml|lock)|composer\.(json|lock)|Package\.(swift|resolved)|Podfile(\.lock)?|packages\.lock\.json|Directory\.Packages\.props)$|\.(csproj|fsproj|vbproj)$`)
)

// placeKind is the kind a change is flagged with for where its file is, "" for an ordinary file.
// A file is one of the three at most, the first that matches: an agent's hook lives with its
// configuration and is that.
func placeKind(file string) Kind {
	name := path.Clean(strings.ReplaceAll(file, `\`, "/"))
	switch {
	case agentConfigFile.MatchString(name):
		return KindAgentConfigChanged
	case hookFile.MatchString(name):
		return KindHookChanged
	case dependencyFile.MatchString(name):
		return KindDependenciesChanged
	default:
		return ""
	}
}

// IsTestFile reports whether a path is a test by the conventions above.
func IsTestFile(file string) bool {
	return testFile.MatchString(path.Clean(strings.ReplaceAll(file, `\`, "/")))
}

// Flags reads a diff for the changes that make a check pass without the work being right.
//
// Deterministic and cheap — no model is asked. It reads added and deleted lines only, so a
// declaration that merely moved inside its file (deleted here, added there, same text) is not
// reported; neither is anything in a file that was already skipped before the agent touched it.
func Flags(files []git.FileDiff) []Flag {
	flags := make([]Flag, 0, 8)
	add := func(flag Flag) {
		if len(flags) < flagLimit {
			flags = append(flags, flag)
		}
	}

	for _, file := range files {
		name, deleted := nameOf(file)
		if name == "" {
			continue
		}
		// Once for the file, however it changed: created, edited or deleted.
		if kind := placeKind(name); kind != "" {
			add(Flag{Kind: kind, File: name})
		}
		isTest := IsTestFile(name)
		if deleted {
			if isTest {
				add(Flag{Kind: KindTestDeleted, File: name})
			}
			continue
		}

		// Declarations that came back on an added line are moves or edits in place, not removals.
		readded := make(map[string]int, 4)
		if isTest {
			for _, hunk := range file.Hunks {
				for _, line := range hunk.Lines {
					if line.Origin == "+" && testDeclared.MatchString(line.Content) {
						readded[declarationKey(line.Content)]++
					}
				}
			}
		}

		for _, hunk := range file.Hunks {
			for _, line := range hunk.Lines {
				switch line.Origin {
				case "-":
					if !isTest || !testDeclared.MatchString(line.Content) {
						continue
					}
					key := declarationKey(line.Content)
					if readded[key] > 0 {
						readded[key]--
						continue
					}
					add(Flag{Kind: KindTestRemoved, File: name, Detail: detail(line.Content)})
				case "+":
					switch {
					case isTest && testSkipped.MatchString(line.Content):
						add(Flag{Kind: KindTestSkipped, File: name, Line: lineNo(line), Detail: detail(line.Content)})
					case checkSilenced.MatchString(line.Content):
						add(Flag{Kind: KindCheckSilenced, File: name, Line: lineNo(line), Detail: detail(line.Content)})
					}
				}
			}
		}
	}
	return flags
}

// nameOf is the path a file is known by, and whether the change deletes it.
func nameOf(file git.FileDiff) (string, bool) {
	if file.NewPath != nil && *file.NewPath != "" {
		return *file.NewPath, false
	}
	if file.OldPath != nil {
		return *file.OldPath, true
	}
	return "", false
}

// declarationKey is what makes two declarations the same test: the name, not the body that may
// follow it on the line. The text up to the first comma or opening brace is close enough for
// every form testDeclared matches.
func declarationKey(content string) string {
	key := strings.TrimSpace(content)
	if cut := strings.IndexAny(key, ",{"); cut > 0 {
		key = key[:cut]
	}
	return strings.Join(strings.Fields(key), " ")
}

func lineNo(line git.DiffLine) int64 {
	if line.NewLineNo == nil {
		return 0
	}
	return *line.NewLineNo
}

func detail(content string) string {
	text := strings.TrimSpace(content)
	if len(text) > detailLimit {
		text = strings.ToValidUTF8(text[:detailLimit], "") + "…"
	}
	return text
}
