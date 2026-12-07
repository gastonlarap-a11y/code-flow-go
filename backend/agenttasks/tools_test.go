package agenttasks_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
)

// TASK-037: a turn is handed what it may ask besides reading files — the code map of the task's
// checkout and, when it writes, the workspace's MCP servers — and it is taken away when the turn ends.

var withMap = agenttasks.Toolbox{Config: "/tmp/turn-mcp.json", Servers: []string{"codemap", "tickets"}, Map: true}

func TestATurnIsHandedItsToolsAndToldWhatTheMapIsFor(t *testing.T) {
	tests := []struct {
		name    string
		tools   agenttasks.Toolbox
		told    bool
		config  string
		servers []string
	}{
		{"the map and the workspace's servers", withMap, true, "/tmp/turn-mcp.json", []string{"codemap", "tickets"}},
		{
			"servers without the map", agenttasks.Toolbox{Config: "/tmp/turn-mcp.json", Servers: []string{"tickets"}},
			false, "/tmp/turn-mcp.json", []string{"tickets"},
		},
		{"nothing to hand", agenttasks.Toolbox{}, false, "", nil},
		{"names with no file to start on are nothing", agenttasks.Toolbox{Servers: []string{"codemap"}, Map: true}, false, "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newBench(t)
			b.place.tools = tt.tools

			_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
			require.NoError(t, err)
			b.settled(t)

			turns := b.engine.asked()
			require.Len(t, turns, 1)
			assert.Equal(t, tt.config, turns[0].MCPConfig)
			assert.Equal(t, tt.servers, turns[0].MCPServers)
			if tt.told {
				assert.Contains(t, turns[0].SystemPrompt, "THE CODE MAP")
				assert.Contains(t, turns[0].SystemPrompt, "ask the map who calls it")
			} else {
				assert.Equal(t, agenttasks.SystemPrompt, turns[0].SystemPrompt, "told nothing it was not told before")
			}

			b.place.mu.Lock()
			defer b.place.mu.Unlock()
			require.Len(t, b.place.toolsAsked, 1)
			assert.Equal(t, toolsAsk{repo: b.place.repo, root: b.place.worktree, readOnly: false}, b.place.toolsAsked[0],
				"the map is of the checkout the turn works in, the servers of the repository's workspace")
			assert.Equal(t, 1, b.place.toolsRemoved, "what was written for the turn is removed when it ends")
		})
	}
}

func TestATurnThatFailsStillGivesItsToolsBack(t *testing.T) {
	b := newBench(t)
	b.place.tools = withMap
	b.engine.err = assert.AnError

	_, err := b.runner.Start(t.Context(), agenttasks.StartRequest{TaskID: b.task.ID, Worktree: true})
	require.NoError(t, err)
	b.settled(t)

	b.place.mu.Lock()
	defer b.place.mu.Unlock()
	assert.Equal(t, 1, b.place.toolsRemoved)
}

func TestAStepThatOnlyReadsIsHandedWhatAReadingTurnMayHave(t *testing.T) {
	b := newBench(t)
	b.place.diff = "diff --git a/export.go b/export.go"
	b.place.tools = withMap
	b.place.readTools = &agenttasks.Toolbox{Config: "/tmp/read-mcp.json", Servers: []string{"codemap"}, Map: true}
	b.engine.script = said("1. touch export.go", "Added the export.", verdictOK)

	b.startPipeline(t, planReview)
	b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 3)
	plan, work, review := turns[0], turns[1], turns[2]
	assert.Equal(t, []string{"codemap"}, plan.MCPServers, "a plan reads: the map alone")
	assert.Equal(t, []string{"codemap", "tickets"}, work.MCPServers, "the work also has the workspace's servers")
	assert.Equal(t, []string{"codemap"}, review.MCPServers, "a review reads: the map alone")
	for _, turn := range turns {
		assert.Contains(t, turn.SystemPrompt, "THE CODE MAP")
	}

	b.place.mu.Lock()
	defer b.place.mu.Unlock()
	asked := make([]bool, 0, len(b.place.toolsAsked))
	for _, ask := range b.place.toolsAsked {
		asked = append(asked, ask.readOnly)
		assert.Equal(t, b.place.worktree, ask.root, "every step asks about the task's one worktree")
	}
	assert.Equal(t, []bool{true, false, true}, asked)
	assert.Equal(t, 3, b.place.toolsRemoved)
}

