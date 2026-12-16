package terminal_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gastonlarap-a11y/coraflow/backend/terminal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These run against a real PTY and a real shell. A fake would prove nothing about the one thing
// that was measured rather than assumed — that the read loop ends only when the PTY is closed.

// collector accumulates what a session printed, safely across the emitter's goroutine.
//
// It reads each payload through JSON, as the renderer does: the wire shape is what is under test,
// not whichever Go type happens to carry it.
type collector struct {
	mu     sync.Mutex
	output strings.Builder
	exited map[string]bool
	states []terminal.Status
}

func newCollector() *collector { return &collector{exited: map[string]bool{}} }

func (c *collector) Emit(name string, payload any) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		panic(err) // a payload that cannot be encoded never reaches the renderer either
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	switch name {
	case "terminal:output":
		var event struct {
			Data string `json:"data"`
		}
		_ = json.Unmarshal(encoded, &event) // shape asserted by the tests that read it
		c.output.WriteString(event.Data)
	case "terminal:exit":
		var event struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(encoded, &event)
		c.exited[event.ID] = true
	case "terminal:state":
		var status terminal.Status
		_ = json.Unmarshal(encoded, &status)
		c.states = append(c.states, status)
	}
}

// lastState is the most recent `terminal:state` for id.
func (c *collector) lastState(id string) (terminal.Status, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, status := range slices.Backward(c.states) {
		if status.ID == id {
			return status, true
		}
	}
	return terminal.Status{}, false
}

// sawState reports whether id ever reported state.
func (c *collector) sawState(id string, state terminal.State) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, status := range c.states {
		if status.ID == id && status.State == state {
			return true
		}
	}
	return false
}

func (c *collector) text() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.output.String()
}

func (c *collector) hasExited(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exited[id]
}

func waitFor(t *testing.T, within time.Duration, condition func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if condition() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return condition()
}

func openSession(t *testing.T) (*terminal.Registry, *collector, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Git Bash through ConPTY is verified on Windows separately; this suite needs a Unix PTY")
	}

	recorder := newCollector()
	registry := terminal.NewRegistry(recorder)
	t.Cleanup(registry.CloseAll)

	id, err := registry.Open(t.Context(), t.TempDir())
	require.NoError(t, err)
	require.NotEmpty(t, id)
	return registry, recorder, id
}

func TestASessionRunsAShellAndReportsItsOutput(t *testing.T) {
	registry, recorder, id := openSession(t)

	// A marker rather than a prompt: a prompt is whatever the developer's own shell config makes
	// it, and asserting on one would pass or fail per machine.
	require.NoError(t, registry.Write(id, "echo coraflow-marker-7\n"))

	require.True(t, waitFor(t, 10*time.Second, func() bool {
		return strings.Contains(recorder.text(), "coraflow-marker-7")
	}), "got: %q", recorder.text())
}

// FILE-015: the exit is detected by the reader ending, never by the child's status — which is only
// possible because closing the PTY is what ends the reader. Measured on both platforms.
func TestExitingTheShellReportsExitExactlyOnce(t *testing.T) {
	registry, recorder, id := openSession(t)

	require.NoError(t, registry.Write(id, "exit\n"))

	require.True(t, waitFor(t, 10*time.Second, func() bool { return recorder.hasExited(id) }),
		"a shell the user typed exit into must not look like it is still running")

	// The session is gone, so writing to it is the same as writing to one that never existed.
	assert.EqualError(t, registry.Write(id, "echo again\n"), "no such terminal session")
}

// The output has to drain before the exit, or the pane closes over text the user never saw.
func TestTheLastOutputArrivesBeforeTheExit(t *testing.T) {
	registry, recorder, id := openSession(t)

	require.NoError(t, registry.Write(id, "echo final-line-marker; exit\n"))

	require.True(t, waitFor(t, 10*time.Second, func() bool { return recorder.hasExited(id) }))
	assert.Contains(t, recorder.text(), "final-line-marker",
		"the exit event is emitted only after the output channel drained")
}

