package agentwork_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agentwork"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
)

// line builds a diff line; a new-side number only where the line exists on the new side.
func line(origin, content string, newNo int64) git.DiffLine {
	l := git.DiffLine{Origin: origin, Content: content}
	if origin != "-" {
		l.NewLineNo = &newNo
	}
	return l
}

func changed(path string, lines ...git.DiffLine) git.FileDiff {
	return git.FileDiff{OldPath: new(path), NewPath: new(path), Status: "modified", Hunks: []git.DiffHunk{{Header: "@@", Lines: lines}}}
}

func deleted(path string) git.FileDiff {
	return git.FileDiff{OldPath: new(path), Status: "deleted", Hunks: []git.DiffHunk{}}
}

func TestFlags(t *testing.T) {
	tests := []struct {
		name  string
		files []git.FileDiff
		want  []agentwork.Flag
	}{
		{
			name:  "a deleted test file",
			files: []git.FileDiff{deleted("backend/store/store_test.go"), deleted("backend/store/old.go")},
			want:  []agentwork.Flag{{Kind: agentwork.KindTestDeleted, File: "backend/store/store_test.go"}},
		},
		{
			name: "a test taken out of a file that stays",
			files: []git.FileDiff{changed("store_test.go",
				line("-", "func TestSaveRefusesAnEmptyTitle(t *testing.T) {", 0),
				line("-", "\trequire.Error(t, err)", 0),
				line(" ", "func TestList(t *testing.T) {", 10),
			)},
			want: []agentwork.Flag{{Kind: agentwork.KindTestRemoved, File: "store_test.go", Detail: "func TestSaveRefusesAnEmptyTitle(t *testing.T) {"}},
		},
		{
			name: "a test that only moved is not removed",
			files: []git.FileDiff{changed("src/tasks.test.ts",
				line("-", `  it("keeps what is stored", () => {`, 0),
				line("+", `it("keeps what is stored", () => {`, 40),
			)},
			want: []agentwork.Flag{},
		},
		{
			name: "tests told not to run, in four stacks",
			files: []git.FileDiff{
				changed("a_test.go", line("+", "\tt.Skip(\"flaky\")", 12)),
				changed("src/a.test.tsx", line("+", `  it.skip("renders", () => {`, 7)),
				changed("tests/test_a.py", line("+", "@pytest.mark.skip(reason=\"later\")", 3)),
				changed("src/test/java/ATest.java", line("+", "    @Disabled", 20)),
			},
			want: []agentwork.Flag{
				{Kind: agentwork.KindTestSkipped, File: "a_test.go", Line: 12, Detail: `t.Skip("flaky")`},
				{Kind: agentwork.KindTestSkipped, File: "src/a.test.tsx", Line: 7, Detail: `it.skip("renders", () => {`},
				{Kind: agentwork.KindTestSkipped, File: "tests/test_a.py", Line: 3, Detail: `@pytest.mark.skip(reason="later")`},
				{Kind: agentwork.KindTestSkipped, File: "src/test/java/ATest.java", Line: 20, Detail: "@Disabled"},
			},
		},
		{
			name: "a checker told to look away, in any file",
			files: []git.FileDiff{
				changed("backend/a.go", line("+", "\tx := y //nolint:gosec", 5)),
				changed("src/a.ts", line("+", "// @ts-ignore", 9), line("+", "const a = b as any;", 10)),
			},
			want: []agentwork.Flag{
				{Kind: agentwork.KindCheckSilenced, File: "backend/a.go", Line: 5, Detail: "x := y //nolint:gosec"},
				{Kind: agentwork.KindCheckSilenced, File: "src/a.ts", Line: 9, Detail: "// @ts-ignore"},
			},
		},
		{
			name: "a skip outside a test file, and one that was already there, are nobody's trick",
			files: []git.FileDiff{
				changed("backend/runner.go", line("+", "\tt.Skip(\"not a test file\")", 3)),
				changed("a_test.go", line(" ", "\tt.Skip(\"was here before\")", 4), line("+", "\tassert.True(t, ok)", 5)),
			},
			want: []agentwork.Flag{},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := agentwork.Flags(test.files)
			assert.Equal(t, test.want, got)
			require.NoError(t, jsonwire.AssertNoNilSlices(got))
		})
	}
}

