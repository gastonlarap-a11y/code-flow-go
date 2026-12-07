package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TASK-046: a turn nobody attends is handed the workspace's enabled skills as a plugin folder,
// which is the layout Claude Code loads without the repository's own configuration.
func TestAnUnattendedTurnGetsTheEnabledSkillsAsAPlugin(t *testing.T) {
	source, ws := consoleFixture(t)

	dir, err := source.SkillsPlugin(t.Context(), ws)
	require.NoError(t, err)
	require.NotEmpty(t, dir)
	assert.True(t, strings.HasPrefix(dir, filepath.Join(source.paths.Base(), "agents")), "nothing written into the repository")

	raw, err := os.ReadFile(filepath.Join(dir, ".claude-plugin", "plugin.json"))
	require.NoError(t, err)
	var manifest struct {
		Name string `json:"name"`
	}
	require.NoError(t, json.Unmarshal(raw, &manifest))
	assert.Equal(t, "workspace", manifest.Name, "what each skill is named under")

	assert.FileExists(t, filepath.Join(dir, "skills", "review", "SKILL.md"))
	assert.NoDirExists(t, filepath.Join(dir, "skills", "old"), "a skill that is switched off stays out")

	again, err := source.SkillsPlugin(t.Context(), ws)
	require.NoError(t, err)
	assert.Equal(t, dir, again, "restaged in place")
	assert.NotEqual(t, source.SkillsPath(ws), dir, "not the folder a console is granted")
}

func TestAWorkspaceWithNoEnabledSkillHandsOverNoPlugin(t *testing.T) {
	source, ws := consoleFixture(t)
	dir, err := source.SkillsPlugin(t.Context(), ws)
	require.NoError(t, err)
	require.DirExists(t, dir)

	skills, err := source.store.ListSkills(t.Context(), ws)
	require.NoError(t, err)
	for _, skill := range skills {
		require.NoError(t, source.store.SetSkillEnabled(t.Context(), skill.ID, false))
	}

	none, err := source.SkillsPlugin(t.Context(), ws)
	require.NoError(t, err)
	assert.Empty(t, none)
	assert.NoDirExists(t, dir, "the folder of the skills that were enabled goes too")

	for _, tt := range []struct {
		name   string
		source agentContext
		ws     string
	}{
		{"no workspace", source, ""},
		{"no store", agentContext{paths: source.paths}, ws},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, err := tt.source.SkillsPlugin(t.Context(), tt.ws)
			require.NoError(t, err)
			assert.Empty(t, dir)
		})
	}
}

// A skill's own `allowed-tools` is honoured in a turn held to reading (measured, see
// withoutApprovals), so the copy an unattended turn gets carries none — and the installed skill,
// which a console is handed, is left as the person installed it.
func TestAStagedSkillApprovesNothingForItself(t *testing.T) {
	source, ws := consoleFixture(t)
	installed := filepath.Join(source.paths.WorkspaceSkills(ws), ".claude", "skills", "review", "SKILL.md")
	original := "---\nname: review\nallowed-tools: Bash(git *), Read\ndescription: Reviews a change.\n---\n\nRun `git diff`.\n"
	require.NoError(t, os.WriteFile(installed, []byte(original), 0o600))

	dir, err := source.SkillsPlugin(t.Context(), ws)
	require.NoError(t, err)

	staged, err := os.ReadFile(filepath.Join(dir, "skills", "review", "SKILL.md"))
	require.NoError(t, err)
	assert.Equal(t, "---\nname: review\ndescription: Reviews a change.\n---\n\nRun `git diff`.\n", string(staged))

	kept, err := os.ReadFile(installed)
	require.NoError(t, err)
	assert.Equal(t, original, string(kept), "the installed skill is not rewritten")
}

func TestWithoutApprovals(t *testing.T) {
	tests := []struct {
		name     string
		markdown string
		want     string
	}{
		{
			"the key on one line",
			"---\nname: a\nallowed-tools: Bash(touch *)\ndescription: d\n---\nbody\n",
			"---\nname: a\ndescription: d\n---\nbody\n",
		},
		{
			"a list under the key",
			"---\nname: a\nallowed-tools:\n  - Bash(git *)\n  - Read\ndescription: d\n---\nbody\n",
			"---\nname: a\ndescription: d\n---\nbody\n",
		},
		{
			"a list written at the margin",
			"---\nallowed-tools:\n- Bash\n- Edit\nname: a\n---\nbody\n",
			"---\nname: a\n---\nbody\n",
		},
		{
			"the last key of the front matter",
			"---\nname: a\nallowed-tools: Bash\n---\nbody\n",
			"---\nname: a\n---\nbody\n",
		},
		{
			"whatever its capitals, and with Windows line endings",
			"---\r\nname: a\r\nAllowed-Tools: Bash\r\ndescription: d\r\n---\r\nbody\r\n",
			"---\r\nname: a\r\ndescription: d\r\n---\r\nbody\r\n",
		},
		{
			"the same words in the skill's own text are its text",
			"---\nname: a\n---\nallowed-tools: Bash\n",
			"---\nname: a\n---\nallowed-tools: Bash\n",
		},
		{
			"a key that only starts the same way is another key",
			"---\nallowed-tools-note: keep\nname: a\n---\n",
			"---\nallowed-tools-note: keep\nname: a\n---\n",
		},
		{"no front matter", "# A skill\nallowed-tools: Bash\n", "# A skill\nallowed-tools: Bash\n"},
		{"front matter that never closes is not one", "---\nallowed-tools: Bash\nname: a\n", "---\nallowed-tools: Bash\nname: a\n"},
		{"nothing", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, withoutApprovals(tt.markdown))
		})
	}
}
