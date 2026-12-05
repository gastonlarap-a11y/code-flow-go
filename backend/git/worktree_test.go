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

func TestAddWorktree(t *testing.T) {
	repo := newTestRepo(t)
	repo.seed()
	root := t.TempDir()

	wt, err := git.AddWorktree(ctx(t), repo.Path, root, "fix-tests", "")
	require.NoError(t, err)

	assert.Equal(t, "agent/fix-tests", wt.Branch)
	assert.True(t, wt.Managed)
	assert.False(t, wt.Main)
	assert.FileExists(t, filepath.Join(wt.Path, "README.md"), "the worktree is a full checkout")
	assert.True(t, strings.HasPrefix(wt.Path, git.WorktreeDir(root, repo.Path)) ||
		strings.Contains(wt.Path, filepath.Base(git.WorktreeDir(root, repo.Path))),
		"created under CodeFlow's directory, never inside the repository")
	assert.Empty(t, repo.git("status", "--porcelain"), "the repository's own status is untouched")
}

// GIT-055: what a piece of work left in its worktree becomes one commit on its branch.
func TestCommitWorktreeRecordsEverythingOnTheWorktreesBranch(t *testing.T) {
	repo := newTestRepo(t)
	repo.seed()
	wt, err := git.AddWorktree(ctx(t), repo.Path, t.TempDir(), "fix-price", "")
	require.NoError(t, err)

	committed, err := git.CommitWorktree(ctx(t), wt.Path, "fix(review): nothing yet")
	require.NoError(t, err)
	assert.False(t, committed, "nothing changed, nothing recorded")

	require.NoError(t, os.WriteFile(filepath.Join(wt.Path, "README.md"), []byte("edited\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(wt.Path, "new.txt"), []byte("untracked\n"), 0o600))

	committed, err = git.CommitWorktree(ctx(t), wt.Path, "fix(review): F-002 null-dereference")
	require.NoError(t, err)
	assert.True(t, committed)

	assert.Equal(t, "fix(review): F-002 null-dereference", strings.TrimSpace(repo.git("log", "-1", "--format=%s", "agent/fix-price")))
	assert.Contains(t, repo.git("show", "--stat", "--format=", "agent/fix-price"), "new.txt", "untracked files are part of the work")
	assert.Empty(t, repo.git("status", "--porcelain"), "the repository's own checkout is untouched")
	assert.NotEqual(t, repo.git("rev-parse", "HEAD"), repo.git("rev-parse", "agent/fix-price"))
}

// TASK-025: several commits of a worktree become one, of the chosen files, and what was not chosen
// stays in the tree.
func TestSquashOntoLeavesOneCommitOfTheChosenFiles(t *testing.T) {
	repo := newTestRepo(t)
	repo.seed()
	wt, err := git.AddWorktree(ctx(t), repo.Path, t.TempDir(), "fix-price", "")
	require.NoError(t, err)
	base := strings.TrimSpace(repo.git("rev-parse", "HEAD"))

	agent := &testRepo{t: t, Path: wt.Path, env: repo.env}
	agent.write("price.go", "one\n")
	agent.commit("feat(agent): fix the price")
	agent.write("price.go", "two\n")
	agent.write("notes.md", "scratch\n")
	agent.commit("feat(agent): fix the price")
	agent.write("untracked.txt", "u\n")
	before := strings.TrimSpace(agent.git("rev-parse", "HEAD"))

	stood, err := git.SquashOnto(ctx(t), wt.Path, base, "fix(price): round half up", []string{"price.go", "untracked.txt"})
	require.NoError(t, err)
	assert.Equal(t, before, stood, "the way back")

	assert.Equal(t, base, strings.TrimSpace(agent.git("rev-parse", "HEAD~1")), "one commit on the base")
	assert.Equal(t, "fix(price): round half up", strings.TrimSpace(agent.git("log", "-1", "--format=%s")))
	shown := agent.git("show", "--stat", "--format=", "HEAD")
	assert.Contains(t, shown, "price.go")
	assert.Contains(t, shown, "untracked.txt")
	assert.NotContains(t, shown, "notes.md")
	assert.Contains(t, agent.git("status", "--porcelain", "--untracked-files=all"), "notes.md", "what was not chosen is still there, uncommitted")
	assert.Equal(t, "two\n", agent.git("show", "HEAD:price.go"), "the work as it last stood")

	tests := []struct {
		name    string
		base    string
		message string
		paths   []string
		want    string
	}{
		{"no message", base, " ", []string{"price.go"}, "a commit needs a message"},
		{"no file", base, "fix: x", nil, "nothing was chosen to commit"},
		{"a base the branch never stood on", "0000000000000000000000000000000000000000", "fix: x", []string{"price.go"}, "is not a commit this branch was made from"},
		{"nothing of what was chosen changed", strings.TrimSpace(agent.git("rev-parse", "HEAD")), "fix: x", []string{"price.go"}, "git commit failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			head := strings.TrimSpace(agent.git("rev-parse", "HEAD"))
			status := agent.git("status", "--porcelain", "--untracked-files=all")

			_, err := git.SquashOnto(ctx(t), wt.Path, tt.base, tt.message, tt.paths)
			require.ErrorContains(t, err, tt.want)
			assert.Equal(t, head, strings.TrimSpace(agent.git("rev-parse", "HEAD")), "the branch is where it stood")
			assert.Equal(t, status, agent.git("status", "--porcelain", "--untracked-files=all"), "and so is the tree")
		})
	}
}

func TestAddWorktreeRefusals(t *testing.T) {
	repo := newTestRepo(t)
	repo.seed()
	root := t.TempDir()

	tests := []struct {
		name    string
		wtName  string
		base    string
		wantErr string
	}{
		{name: "a path in the name", wtName: "../escape", wantErr: "invalid worktree name"},
		{name: "a space", wtName: "two words", wantErr: "invalid worktree name"},
		{name: "a leading dash", wtName: "-x", wantErr: "invalid worktree name"},
		{name: "an unknown base", wtName: "ok", base: "no-such-ref", wantErr: "git worktree add failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := git.AddWorktree(ctx(t), repo.Path, root, tt.wtName, tt.base)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}

	t.Run("the same name twice", func(t *testing.T) {
		_, err := git.AddWorktree(ctx(t), repo.Path, root, "twice", "")
		require.NoError(t, err)
		_, err = git.AddWorktree(ctx(t), repo.Path, root, "twice", "")
		require.ErrorContains(t, err, "already exists")
	})

	t.Run("an empty repository", func(t *testing.T) {
		empty := newTestRepo(t)
		_, err := git.AddWorktree(ctx(t), empty.Path, root, "x", "")
		require.ErrorContains(t, err, "no commits yet")
	})
}

func TestListWorktreesCountsTheAgentsWork(t *testing.T) {
	repo := newTestRepo(t)
	repo.seed()
	root := t.TempDir()

	wt, err := git.AddWorktree(ctx(t), repo.Path, root, "feature", "")
	require.NoError(t, err)

	// Two commits in the worktree, one uncommitted file, and one commit on main since.
	agent := &testRepo{t: t, Path: wt.Path, env: repo.env}
	agent.write("a.txt", "a\n")
	agent.commit("a")
	agent.write("b.txt", "b\n")
	agent.commit("b")
	agent.write("draft.txt", "wip\n")
	repo.write("main.txt", "m\n")
	repo.commit("main moved on")

	all, err := git.ListWorktrees(ctx(t), repo.Path, root, "")
	require.NoError(t, err)
	require.Len(t, all, 2)

	assert.True(t, all[0].Main, "the repository's own checkout comes first")
	assert.Equal(t, "main", all[0].Branch)

	got := all[1]
	assert.Equal(t, "agent/feature", got.Branch)
	assert.Equal(t, 2, got.Ahead)
	assert.Equal(t, 1, got.Behind)
	assert.Equal(t, 1, got.Changed)
	assert.NotEmpty(t, got.Head)
}

func TestRemoveWorktree(t *testing.T) {
	setup := func(t *testing.T) (*testRepo, string, git.Worktree) {
		repo := newTestRepo(t)
		repo.seed()
		root := t.TempDir()
		wt, err := git.AddWorktree(ctx(t), repo.Path, root, "throwaway", "")
		require.NoError(t, err)
		return repo, root, wt
	}

	t.Run("a clean one goes, with its branch when asked", func(t *testing.T) {
		repo, root, wt := setup(t)
		require.NoError(t, git.RemoveWorktree(ctx(t), repo.Path, root, wt.Path, false, true))

		assert.NoDirExists(t, wt.Path)
		assert.NotContains(t, repo.git("branch"), "agent/throwaway")
	})

	t.Run("the branch stays unless asked", func(t *testing.T) {
		repo, root, wt := setup(t)
		require.NoError(t, git.RemoveWorktree(ctx(t), repo.Path, root, wt.Path, false, false))
		assert.Contains(t, repo.git("branch"), "agent/throwaway")
	})

	t.Run("uncommitted work is refused without force", func(t *testing.T) {
		repo, root, wt := setup(t)
		require.NoError(t, os.WriteFile(filepath.Join(wt.Path, "unsaved.txt"), []byte("x"), 0o600))

		err := git.RemoveWorktree(ctx(t), repo.Path, root, wt.Path, false, true)
		require.Error(t, err)
		assert.DirExists(t, wt.Path, "the agent's unsaved work survives")
		assert.Contains(t, repo.git("branch"), "agent/throwaway")

		require.NoError(t, git.RemoveWorktree(ctx(t), repo.Path, root, wt.Path, true, true))
		assert.NoDirExists(t, wt.Path)
	})

	t.Run("a directory deleted by hand is pruned", func(t *testing.T) {
		repo, root, wt := setup(t)
		require.NoError(t, os.RemoveAll(wt.Path))

		require.NoError(t, git.RemoveWorktree(ctx(t), repo.Path, root, wt.Path, false, false))
		all, err := git.ListWorktrees(ctx(t), repo.Path, root, "")
		require.NoError(t, err)
		assert.Len(t, all, 1)
	})

	t.Run("the main checkout and a user branch are never removed", func(t *testing.T) {
		repo, root, _ := setup(t)
		err := git.RemoveWorktree(ctx(t), repo.Path, root, repo.Path, true, true)
		require.ErrorContains(t, err, "not a worktree to remove")

		// A worktree of the user's own, on a branch that is not an agent's.
		other := filepath.Join(t.TempDir(), "mine")
		repo.git("worktree", "add", "-b", "mine", other)
		require.NoError(t, git.RemoveWorktree(ctx(t), repo.Path, root, other, false, true))
		assert.Contains(t, repo.git("branch"), "mine", "only agent/ branches are ever deleted")
	})
}

func TestMergingAnAgentBranchUsesTheOrdinaryMerge(t *testing.T) {
	repo := newTestRepo(t)
	repo.seed()
	root := t.TempDir()
	wt, err := git.AddWorktree(ctx(t), repo.Path, root, "done", "")
	require.NoError(t, err)

	agent := &testRepo{t: t, Path: wt.Path, env: repo.env}
	agent.write("feature.txt", "ready\n")
	agent.commit("feature")

	outcome, err := git.MergeBranch(ctx(t), repo.Path, wt.Branch, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, git.MergeFastForward, outcome.Status)
	assert.FileExists(t, filepath.Join(repo.Path, "feature.txt"))
}

// mergeFixture is a repository on main with a `develop` branch, an agent worktree started from
func TestWorktreeChangesAreTheAgentsCommitsAndItsUncommittedEdits(t *testing.T) {
	repo := newTestRepo(t)
	repo.seed()
	root := t.TempDir()
	wt, err := git.AddWorktree(ctx(t), repo.Path, root, "feature", "")
	require.NoError(t, err)

	agent := &testRepo{t: t, Path: wt.Path, env: repo.env}
	agent.write("committed.txt", "c\n")
	agent.commit("committed")
	agent.write("README.md", "# Test\nedited, not committed\n")
	agent.write("untracked.txt", "u\n")
	// What main gained since is not the agent's doing.
	repo.write("main.txt", "m\n")
	repo.commit("main moved on")

	files, err := git.WorktreeChanges(ctx(t), wt.Path, "main")
	require.NoError(t, err)

	paths := make([]string, 0, len(files))
	for _, file := range files {
		if file.NewPath != nil {
			paths = append(paths, *file.NewPath)
		}
	}
	assert.ElementsMatch(t, []string{"committed.txt", "README.md"}, paths,
		"committed and uncommitted tracked edits; neither main's commit nor the untracked file")

	_, err = git.WorktreeChanges(ctx(t), wt.Path, "no-such-branch")
	require.Error(t, err)
}

// develop with one commit of its own, and an uncommitted file in the user's checkout that no
// merge into develop may disturb.
func mergeFixture(t *testing.T) (*testRepo, string, git.Worktree) {
	t.Helper()
	repo := newTestRepo(t)
	repo.seed()
	repo.git("branch", "develop")
	root := t.TempDir()
	wt, err := git.AddWorktree(ctx(t), repo.Path, root, "task", "develop")
	require.NoError(t, err)
	agent := &testRepo{t: t, Path: wt.Path, env: repo.env}
	agent.write("agent.txt", "from the agent\n")
	agent.commit("agent work")
	repo.write("draft.txt", "the user's unsaved work\n")
	return repo, root, wt
}

func TestMergeWorktreeIntoABranchThatIsNotCheckedOut(t *testing.T) {
	branchHead := func(repo *testRepo, branch string) string {
		return strings.TrimSpace(repo.git("rev-parse", "refs/heads/"+branch))
	}

	t.Run("the worktree starts from the base it was given", func(t *testing.T) {
		repo, _, wt := mergeFixture(t)
		assert.Equal(t, branchHead(repo, "develop"), strings.TrimSpace(repo.git("rev-parse", wt.Branch+"~1")))
	})

	t.Run("a fast-forward moves the target and nothing else", func(t *testing.T) {
		repo, root, wt := mergeFixture(t)
		mainBefore := branchHead(repo, "main")

		outcome, err := git.MergeWorktree(ctx(t), repo.Path, root, wt.Branch, "develop", nil, nil)
		require.NoError(t, err)
		assert.Equal(t, git.MergeFastForward, outcome.Status)
		assert.Equal(t, branchHead(repo, wt.Branch), branchHead(repo, "develop"))
		assert.Equal(t, mainBefore, branchHead(repo, "main"))
		assert.NoFileExists(t, filepath.Join(repo.Path, "agent.txt"), "the user's checkout is untouched")
		assert.Equal(t, "?? draft.txt\n", repo.git("status", "--porcelain"))

		again, err := git.MergeWorktree(ctx(t), repo.Path, root, wt.Branch, "develop", nil, nil)
		require.NoError(t, err)
		assert.Equal(t, git.MergeUpToDate, again.Status)
	})

	t.Run("a diverged target gets a merge commit with both parents", func(t *testing.T) {
		repo, root, wt := mergeFixture(t)
		repo.git("checkout", "-q", "develop")
		repo.write("other.txt", "develop moved on\n")
		repo.git("add", "other.txt")
		repo.git("commit", "-q", "-m", "develop work")
		repo.git("checkout", "-q", "main")
		developBefore := branchHead(repo, "develop")

		outcome, err := git.MergeWorktree(ctx(t), repo.Path, root, wt.Branch, "develop", nil, nil)
		require.NoError(t, err)
		assert.Equal(t, git.MergeMerged, outcome.Status)
		assert.Empty(t, outcome.Conflicts)

		parents := strings.Fields(repo.git("log", "-1", "--format=%P", "develop"))
		assert.Equal(t, []string{developBefore, branchHead(repo, wt.Branch)}, parents)
		assert.Equal(t, "Merge branch 'agent/task' into develop", strings.TrimSpace(repo.git("log", "-1", "--format=%s", "develop")))
		files := repo.git("ls-tree", "--name-only", "develop")
		assert.Contains(t, files, "agent.txt")
		assert.Contains(t, files, "other.txt")
		assert.Equal(t, "?? draft.txt\n", repo.git("status", "--porcelain"), "the user's checkout is untouched")
	})

	t.Run("a conflict writes nothing and names the paths", func(t *testing.T) {
		repo, root, wt := mergeFixture(t)
		repo.git("checkout", "-q", "develop")
		repo.write("agent.txt", "the same file, differently\n")
		repo.git("add", "agent.txt")
		repo.git("commit", "-q", "-m", "clash")
		repo.git("checkout", "-q", "main")
		developBefore := branchHead(repo, "develop")

		outcome, err := git.MergeWorktree(ctx(t), repo.Path, root, wt.Branch, "develop", nil, nil)
		require.NoError(t, err)
		assert.Equal(t, git.MergeConflicts, outcome.Status)
		assert.Equal(t, []string{"agent.txt"}, outcome.Conflicts)
		assert.Equal(t, developBefore, branchHead(repo, "develop"))
		assert.Equal(t, "?? draft.txt\n", repo.git("status", "--porcelain"))
	})

	t.Run("into the checked-out branch it is the ordinary merge", func(t *testing.T) {
		repo, root, wt := mergeFixture(t)
		repo.git("checkout", "-q", "develop")

		outcome, err := git.MergeWorktree(ctx(t), repo.Path, root, wt.Branch, "develop", nil, nil)
		require.NoError(t, err)
		assert.Equal(t, git.MergeFastForward, outcome.Status)
		assert.FileExists(t, filepath.Join(repo.Path, "agent.txt"), "the working tree follows, as merge_branch does")
	})

	t.Run("refusals", func(t *testing.T) {
		repo, root, wt := mergeFixture(t)
		other, err := git.AddWorktree(ctx(t), repo.Path, root, "other", "")
		require.NoError(t, err)

		_, err = git.MergeWorktree(ctx(t), repo.Path, root, wt.Branch, other.Branch, nil, nil)
		require.ErrorContains(t, err, "is checked out in the worktree at")

		_, err = git.MergeWorktree(ctx(t), repo.Path, root, wt.Branch, "no-such-branch", nil, nil)
		require.ErrorContains(t, err, "no local branch 'no-such-branch'")
	})

	t.Run("the diff is the agent's own changes, not what the target gained since", func(t *testing.T) {
		repo, _, wt := mergeFixture(t)
		repo.git("checkout", "-q", "develop")
		repo.write("other.txt", "develop moved on\n")
		repo.git("add", "other.txt")
		repo.git("commit", "-q", "-m", "develop work")
		repo.git("checkout", "-q", "main")

		files, err := git.WorktreeDiff(ctx(t), repo.Path, wt.Branch, "develop")
		require.NoError(t, err)
		require.Len(t, files, 1)
		require.NotNil(t, files[0].NewPath)
		assert.Equal(t, "agent.txt", *files[0].NewPath)

		_, err = git.WorktreeDiff(ctx(t), repo.Path, wt.Branch, "no-such-branch")
		require.ErrorContains(t, err, "no local branch 'no-such-branch'")
	})

	t.Run("ahead and behind are counted against the chosen branch", func(t *testing.T) {
		repo, root, wt := mergeFixture(t)
		repo.write("m.txt", "main only\n")
		repo.git("add", "m.txt")
		repo.git("commit", "-q", "-m", "main only")

		against := func(branch string) git.Worktree {
			all, err := git.ListWorktrees(ctx(t), repo.Path, root, branch)
			require.NoError(t, err)
			for _, w := range all {
				if w.Branch == wt.Branch {
					return w
				}
			}
			t.Fatalf("worktree %s not listed", wt.Branch)
			return git.Worktree{}
		}
		assert.Equal(t, [2]int{1, 1}, [2]int{against("").Ahead, against("").Behind}, "against main's HEAD")
		assert.Equal(t, [2]int{1, 0}, [2]int{against("develop").Ahead, against("develop").Behind})
	})
}