func TestClosingASessionEndsIt(t *testing.T) {
	registry, recorder, id := openSession(t)

	registry.Close(id)

	assert.True(t, recorder.hasExited(id), "Close waits for the same path an exit takes")
	assert.EqualError(t, registry.Resize(id, 80, 24), "no such terminal session")
}

// The renderer closes a pane it may already have lost.
func TestClosingAnUnknownSessionIsANoOp(t *testing.T) {
	registry := terminal.NewRegistry(nil)

	assert.NotPanics(t, func() {
		registry.Close("00000000-0000-0000-0000-000000000000")
		registry.CloseAll()
	})
}

func TestResize(t *testing.T) {
	registry, recorder, id := openSession(t)

	require.NoError(t, registry.Resize(id, 100, 24))

	// Proven through the shell rather than by asking the library back: COLUMNS is what a program
	// running inside the terminal actually sees, which is the point of resizing at all.
	require.NoError(t, registry.Write(id, "stty size\n"))
	require.True(t, waitFor(t, 10*time.Second, func() bool {
		return strings.Contains(recorder.text(), "24 100")
	}), "rows then columns, as stty prints them; got: %q", recorder.text())
}

// FILE-019: the PTY is the shell's controlling terminal, so the kernel's two signals reach it.
// `stty size` above asks the PTY and passes either way; these ask the shell.
func TestTheShellHasThePTYAsItsControllingTerminal(t *testing.T) {
	t.Run("a resize reaches the shell", func(t *testing.T) {
		// zsh keeps $COLUMNS from SIGWINCH alone, so it reads the old width when no signal came.
		registry, recorder, id := openWith(t, "/bin/zsh", terminal.Options{Cols: 100, Rows: 30})
		require.NoError(t, registry.Write(id, "echo ready-$((1+1))\n"))
		require.True(t, waitFor(t, 10*time.Second, func() bool { return strings.Contains(recorder.text(), "ready-2") }))

		require.NoError(t, registry.Resize(id, 77, 30))
		require.NoError(t, registry.Write(id, "echo cols-$COLUMNS\n"))
		require.True(t, waitFor(t, 10*time.Second, func() bool {
			return strings.Contains(recorder.text(), "cols-77")
		}), "the shell must see the new width; got: %q", recorder.text())
	})

	t.Run("Ctrl+C interrupts the running command", func(t *testing.T) {
		registry, recorder, id := openWith(t, "/bin/sh", terminal.Options{})
		require.NoError(t, registry.Write(id, "sleep 30\n"))
		time.Sleep(300 * time.Millisecond)

		require.NoError(t, registry.Write(id, "\x03"))
		require.NoError(t, registry.Write(id, "echo after-$((2+3))\n"))
		require.True(t, waitFor(t, 5*time.Second, func() bool {
			return strings.Contains(recorder.text(), "after-5")
		}), "Ctrl+C must end the sleep long before its 30 s; got: %q", recorder.text())
	})
}

func TestCommandsOnAnUnknownSession(t *testing.T) {
	registry := terminal.NewRegistry(nil)
	const unknown = "00000000-0000-0000-0000-000000000000"

	assert.EqualError(t, registry.Write(unknown, "x"), "no such terminal session")
	assert.EqualError(t, registry.Resize(unknown, 80, 24), "no such terminal session")
}

func TestTwoSessionsAreIndependent(t *testing.T) {
	registry, recorder, first := openSession(t)

	second, err := registry.Open(t.Context(), t.TempDir())
	require.NoError(t, err)
	require.NotEqual(t, first, second)

	registry.Close(first)

	assert.True(t, recorder.hasExited(first))
	assert.False(t, recorder.hasExited(second), "closing one must not touch the other")
	assert.NoError(t, registry.Write(second, "echo still-here\n"))
}

