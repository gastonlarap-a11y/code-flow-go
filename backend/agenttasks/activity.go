package agenttasks

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
)

// What a turn is remembered to have done (TASK-029).
//
// A turn's answer says what the agent concluded; it does not say what the agent looked at. A person
// who pointed it at a context folder wants to know it went there, and reading the engine's own
// transcript to find out is not something to ask of them. So a finished turn keeps a summary: the
// tools it called, and how many files it read under each place it could reach.

// Seen is what the engine said a turn did: its tool calls counted and the files it read.
type Seen struct {
	Tools map[string]int
	Read  []string
	// Refused are the calls the engine would not make for want of an approval (TASK-040).
	Refused []Refused
}

// Refused is one call a turn was refused: nobody was there to approve it, and no rule of the
// workspace's allowed it (TASK-040).
type Refused struct {
	// Tool is the engine's name for the tool: `Bash`, `WebFetch`, `WebSearch`.
	Tool string `json:"tool"`
	// What is what it was called with — the command, the address; "" when the engine did not say.
	What string `json:"what"`
	// Outside reports a command that asked to run outside the engine's sandbox (TASK-044). False
	// on every refusal kept before 3.40.
	Outside bool `json:"outside"`
}

// decidable are the refusals of a turn that are the person's to decide on (TASK-044): everything
// but a commit and a push, which every turn is refused and told it is — an agent that tried one
// anyway was stopped by the rule doing its work, and there is nothing to allow.
func decidable(activity *Activity) []Refused {
	if activity == nil {
		return nil
	}
	out := make([]Refused, 0, len(activity.Refused))
	for _, refusal := range activity.Refused {
		if refusal.Tool != "Bash" || !recordsOrSends(refusal.What) {
			out = append(out, refusal)
		}
	}
	return out
}

// recordsOrSends reports whether any command of a shell line is `git commit` or `git push`, as
// the fixed denials match them: by the words a command starts with, in any part of a line that
// chains several.
func recordsOrSends(line string) bool {
	for _, command := range commandBreaks.Split(line, -1) {
		words := strings.Fields(command)
		if len(words) >= 2 && words[0] == "git" && (words[1] == "commit" || words[1] == "push") {
			return true
		}
	}
	return false
}

// commandBreaks are what separates the commands of one shell line.
var commandBreaks = regexp.MustCompile(`&&|\|\||[;|\n]`)

// ToolCount is how often a turn called one tool.
type ToolCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// ReadGroup is how many files a turn read under one place.
type ReadGroup struct {
	// Root is the folder: where the turn worked, one of the workspace's context folders, or ""
	// for files outside all of them.
	Root string `json:"root"`
	// Kind says which of the three Root is: `work`, `context` or `elsewhere`.
	Kind  string `json:"kind"`
	Files int    `json:"files"`
}

// The three kinds of place a file a turn read can be under.
const (
	ReadWork      = "work"
	ReadContext   = "context"
	ReadElsewhere = "elsewhere"
)

// Activity is a turn's summary, as the renderer reads it.
type Activity struct {
	// Tools is most called first, then by name.
	Tools []ToolCount `json:"tools"`
	// Reads is where the turn worked, then every context folder it could reach — one it read
	// nothing in included, which is the answer the summary exists for — then elsewhere, when any.
	Reads []ReadGroup `json:"reads"`
	// Refused is what the turn was refused, in the order it was (TASK-040).
	Refused []Refused `json:"refused"`
	// Undone is how many files a turn that was only to read left in its checkout, which were
	// removed when it ended (TASK-039); 0 for every other turn.
	Undone int `json:"undone"`
}

// summarise turns what the engine said into the turn's summary; nil when it said nothing.
func summarise(seen *Seen, workDir string, folders []extradirs.Dir) *Activity {
	if seen == nil || (len(seen.Tools) == 0 && len(seen.Refused) == 0) {
		return nil
	}
	activity := &Activity{
		Tools:   make([]ToolCount, 0, len(seen.Tools)),
		Reads:   make([]ReadGroup, 0, len(folders)+2),
		Refused: append(make([]Refused, 0, len(seen.Refused)), seen.Refused...),
	}
	for name, count := range seen.Tools {
		activity.Tools = append(activity.Tools, ToolCount{Name: name, Count: count})
	}
	slices.SortFunc(activity.Tools, func(a, b ToolCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Name, b.Name))
	})

	activity.Reads = append(activity.Reads, ReadGroup{Root: filepath.Clean(workDir), Kind: ReadWork})
	for _, folder := range folders {
		activity.Reads = append(activity.Reads, ReadGroup{Root: filepath.Clean(folder.Path), Kind: ReadContext})
	}
	elsewhere := 0
	for _, file := range seen.Read {
		if !filepath.IsAbs(file) {
			file = filepath.Join(workDir, file) // an engine that names a file from where it works
		}
		if at := deepestRoot(activity.Reads, filepath.Clean(file)); at >= 0 {
			activity.Reads[at].Files++
		} else {
			elsewhere++
		}
	}
	if elsewhere > 0 {
		activity.Reads = append(activity.Reads, ReadGroup{Kind: ReadElsewhere, Files: elsewhere})
	}
	return activity
}

// deepestRoot is the group whose folder holds file, the innermost when one folder is inside
// another; -1 when none does.
func deepestRoot(groups []ReadGroup, file string) int {
	found := -1
	for i, group := range groups {
		if !within(group.Root, file) {
			continue
		}
		if found < 0 || len(group.Root) > len(groups[found].Root) {
			found = i
		}
	}
	return found
}

func within(root, file string) bool {
	return file == root || strings.HasPrefix(file, root+string(filepath.Separator))
}

// encodeActivity is the summary as its column holds it: JSON, "" for none.
func encodeActivity(activity *Activity) string {
	if activity == nil {
		return ""
	}
	raw, err := json.Marshal(activity)
	if err != nil {
		return "" // two slices of plain fields: it cannot fail, and no summary is a fair answer if it did
	}
	return string(raw)
}

// decodeActivity reads the column back; nil for none and for what cannot be read, which is a turn
// without a summary and nothing worse.
func decodeActivity(stored string) *Activity {
	if stored == "" {
		return nil
	}
	var activity Activity
	if json.Unmarshal([]byte(stored), &activity) != nil {
		return nil
	}
	if activity.Tools == nil {
		activity.Tools = []ToolCount{}
	}
	if activity.Reads == nil {
		activity.Reads = []ReadGroup{}
	}
	if activity.Refused == nil {
		activity.Refused = []Refused{} // every turn kept before 3.37
	}
	return &activity
}
