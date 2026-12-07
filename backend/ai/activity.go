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
	// Refused are the calls the engine would not make because nothing approved them (AI-066), each
	// once, in the order they were refused.
	Refused []Refusal
}

// Refusal is one call an engine refused for want of an approval nobody was there to give.
type Refusal struct {
	// Tool is the engine's own name for the tool.
	Tool string
	// What is what it was called with — the command, the address, the path; "" when the engine
	// did not say.
	What string
	// Outside reports a command that asked to run outside the engine's sandbox (AI-067): it was
	// refused for that, whatever the command is.
	Outside bool
}

// The bounds of what is remembered of a run's refusals: a turn that is refused the same command in
// a loop is told apart by one entry, and a command is long enough at a line.
const (
	maxRefusals    = 20
	maxRefusalText = 300
)

// withRefused is activity with the run's refusals added, each once and no more than maxRefusals;
// activity itself when there are none. A run that called nothing and was refused something still
// has that to show, so a nil activity becomes one.
func withRefused(activity *Activity, refused []Refusal) *Activity {
	if len(refused) == 0 {
		return activity
	}
	if activity == nil {
		activity = &Activity{Tools: map[string]int{}}
	}
	// By what was asked, not by where it was to run: the same command refused inside the sandbox
	// and then outside it is one refusal, which asked to leave it.
	type asked struct{ tool, what string }
	seen := make(map[asked]int, len(refused))
	for _, refusal := range refused {
		refusal.Tool = strings.TrimSpace(refusal.Tool)
		refusal.What = truncate(strings.TrimSpace(refusal.What), maxRefusalText)
		if refusal.Tool == "" {
			continue
		}
		key := asked{refusal.Tool, refusal.What}
		if at, dup := seen[key]; dup {
			activity.Refused[at].Outside = activity.Refused[at].Outside || refusal.Outside
			continue
		}
		if len(activity.Refused) >= maxRefusals {
			continue
		}
		seen[key] = len(activity.Refused)
		activity.Refused = append(activity.Refused, refusal)
	}
	return activity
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