// openWith starts a session under a given shell, with a home directory of its own so the
// developer's rc files cannot change what the test sees.
func openWith(t *testing.T, shell string, opts terminal.Options) (*terminal.Registry, *collector, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Git Bash through ConPTY is verified on Windows separately; this suite needs a Unix PTY")
	}
	if _, err := os.Stat(shell); err != nil {
		t.Skipf("%s is not installed here", shell)
	}
	t.Setenv("SHELL", shell)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ZDOTDIR", "")

	recorder := newCollector()
	registry := terminal.NewRegistry(recorder)
	t.Cleanup(registry.CloseAll)

	if opts.Cwd == "" {
		opts.Cwd = t.TempDir()
	}
	id, err := registry.OpenWith(t.Context(), opts)
	require.NoError(t, err)
	return registry, recorder, id
}

// AGT-006: the command is typed as the shell's first line, so it runs with the shell's own setup.
func TestASessionOpenedWithACommandRunsIt(t *testing.T) {
	_, recorder, id := openWith(t, "/bin/sh", terminal.Options{Command: "echo agent-started-$((40+2))"})

	require.True(t, waitFor(t, 10*time.Second, func() bool {
		return strings.Contains(recorder.text(), "agent-started-42")
	}), "got: %q", recorder.text())

	// A command session is inside its command until something says otherwise, so going quiet
	// reads as waiting for input — the state an agent's finished turn has to show.
	require.True(t, waitFor(t, 10*time.Second, func() bool {
		return recorder.sawState(id, terminal.StateWaitingInput)
	}))
}

// AGT-006: with the integration, the command waits for the first prompt, so the line shows once —
// typed earlier, the terminal driver echoes it and the shell's editor draws it again.
func TestAnIntegratedSessionTypesItsCommandAtTheFirstPrompt(t *testing.T) {
	for _, shell := range []string{"/bin/zsh", "/bin/bash"} {
		t.Run(shell, func(t *testing.T) {
			_, recorder, _ := openWith(t, shell, terminal.Options{ShellIntegration: true, Command: "echo started-$((6*7))", Cols: 100, Rows: 30})

			require.True(t, waitFor(t, 10*time.Second, func() bool {
				return strings.Contains(recorder.text(), "started-42")
			}), "got: %q", recorder.text())
			// The integration's OSC 633;E carries the command line too, and is never drawn.
			text := recorder.text()
			visible := strings.Count(text, "echo started-") - strings.Count(text, "633;E;echo started-")
			assert.Equal(t, 1, visible, "got: %q", text)
		})
	}
}

// AGT-004: a bell is the program asking for the user; typing into the session answers it.
func TestABellAsksForAttentionUntilTheUserTypes(t *testing.T) {
	registry, recorder, id := openWith(t, "/bin/sh", terminal.Options{})

	require.NoError(t, registry.Write(id, "printf 'ring\\007\\n'\n"))
	require.True(t, waitFor(t, 10*time.Second, func() bool {
		status, ok := recorder.lastState(id)
		return ok && status.State == terminal.StateAttention
	}), "a bell must surface as attention")

	require.NoError(t, registry.Write(id, "\n"))
	require.True(t, waitFor(t, 10*time.Second, func() bool {
		status, ok := recorder.lastState(id)
		return ok && status.State != terminal.StateAttention
	}), "typing into the session clears attention")
}

