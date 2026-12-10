package diagram_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
	"github.com/gastonlarap-a11y/code-flow/backend/diagram"
)

func registryFor(t *testing.T) *bridge.Registry {
	t.Helper()

	registry := bridge.NewRegistry()
	diagram.Register(registry)
	registry.Seal()
	return registry
}

func invoke(t *testing.T, registry *bridge.Registry, name string, params map[string]any) (any, error) {
	t.Helper()

	handler, found := registry.Lookup(name)
	require.True(t, found, "%s is not registered", name)

	raw, err := json.Marshal(params)
	require.NoError(t, err)
	return handler(t.Context(), bridge.NewParams(raw))
}

// write creates a file and every directory above it.
func write(t *testing.T, root string, parts ...string) {
	t.Helper()

	path := filepath.Join(append([]string{root}, parts...)...)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(`{"schema":"codeflow.diagram/1"}`), 0o600))
}

func TestTheTwoCommandsAreRegistered(t *testing.T) {
	registry := registryFor(t)

	for _, name := range []string{"diagram_list_documents", "diagram_delete_document"} {
		_, found := registry.Lookup(name)
		assert.True(t, found, name)
	}
	assert.Equal(t, 2, registry.Len(), "finding documents and deleting one; everything else is a file command")
}

func TestListDocumentsFindsOnlyDiagrams(t *testing.T) {
	root := t.TempDir()

	write(t, root, "checkout.mmd")
	write(t, root, "flows", "onboarding.mmd")
	write(t, root, "codemap", "shop-class.archify.json")
	write(t, root, "package.json")
	write(t, root, "n8n.workflow.json")
	write(t, root, "schema.dbml")
	write(t, root, "node_modules", "ignored.mmd")

	found, err := diagram.ListDocuments(t.Context(), root)
	require.NoError(t, err)

	assert.Equal(t, []string{"checkout.mmd", "codemap/shop-class.archify.json", "flows/onboarding.mmd"}, found,
		"Archify documents by their one suffix, never any JSON that merely names a diagram type")
}

// The shape the renderer receives, asserted through the bridge rather than through the Go
// signature: `rootPath` is the renderer's spelling, and an empty folder has to arrive as `[]` and
// never as `null` — a nil slice would crash the picker's `.map` on the one case that is most
// common, a project with no diagrams yet.
func TestTheCommandCrossesInTheRenderersShape(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.mmd")

	registry := registryFor(t)

	answer, err := invoke(t, registry, "diagram_list_documents", map[string]any{"rootPath": root})
	require.NoError(t, err)

	encoded, err := json.Marshal(answer)
	require.NoError(t, err)
	assert.JSONEq(t, `["a.mmd"]`, string(encoded))
}

func TestAnEmptyFolderAnswersAnEmptyArray(t *testing.T) {
	registry := registryFor(t)

	answer, err := invoke(t, registry, "diagram_list_documents", map[string]any{"rootPath": t.TempDir()})
	require.NoError(t, err)

	encoded, err := json.Marshal(answer)
	require.NoError(t, err)
	assert.JSONEq(t, `[]`, string(encoded), "never null: the renderer maps over this")
}

func TestAMissingParameterIsNamed(t *testing.T) {
	registry := registryFor(t)

	_, err := invoke(t, registry, "diagram_list_documents", map[string]any{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing required parameter 'rootPath'")
}

func TestAFolderThatIsNotOneIsRefused(t *testing.T) {
	registry := registryFor(t)

	_, err := invoke(t, registry, "diagram_list_documents",
		map[string]any{"rootPath": filepath.Join(t.TempDir(), "nowhere")})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "no such folder: ")
}

func TestDeleteDocumentRemovesOnlyADocument(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	write(t, outside, "secret.mmd")

	write(t, root, "checkout.mmd")
	write(t, root, "flows", "Onboarding.MMD")
	write(t, root, "codemap", "shop-class.archify.json")
	write(t, root, "package.json")
	write(t, root, "folder.mmd", "inside.txt")
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret.mmd"), filepath.Join(root, "link.mmd")))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "away")))

	tests := []struct {
		name    string
		relPath string
		refusal string // "" when the document is deleted
		stays   string // what must still exist after a refusal
	}{
		{name: "a Mermaid document", relPath: "checkout.mmd"},
		{name: "in a folder, whatever the case of its suffix", relPath: "flows/Onboarding.MMD"},
		{name: "an Archify document", relPath: "codemap/shop-class.archify.json"},
		{
			name: "a file that is not a document", relPath: "package.json",
			refusal: "not a diagram document: package.json", stays: filepath.Join(root, "package.json"),
		},
		{name: "a name that is only the suffix", relPath: ".mmd", refusal: "not a diagram document: .mmd"},
		{
			name: "a directory named like one", relPath: "folder.mmd",
			refusal: "not a diagram document: folder.mmd", stays: filepath.Join(root, "folder.mmd", "inside.txt"),
		},
		{
			name: "a link named like one", relPath: "link.mmd",
			refusal: "not a diagram document: link.mmd", stays: filepath.Join(outside, "secret.mmd"),
		},
		{
			name: "a path that climbs out", relPath: "../" + filepath.Base(outside) + "/secret.mmd",
			refusal: "path escapes the folder", stays: filepath.Join(outside, "secret.mmd"),
		},
		{
			name: "an absolute path", relPath: filepath.Join(outside, "secret.mmd"),
			refusal: "path escapes the folder", stays: filepath.Join(outside, "secret.mmd"),
		},
		{
			name: "through a linked folder", relPath: "away/secret.mmd",
			refusal: "away/secret.mmd", stays: filepath.Join(outside, "secret.mmd"),
		},
		{name: "one that is not there", relPath: "gone.mmd", refusal: "no such document: gone.mmd"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := diagram.DeleteDocument(root, test.relPath)

			if test.refusal == "" {
				require.NoError(t, err)
				assert.NoFileExists(t, filepath.Join(root, filepath.FromSlash(test.relPath)))
				return
			}
			require.ErrorContains(t, err, test.refusal)
			if test.stays != "" {
				assert.FileExists(t, test.stays)
			}
		})
	}

	assert.DirExists(t, filepath.Join(root, "flows"), "the folder a document sat in stays")
}

func TestDeleteDocumentThroughTheCommand(t *testing.T) {
	registry := registryFor(t)
	root := t.TempDir()
	write(t, root, "checkout.mmd")

	result, err := invoke(t, registry, "diagram_delete_document", map[string]any{"rootPath": root, "relPath": "checkout.mmd"})
	require.NoError(t, err)
	assert.Nil(t, result)
	assert.NoFileExists(t, filepath.Join(root, "checkout.mmd"))

	_, err = invoke(t, registry, "diagram_delete_document", map[string]any{"rootPath": filepath.Join(root, "missing"), "relPath": "a.mmd"})
	require.ErrorContains(t, err, "no such folder")

	_, err = invoke(t, registry, "diagram_delete_document", map[string]any{"rootPath": root})
	require.ErrorContains(t, err, "relPath")
}
