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

			assert.Equal(t, c.want, withTask(c.command, c.task, c.dir, c.shell))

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

	assert.Equal(t, `claude -- 'go'`, withTask("claude", "go", blocked, "/bin/zsh"))
}
