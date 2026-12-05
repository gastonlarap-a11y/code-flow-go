package workspaces_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/workspaces"
)

// write puts a file under root, making the folders above it.
func write(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// skippedBy is the account's files by path, with why each was not read ("" when it was).
func skippedBy(read workspaces.FolderContext) map[string]string {
	out := make(map[string]string, len(read.Files))
	for _, file := range read.Files {
		out[file.Path] = file.Skipped
	}
	return out
}

func TestReadFolderContextReadsWhatThePatternsName(t *testing.T) {
	root := t.TempDir()
	write(t, root, "README.md", "The readme.")
	write(t, root, "decisions/ADR-001.md", "Use queues.")
	write(t, root, "decisions/old/ADR-000.MD", "Superseded.")
	write(t, root, "decisions/notes.txt", "A note.")
	write(t, root, "src/main.go", "package main")
	write(t, root, "node_modules/pkg/README.md", "Never read.")

	tests := []struct {
		name     string
		patterns string
		want     []string
	}{
		{"no pattern is the folder's Markdown", "", []string{"README.md", "decisions/ADR-001.md", "decisions/old/ADR-000.MD"}},
		{"a name pattern matches at any depth", "ADR-*.md", []string{"decisions/ADR-001.md", "decisions/old/ADR-000.MD"}},
		{"a folder holds the match under it, at any depth", "decisions/*", []string{"decisions/ADR-001.md", "decisions/notes.txt", "decisions/old/ADR-000.MD"}},
		{"several, by comma or line", "README.md,\n src/*.go ", []string{"README.md", "src/main.go"}},
		{"a pattern that matches nothing", "*.rst", []string{}},
		{"a malformed pattern matches nothing", "[", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			read, err := workspaces.ReadFolderContext(t.Context(), root, tt.patterns, workspaces.MaxFolderContextChars)
			require.NoError(t, err)

			paths := make([]string, 0, len(read.Files))
			for _, file := range read.Files {
				paths = append(paths, file.Path)
				assert.Contains(t, read.Content, "--- "+file.Path+" ---", "each file under a line naming it")
			}
			assert.Equal(t, tt.want, paths)
			require.NoError(t, jsonwire.AssertNoNilSlices(read))
		})
	}
}

func TestReadFolderContextLeavesOutWhatIsNotForAPrompt(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.md", "Kept.")
	write(t, root, ".env", "TOKEN=s3cret")
	write(t, root, "certs/server.pem", "-----BEGIN PRIVATE KEY-----")
	write(t, root, "logo.png", "\x89PNG\x00\x00binary")
	write(t, root, "latin1.txt", "caf\xe9")

	read, err := workspaces.ReadFolderContext(t.Context(), root, "*", workspaces.MaxFolderContextChars)
	require.NoError(t, err)

	assert.Equal(t, map[string]string{
		"a.md": "", ".env": "secret", "certs/server.pem": "secret", "logo.png": "binary", "latin1.txt": "binary",
	}, skippedBy(read))
	assert.NotContains(t, read.Content, "s3cret")
	assert.NotContains(t, read.Content, "PRIVATE KEY")
	assert.Contains(t, read.Content, "Kept.")
}

func TestReadFolderContextStopsAtItsBudgetAndSaysSo(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.md", strings.Repeat("a", 300))
	write(t, root, "b.md", strings.Repeat("b", 300))
	write(t, root, "c.md", strings.Repeat("c", 300))

	read, err := workspaces.ReadFolderContext(t.Context(), root, "", 400)
	require.NoError(t, err)

	require.Len(t, read.Files, 3)
	assert.False(t, read.Files[0].Cut)
	assert.True(t, read.Files[1].Cut, "the file that crosses the budget is read up to it")
	assert.Equal(t, "budget", read.Files[2].Skipped)
	assert.Contains(t, read.Content, "the rest of this file was left out")
	assert.Contains(t, read.Content, "1 more file(s) of this folder were left out")
	assert.NotContains(t, read.Content, "ccc")
	assert.Equal(t, workspaces.MaxFolderContextChars, read.Limit)

	t.Run("a file longer than its own bound is read to there", func(t *testing.T) {
		big := t.TempDir()
		write(t, big, "big.md", strings.Repeat("é", 40_000)) // 80 000 bytes
		read, err := workspaces.ReadFolderContext(t.Context(), big, "", workspaces.MaxFolderContextChars)
		require.NoError(t, err)
		require.Len(t, read.Files, 1)
		assert.True(t, read.Files[0].Cut)
		assert.Empty(t, read.Files[0].Skipped, "a cut inside a character does not make the file binary")
	})

	t.Run("a folder that is gone is an error, not an empty context", func(t *testing.T) {
		_, err := workspaces.ReadFolderContext(t.Context(), filepath.Join(root, "nowhere"), "", 400)
		require.Error(t, err)
	})
}

