package git_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gastonlarap-a11y/code-flow/backend/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TASK-019: an integration branch merged into a part's own checkout, so that its agent can settle
// what conflicts there.

// conflictFixture is a repository with an integration branch nobody has checked out and a worktree
// made from it, the two having since changed the same line of shared.txt.
func conflictFixture(t *testing.T) (repo *testRepo, root string, wt git.Worktree, integration string) {
	t.Helper()
	repo = newTestRepo(t)
	repo.write("shared.txt", "base\n")
	repo.commit("base")
	root = t.TempDir()

	integration, err := git.ForkAgentBranch(ctx(t), repo.Path, "team")
	require.NoError(t, err)
	wt, err = git.AddWorktree(ctx(t), repo.Path, root, "part", integration)
	require.NoError(t, err)

	// The part's own work, committed in its worktree.
	require.NoError(t, os.WriteFile(filepath.Join(wt.Path, "shared.txt"), []byte("the part's line\n"), 0o644))
	committed, err := git.CommitWorktree(ctx(t), wt.Path, "feat(agent): the part")
	require.NoError(t, err)
	require.True(t, committed)

	// Another part's work, which got into the integration branch meanwhile.
	other, err := git.AddWorktree(ctx(t), repo.Path, root, "other", integration)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(other.Path, "shared.txt"), []byte("the other's line\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(other.Path, "theirs.txt"), []byte("theirs\n"), 0o644))
	_, err = git.CommitWorktree(ctx(t), other.Path, "feat(agent): the other")
	require.NoError(t, err)
	outcome, err := git.MergeWorktree(ctx(t), repo.Path, root, other.Branch, integration, nil, nil)
	require.NoError(t, err)
	require.Equal(t, git.MergeFastForward, outcome.Status)
	return repo, root, wt, integration
}

func TestAnIntegrationBranchIsMergedIntoAPartsCheckoutAndSettledThere(t *testing.T) {
	repo, root, wt, integration := conflictFixture(t)

	// The part no longer merges into the integration branch…
	first, err := git.MergeWorktree(ctx(t), repo.Path, root, wt.Branch, integration, nil, nil)
	require.NoError(t, err)
	require.Equal(t, git.MergeConflicts, first.Status)

	// …so the branch is merged into the part, and the conflict is left in its files.
	conflicts, err := git.MergeIntoWorktree(ctx(t), wt.Path, integration)
	require.NoError(t, err)
	assert.Equal(t, []string{"shared.txt"}, conflicts)
	assert.Equal(t, []string{"shared.txt"}, git.ConflictMarkersIn(wt.Path, []string{"shared.txt", "theirs.txt", "gone.txt"}))
	assert.FileExists(t, filepath.Join(wt.Path, "theirs.txt"), "what did not conflict is already there")

	// Settled by whoever edits the file; the commit concludes the merge with both parents.
	require.NoError(t, os.WriteFile(filepath.Join(wt.Path, "shared.txt"), []byte("the part's line\nthe other's line\n"), 0o644))
	assert.Empty(t, git.ConflictMarkersIn(wt.Path, []string{"shared.txt"}))
	committed, err := git.CommitWorktree(ctx(t), wt.Path, "merge: bring the team's work in")
	require.NoError(t, err)
	assert.True(t, committed)
	parents := strings.Fields(repo.git("log", "-1", "--format=%P", wt.Branch))
	assert.Len(t, parents, 2, "a merge commit")

	// And now the part gets in.
	second, err := git.MergeWorktree(ctx(t), repo.Path, root, wt.Branch, integration, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, git.MergeFastForward, second.Status)
	assert.Equal(t, "the part's line\nthe other's line\n", repo.git("show", integration+":shared.txt"))
}

func TestAnUnsettledMergeInAPartsCheckoutIsUndoneBackToThePartsOwnWork(t *testing.T) {
	repo, _, wt, integration := conflictFixture(t)
	before := strings.TrimSpace(repo.git("rev-parse", wt.Branch))

	conflicts, err := git.MergeIntoWorktree(ctx(t), wt.Path, integration)
	require.NoError(t, err)
	require.NotEmpty(t, conflicts)

	require.NoError(t, git.AbortMerge(ctx(t), wt.Path))

	assert.Equal(t, before, strings.TrimSpace(repo.git("rev-parse", wt.Branch)))
	content, err := os.ReadFile(filepath.Join(wt.Path, "shared.txt"))
	require.NoError(t, err)
	assert.Equal(t, "the part's line\n", string(content))
	assert.Empty(t, git.ConflictMarkersIn(wt.Path, []string{"shared.txt"}))
	again, err := git.MergeIntoWorktree(ctx(t), wt.Path, integration)
	require.NoError(t, err)
	assert.Equal(t, []string{"shared.txt"}, again, "nothing of the merge was left behind: it can be tried again")
}

func TestMergingWhatIsAlreadyInAnswersNoConflictsAndALineOfEqualsIsNotAMarker(t *testing.T) {
	repo := newTestRepo(t)
	repo.write("README.md", "Title\n=======\n\ntext\n")
	repo.commit("base")
	root := t.TempDir()
	integration, err := git.ForkAgentBranch(ctx(t), repo.Path, "team")
	require.NoError(t, err)
	wt, err := git.AddWorktree(ctx(t), repo.Path, root, "part", integration)
	require.NoError(t, err)

	conflicts, err := git.MergeIntoWorktree(ctx(t), wt.Path, integration)

	require.NoError(t, err)
	assert.NotNil(t, conflicts)
	assert.Empty(t, conflicts)
	assert.Empty(t, git.ConflictMarkersIn(wt.Path, []string{"README.md"}))
}