// AGT-005: with the integration loaded, each command reports its exit code and the directory
// follows the shell.
func TestTheShellIntegrationReportsExitCodesAndTheDirectory(t *testing.T) {
	for _, shell := range []string{"/bin/zsh", "/bin/bash"} {
		t.Run(shell, func(t *testing.T) {
			registry, recorder, id := openWith(t, shell, terminal.Options{ShellIntegration: true})
			target := t.TempDir()

			require.NoError(t, registry.Write(id, "cd '"+target+"'; (exit 3)\n"))

			require.True(t, waitFor(t, 10*time.Second, func() bool {
				status, ok := recorder.lastState(id)
				return ok && status.ExitCode != nil && *status.ExitCode == 3
			}), "the integration must report the last command's exit code; output: %q", recorder.text())

			status, _ := recorder.lastState(id)
			assert.True(t, status.ShellIntegration)
			// macOS hands out /var/… and reports /private/var/…; compare the resolved paths.
			want, err := filepath.EvalSymlinks(target)
			require.NoError(t, err)
			got, err := filepath.EvalSymlinks(status.Cwd)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

// AGT-002: a pane rebuilt from the snapshot sees what was printed before it existed.
func TestTheSnapshotHoldsWhatWasPrinted(t *testing.T) {
	registry, recorder, id := openWith(t, "/bin/sh", terminal.Options{})

	require.NoError(t, registry.Write(id, "echo snapshot-marker\n"))
	require.True(t, waitFor(t, 10*time.Second, func() bool {
		return strings.Count(recorder.text(), "snapshot-marker") >= 2 // the echo of the line, then its output
	}))

	snapshot, err := registry.Snapshot(id)
	require.NoError(t, err)
	assert.Contains(t, snapshot.Data, "snapshot-marker")
	// The shell may still be printing its prompt, so compare against the emitted stream once it
	// has caught up with the snapshot: the snapshot is exactly the stream up to its end.
	require.True(t, waitFor(t, 10*time.Second, func() bool { return int64(len(recorder.text())) >= snapshot.End }))
	emitted := recorder.text()[:snapshot.End]
	assert.Equal(t, emitted, snapshot.Data, "nothing has wrapped yet, so the snapshot is the whole stream")

	// The size the output was laid out at travels with it: the opening one, then the last resize.
	assert.Equal(t, [2]int{100, 30}, [2]int{snapshot.Cols, snapshot.Rows})
	require.NoError(t, registry.Resize(id, 72, 20))
	snapshot, err = registry.Snapshot(id)
	require.NoError(t, err)
	assert.Equal(t, [2]int{72, 20}, [2]int{snapshot.Cols, snapshot.Rows})

	_, err = registry.Snapshot("00000000-0000-0000-0000-000000000000")
	assert.EqualError(t, err, "no such terminal session")
}

func TestListReportsTheRunningSessions(t *testing.T) {
	registry, _, first := openWith(t, "/bin/sh", terminal.Options{Command: "true"})
	second, err := registry.Open(t.Context(), t.TempDir())
	require.NoError(t, err)

	listed := registry.List()
	require.Len(t, listed, 2)
	assert.Equal(t, first, listed[0].ID, "oldest first")
	assert.Equal(t, "true", listed[0].Command)
	assert.Equal(t, second, listed[1].ID)

	registry.Close(first)
	assert.Len(t, registry.List(), 1)
}

func TestAnAgentConsoleAdvertisesTrueColourAsItsOwnTerminal(t *testing.T) {
	// What CoraFlow inherits when started from iTerm: the console must not pass it on.
	t.Setenv("TERM_PROGRAM", "iTerm.app")
	t.Setenv("COLORTERM", "")

	registry, recorder, id := openWith(t, "/bin/sh", terminal.Options{Agent: true})
	require.NoError(t, registry.Write(id, "echo env-$COLORTERM-$TERM_PROGRAM\n"))
	assert.True(t, waitFor(t, 10*time.Second, func() bool {
		return strings.Contains(recorder.text(), "env-truecolor-CoraFlow")
	}), "got %q", recorder.text())

	plain, plainRecorder, plainID := openWith(t, "/bin/sh", terminal.Options{})
	require.NoError(t, plain.Write(plainID, "echo env-$TERM_PROGRAM\n"))
	assert.True(t, waitFor(t, 10*time.Second, func() bool {
		return strings.Contains(plainRecorder.text(), "env-iTerm.app")
	}), "the dock terminal keeps the environment it was ported with")
}

// AGT-021: a console that launches Claude Code hands it hook settings of the session's own, and
// what the agent reports through them becomes the session's state.
//
// The agent here is a script that does what Claude Code's hooks end up doing — an event file in
// the folder its `--settings` file lives in — so the wiring is exercised without the real CLI.
func TestAnAgentConsoleFollowsWhatItsAgentReports(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in agent is a POSIX script")
	}
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HOME", t.TempDir())

	bin := t.TempDir()
	agent := filepath.Join(bin, "claude")
	script := `#!/bin/sh
[ "$1" = "--settings" ] || { echo "no settings handed over: $*"; exit 1; }
[ -f "$2" ] || { echo "settings file missing"; exit 1; }
dir=$(dirname "$2")
report() { printf '%s' "$2" > "$dir/$1.tmp" && mv "$dir/$1.tmp" "$dir/$1.json"; }
report 00000000000000000001-1 '{"hook_event_name":"SessionStart","session_id":"conv-7"}'
report 00000000000000000002-1 '{"hook_event_name":"UserPromptSubmit","session_id":"conv-7"}'
report 00000000000000000003-1 '{"hook_event_name":"PermissionRequest","session_id":"conv-7","tool_name":"Bash"}'
echo "agent-args: $3"
sleep 60
`
	require.NoError(t, os.WriteFile(agent, []byte(script), 0o700))

	hooksRoot := filepath.Join(t.TempDir(), "hooks")
	recorder := newCollector()
	registry := terminal.NewRegistry(recorder)
	registry.EnableAgentHooks("/Applications/CoraFlow.app/Contents/MacOS/CoraFlow", hooksRoot)
	turns := make(chan string, 4)
	registry.OnAgentTurn(func(cwd string) { turns <- cwd })
	t.Cleanup(registry.CloseAll)

	command := agent + " --continue"
	cwd := t.TempDir()
	id, err := registry.OpenWith(t.Context(), terminal.Options{Cwd: cwd, Command: command, Agent: true})
	require.NoError(t, err)

	// AGT-027: the prompt the agent reported is a turn beginning, told once, with the console's folder.
	select {
	case began := <-turns:
		assert.Equal(t, cwd, began)
	case <-time.After(10 * time.Second):
		t.Fatalf("no turn was reported; got: %q", recorder.text())
	}

	require.True(t, waitFor(t, 10*time.Second, func() bool {
		status, ok := recorder.lastState(id)
		return ok && status.State == terminal.StateAttention && status.Asking == "permission"
	}), "got: %q", recorder.text())

	status, _ := recorder.lastState(id)
	assert.True(t, status.Exact)
	assert.True(t, status.Dialog, "the permission is a menu inside the turn (AGT-056)")
	assert.Equal(t, "Bash", status.AskingTool)
	assert.Equal(t, "conv-7", status.AgentSession)
	assert.Equal(t, command, status.Command, "the status keeps the command as it was asked for")
	assert.Contains(t, recorder.text(), "agent-args: --continue", "the flag goes before the command's own arguments")

	// Typing answers the permission, and the turn the agent reported is still running.
	require.NoError(t, registry.Write(id, "y"))
	require.True(t, waitFor(t, 10*time.Second, func() bool {
		status, ok := recorder.lastState(id)
		return ok && status.State == terminal.StateRunning && status.Asking == ""
	}))

	// AGT-056: Esc stops the turn, which Claude Code follows with no Stop; an arrow key does not.
	require.NoError(t, registry.Write(id, "\x1b[A"))
	time.Sleep(500 * time.Millisecond)
	status, _ = recorder.lastState(id)
	assert.Equal(t, terminal.StateRunning, status.State, "an arrow key starts with Esc and stops nothing")
	// Joined after the terminal's focus report, as the renderer sends keys typed together.
	require.NoError(t, registry.Write(id, "\x1b[I\x1b"))
	require.True(t, waitFor(t, 10*time.Second, func() bool {
		status, ok := recorder.lastState(id)
		return ok && status.State == terminal.StateWaitingInput
	}), "got: %q", recorder.text())

	sessionDir := filepath.Join(hooksRoot, id)
	raw, err := os.ReadFile(filepath.Join(sessionDir, "settings.json"))
	require.NoError(t, err)
	// AGT-039: opened with no workspace and nothing protected, the console still asks the person
	// before it records or sends anything.
	var settings struct {
		Permissions struct {
			Ask []string `json:"ask"`
		} `json:"permissions"`
	}
	require.NoError(t, json.Unmarshal(raw, &settings))
	assert.Equal(t, []string{"Bash(git commit *)", "Bash(git push *)"}, settings.Permissions.Ask)
	registry.Close(id)
	_, err = os.Stat(sessionDir)
	assert.True(t, os.IsNotExist(err), "a session's folder goes with it")
}

// AGT-021, AGT-022: a console that does not launch a CLI that takes hook settings types the command
// untouched; an agent console still gets the folder its agent's tools report into.
func TestOnlyAnAgentThatReportsIsHandedHooks(t *testing.T) {
	hooksRoot := filepath.Join(t.TempDir(), "hooks")
	tests := []struct {
		name string
		opts terminal.Options
		// folder: an agent console has one to report into whatever it runs (AGT-022).
		folder bool
	}{
		{"not an agent console", terminal.Options{Command: "echo claude-$((1+1))-[$CORAFLOW_AGENT_DIR]"}, false},
		{"an agent console running something else", terminal.Options{Command: "echo other-$((1+1))-[$CORAFLOW_AGENT_DIR]", Agent: true}, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if runtime.GOOS == "windows" {
				t.Skip("needs /bin/sh")
			}
			t.Setenv("SHELL", "/bin/sh")
			t.Setenv("HOME", t.TempDir())
			recorder := newCollector()
			registry := terminal.NewRegistry(recorder)
			registry.EnableAgentHooks("/x/CoraFlow", hooksRoot)
			t.Cleanup(registry.CloseAll)
			test.opts.Cwd = t.TempDir()
			id, err := registry.OpenWith(t.Context(), test.opts)
			require.NoError(t, err)

			require.True(t, waitFor(t, 10*time.Second, func() bool {
				return strings.Contains(recorder.text(), "-2")
			}), "got: %q", recorder.text())
			assert.NotContains(t, recorder.text(), "--settings")

			sessionDir := filepath.Join(hooksRoot, id)
			_, err = os.Stat(sessionDir)
			if !test.folder {
				assert.True(t, os.IsNotExist(err))
				assert.Contains(t, recorder.text(), "-2-[]", "and its shell is told of none")
				return
			}
			require.NoError(t, err)
			_, err = os.Stat(filepath.Join(sessionDir, "settings.json"))
			assert.True(t, os.IsNotExist(err), "hook settings are for a CLI that takes them")
			assert.Contains(t, recorder.text(), "-2-["+sessionDir+"]", "the folder reaches whatever the shell starts")

			// What the agent's tools write there becomes the console's state.
			require.NoError(t, terminal.Declare(sessionDir, terminal.DeclareAsk, "Which database?"))
			require.True(t, waitFor(t, 10*time.Second, func() bool {
				status, ok := recorder.lastState(id)
				return ok && status.State == terminal.StateAttention && status.Note == "Which database?"
			}))
		})
	}
}

func TestFlowControlHoldsAFloodToWhatThePaneHasDrawn(t *testing.T) {
	registry, recorder, id := openWith(t, "/bin/sh", terminal.Options{})
	const highWater, batch = 512 << 10, 64 << 10

	// A pane appears and acknowledges nothing past the start: flow control is on.
	require.NoError(t, registry.Ack(id, 0))
	require.NoError(t, registry.Write(id, "head -c 4000000 /dev/zero | tr '\\0' x; echo; echo flood-$((1+1))\n"))

	require.True(t, waitFor(t, 5*time.Second, func() bool { return len(recorder.text()) > highWater }))
	time.Sleep(300 * time.Millisecond) // well inside ackStall: still paused
	held := len(recorder.text())
	assert.LessOrEqual(t, held, highWater+batch+4096, "stops one batch past the high-water mark at most")

	// The pane keeps up: acknowledging what arrived lets the rest through.
	require.True(t, waitFor(t, 20*time.Second, func() bool {
		require.NoError(t, registry.Ack(id, int64(len(recorder.text()))))
		return strings.Contains(recorder.text(), "flood-2")
	}))

	// The pane goes away without a word: after ackStall the session stops waiting for it.
	require.NoError(t, registry.Write(id, "head -c 3000000 /dev/zero | tr '\\0' y; echo; echo again-$((2+2))\n"))
	assert.True(t, waitFor(t, 10*time.Second, func() bool { return strings.Contains(recorder.text(), "again-4") }))

	// And a pane that says it unmounts turns it off at once; an unknown id is the usual error.
	require.NoError(t, registry.Ack(id, -1))
	assert.EqualError(t, registry.Ack("00000000-0000-0000-0000-000000000000", 0), "no such terminal session")
}

// A terminal reads as UTF-8 even when CoraFlow inherits no locale, which is what an app opened from
// the Dock gets: in the C locale zsh pads a prompt line of `·` byte by byte and the pane drew a row
// of replacement characters. An inherited locale is the user's, and is left alone.
func TestATerminalReadsAsUTF8(t *testing.T) {
	want := map[string]string{"darwin": "UTF-8", "linux": "C.UTF-8"}[runtime.GOOS]
	if want == "" {
		t.Skipf("no locale is set on %s", runtime.GOOS)
	}

	for _, agent := range []bool{true, false} {
		t.Run(map[bool]string{true: "agent console", false: "dock terminal"}[agent], func(t *testing.T) {
			t.Setenv("LANG", "")
			t.Setenv("LC_ALL", "")
			t.Setenv("LC_CTYPE", "")
			registry, recorder, id := openWith(t, "/bin/sh", terminal.Options{Agent: agent})
			require.NoError(t, registry.Write(id, "echo loc-$LC_CTYPE-$(locale charmap)\n"))
			assert.True(t, waitFor(t, 10*time.Second, func() bool {
				return strings.Contains(recorder.text(), "loc-"+want+"-UTF-8")
			}), "got %q", recorder.text())
		})
	}

	t.Run("an inherited locale is kept", func(t *testing.T) {
		t.Setenv("LANG", "en_US.UTF-8")
		t.Setenv("LC_ALL", "")
		t.Setenv("LC_CTYPE", "")
		registry, recorder, id := openWith(t, "/bin/sh", terminal.Options{Agent: true})
		require.NoError(t, registry.Write(id, "echo kept-$LANG-[$LC_CTYPE]\n"))
		assert.True(t, waitFor(t, 10*time.Second, func() bool {
			return strings.Contains(recorder.text(), "kept-en_US.UTF-8-[]")
		}), "got %q", recorder.text())
	})
}

// A multi-byte character that lands across two reads of the PTY arrives whole. Decoded a read at a
// time, its pieces became two or three replacement characters, the line grew wider than the program
// that drew it had counted, and a CLI's redraw left copies of its prompt behind.
func TestACharacterIsNeverCutBetweenReads(t *testing.T) {
	// One write of the whole file, so the PTY hands it over in reads cut wherever its buffer ends
	// rather than at the end of each character, as a program writing a character at a time would.
	lines := filepath.Join(t.TempDir(), "lines.txt")
	require.NoError(t, os.WriteFile(lines, []byte(strings.Repeat(strings.Repeat("─", 100)+"\n", 60)), 0o600))
	registry, recorder, id := openWith(t, "/bin/sh", terminal.Options{})

	require.NoError(t, registry.Write(id, "cat '"+lines+"'; echo done-$((6*7))\n"))
	require.True(t, waitFor(t, 20*time.Second, func() bool {
		return strings.Contains(recorder.text(), "done-42")
	}), "got %q", recorder.text())

	text := recorder.text()
	assert.Equal(t, 0, strings.Count(text, "�"), "no character may be cut into replacement characters")
	assert.GreaterOrEqual(t, strings.Count(text, "─"), 6000)
}

// AGT-006: a console's command is typed once its pane has given it a size, so the agent's first
// screen is drawn at the pane's width instead of at the default and reflowed under it.
func TestAnAgentConsoleTypesItsCommandOnceItHasASize(t *testing.T) {
	registry, recorder, id := openWith(t, "/bin/zsh", terminal.Options{ShellIntegration: true, Command: "echo started-$((6*7))"})

	// Well past the first prompt and its settle, well short of the fallback.
	time.Sleep(1500 * time.Millisecond)
	require.NotContains(t, recorder.text(), "started-42", "typed before the pane gave a size")

	require.NoError(t, registry.Resize(id, 90, 28))
	assert.True(t, waitFor(t, 3*time.Second, func() bool {
		return strings.Contains(recorder.text(), "started-42")
	}), "got %q", recorder.text())
}
