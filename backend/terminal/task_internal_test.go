package terminal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// AGT-034: which line hands a command its task, by shell and by whether the session has a folder.
func TestWithTask(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, taskFile)

	cases := []struct {
		name, command, task, dir, shell, want string
		written                               bool
	}{
		{name: "no task leaves the command alone", command: "claude ", task: "  \n", dir: dir, shell: "/bin/zsh", want: "claude "},
		{name: "zsh reads the file", command: "claude --model x ", task: " do it's\nwork \n", dir: dir, shell: "/bin/zsh",
			want: `claude --model x -- "$(cat '` + file + `')"`, written: true},
		{name: "git bash reads the file", command: "codex", task: "go", dir: dir, shell: `C:\Program Files\Git\bin\bash.exe`,
			want: `codex -- "$(cat '` + file + `')"`, written: true},
		{name: "fish reads the file", command: "claude", task: "go", dir: dir, shell: "/opt/homebrew/bin/fish",
			want: `claude -- "$(cat '` + file + `')"`, written: true},
		{name: "an unknown shell is handed the task on the line", command: "claude", task: "it's", dir: dir, shell: "/usr/bin/nu",
			want: `claude -- 'it'\''s'`},
		{name: "no folder: on the line", command: "claude", task: "go", dir: "", shell: "/bin/zsh", want: `claude -- 'go'`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_ = os.Remove(file) // absent is fine: each case starts without the previous one's file

			assert.Equal(t, c.want, withTask(c.command, "", c.task, c.dir, c.shell))

			written, err := os.ReadFile(file)
			if !c.written {
				assert.ErrorIs(t, err, os.ErrNotExist)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, strings.TrimSpace(c.task), string(written), "the file holds the task, trimmed")
		})
	}
}

// A folder that cannot be written to costs the file, not the task.
func TestWithTaskFallsBackWhenTheFileCannotBeWritten(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "a-file")
	require.NoError(t, os.WriteFile(blocked, nil, 0o600))

	assert.Equal(t, `claude -- 'go'`, withTask("claude", "", "go", blocked, "/bin/zsh"))
}

// Antigravity takes no positional prompt and has no place for the workspace's instructions but its
// first message (AGT-019, AGT-034).
func TestAntigravityIsToldEverythingInItsOpening(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, taskFile)
	line := `agy --prompt-interactive "$(cat '` + file + `')"`

	cases := []struct {
		name, command, preamble, task string
		want, written                 string
	}{
		{name: "a task alone", command: "agy", task: " fix it \n", want: line, written: "fix it"},
		{name: "the workspace speaks first, then the task", command: "agy", preamble: "Answer in Spanish.", task: "fix it", want: line,
			written: "Answer in Spanish.\n\n" + agyTaskHeading + "\nfix it"},
		{name: "with no task it is told to stand by", command: "agy ", preamble: "Answer in Spanish.", want: line,
			written: "Answer in Spanish.\n\n" + agyStandBy},
		{name: "nothing to say leaves the command alone", command: "agy --model x", want: "agy --model x"},
		{name: "after its flags", command: "agy --model 'x' --add-dir '/docs'", task: "go",
			want: `agy --model 'x' --add-dir '/docs' --prompt-interactive "$(cat '` + file + `')"`, written: "go"},
		{name: "a conversation picked up is told nothing again", command: "agy --conversation abc12345", preamble: "Answer in Spanish.", task: "go",
			want: "agy --conversation abc12345"},
		{name: "nor one continued", command: "agy -c", preamble: "Answer in Spanish.", want: "agy -c"},
		{name: "nor one that brings its own prompt", command: "agy -i hello", task: "go", want: "agy -i hello"},
		{name: "nor a subcommand", command: "agy models", preamble: "Answer in Spanish.", want: "agy models"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_ = os.Remove(file) // absent is fine: each case starts without the previous one's file

			assert.Equal(t, c.want, withTask(c.command, c.preamble, c.task, dir, "/bin/zsh"))

			written, err := os.ReadFile(file)
			if c.written == "" {
				assert.ErrorIs(t, err, os.ErrNotExist)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, c.written, string(written))
		})
	}

	t.Run("the two that are handed a file are not typed the preamble", func(t *testing.T) {
		assert.Equal(t, "claude", withTask("claude", "Answer in Spanish.", "", "", "/bin/zsh"))
		assert.Equal(t, `codex -- 'go'`, withTask("codex", "Answer in Spanish.", "go", "", "/bin/zsh"))
	})
}