func TestAReviewContextCanBeReadFromAContextFolder(t *testing.T) {
	store := newStore(t)
	w := seedWorkspace(t, store)
	other, err := store.CreateWorkspace(t.Context(), "Other", "folder", "#6366f1", nil)
	require.NoError(t, err)

	docs := t.TempDir()
	write(t, docs, "decisions/ADR-001.md", "Use queues.")
	write(t, docs, "README.md", "The readme.")
	folder, err := store.UpsertContextFolder(t.Context(), nil, workspaces.ContextFolder{WorkspaceID: w.ID, Path: docs, Enabled: true})
	require.NoError(t, err)
	foreign, err := store.UpsertContextFolder(t.Context(), nil, workspaces.ContextFolder{WorkspaceID: other.ID, Path: t.TempDir(), Enabled: true})
	require.NoError(t, err)

	_, err = store.UpsertReviewContext(t.Context(), nil, w.ID, "Pasted", "Be kind.", true, workspaces.ReviewContextSource{})
	require.NoError(t, err)
	fed, err := store.UpsertReviewContext(t.Context(), nil, w.ID, "Decisions", "Binding.", true,
		workspaces.ReviewContextSource{FolderID: folder.ID, Patterns: " decisions/*.md "})
	require.NoError(t, err)
	assert.Equal(t, folder.ID, fed.FolderID)
	assert.Equal(t, "decisions/*.md", fed.Patterns)

	t.Run("the stored row keeps its own text; the prompt gets the folder's", func(t *testing.T) {
		stored, err := store.ListReviewContexts(t.Context(), w.ID)
		require.NoError(t, err)
		require.Len(t, stored, 2)
		assert.Equal(t, "Binding.", stored[1].Content)
		assert.Equal(t, folder.ID, stored[1].FolderID)

		briefed, err := store.ReviewContextsForPrompt(t.Context(), w.ID)
		require.NoError(t, err)
		require.Len(t, briefed, 2)
		assert.Equal(t, "Be kind.", briefed[0].Content)
		assert.True(t, strings.HasPrefix(briefed[1].Content, "Binding.\n(read from "+docs+")"))
		assert.Contains(t, briefed[1].Content, "--- decisions/ADR-001.md ---\nUse queues.")
		assert.NotContains(t, briefed[1].Content, "The readme.")
	})

	t.Run("a folder switched off or gone leaves the context out, and the review goes on", func(t *testing.T) {
		folder.Enabled = false
		_, err := store.UpsertContextFolder(t.Context(), &folder.ID, folder)
		require.NoError(t, err)
		briefed, err := store.ReviewContextsForPrompt(t.Context(), w.ID)
		require.NoError(t, err)
		assert.Empty(t, briefed[1].Content)

		require.NoError(t, store.DeleteContextFolder(t.Context(), folder.ID))
		briefed, err = store.ReviewContextsForPrompt(t.Context(), w.ID)
		require.NoError(t, err)
		assert.Empty(t, briefed[1].Content)
		assert.Equal(t, "Be kind.", briefed[0].Content)
	})

	t.Run("another workspace's folder is refused", func(t *testing.T) {
		_, err := store.UpsertReviewContext(t.Context(), nil, w.ID, "Theirs", "", true, workspaces.ReviewContextSource{FolderID: foreign.ID})
		require.ErrorIs(t, err, workspaces.ErrContextFolderNotInWorkspace)
	})

	t.Run("without a folder the patterns mean nothing and are not kept", func(t *testing.T) {
		plain, err := store.UpsertReviewContext(t.Context(), nil, w.ID, "Plain", "x", true, workspaces.ReviewContextSource{Patterns: "*.md"})
		require.NoError(t, err)
		assert.Empty(t, plain.Patterns)
	})

	t.Run("the preview is the account of what would be read", func(t *testing.T) {
		preview, err := store.PreviewFolderContext(t.Context(), foreign.ID, "")
		require.NoError(t, err)
		assert.Empty(t, preview.Files)
		require.NoError(t, jsonwire.AssertNoNilSlices(preview))
	})
}
