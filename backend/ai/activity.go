package ai

import (
	"maps"
	"slices"
	"strings"
)

// What a run is remembered to have done (TASK-029).
//
// The activity log is live and is not kept: a finished run leaves its answer and nothing of how it
// got there. That is too little for one question a person asks of an agent's answer — did it read
// what I pointed it at? — so a run counts the tools it called and keeps the files it read, both
// taken from the same events the log shows.

// maxActivityFiles bounds the files a run is remembered to have read. A turn reads tens of files;
// one that reads thousands is told apart by its count of calls, not by their names.
const maxActivityFiles = 500

// Activity is what a run did, as far as its engine said.
type Activity struct {
	// Tools counts the calls of each tool, by the engine's own name for it.
	Tools map[string]int
	// Read is the files the run read, each once, in the order it first read them.
	Read []string
}

// reads reports whether a tool call is the reading of one file. Claude's `Read` and opencode's
// `read`; a search (`Grep`, `Glob`) names where it looked, not what was read.
func reads(call toolCall) bool {
	return strings.EqualFold(call.Name, "read") && call.Arg != "" && !strings.HasSuffix(call.Arg, "…")
}

// tally adds a line's tool calls to what the run did.
func (run *Run) tally(calls []toolCall) {
	if len(calls) == 0 {
		return
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	if run.tools == nil {
		run.tools = make(map[string]int, 8)
		run.readSeen = make(map[string]struct{}, 16)
	}
	for _, call := range calls {
		run.tools[call.Name]++
		if !reads(call) {
			continue
		}
		if _, seen := run.readSeen[call.Arg]; seen || len(run.read) >= maxActivityFiles {
			continue
		}
		run.readSeen[call.Arg] = struct{}{}
		run.read = append(run.read, call.Arg)
	}
}

// Activity is what the run did so far; nil when its engine named no tool call, which is every
// engine that does not stream events and every run that only answered.
func (run *Run) Activity() *Activity {
	if run == nil {
		return nil
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	if len(run.tools) == 0 {
		return nil
	}
	return &Activity{Tools: maps.Clone(run.tools), Read: slices.Clone(run.read)}
}