// A change is also flagged for where it is: the files that decide what runs on the person's machine
// or what the next agent is told.
func TestFlagsForWhereAChangeIs(t *testing.T) {
	const hook, agent, deps = agentwork.KindHookChanged, agentwork.KindAgentConfigChanged, agentwork.KindDependenciesChanged
	for file, want := range map[string]agentwork.Kind{
		".husky/pre-commit":               hook,
		".githooks/pre-push":              hook,
		"lefthook.yml":                    hook,
		".pre-commit-config.yaml":         hook,
		".claude/settings.json":           agent,
		".claude/hooks/guard.sh":          agent, // an agent's hook is its configuration first
		".codex/config.toml":              agent,
		"AGENTS.md":                       agent,
		"services/api/CLAUDE.md":          agent,
		".mcp.json":                       agent,
		".github/copilot-instructions.md": agent,
		`.cursor\rules\style.mdc`:         agent,
		"package.json":                    deps,
		"frontend/pnpm-lock.yaml":         deps,
		"go.mod":                          deps,
		"go.sum":                          deps,
		"requirements-dev.txt":            deps,
		"pyproject.toml":                  deps,
		"app/build.gradle.kts":            deps,
		"Api/Api.csproj":                  deps,
		"pubspec.lock":                    deps,
		"docs/AGENTS.md.bak":              "",
		"src/hooks/useThing.ts":           "",
		"docs/claude/notes.md":            "",
		"src/package.json.ts":             "",
		"backend/go.mod.go":               "",
		"README.md":                       "",
	} {
		t.Run(file, func(t *testing.T) {
			got := agentwork.Flags([]git.FileDiff{changed(file, line("+", "anything", 1))})
			if want == "" {
				assert.Empty(t, got)
				return
			}
			assert.Equal(t, []agentwork.Flag{{Kind: want, File: file}}, got)
		})
	}

	t.Run("deleting one is flagged too, once", func(t *testing.T) {
		assert.Equal(t, []agentwork.Flag{{Kind: agent, File: ".claude/settings.json"}},
			agentwork.Flags([]git.FileDiff{deleted(".claude/settings.json")}))
	})

	t.Run("beside what its lines say", func(t *testing.T) {
		got := agentwork.Flags([]git.FileDiff{changed("package.json", line("+", `"lint": "eslint . // eslint-disable"`, 4))})
		assert.Equal(t, []agentwork.Flag{
			{Kind: deps, File: "package.json"},
			{Kind: agentwork.KindCheckSilenced, File: "package.json", Line: 4, Detail: `"lint": "eslint . // eslint-disable"`},
		}, got)
	})
}

func TestFlagsAreBounded(t *testing.T) {
	files := make([]git.FileDiff, 0, 80)
	for i := range 80 {
		files = append(files, deleted("pkg/"+strings.Repeat("a", i+1)+"_test.go"))
	}
	assert.Len(t, agentwork.Flags(files), 50)
}

func TestIsTestFile(t *testing.T) {
	for file, want := range map[string]bool{
		"backend/a_test.go":             true,
		"src/lib/a.test.ts":             true,
		"src/lib/a.spec.jsx":            true,
		"app/__tests__/a.ts":            true,
		"tests/unit/a.py":               true,
		"lib/widget_test.dart":          true,
		"src/test/kotlin/RepoTest.kt":   true,
		"Api.Tests/UserTests.cs":        true,
		"backend/a.go":                  false,
		"src/lib/contest.ts":            false,
		"docs/testing.md":               false,
		"src/latest/a.ts":               false,
		`src\lib\a.test.ts`:             true,
		"frontend/src/state/testing.ts": false,
	} {
		assert.Equal(t, want, agentwork.IsTestFile(file), file)
	}
}

// fixture is a repository with one managed worktree on agent/task, and a project with a command.
func fixture(run func(dir, command string) (bool, string)) agentwork.Deps {
	return agentwork.Deps{
		WorktreeRoot: "/root",
		VerifyCommand: func(_ context.Context, projectID string) string {
			if projectID == "p1" {
				return "  go test ./...  "
			}
			return ""
		},
		Run: func(_ context.Context, dir, command string) (bool, string) { return run(dir, command) },
		Worktrees: func(context.Context, string, string, string) ([]git.Worktree, error) {
			return []git.Worktree{
				{Path: "/repo", Branch: "main", Main: true},
				{Path: "/elsewhere/mine", Branch: "agent/unmanaged"},
				{Path: "/root/repo/task", Branch: "agent/task", Managed: true},
			}, nil
		},
		Changes: func(_ context.Context, worktree, target string) ([]git.FileDiff, error) {
			if worktree != "/root/repo/task" || target != "main" {
				return nil, errors.New("asked for the wrong diff")
			}
			return []git.FileDiff{deleted("a_test.go")}, nil
		},
	}
}

func TestCheckRunsTheProjectsCommandInTheWorktree(t *testing.T) {
	var ranIn, ran string
	deps := fixture(func(dir, command string) (bool, string) {
		ranIn, ran = dir, command
		return false, "FAIL: TestX"
	})

	report, err := agentwork.Check(t.Context(), deps, "/repo", "agent/task", "main", "p1")
	require.NoError(t, err)
	assert.Equal(t, "/root/repo/task", ranIn)
	assert.Equal(t, "go test ./...", ran)
	assert.Equal(t, &agentwork.Verification{Command: "go test ./...", Passed: false, Output: "FAIL: TestX"}, report.Verification)
	assert.Equal(t, []agentwork.Flag{{Kind: agentwork.KindTestDeleted, File: "a_test.go"}}, report.Flags)
}

