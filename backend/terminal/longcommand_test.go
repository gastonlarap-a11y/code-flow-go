package terminal_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/terminal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// goalOf answers a task's goal of at least size bytes: dozens of lines, with the characters a
// shell would read as its own.
func goalOf(size int) string {
	var goal strings.Builder
	for line := 0; goal.Len() < size; line++ {
		fmt.Fprintf(&goal, "línea %02d: valida «todo» lo que hoy se pide — it's \"quoted\", $HOME, `date` y \\n.\n", line)
	}
	return goal.String() + "END"
}

// AGT-006: the line a session is opened with is typed whole, whatever its length. The shell
// echoes what it is typed and the session's loop is what reads that echo — written from that
// loop, a line of 1 500 characters waited for its own reader and the console stayed blank.
//
// zsh only: the bash macOS ships (3.2) was measured not to take a typed line of 1 500 characters
// whole even when nothing blocks — its line editor loses part of it. That a long text cannot be
// trusted to a line editor is why a task travels through a file instead (AGT-034).
func TestASessionTypesALongCommandWhole(t *testing.T) {
	for _, shell := range []string{"/bin/zsh"} {
		for _, integration := range []bool{true, false} {
			for _, size := range []int{600, 1500, 6000} {
				t.Run(fmt.Sprintf("%s/integration=%t/%d", filepath.Base(shell), integration, size), func(t *testing.T) {
					goal := goalOf(size)
					out := filepath.Join(t.TempDir(), "goal.txt")
					command := "printf %s " + quote(goal) + " > " + quote(out)

					_, recorder, _ := openWith(t, shell, terminal.Options{ShellIntegration: integration, Command: command, Cols: 100, Rows: 30})

					require.True(t, waitFor(t, 15*time.Second, func() bool {
						written, err := os.ReadFile(out)
						return err == nil && string(written) == goal
					}), "the command never ran whole; the console ends with: %q", tail(recorder.text(), 400))
				})
			}
		}
	}
}

// AGT-034: an agent console's opening task reaches its program as one word, byte for byte, and
// is not typed: the console shows a short line that reads it from the session's folder.
func TestAnAgentConsoleIsHandedItsTaskThroughAFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a Unix PTY")
	}
	for _, shell := range []string{"/bin/zsh", "/bin/bash"} {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			if _, err := os.Stat(shell); err != nil {
				t.Skipf("%s is not installed here", shell)
			}
			t.Setenv("SHELL", shell)
			t.Setenv("HOME", t.TempDir())
			t.Setenv("ZDOTDIR", "")

			// A program that keeps what it was handed: `--`, then the task.
			bin := t.TempDir()
			out := filepath.Join(bin, "handed.txt")
			program := filepath.Join(bin, "agent")
			script := "#!/bin/sh\nprintf '%s|%s' \"$#\" \"$1\" > " + quote(out+".args") + "\nprintf %s \"$2\" > " + quote(out) + "\n"
			require.NoError(t, os.WriteFile(program, []byte(script), 0o700))

			recorder := newCollector()
			registry := terminal.NewRegistry(recorder)
			sessions := filepath.Join(t.TempDir(), "sessions")
			registry.EnableAgentHooks("/usr/bin/true", sessions)
			t.Cleanup(registry.CloseAll)

			goal := goalOf(3000)
			_, err := registry.OpenWith(t.Context(), terminal.Options{
				// Wide enough that the line is not wrapped where the assertion below reads it.
				Cwd: t.TempDir(), Agent: true, ShellIntegration: true, Cols: 500, Rows: 40,
				Command: program, Task: "\n" + goal + "\n\n",
			})
			require.NoError(t, err)

			require.True(t, waitFor(t, 15*time.Second, func() bool {
				handed, readErr := os.ReadFile(out)
				return readErr == nil && string(handed) == goal
			}), "the task did not arrive whole; the console ends with: %q", tail(recorder.text(), 400))

			args, err := os.ReadFile(out + ".args")
			require.NoError(t, err)
			assert.Equal(t, "2|--", string(args), "the task is one word, after the end of the options")
			assert.NotContains(t, recorder.text(), "línea 05", "the goal itself is never typed into the console")
			assert.Contains(t, recorder.text(), "task.md")
		})
	}
}

// AGT-034: with no folder of its own to keep the file in, the session is still handed its task —
// quoted on the line.
func TestASessionWithNoFolderIsHandedItsTaskOnTheLine(t *testing.T) {
	bin := t.TempDir()
	out := filepath.Join(bin, "handed.txt")
	program := filepath.Join(bin, "agent")
	require.NoError(t, os.WriteFile(program, []byte("#!/bin/sh\nprintf %s \"$2\" > "+quote(out)+"\n"), 0o700))

	goal := goalOf(3000)
	_, recorder, _ := openWith(t, "/bin/zsh", terminal.Options{Agent: true, ShellIntegration: true, Command: program, Task: goal, Cols: 100, Rows: 30})

	require.True(t, waitFor(t, 15*time.Second, func() bool {
		handed, err := os.ReadFile(out)
		return err == nil && string(handed) == goal
	}), "the task did not arrive whole; the console ends with: %q", tail(recorder.text(), 400))
}

// quote is single quotes for a POSIX shell.
func quote(text string) string {
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

func tail(text string, n int) string {
	if len(text) <= n {
		return text
	}
	return text[len(text)-n:]
}
