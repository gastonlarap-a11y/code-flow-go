package agenttasks

import (
	"embed"
	"fmt"
	"strings"
)

// What the package tells an agent, kept as text files rather than string literals: a prompt is
// prose that is read and changed as prose, and a diff of one should read like a diff of prose.

//go:embed prompts/*.txt
var promptFiles embed.FS

// briefs are the prompts by name, read once: they are embedded, so a missing one is a build mistake
// the package's own test catches.
var briefs = readBriefs()

func readBriefs() map[string]string {
	entries, err := promptFiles.ReadDir("prompts")
	if err != nil {
		panic(fmt.Sprintf("agenttasks: reading the embedded prompts: %v", err)) // composition-time: the files are embedded
	}
	out := make(map[string]string, len(entries))
	for _, entry := range entries {
		text, err := promptFiles.ReadFile("prompts/" + entry.Name())
		if err != nil {
			panic(fmt.Sprintf("agenttasks: reading prompt %s: %v", entry.Name(), err)) // composition-time, as above
		}
		out[strings.TrimSuffix(entry.Name(), ".txt")] = strings.TrimSpace(string(text))
	}
	return out
}

// brief is one of the package's prompts by its file's name, without the extension.
func brief(name string) string { return briefs[name] }
