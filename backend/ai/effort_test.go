package ai_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
)

// AI-064: the efforts each CLI takes, as measured on the CLIs themselves.
func TestTheEffortsAnEngineTakes(t *testing.T) {
	five := []string{"low", "medium", "high", "xhigh", "max"}
	tests := []struct {
		provider string
		want     []string
	}{
		{"claude", five},
		{"codex", five},
		{" Claude ", five},
		// The three every agy family that has an effort shares: Hydrogen stops at xhigh, Carbon at high.
		{"gemini", []string{"low", "medium", "high"}},
		{"opencode", []string{}},
		{"ollama", []string{}},
		{"", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			levels := ai.EffortLevels(tt.provider)
			assert.Equal(t, tt.want, levels)
			assert.NotNil(t, levels, "it crosses to the renderer, which maps over it")
		})
	}

	t.Run("the answer is the caller's own", func(t *testing.T) {
		ai.EffortLevels("claude")[0] = "changed"
		assert.Equal(t, "low", ai.EffortLevels("claude")[0])
	})
}

// An effort outlives the engine it was chosen for — in a template, on a workspace's agent — so one
// the engine does not take is dropped, never an error.
func TestAnEffortTheEngineDoesNotTakeIsDropped(t *testing.T) {
	tests := []struct{ name, provider, level, want string }{
		{"one it takes", "claude", "xhigh", "xhigh"},
		{"as the person typed it", "codex", "  High ", "high"},
		{"none asked for", "claude", "", ""},
		{"one nobody has", "claude", "ultra", ""},
		{"an engine that takes none", "opencode", "high", ""},
		{"one only some of the engine's models have", "gemini", "max", ""},
		{"one all of them have", "gemini", "high", "high"},
		{"no engine", "", "high", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ai.EffortFor(tt.provider, tt.level))
		})
	}
}

func TestEachEngineIsHandedItsEffortItsOwnWay(t *testing.T) {
	t.Run("Claude takes a flag", func(t *testing.T) {
		assert.Contains(t, claudeArgs(ai.Invocation{Prompt: "ask", Model: "a-model", Effort: "xhigh"}), "--model a-model --effort xhigh")
		assert.NotContains(t, claudeArgs(ai.Invocation{Prompt: "ask"}), "--effort", "none asked for is the CLI's own default")
	})

	t.Run("Codex takes a configuration key", func(t *testing.T) {
		assert.Contains(t, argsOf(ai.CodexCommands{}, ai.Invocation{Effort: "high"}), `-c model_reasoning_effort="high"`)
		assert.NotContains(t, argsOf(ai.CodexCommands{}, ai.Invocation{}), "model_reasoning_effort")
	})

	t.Run("agy takes a flag", func(t *testing.T) {
		assert.Contains(t, argsOf(ai.AgyCommands{}, ai.Invocation{Prompt: "ask", Effort: "high"}), "--effort high")
		assert.NotContains(t, argsOf(ai.AgyCommands{}, ai.Invocation{Prompt: "ask"}), "--effort")
	})

	t.Run("an engine that takes none is handed none", func(t *testing.T) {
		args := argsOf(ai.OpenCodeCommands{}, ai.Invocation{Prompt: "ask", Effort: "high"})
		assert.NotContains(t, args, "effort")
		assert.NotContains(t, args, "high")
	})
}

// The renderer offers the levels without asking Go: its copy must be this one.
func TestTheEffortLevelsMatchTheRenderer(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "lib", "agents", "effort.ts"))
	require.NoError(t, err)

	for _, provider := range []string{"claude", "codex", "gemini"} {
		quoted := make([]string, 0, 5)
		for _, level := range ai.EffortLevels(provider) {
			quoted = append(quoted, `"`+level+`"`)
		}
		assert.Contains(t, string(source), provider+": ["+strings.Join(quoted, ", ")+"],",
			"EFFORT_LEVELS.%s in effort.ts must equal ai.EffortLevels(%q)", provider, provider)
	}
	for _, provider := range []string{"opencode", "ollama", "openai"} {
		assert.Empty(t, ai.EffortLevels(provider))
		assert.NotContains(t, string(source), provider+": [", "effort.ts offers %s levels Go would drop", provider)
	}
}
