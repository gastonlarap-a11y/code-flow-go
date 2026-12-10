package terminal

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// AGT-043: a Claude console is resumed in the conversation that was its own.
func TestAClaudeConsoleResumesItsOwnConversation(t *testing.T) {
	const (
		own   = "8fcffbe2-0000-4000-8000-000000000001"
		other = "2d74ea0c-0000-4000-8000-000000000002"
	)
	projects := t.TempDir()
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	// The folder Claude Code names after the working directory: every other character a dash.
	slug := claudeSlugOther.ReplaceAllString(cwd, "-")
	require.NoError(t, os.MkdirAll(filepath.Join(projects, slug), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(projects, slug, own+".jsonl"), []byte("{}\n"), 0o600))

	tests := []struct {
		name, command, cwd, session, projects, want string
	}{
		{"its conversation, by id", "claude --continue", cwd, own, projects, "claude --resume '" + own + "'"},
		{"the short flag too", "claude -c", cwd, own, projects, "claude --resume '" + own + "'"},
		{"what else the command says stays", "claude --model opus --continue --verbose", cwd, own, projects,
			"claude --resume '" + own + "' --model opus --verbose"},
		{"a conversation no longer on disk is left to Claude", "claude --continue", cwd, other, projects, "claude --continue"},
		{"another folder's conversation is not this one's", "claude --continue", filepath.Join(cwd, "elsewhere"), own, projects, "claude --continue"},
		{"a console that never reported one", "claude --continue", cwd, "", projects, "claude --continue"},
		{"an id that is not one is not typed", "claude --continue", cwd, "x'; rm -rf ~ #", projects, "claude --continue"},
		{"a new session is left alone", "claude", cwd, own, projects, "claude"},
		{"a conversation named by the command is the command's", "claude --resume abc12345", cwd, own, projects, "claude --resume abc12345"},
		{"so is another program", "codex resume --last", cwd, own, projects, "codex resume --last"},
		{"with no folder named the flag stays", "claude --continue", cwd, own, "", "claude --continue"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, claudeResume(tt.command, tt.cwd, tt.session, tt.projects))
		})
	}

	t.Run("a folder reached through a link is the folder it resolves to", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "link")
		require.NoError(t, os.Symlink(cwd, link))
		assert.Equal(t, "claude --resume '"+own+"'", claudeResume("claude --continue", link, own, projects))
	})

	t.Run("through the registry, by Claude's own folder", func(t *testing.T) {
		registry := NewRegistry(nil)
		assert.Equal(t, "claude --continue", registry.resumedIn("claude --continue", cwd, own), "not named: as typed")

		registry.UseClaudeProjects(projects)
		assert.Equal(t, "claude --resume '"+own+"'", registry.resumedIn("claude --continue", cwd, own))
	})
}

func TestClaudesProjectsFolderIsUnderTheHome(t *testing.T) {
	assert.Equal(t, filepath.Join("/home/u", ".claude", "projects"), ClaudeProjects("/home/u"))
}
