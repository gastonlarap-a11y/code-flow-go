package archify

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Whether the code a document cites is still the code it was drawn from (ARCHIFY-011).
//
// A document that cites anything pins the commit it was checked against (`meta.repository`,
// CODEMAP-017), and every citation names a file. So what changed since is a question git answers:
// the cited files that differ between that commit and the folder as it is now. Nothing is read
// from the files themselves, and nothing says *what* changed — a diagram is out of date when the
// code under it moved, and only a person or a model reading both knows whether it still holds.

const (
	// StaleCurrent is a document none of whose cited files changed since its commit.
	StaleCurrent = "current"
	// StaleChanged is a document with at least one cited file that differs from its commit.
	StaleChanged = "stale"
	// StaleUnknown is a document that cannot be asked about: it cites nothing or pins no commit,
	// it could not be read, or this clone does not know the commit.
	StaleUnknown = "unknown"

	// maxStaleDocuments bounds one call. A folder holds a handful of these documents; the bound is
	// for the one that holds two thousand (DIAG-002's limit), which are answered as unknown past it.
	maxStaleDocuments = 200
)

// Staleness is one document's answer.
type Staleness struct {
	Path string `json:"path"`
	// State is StaleCurrent, StaleChanged or StaleUnknown.
	State string `json:"state"`
	// Revision is the commit the document pins, "" when it pins none.
	Revision string `json:"revision"`
	// Cited is how many different files the document cites.
	Cited int `json:"cited"`
	// Changed are the cited files that differ from the commit, sorted; never nil.
	Changed []string `json:"changed"`
}

// pinnedRevision is what a commit's id looks like. Anything else in a document's `revision` is not
// handed to git: a value starting with `-` would be read as an option.
var pinnedRevision = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)

// cites is what a document says about the code under it.
type cites struct {
	revision string
	files    []string
}

// Stale answers, for each document, whether a file it cites changed since the commit it pins.
//
// One unreadable document is unknown, not an error: it must not cost the others their answer.
// Git is asked once per commit, however many documents pin it.
func Stale(ctx context.Context, rt Runtime, rootPath string, paths []string) []Staleness {
	answers := make([]Staleness, 0, len(paths))
	cited := make([]cites, 0, len(paths))
	filesByRevision := map[string][]string{}
	root := ""
	for index, path := range paths {
		answer := Staleness{Path: path, State: StaleUnknown, Changed: make([]string, 0)}
		var found cites
		if index < maxStaleDocuments {
			if resolved, document, err := readDocument(rootPath, path); err == nil {
				root, found = resolved, citations(document)
			}
		}
		answer.Revision, answer.Cited = found.revision, len(found.files)
		if found.revision != "" && len(found.files) > 0 {
			filesByRevision[found.revision] = append(filesByRevision[found.revision], found.files...)
		}
		answers = append(answers, answer)
		cited = append(cited, found)
	}

	for revision, files := range filesByRevision {
		changed, known := changedSince(ctx, rt, root, revision, files)
		if !known {
			continue
		}
		for index := range answers {
			if cited[index].revision != revision || len(cited[index].files) == 0 {
				continue
			}
			answers[index].State = StaleCurrent
			for _, file := range cited[index].files {
				if changed[file] {
					answers[index].Changed = append(answers[index].Changed, file)
					answers[index].State = StaleChanged
				}
			}
		}
	}
	return answers
}

// citations reads a document's pinned commit and the files it cites, each once and sorted. A
// document that is not JSON, pins nothing or pins something that is not a commit's id cites
// nothing as far as this goes.
func citations(document []byte) cites {
	var parsed map[string]any
	if json.Unmarshal(document, &parsed) != nil {
		return cites{}
	}
	meta, _ := parsed["meta"].(map[string]any)
	repository, _ := meta["repository"].(map[string]any)
	revision, _ := repository["revision"].(string)
	if !pinnedRevision.MatchString(revision) {
		return cites{}
	}
	files := make([]string, 0, 16)
	collectSources(parsed, &files)
	slices.Sort(files)
	return cites{revision: revision, files: slices.Compact(files)}
}

// collectSources gathers the `path` of every entry of every `sources` list, wherever in the
// document it is: each diagram type keeps its elements under names of its own (`types`,
// `components`, `messages`…), and all of them cite the same way.
func collectSources(value any, files *[]string) {
	switch typed := value.(type) {
	case map[string]any:
		for key, inner := range typed {
			if key == "sources" {
				addSources(inner, files)
				continue
			}
			collectSources(inner, files)
		}
	case []any:
		for _, inner := range typed {
			collectSources(inner, files)
		}
	}
}

// addSources adds the files one `sources` list names. A path that is not a plain relative one —
// absolute, or climbing out with `..` — is not a file of the repository and is left out.
func addSources(value any, files *[]string) {
	list, _ := value.([]any)
	for _, entry := range list {
		source, _ := entry.(map[string]any)
		path, _ := source["path"].(string)
		path = strings.TrimSpace(path)
		if path != "" && filepath.IsLocal(filepath.FromSlash(path)) {
			*files = append(*files, filepath.ToSlash(filepath.Clean(filepath.FromSlash(path))))
		}
	}
}

// changedSince answers which of files differ between revision and the folder as it is now —
// committed since, staged or only edited — and false when git cannot say: not a checkout, or a
// commit this clone does not have.
//
// `--relative` keeps both the paths asked about and the ones answered relative to root, which is
// what a document's citations are written against.
func changedSince(ctx context.Context, rt Runtime, root, revision string, files []string) (map[string]bool, bool) {
	slices.Sort(files)
	files = slices.Compact(files)
	args := append([]string{"diff", "--name-only", "-z", "--relative", revision, "--"}, files...)
	out, err := git(ctx, rt, root, args...)
	if err != nil {
		return nil, false
	}
	changed := make(map[string]bool, 8)
	for name := range strings.SplitSeq(out, "\x00") {
		if name != "" {
			changed[name] = true
		}
	}
	return changed, true
}
