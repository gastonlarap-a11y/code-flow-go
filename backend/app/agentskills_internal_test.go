package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/codemap"
	"github.com/gastonlarap-a11y/code-flow/backend/platform"
	"github.com/gastonlarap-a11y/code-flow/backend/storage"
	"github.com/gastonlarap-a11y/code-flow/backend/workspaces"
)

// consoleFixture is a workspace with two installed skills, `review` enabled and `old` disabled,
// and instructions for its consoles.
func consoleFixture(t *testing.T) (agentContext, string) {
	t.Helper()
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "codeflow.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := workspaces.NewStore(db, storage.SystemClock{})
	ws, err := store.CreateWorkspace(t.Context(), "Flow", "folder", "teal", nil)
	require.NoError(t, err)
	paths := platform.NewPaths(t.TempDir())

	for _, name := range []string{"review", "old"} {
		dir := filepath.Join(paths.WorkspaceSkills(ws.ID), ".claude", "skills", name)
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+name+"\n---\n"), 0o600))
		skill, err := store.RecordSkill(t.Context(), ws.ID, name, workspaces.SourceLocal)
		require.NoError(t, err)
		if name == "old" {
			require.NoError(t, store.SetSkillEnabled(t.Context(), skill.ID, false))
		}
	}
	require.NoError(t, store.SetWorkspacePrompt(t.Context(), ws.ID, workspaces.AgentInstructionsKind, "  Usa español.  "))
	return agentContext{store: store, paths: paths}, ws.ID
}

func gitRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"}} {
		out, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	return root
}

// workspaces cannot import codemap without pulling the parser in, so it holds a copy of the name.
func TestTheReservedServerNameIsTheCodeMaps(t *testing.T) {
	assert.Equal(t, codemap.MCPServerName, workspaces.ReservedMCPName)
}

func TestAConsoleIsToldTheWorkspacesInstructions(t *testing.T) {
	source, ws := consoleFixture(t)

	text, err := source.Instructions(t.Context(), ws)
	require.NoError(t, err)
	assert.Equal(t, "Usa español.", text)

	none, err := source.Instructions(t.Context(), "")
	require.NoError(t, err)
	assert.Empty(t, none)
}

// AGT-045: a console's skills are a plugin folder, which Claude Code loads without asking.
func TestClaudeIsHandedAPluginWithOnlyTheEnabledSkills(t *testing.T) {
	source, ws := consoleFixture(t)
	// Until 3.49.0 they were staged here, as a folder to grant: it goes with the first staging.
	legacy := source.legacySkillsPath(ws)
	require.NoError(t, os.MkdirAll(filepath.Join(legacy, ".claude", "skills", "review"), 0o700))
	// A skill that approves tools for itself keeps that in a console, where the person is.
	approving := "---\nname: review\nallowed-tools: Bash(git log:*)\n---\n"
	require.NoError(t, os.WriteFile(
		filepath.Join(source.paths.WorkspaceSkills(ws), ".claude", "skills", "review", "SKILL.md"), []byte(approving), 0o600))

	dir, err := source.Skills(t.Context(), "/w/repo", ws, "claude")
	require.NoError(t, err)
	require.NotEmpty(t, dir)
	assert.Equal(t, source.SkillsPath(ws), dir, "the folder the preview names")
	assert.FileExists(t, filepath.Join(dir, ".claude-plugin", "plugin.json"))
	staged, err := os.ReadFile(filepath.Join(dir, "skills", "review", "SKILL.md"))
	require.NoError(t, err)
	assert.Equal(t, approving, string(staged), "as installed, approvals and all")
	assert.NoDirExists(t, filepath.Join(dir, "skills", "old"))
	assert.NoDirExists(t, legacy)
	assert.NotEqual(t, source.SkillsPluginPath(ws), dir, "not an unattended turn's, which drops the approvals")
	assert.True(t, strings.HasPrefix(dir, filepath.Join(source.paths.Base(), "agents")), "nothing written into the repository")

	again, err := source.Skills(t.Context(), "/w/repo", ws, "claude")
	require.NoError(t, err)
	assert.Equal(t, dir, again, "restaged in place")
}

func TestCodexGetsTheSkillsInTheRepositoryAndGitStatusStaysClean(t *testing.T) {
	source, ws := consoleFixture(t)
	root := gitRepo(t)
	// A stale copy of a skill that has since been disabled, and an unrelated folder of the user's.
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".agents", "skills", "old"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".agents", "skills", "mine"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".agents", "skills", "mine", "SKILL.md"), []byte("x"), 0o600))

	for range 2 { // twice: the exclude is written once
		dir, err := source.Skills(t.Context(), root, ws, "codex")
		require.NoError(t, err)
		assert.Empty(t, dir, "nothing to add to Codex's command line")
	}

	assert.FileExists(t, filepath.Join(root, ".agents", "skills", "review", "SKILL.md"))
	assert.NoDirExists(t, filepath.Join(root, ".agents", "skills", "old"), "a disabled skill is removed")
	assert.FileExists(t, filepath.Join(root, ".agents", "skills", "mine", "SKILL.md"), "a folder no skill row names is never touched")

	exclude, err := os.ReadFile(filepath.Join(root, ".git", "info", "exclude"))
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(exclude), "/.agents/skills/review/"))

	status, err := exec.CommandContext(t.Context(), "git", "-C", root, "status", "--porcelain").Output()
	require.NoError(t, err)
	assert.NotContains(t, string(status), "review", "the copied skill does not show up as a change")
}

// A console opened in a folder below the checkout's top: the exclusion names the folder from the
// top, where git reads `info/exclude` from, or the copied skill would show in `git status`.
func TestCodexSkillsBelowTheCheckoutsTopStayOutOfGitStatus(t *testing.T) {
	source, ws := consoleFixture(t)
	top := gitRepo(t)
	root := filepath.Join(top, "services", "api")
	require.NoError(t, os.MkdirAll(root, 0o700))

	for range 2 { // twice: the exclude is written once
		_, err := source.Skills(t.Context(), root, ws, "codex")
		require.NoError(t, err)
	}
	assert.FileExists(t, filepath.Join(root, ".agents", "skills", "review", "SKILL.md"))

	exclude, err := os.ReadFile(filepath.Join(top, ".git", "info", "exclude"))
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(exclude), "/services/api/.agents/skills/review/"))
	status, err := exec.CommandContext(t.Context(), "git", "-C", top, "status", "--porcelain", "--untracked-files=all").Output()
	require.NoError(t, err)
	assert.Empty(t, string(status), "the copied skill does not show up as a change")
}

func TestATrackedSkillFolderIsTheProjectsOwnAndIsLeftAlone(t *testing.T) {
	source, ws := consoleFixture(t)
	root := gitRepo(t)
	own := filepath.Join(root, ".agents", "skills", "review", "SKILL.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(own), 0o700))
	require.NoError(t, os.WriteFile(own, []byte("the project's own"), 0o600))
	out, err := exec.CommandContext(t.Context(), "git", "-C", root, "add", ".").CombinedOutput()
	require.NoError(t, err, string(out))

	_, err = source.Skills(t.Context(), root, ws, "codex")
	require.NoError(t, err)

	content, err := os.ReadFile(own)
	require.NoError(t, err)
	assert.Equal(t, "the project's own", string(content))
}
