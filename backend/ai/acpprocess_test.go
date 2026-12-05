package ai_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The process side of an ACP turn (AI-063), against a stand-in agent that is a real executable.

var acpAgent = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "codeflow-acp-agent-")
	if err != nil {
		return "", err
	}
	binary := filepath.Join(dir, "acpagent")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-o", binary, "./testdata/acpagent") //nolint:gosec
	if out, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("building the stand-in agent (%s): %w", out, err)
	}
	return binary, nil
})

func acpBinary(t *testing.T, mode string) string {
	t.Helper()
	binary, err := acpAgent()
	require.NoError(t, err)
	t.Setenv("ACP_MODE", mode)
	return binary
}

func TestAnACPTurnRunsAgainstAProcessAndLeavesNoneBehind(t *testing.T) {
	binary := acpBinary(t, "answer")
	_, run, recorder := newRun(t, time.Minute, false)
	dir := t.TempDir()

	result, err := ai.NewRunner(nil).ExecuteACP(t.Context(), run, binary, nil,
		ai.Invocation{Prompt: "do it", WorkingDir: dir})

	require.NoError(t, err)
	assert.Equal(t, "done over the protocol", result.Text)
	assert.Equal(t, "ses_test", result.SessionID)
	require.NotNil(t, result.Usage)
	assert.Equal(t, int64(10), result.Usage.BilledTokens)
	assert.InDelta(t, 0.25, result.Usage.CostUSD, 1e-9)

	lines := make([]string, 0, 2)
	for _, event := range recorder.Events() {
		lines = append(lines, fmt.Sprint(event.Payload))
	}
	joined := fmt.Sprint(lines)
	assert.Contains(t, joined, "done over the protocol", "the answer reaches the activity log")
	resolved, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	assert.Contains(t, joined, filepath.Base(resolved), "the agent runs in the checkout, and its stderr is shown")
}

func TestStoppingAnACPTurnKillsAnAgentThatWillNotStop(t *testing.T) {
	binary := acpBinary(t, "hang")
	registry, run, _ := newRun(t, time.Minute, false)

	done := make(chan error, 1)
	go func() {
		_, err := ai.NewRunner(nil).ExecuteACP(t.Context(), run, binary, nil,
			ai.Invocation{Prompt: "do it", WorkingDir: t.TempDir()})
		done <- err
	}()

	// Let the turn open before stopping it: a stop during the handshake is the easy case.
	time.Sleep(500 * time.Millisecond)
	require.True(t, registry.Cancel("run-1"))

	select {
	case err := <-done:
		require.EqualError(t, err, "RUN_CANCELLED::", "the sentinel, unwrapped")
	case <-time.After(20 * time.Second):
		t.Fatal("an agent that ignores the cancel was never killed")
	}
}

// The setting is what sends an agent's turn over the protocol, and only on an engine that speaks it.
func TestAnAgentTurnGoesOverACPOnlyWhenAskedAndOnlyWhereSpoken(t *testing.T) {
	cases := map[string]struct {
		provider  string
		transport string
		overACP   bool
	}{
		"opencode, asked":      {"opencode", "acp", true},
		"opencode, any case":   {"opencode", " ACP ", true},
		"opencode, not asked":  {"opencode", "", false},
		"claude, though asked": {"claude", "acp", false},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			// One binary cannot be both: the stand-in agent answers the protocol and nothing
			// else, so a turn sent to it the other way ends without the protocol's answer.
			rows := settings{
				"ai_provider": test.provider, test.provider + "_binary_path": acpBinary(t, "answer"),
				"agent_transport": test.transport,
			}
			operations := ai.NewOperations(ai.NewRouter(rows), nil, nil, nil)

			outcome, err := operations.RunAgentTurn(t.Context(), "", ai.AgentTurn{Prompt: "do it", WorkingDir: t.TempDir()})

			if !test.overACP {
				assert.NotEqual(t, "done over the protocol", outcome.Text)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "done over the protocol", outcome.Text)
			assert.Equal(t, "ses_test", outcome.SessionID)
			require.NotNil(t, outcome.Usage)
			assert.InDelta(t, 0.25, outcome.Usage.CostUSD, 1e-9)
		})
	}
	assert.True(t, ai.SpeaksACP("opencode"))
	assert.False(t, ai.SpeaksACP("codex"))
}

func TestAnACPTurnThatSaidNothingBorrowsTheAgentsOwnWords(t *testing.T) {
	binary := acpBinary(t, "refused")
	_, run, _ := newRun(t, time.Minute, false)

	_, err := ai.NewRunner(nil).ExecuteACP(t.Context(), run, binary, nil,
		ai.Invocation{Prompt: "do it", WorkingDir: t.TempDir()})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "401 unauthorized")
}