// A context step works in the folder it updates, and what it writes there is about the task's
// checkout: that is the code it is handed the map of.
func TestAContextStepIsHandedTheMapOfTheTasksCheckout(t *testing.T) {
	b := newBench(t)
	b.place.tools = withMap
	b.place.diff = "diff --git a/export.go b/export.go"
	b.engine.script = said("Added the export.", "Recorded it.")
	own := b.saved(t, writeThenRecord("Write and record"))

	b.startPipeline(t, own.ID)
	b.finished(t)

	turns := b.engine.asked()
	require.Len(t, turns, 2)
	assert.Equal(t, docsFolder, turns[1].WorkDir)

	b.place.mu.Lock()
	defer b.place.mu.Unlock()
	require.Len(t, b.place.toolsAsked, 2)
	assert.Equal(t, b.place.worktree, b.place.toolsAsked[1].root, "not the folder it works in")
}

func TestAJudgeIsHandedTheMapOfTheRepositoryItReads(t *testing.T) {
	b := newBench(t)
	b.engine.outcome = agenttasks.Outcome{Text: "Added the export."}
	b.place.diff = "diff --git a/export.go b/export.go"
	tasks := b.raced(t, twoContenders)

	b.place.readTools = &agenttasks.Toolbox{Config: "/tmp/read-mcp.json", Servers: []string{"codemap"}, Map: true}
	b.engine.script = []agenttasks.Outcome{{Text: `{"ranking":[{"id":"A","rank":1,"reason":"Smaller."},{"id":"B","rank":2,"reason":"Larger."}],"summary":"A."}`}}
	_, err := b.runner.Compare(t.Context(), tasks[0].GroupID)
	require.NoError(t, err)

	judge := b.engine.asked()[2]
	require.True(t, judge.ReadOnly)
	assert.Equal(t, "/tmp/read-mcp.json", judge.MCPConfig)
	assert.Equal(t, []string{"codemap"}, judge.MCPServers)
	assert.Contains(t, judge.SystemPrompt, "THE CODE MAP")

	b.place.mu.Lock()
	defer b.place.mu.Unlock()
	last := b.place.toolsAsked[len(b.place.toolsAsked)-1]
	assert.Equal(t, toolsAsk{repo: b.place.repo, root: b.place.repo, readOnly: true}, last)
	assert.Len(t, b.place.toolsAsked, b.place.toolsRemoved, "every toolbox handed out was taken back")
}

// The note names the map's tools for the agent to call. One the map does not serve would be a tool
// the agent looks for and does not find; the server's own source is where the names are.
func TestTheMapNoteNamesOnlyToolsTheMapServes(t *testing.T) {
	note, err := os.ReadFile(filepath.Join("prompts", "map-note.txt"))
	require.NoError(t, err)
	server, err := os.ReadFile(filepath.Join("..", "codemap", "mcp.go"))
	require.NoError(t, err)

	// A letter after the underscore: `mcp__codemap__` is the prefix, not a tool.
	named := regexp.MustCompile(`codemap_[a-z][a-z_]*`).FindAllString(string(note), -1)
	require.NotEmpty(t, named)
	for _, tool := range named {
		assert.Contains(t, string(server), `"`+tool+`"`, "map-note.txt names %s, which backend/codemap/mcp.go does not register", tool)
	}
	assert.Contains(t, string(note), "mcp__codemap__", "the prefix the engine gives the server's tools")
}
