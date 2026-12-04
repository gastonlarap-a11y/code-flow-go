package git_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/git"
)

// The commits a pull request would bring in, oldest first, and none the target already has.
func TestBranchSubjectsAreWhatThePullRequestBringsIn(t *testing.T) {
	repo := newTestRepo(t)
	repo.seed()
	repo.git("checkout", "--quiet", "-b", "feature")
	repo.write("a.txt", "a\n")
	repo.commit("feat: add a")
	repo.write("b.txt", "b\n")
	repo.commit("fix: correct b")
	repo.git("checkout", "--quiet", "main")
	repo.write("c.txt", "c\n")
	repo.commit("chore: something on main")

	subjects, err := git.BranchSubjects(ctx(t), repo.Path, "feature", "main")

	require.NoError(t, err)
	assert.Equal(t, []string{"feat: add a", "fix: correct b"}, subjects)
}

func TestBranchSubjectsOfAnEmptyComparisonIsEmptyNotNil(t *testing.T) {
	repo := newTestRepo(t)
	repo.seed()

	subjects, err := git.BranchSubjects(ctx(t), repo.Path, "main", "main")

	require.NoError(t, err)
	assert.NotNil(t, subjects)
	assert.Empty(t, subjects)
}

func TestPullRequestTemplate(t *testing.T) {
	t.Run("none is not an error", func(t *testing.T) {
		repo := newTestRepo(t)

		template, err := git.PullRequestTemplate(repo.Path)

		require.NoError(t, err)
		assert.Empty(t, template)
	})

	t.Run("a symlink out of the repository is refused, not followed", func(t *testing.T) {
		repo := newTestRepo(t)
		secret := filepath.Join(t.TempDir(), "secret")
		require.NoError(t, os.WriteFile(secret, []byte("private key"), 0o600))
		require.NoError(t, os.MkdirAll(filepath.Join(repo.Path, ".github"), 0o750))
		require.NoError(t, os.Symlink(secret, filepath.Join(repo.Path, ".github", "pull_request_template.md")))

		template, err := git.PullRequestTemplate(repo.Path)

		require.Error(t, err)
		assert.NotContains(t, template, "private key")
	})

	t.Run("GitHub's location wins over Azure DevOps'", func(t *testing.T) {
		repo := newTestRepo(t)
		repo.write(".azuredevops/pull_request_template.md", "azure")
		repo.write(".github/pull_request_template.md", "## What\n\n## Why\n")

		template, err := git.PullRequestTemplate(repo.Path)

		require.NoError(t, err)
		assert.Equal(t, "## What\n\n## Why", template)
	})
}