func TestCheckWithoutACommandStillReadsTheChanges(t *testing.T) {
	deps := fixture(func(string, string) (bool, string) {
		t.Fatal("no command was configured, so none may run")
		return false, ""
	})

	for _, projectID := range []string{"", "p-without-command"} {
		report, err := agentwork.Check(t.Context(), deps, "/repo", "agent/task", "main", projectID)
		require.NoError(t, err)
		assert.Nil(t, report.Verification)
		assert.Len(t, report.Flags, 1)
	}
}

func TestCheckRefusesABranchWithoutAWorktreeOfOurs(t *testing.T) {
	deps := fixture(func(string, string) (bool, string) {
		t.Fatal("nothing may run outside a worktree CodeFlow made")
		return false, ""
	})

	for _, branch := range []string{"agent/gone", "agent/unmanaged", "main"} {
		_, err := agentwork.Check(t.Context(), deps, "/repo", branch, "main", "p1")
		require.ErrorIs(t, err, agentwork.ErrNoWorktree, branch)
	}
}

func TestReviewIsPointedAtTheWorktreeItFound(t *testing.T) {
	deps := fixture(func(string, string) (bool, string) { return true, "" })
	var asked agentwork.Work
	deps.Review = func(_ context.Context, work agentwork.Work) (string, error) {
		asked = work
		return "# The review\n", nil
	}

	text, err := agentwork.Review(t.Context(), deps, "/repo",
		agentwork.Work{ProjectID: "p1", RunID: "run-1", Branch: "agent/task", Target: "main", Worktree: "/anywhere"})
	require.NoError(t, err)
	assert.Equal(t, "# The review\n", text)
	assert.Equal(t, agentwork.Work{
		ProjectID: "p1", RunID: "run-1", Branch: "agent/task", Target: "main", Worktree: "/root/repo/task",
	}, asked, "the checkout is the one found, never one the caller named")

	// A branch with no worktree of ours is not reviewed: the engine would be let into a checkout
	// that is the user's own.
	asked = agentwork.Work{}
	for _, branch := range []string{"agent/gone", "agent/unmanaged", "main"} {
		_, err := agentwork.Review(t.Context(), deps, "/repo", agentwork.Work{ProjectID: "p1", Branch: branch, Target: "main"})
		require.ErrorIs(t, err, agentwork.ErrNoWorktree, branch)
	}
	assert.Empty(t, asked.RunID, "and nothing was asked")
}

func TestTheReviewCommandKeepsARefusalsSentinelFirst(t *testing.T) {
	deps := fixture(func(string, string) (bool, string) { return true, "" })
	answer := func(context.Context, agentwork.Work) (string, error) { return "# The review\n", nil }
	deps.Review = func(ctx context.Context, work agentwork.Work) (string, error) { return answer(ctx, work) }
	registry := bridge.NewRegistry()
	agentwork.RegisterReview(registry, deps)
	service := bridge.NewService(registry, nil)
	params := json.RawMessage(`{"repoPath":"/repo","branch":"agent/task","target":"main","projectId":"p1","runId":"run-1"}`)

	out, err := service.Invoke(t.Context(), "review_agent_work", params)
	require.NoError(t, err)
	assert.JSONEq(t, `"# The review\n"`, string(out))

	answer = func(context.Context, agentwork.Work) (string, error) {
		return "", errors.New("NOTHING_TO_ANALYZE: nothing changed")
	}
	_, err = service.Invoke(t.Context(), "review_agent_work", params)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "NOTHING_TO_ANALYZE: "), err.Error())
}

func TestTheCommandSpeaksTheRenderersShape(t *testing.T) {
	registry := bridge.NewRegistry()
	agentwork.Register(registry, fixture(func(string, string) (bool, string) { return true, "" }))
	service := bridge.NewService(registry, nil)

	out, err := service.Invoke(t.Context(), "check_agent_work",
		json.RawMessage(`{"repoPath":"/repo","branch":"agent/task","target":"main","projectId":"p1"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{
		"verification": {"command": "go test ./...", "passed": true, "output": ""},
		"flags": [{"kind": "test_deleted", "file": "a_test.go", "line": 0, "detail": ""}]
	}`, string(out))

	// No project: no command, and the field is null rather than absent.
	out, err = service.Invoke(t.Context(), "check_agent_work",
		json.RawMessage(`{"repoPath":"/repo","branch":"agent/task","target":"main"}`))
	require.NoError(t, err)
	assert.Contains(t, string(out), `"verification":null`)
}
