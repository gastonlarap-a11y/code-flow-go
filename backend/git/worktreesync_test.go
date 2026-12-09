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

// AGT-041: a console's worktree keeps up with the branch it was made from.

// syncFixture is a repository on main with a worktree made from main.
func syncFixture(t *testing.T) (*testRepo, git.Worktree) {
	t.Helper()
	repo := newTestRepo(t)
	repo.seed()
	repo.write("app.txt", "v1\n")
	repo.commit("app v1")
	wt, err := git.AddWorktree(ctx(t), repo.Path, t.TempDir(), "agent-b", "main")
	require.NoError(t, err)
	return repo, wt
}

// moveMain commits a change to app.txt on main, in the repository's own checkout.
func moveMain(repo *testRepo, content string) {
	repo.write("app.txt", content)
	repo.commit("app " + strings.TrimSpace(content))
}

func writeIn(t *testing.T, dir, name, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
}

func TestAddWorktreeRecordsTheBranchItWasMadeFrom(t *testing.T) {
	repo, wt := syncFixture(t)
	assert.Equal(t, "main", git.WorktreeBase(ctx(t), wt.Path))

	fromCommit, err := git.AddWorktree(ctx(t), repo.Path, t.TempDir(), "task-x", strings.TrimSpace(repo.git("rev-parse", "HEAD")))
	require.NoError(t, err)
	assert.Empty(t, git.WorktreeBase(ctx(t), fromCommit.Path), "a commit is not a branch to follow")

	fromHead, err := git.AddWorktree(ctx(t), repo.Path, t.TempDir(), "fix-y", "")
	require.NoError(t, err)
	assert.Empty(t, git.WorktreeBase(ctx(t), fromHead.Path), "HEAD names no branch")
}

func TestSyncWorktreeIsCurrentWhenTheBaseHasNotMoved(t *testing.T) {
	_, wt := syncFixture(t)
	got, err := git.SyncWorktree(ctx(t), wt.Path, git.SyncOptions{})
	require.NoError(t, err)
	assert.Equal(t, git.SyncCurrent, got.Status)
	assert.Equal(t, "main", got.Base)
	assert.Equal(t, "main", got.Target)
	assert.NotNil(t, got.Files)
	assert.NotNil(t, got.Commits)
}

func TestSyncWorktreeFastForwardsABranchWithNoCommitsOfItsOwn(t *testing.T) {
	repo, wt := syncFixture(t)
	moveMain(repo, "v2\n")
	// Uncommitted work the incoming commit does not touch survives the fast-forward.
	writeIn(t, wt.Path, "notes.txt", "agent's draft\n")

	got, err := git.SyncWorktree(ctx(t), wt.Path, git.SyncOptions{})
	require.NoError(t, err)

	assert.Equal(t, git.SyncAdvanced, got.Status)
	assert.Equal(t, 1, got.Behind)
	assert.Equal(t, []string{"app.txt"}, got.Files)
	require.Len(t, got.Commits, 1)
	assert.Contains(t, got.Commits[0], "app v2")
	content, err := os.ReadFile(filepath.Join(wt.Path, "app.txt"))
	require.NoError(t, err)
	assert.Equal(t, "v2\n", string(content))
	draft, err := os.ReadFile(filepath.Join(wt.Path, "notes.txt"))
	require.NoError(t, err)
	assert.Equal(t, "agent's draft\n", string(draft))
	assert.Equal(t, repo.git("rev-parse", "main"), repo.git("rev-parse", "agent/agent-b"), "no commit of its own was made")
}

func TestSyncWorktreeIsBlockedByAnUncommittedFileInTheWay(t *testing.T) {
	repo, wt := syncFixture(t)
	moveMain(repo, "v2\n")
	writeIn(t, wt.Path, "app.txt", "agent's edit\n")
	before := repo.git("rev-parse", "agent/agent-b")

	got, err := git.SyncWorktree(ctx(t), wt.Path, git.SyncOptions{})
	require.NoError(t, err)

	assert.Equal(t, git.SyncBlocked, got.Status)
	require.NotNil(t, got.Message)
	assert.Contains(t, *got.Message, "app.txt")
	assert.Equal(t, []string{"app.txt"}, got.Files)
	assert.Equal(t, before, repo.git("rev-parse", "agent/agent-b"), "nothing moved")
	content, err := os.ReadFile(filepath.Join(wt.Path, "app.txt"))
	require.NoError(t, err)
	assert.Equal(t, "agent's edit\n", string(content), "the agent's edit is kept")
}

func TestSyncWorktreeOnlyReportsABranchWithCommitsOfItsOwn(t *testing.T) {
	repo, wt := syncFixture(t)
	writeIn(t, wt.Path, "feature.txt", "agent work\n")
	repo.git("-C", wt.Path, "add", "-A")
	repo.git("-C", wt.Path, "commit", "--quiet", "-m", "agent work")
	moveMain(repo, "v2\n")
	before := repo.git("rev-parse", "agent/agent-b")

	got, err := git.SyncWorktree(ctx(t), wt.Path, git.SyncOptions{})
	require.NoError(t, err)

	assert.Equal(t, git.SyncDiverged, got.Status)
	assert.Equal(t, 1, got.Ahead)
	assert.Equal(t, 1, got.Behind)
	assert.Contains(t, got.Files, "app.txt")
	assert.Equal(t, before, repo.git("rev-parse", "agent/agent-b"), "a merge is the person's to make")
}

