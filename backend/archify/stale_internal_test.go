package archify

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/repomap"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/proc"
)

// gitIn runs git in root and answers what it printed, trimmed.
func gitIn(t *testing.T, rt Runtime, root string, args ...string) string {
	t.Helper()
	cmd := proc.Command(t.Context(), "git", append([]string{"-C", root}, args...)...)
	cmd.Env = proc.Environment(rt.Path)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

// citing is an Archify document that pins revision and cites files, the way each diagram type
// does: under names of its own, at different depths.
func citing(revision string, files ...string) string {
	components := make([]map[string]any, 0, len(files))
	for _, file := range files {
		components = append(components, map[string]any{"id": file, "sources": []map[string]any{{"path": file, "line": 1}}})
	}
	document := map[string]any{
		"schema_version": 1,
		"diagram_type":   "architecture",
		"meta":           map[string]any{"title": "shop"},
		"components":     components[:len(components)/2],
		"boundaries":     []map[string]any{{"id": "b", "members": components[len(components)/2:]}},
	}
	if revision != "" {
		document["meta"] = map[string]any{"title": "shop", "repository": map[string]any{"url": "https://github.com/acme/shop.git", "revision": revision}}
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		panic(err) // a map of strings always encodes
	}
	return string(encoded)
}

func TestStaleSaysWhichCitedFilesChangedSinceTheCommit(t *testing.T) {
	rt := Runtime{Path: filepath.SplitList(os.Getenv("PATH"))}
	root := committedRepo(t, rt, map[string]string{
		"api/orders.go":  "package api\n",
		"api/cart.go":    "package api\n",
		"web/page.ts":    "export const page = 1;\n",
		"web/unused.ts":  "export const unused = 1;\n",
		"docs/readme.md": "# shop\n",
	})
	pinned := gitIn(t, rt, root, "rev-parse", "HEAD")

	write := func(path, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(path))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o750))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o600))
	}
	write("codemap/current.archify.json", citing(pinned, "web/page.ts", "docs/readme.md"))
	write("codemap/stale.archify.json", citing(pinned, "api/orders.go", "api/cart.go", "web/page.ts", "web/unused.ts"))
	write("codemap/unpinned.archify.json", citing("", "api/orders.go"))
	write("codemap/citing-nothing.archify.json", citing(pinned))
	write("codemap/unknown-commit.archify.json", citing(strings.Repeat("0", 40), "api/orders.go"))
	write("codemap/option.archify.json", citing("--output=owned", "api/orders.go"))
	write("codemap/outside.archify.json", citing(pinned, "../elsewhere/secret.go", "/etc/passwd", "api/orders.go"))
	write("codemap/broken.archify.json", "{not json")

	// Since the commit: one cited file committed again, one only edited, one deleted.
	write("api/orders.go", "package api\n\nfunc Orders() {}\n")
	gitIn(t, rt, root, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-qam", "orders")
	write("api/cart.go", "package api\n\nfunc Cart() {}\n")
	require.NoError(t, os.Remove(filepath.Join(root, "web", "unused.ts")))

	paths := []string{
		"codemap/current.archify.json", "codemap/stale.archify.json", "codemap/unpinned.archify.json",
		"codemap/citing-nothing.archify.json", "codemap/unknown-commit.archify.json", "codemap/option.archify.json",
		"codemap/outside.archify.json", "codemap/broken.archify.json", "codemap/missing.archify.json", "../escape.archify.json",
	}
	answers := Stale(t.Context(), rt, root, paths)
	require.Len(t, answers, len(paths), "one answer a document, in the order asked")
	require.NoError(t, jsonwire.AssertNoNilSlices(answers))

	byPath := map[string]Staleness{}
	for index, answer := range answers {
		assert.Equal(t, paths[index], answer.Path)
		byPath[answer.Path] = answer
	}
	tests := []struct {
		path    string
		state   string
		cited   int
		changed []string
		pins    bool
	}{
		{"codemap/current.archify.json", StaleCurrent, 2, []string{}, true},
		{"codemap/stale.archify.json", StaleChanged, 4, []string{"api/cart.go", "api/orders.go", "web/unused.ts"}, true},
		{"codemap/unpinned.archify.json", StaleUnknown, 0, []string{}, false},
		{"codemap/citing-nothing.archify.json", StaleUnknown, 0, []string{}, true},
		{"codemap/unknown-commit.archify.json", StaleUnknown, 1, []string{}, true},
		{"codemap/option.archify.json", StaleUnknown, 0, []string{}, false},
		{"codemap/outside.archify.json", StaleChanged, 1, []string{"api/orders.go"}, true},
		{"codemap/broken.archify.json", StaleUnknown, 0, []string{}, false},
		{"codemap/missing.archify.json", StaleUnknown, 0, []string{}, false},
		{"../escape.archify.json", StaleUnknown, 0, []string{}, false},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			answer := byPath[test.path]
			assert.Equal(t, test.state, answer.State)
			assert.Equal(t, test.cited, answer.Cited)
			assert.Equal(t, test.changed, answer.Changed)
			assert.Equal(t, test.pins, answer.Revision != "")
		})
	}
	assert.NoFileExists(t, filepath.Join(root, "owned"), "a revision is never read as an option")
}

func TestStaleIsUnknownOutsideACheckoutAndPastTheBound(t *testing.T) {
	rt := Runtime{Path: filepath.SplitList(os.Getenv("PATH"))}
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	document := citing(strings.Repeat("a", 40), "api/orders.go")
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.archify.json"), []byte(document), 0o600))

	answers := Stale(t.Context(), rt, root, []string{"a.archify.json"})
	require.Len(t, answers, 1)
	assert.Equal(t, StaleUnknown, answers[0].State, "a folder git does not know says nothing")
	assert.Equal(t, 1, answers[0].Cited)

	many := make([]string, maxStaleDocuments+3)
	for index := range many {
		many[index] = "a.archify.json"
	}
	answers = Stale(t.Context(), rt, root, many)
	require.Len(t, answers, len(many))
	assert.Equal(t, 1, answers[maxStaleDocuments-1].Cited, "read up to the bound")
	assert.Equal(t, 0, answers[maxStaleDocuments].Cited, "and not past it")

	assert.Empty(t, Stale(t.Context(), rt, root, nil))
}

func TestTheStaleCommandAnswersAListNeverNull(t *testing.T) {
	registry := bridge.NewRegistry()
	Register(registry, Deps{Runtime: func() Runtime { return Runtime{} }, Maps: repomap.NewService(t.TempDir())})

	none, err := invoke(t, registry, "archify_stale", map[string]any{"rootPath": t.TempDir(), "paths": []string{}})
	require.NoError(t, err)
	assert.Equal(t, "[]", none)

	one, err := invoke(t, registry, "archify_stale", map[string]any{"rootPath": t.TempDir(), "paths": []string{"gone.archify.json"}})
	require.NoError(t, err)
	assert.JSONEq(t, `[{"path":"gone.archify.json","state":"unknown","revision":"","cited":0,"changed":[]}]`, one)

	_, err = invoke(t, registry, "archify_stale", map[string]any{"rootPath": t.TempDir()})
	require.EqualError(t, err, "missing required parameter 'paths'")
}
