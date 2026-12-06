package ai

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
)

// An internal test because a run is only made by the registry and fed by the pump: what it
// remembers is checked from the lines themselves.

func toolLine(name, key, value string) string {
	return `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"` + name + `","input":{"` + key + `":"` + value + `"}}]}}`
}

func TestARunRemembersTheToolsItCalledAndTheFilesItRead(t *testing.T) {
	run := NewRunRegistry(bridge.NopEmitter{}, 0).Begin("r1", false)
	for _, line := range []string{
		toolLine("Read", "file_path", "/repo/main.go"),
		toolLine("Read", "file_path", "/ctx/adr-001.md"),
		toolLine("Read", "file_path", "/repo/main.go"), // a second part of the same file
		toolLine("Grep", "pattern", "Invoke"),
		toolLine("Bash", "command", "ls /ctx"),
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"package main"}]}}`,
		"plain text an engine printed",
	} {
		run.EmitLine(StreamStdout, line)
	}

	did := run.Activity()
	require.NotNil(t, did)
	assert.Equal(t, map[string]int{"Read": 3, "Grep": 1, "Bash": 1}, did.Tools)
	assert.Equal(t, []string{"/repo/main.go", "/ctx/adr-001.md"}, did.Read)
}

func TestARunThatCalledNoToolRemembersNothing(t *testing.T) {
	run := NewRunRegistry(bridge.NopEmitter{}, 0).Begin("r1", false)
	run.EmitLine(StreamStdout, `{"type":"assistant","message":{"content":[{"type":"text","text":"Done."}]}}`)

	assert.Nil(t, run.Activity())
	assert.Nil(t, (*Run)(nil).Activity(), "a turn with no run — an HTTP engine — has none either")
}

// A path the log cut is not a path: it would be counted under the wrong folder, or none.
func TestAReadWhosePathWasCutIsCountedButNotNamed(t *testing.T) {
	run := NewRunRegistry(bridge.NopEmitter{}, 0).Begin("r1", false)
	run.EmitLine(StreamStdout, toolLine("Read", "file_path", "/"+strings.Repeat("a", logArgRunes+10)))

	did := run.Activity()
	require.NotNil(t, did)
	assert.Equal(t, 1, did.Tools["Read"])
	assert.Empty(t, did.Read)
}

func TestTheFilesARunRemembersAreBounded(t *testing.T) {
	run := NewRunRegistry(bridge.NopEmitter{}, 0).Begin("r1", false)
	for i := range maxActivityFiles + 20 {
		run.EmitLine(StreamStdout, toolLine("Read", "file_path", "/repo/"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+"/"+strings.Repeat("y", i/26+1)))
	}

	did := run.Activity()
	require.NotNil(t, did)
	assert.Equal(t, maxActivityFiles+20, did.Tools["Read"])
	assert.LessOrEqual(t, len(did.Read), maxActivityFiles)
}
