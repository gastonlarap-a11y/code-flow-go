package workspaces_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/docwalk"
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

// A folder with more files than the walk lists must still give up the ones a pattern names: the
// pattern's own folder is where the walk starts.
func TestReadFolderContextFindsItsFilesInALargeFolder(t *testing.T) {
	root := t.TempDir()
	for i := range docwalk.MaxDocuments + 5 {
		write(t, root, fmt.Sprintf("assets/icon-%04d.svg", i), "x")
	}
	write(t, root, "projects/one/decisions/ADR-001.md", "Use queues.")
	write(t, root, "projects/one/pending/gaps.md", "A gap.")

	tests := []struct {
		name     string
		patterns string
		want     []string
	}{
		{"under the pattern's folder", "projects/one/decisions/*.md", []string{"projects/one/decisions/ADR-001.md"}},
		{"one file by its path", "projects/one/pending/gaps.md", []string{"projects/one/pending/gaps.md"}},
		{"two patterns, two folders", "projects/one/pending/*.md, projects/one/decisions/*.md",
			[]string{"projects/one/decisions/ADR-001.md", "projects/one/pending/gaps.md"}},
		{"a folder outside the root names nothing", "../*.md", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			read, err := workspaces.ReadFolderContext(t.Context(), root, tt.patterns, workspaces.MaxFolderContextChars)
			require.NoError(t, err)

			paths := make([]string, 0, len(read.Files))
			for _, file := range read.Files {
				paths = append(paths, file.Path)
			}
			assert.Equal(t, tt.want, paths)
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

// REVIEW-057: a context can be one project's alone, so one repository's documents do not brief the
// review of another in the same workspace.
func TestAReviewContextCanBeOneProjectsAlone(t *testing.T) {
	store := newStore(t)
	w := seedWorkspace(t, store)
	mine := seedProject(t, store, w.ID)
	theirs, err := store.CreateProject(t.Context(), workspaces.NewProject{
		WorkspaceID: w.ID, Name: "Other repo", LocalPath: "/repos/other", Icon: "git-branch",
	})
	require.NoError(t, err)
	other, err := store.CreateWorkspace(t.Context(), "Other", "folder", "#6366f1", nil)
	require.NoError(t, err)
	foreign := seedProject(t, store, other.ID)

	_, err = store.UpsertReviewContext(t.Context(), nil, w.ID, "Everyone's", "Be kind.", true, workspaces.ReviewContextSource{})
	require.NoError(t, err)
	scoped, err := store.UpsertReviewContext(t.Context(), nil, w.ID, "Mine", "My decisions.", true,
		workspaces.ReviewContextSource{ProjectID: mine.ID})
	require.NoError(t, err)
	assert.Equal(t, mine.ID, scoped.ProjectID)

	names := func(projectID string) []string {
		t.Helper()
		briefed, err := store.ReviewContextsForPrompt(t.Context(), w.ID, projectID)
		require.NoError(t, err)
		out := make([]string, 0, len(briefed))
		for _, context := range briefed {
			out = append(out, context.Name)
		}
		return out
	}

	cases := []struct {
		name      string
		projectID string
		want      []string
	}{
		{"its own project gets it, with the workspace's", mine.ID, []string{"Everyone's", "Mine"}},
		{"another project of the workspace does not", theirs.ID, []string{"Everyone's"}},
		{"a review with no project does not either", "", []string{"Everyone's"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, names(tc.projectID))
		})
	}

	t.Run("a project of another workspace is refused, and nothing is stored", func(t *testing.T) {
		_, err := store.UpsertReviewContext(t.Context(), nil, w.ID, "Wrong", "x", true,
			workspaces.ReviewContextSource{ProjectID: foreign.ID})
		require.ErrorIs(t, err, workspaces.ErrProjectNotInWorkspace)

		stored, err := store.ListReviewContexts(t.Context(), w.ID)
		require.NoError(t, err)
		assert.Len(t, stored, 2)
	})

	t.Run("it can be given back to the whole workspace", func(t *testing.T) {
		widened, err := store.UpsertReviewContext(t.Context(), &scoped.ID, w.ID, "Mine", "My decisions.", true,
			workspaces.ReviewContextSource{})
		require.NoError(t, err)
		assert.Empty(t, widened.ProjectID)
		assert.Equal(t, []string{"Everyone's", "Mine"}, names(theirs.ID))

		_, err = store.UpsertReviewContext(t.Context(), &scoped.ID, w.ID, "Mine", "My decisions.", true,
			workspaces.ReviewContextSource{ProjectID: mine.ID})
		require.NoError(t, err)
	})

	t.Run("it goes with its project, and the workspace's stays", func(t *testing.T) {
		require.NoError(t, store.DeleteProject(t.Context(), mine.ID))

		stored, err := store.ListReviewContexts(t.Context(), w.ID)
		require.NoError(t, err)
		require.Len(t, stored, 1)
		assert.Equal(t, "Everyone's", stored[0].Name)

		require.ErrorIs(t, store.DeleteProject(t.Context(), mine.ID), workspaces.ErrNotFound)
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

		briefed, err := store.ReviewContextsForPrompt(t.Context(), w.ID, "")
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
		briefed, err := store.ReviewContextsForPrompt(t.Context(), w.ID, "")
		require.NoError(t, err)
		assert.Empty(t, briefed[1].Content)

		require.NoError(t, store.DeleteContextFolder(t.Context(), folder.ID))
		briefed, err = store.ReviewContextsForPrompt(t.Context(), w.ID, "")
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