func TestSyncWorktreeChecksWithoutMovingWhenAsked(t *testing.T) {
	repo, wt := syncFixture(t)
	moveMain(repo, "v2\n")
	before := repo.git("rev-parse", "agent/agent-b")

	got, err := git.SyncWorktree(ctx(t), wt.Path, git.SyncOptions{CheckOnly: true})
	require.NoError(t, err)

	assert.Equal(t, git.SyncBehind, got.Status)
	assert.Equal(t, 1, got.Behind)
	assert.Equal(t, before, repo.git("rev-parse", "agent/agent-b"))
}

func TestSyncWorktreeLeavesAHalfDoneMergeAlone(t *testing.T) {
	repo, wt := syncFixture(t)
	writeIn(t, wt.Path, "app.txt", "agent side\n")
	repo.git("-C", wt.Path, "commit", "--quiet", "-am", "agent side")
	moveMain(repo, "main side\n")
	repo.tryGit("-C", wt.Path, "merge", "main") // conflicts on app.txt

	got, err := git.SyncWorktree(ctx(t), wt.Path, git.SyncOptions{})
	require.NoError(t, err)
	assert.Equal(t, git.SyncBusy, got.Status)
}

func TestSyncWorktreeFollowsWhatItIsToldForAnOlderWorktree(t *testing.T) {
	repo := newTestRepo(t)
	repo.seed()
	wt, err := git.AddWorktree(ctx(t), repo.Path, t.TempDir(), "old", "")
	require.NoError(t, err)
	moveMain(repo, "v2\n")

	untracked, err := git.SyncWorktree(ctx(t), wt.Path, git.SyncOptions{})
	require.NoError(t, err)
	assert.Equal(t, git.SyncUntracked, untracked.Status, "no recorded base and none given")

	got, err := git.SyncWorktree(ctx(t), wt.Path, git.SyncOptions{FallbackBase: "main"})
	require.NoError(t, err)
	assert.Equal(t, git.SyncAdvanced, got.Status)
	assert.Equal(t, "main", git.WorktreeBase(ctx(t), wt.Path), "recorded, so the hook finds it next time")
}

func TestSyncWorktreeNeverMovesThePersonsOwnCheckout(t *testing.T) {
	repo := newTestRepo(t)
	repo.seed()
	repo.git("branch", "feature")
	repo.git("checkout", "--quiet", "feature")
	repo.git("checkout", "--quiet", "main")
	moveMain(repo, "v2\n")
	repo.git("checkout", "--quiet", "feature")

	got, err := git.SyncWorktree(ctx(t), repo.Path, git.SyncOptions{FallbackBase: "main"})
	require.NoError(t, err)
	assert.Equal(t, git.SyncUntracked, got.Status)
	assert.NotEqual(t, repo.git("rev-parse", "main"), repo.git("rev-parse", "feature"))
}

func TestAgentNoteSaysWhatMovedAndNothingOtherwise(t *testing.T) {
	tests := []struct {
		name string
		sync git.WorktreeSync
		want []string
	}{
		{"current", git.WorktreeSync{Status: git.SyncCurrent, Base: "main", Target: "main"}, nil},
		{"untracked", git.WorktreeSync{Status: git.SyncUntracked}, nil},
		{"behind, only looked at", git.WorktreeSync{Status: git.SyncBehind, Base: "main", Target: "main", Behind: 2}, nil},
		{
			"advanced",
			git.WorktreeSync{Status: git.SyncAdvanced, Base: "main", Target: "origin/main", Behind: 3, Files: []string{"a.ts", "b.ts"}},
			[]string{"`main` (as `origin/main`) moved", "fast-forwarded", "3 commits", "a.ts, b.ts", "Read them again"},
		},
		{
			"diverged",
			git.WorktreeSync{Status: git.SyncDiverged, Base: "dev", Target: "dev", Behind: 1, Ahead: 2, Files: []string{"x.go"}},
			[]string{"`dev` has 1 commit", "commits of its own", "x.go", "Tell the person"},
		},
		{
			"blocked",
			git.WorktreeSync{Status: git.SyncBlocked, Base: "main", Target: "main", Behind: 1, Files: []string{"app.txt"}},
			[]string{"refused", "uncommitted", "app.txt"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			note := test.sync.AgentNote()
			if test.want == nil {
				assert.Empty(t, note)
				return
			}
			for _, part := range test.want {
				assert.Contains(t, note, part)
			}
		})
	}

	many := make([]string, 0, 20)
	for i := range 20 {
		many = append(many, "f"+strings.Repeat("x", i)+".go")
	}
	note := git.WorktreeSync{Status: git.SyncAdvanced, Base: "main", Target: "main", Behind: 1, Files: many}.AgentNote()
	assert.Contains(t, note, "and 5 more")
}

// A pull request merged on the host moves origin/main at the next fetch; the local main has not
// been pulled. The worktree follows the upstream, which already holds everything main does.
func TestSyncWorktreeFollowsTheBasesUpstreamWhenItIsFurtherAlong(t *testing.T) {
	repo, wt := syncFixture(t)
	remote := filepath.Join(t.TempDir(), "origin.git")
	repo.git("clone", "--quiet", "--bare", repo.Path, remote)
	repo.git("remote", "add", "origin", remote)
	repo.git("fetch", "--quiet", "origin")
	repo.git("branch", "--quiet", "--set-upstream-to=origin/main", "main")

	moveMain(repo, "merged on the host\n")
	repo.git("push", "--quiet", "origin", "main")
	repo.git("reset", "--quiet", "--hard", "HEAD~1") // the local main was never pulled

	got, err := git.SyncWorktree(ctx(t), wt.Path, git.SyncOptions{})
	require.NoError(t, err)
	assert.Equal(t, "main", got.Base)
	assert.Equal(t, "origin/main", got.Target)
	assert.Equal(t, git.SyncAdvanced, got.Status)
}
