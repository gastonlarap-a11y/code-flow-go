package git_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// GIT-057: an agent's worktree brought into the checkout of its target as uncommitted changes.

// landFixture is a repository on main with four committed files and the directory worktrees go in.
func landFixture(t *testing.T) (repo *testRepo, root string) {
	t.Helper()
	repo = newTestRepo(t)
	repo.write("a.txt", "one\ntwo\nthree\n")
	repo.write("b.txt", "keep\n")
	repo.write("old.txt", "gone\n")
	repo.write("dir/deep.txt", "deep\n")
	repo.commit("base")
	return repo, t.TempDir()
}

// agentWorktree makes a managed worktree from main and returns it.
func agentWorktree(t *testing.T, repo *testRepo, root, name string) git.Worktree {
	t.Helper()
	wt, err := git.AddWorktree(ctx(t), repo.Path, root, name, "main")
	require.NoError(t, err)
	return wt
}

// put writes a file of a worktree, creating its directories.
func put(t *testing.T, dir, path, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(path))
	require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
}

func fileIn(t *testing.T, dir, path string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
	require.NoError(t, err)
	return string(content)
}

func TestLandingBringsCommittedAndUncommittedWorkAsUncommittedChanges(t *testing.T) {
	repo, root := landFixture(t)
	wt := agentWorktree(t, repo, root, "one")
	head := repo.git("rev-parse", "HEAD")

	// What the user had going in the target: one change staged, one file untracked.
	repo.write("b.txt", "keep\nmine\n")
	repo.git("add", "b.txt")
	repo.write("note.txt", "the user's note\n")

	// The agent: one commit, then a change, a new file in a new directory and a removal, none committed.
	put(t, wt.Path, "a.txt", "ONE\ntwo\nthree\n")
	committed, err := git.CommitWorktree(ctx(t), wt.Path, "feat(agent): one")
	require.NoError(t, err)
	require.True(t, committed)
	put(t, wt.Path, "a.txt", "ONE\ntwo\nTHREE\n")
	put(t, wt.Path, "fresh/new.txt", "new\n")
	require.NoError(t, os.Remove(filepath.Join(wt.Path, "old.txt")))
	require.NoError(t, os.Remove(filepath.Join(wt.Path, "dir", "deep.txt")))

	outcome, err := git.LandWorktree(ctx(t), repo.Path, root, wt.Path, "main")
	require.NoError(t, err)

	assert.Equal(t, git.LandLanded, outcome.Status)
	assert.Equal(t, "main", outcome.Target)
	assert.ElementsMatch(t, []string{"a.txt", "fresh/new.txt", "old.txt", "dir/deep.txt"}, outcome.Files)
	assert.Empty(t, outcome.Conflicts)
	require.NoError(t, jsonwire.AssertNoNilSlices(outcome), "never null on the wire")

	// The work is in the files…
	assert.Equal(t, "ONE\ntwo\nTHREE\n", fileIn(t, repo.Path, "a.txt"))
	assert.Equal(t, "new\n", fileIn(t, repo.Path, "fresh/new.txt"))
	assert.NoFileExists(t, filepath.Join(repo.Path, "old.txt"))
	assert.NoDirExists(t, filepath.Join(repo.Path, "dir"), "a directory left empty goes with its last file")

	// …and nowhere else: no commit was made, and the index is what the user staged.
	assert.Equal(t, head, repo.git("rev-parse", "HEAD"))
	assert.Equal(t, "b.txt", strings.TrimSpace(repo.git("diff", "--cached", "--name-only")))
	status := repo.git("status", "--porcelain")
	for _, line := range []string{" M a.txt", "M  b.txt", " D old.txt", " D dir/deep.txt", "?? fresh/", "?? note.txt"} {
		assert.Contains(t, status, line)
	}

	// The worktree and its branch are gone.
	assert.True(t, outcome.Removed)
	assert.Nil(t, outcome.RemoveError)
	assert.NoDirExists(t, wt.Path)
	assert.Empty(t, repo.git("branch", "--list", "agent/one"))
}

func TestLandingASecondAgentMergesWithWhatTheFirstLeft(t *testing.T) {
	tests := []struct {
		name          string
		second        string
		wantStatus    string
		wantConflicts []string
		wantContent   string
	}{
		{
			name:          "another part of the file",
			second:        "one\ntwo\nTHREE\n",
			wantStatus:    git.LandLanded,
			wantConflicts: []string{},
			wantContent:   "ONE\ntwo\nTHREE\n",
		},
		{
			name:          "the same line",
			second:        "UNO\ntwo\nthree\n",
			wantStatus:    git.LandConflicts,
			wantConflicts: []string{"a.txt"},
			wantContent:   "<<<<<<< main\nONE\n=======\nUNO\n>>>>>>> agent/two\ntwo\nthree\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, root := landFixture(t)
			one := agentWorktree(t, repo, root, "one")
			two := agentWorktree(t, repo, root, "two")
			put(t, one.Path, "a.txt", "ONE\ntwo\nthree\n")
			put(t, two.Path, "a.txt", tt.second)
			put(t, two.Path, "two.txt", "two's own\n")

			first, err := git.LandWorktree(ctx(t), repo.Path, root, one.Path, "main")
			require.NoError(t, err)
			require.Equal(t, git.LandLanded, first.Status)

			second, err := git.LandWorktree(ctx(t), repo.Path, root, two.Path, "main")
			require.NoError(t, err)
			assert.Equal(t, tt.wantStatus, second.Status)
			assert.Equal(t, tt.wantConflicts, second.Conflicts)
			assert.Equal(t, tt.wantContent, fileIn(t, repo.Path, "a.txt"))
			assert.Equal(t, "two's own\n", fileIn(t, repo.Path, "two.txt"), "what did not conflict is there")
			assert.True(t, second.Removed, "both sides are in the target, so the worktree goes either way")

			// A conflict is one for git and for the panel: three stages in the index.
			conflicts, err := git.ListConflicts(ctx(t), repo.Path)
			require.NoError(t, err)
			assert.Len(t, conflicts, len(tt.wantConflicts))

			// And the panel is told which road they came by — only while there are any.
			landing, err := git.LandedConflicts(ctx(t), repo.Path)
			require.NoError(t, err)
			if len(tt.wantConflicts) == 0 {
				assert.Equal(t, git.Landing{}, landing)
			} else {
				assert.Equal(t, git.Landing{Pending: true, Branch: "agent/two"}, landing)
			}

			if len(tt.wantConflicts) > 0 {
				assert.Contains(t, repo.git("status", "--porcelain"), "UU a.txt")
				versions, err := git.ConflictVersionsFor(ctx(t), repo.Path, "a.txt")
				require.NoError(t, err)
				assert.Equal(t, "ONE\ntwo\nthree\n", versions.Ours)
				assert.Equal(t, "UNO\ntwo\nthree\n", versions.Theirs)

				// And it is resolved as any other.
				require.NoError(t, git.ResolveConflictSide(ctx(t), repo.Path, "a.txt", "theirs"))
				assert.Equal(t, "UNO\ntwo\nthree\n", fileIn(t, repo.Path, "a.txt"))
				left, err := git.ListConflicts(ctx(t), repo.Path)
				require.NoError(t, err)
				assert.Empty(t, left)

				// Resolved, the landing is over: conflicts that come later are not its own.
				after, err := git.LandedConflicts(ctx(t), repo.Path)
				require.NoError(t, err)
				assert.Equal(t, git.Landing{}, after)
				assert.NoFileExists(t, filepath.Join(repo.Path, ".git", "CODEFLOW_LANDED"), "the note goes with its conflicts")
				assert.NotContains(t, repo.git("status", "--porcelain"), "CODEFLOW_LANDED", "and was never in the working tree")
			}
		})
	}
}

// Conflicts that no landing left — a stash that would not apply — are not a landing's, and the
// answer has the same two fields either way.
func TestConflictsThatNoLandingLeftAreNotALandings(t *testing.T) {
	repo, _ := landFixture(t)
	put(t, repo.Path, "a.txt", "MINE\ntwo\nthree\n")
	repo.git("stash")
	put(t, repo.Path, "a.txt", "THEIRS\ntwo\nthree\n")
	repo.git("commit", "-am", "changed underneath")
	// Leaves the conflict in the index and exits non-zero, which is the point.
	out, _ := exec.CommandContext(ctx(t), "git", "-C", repo.Path, "stash", "pop").CombinedOutput()
	require.Contains(t, string(out), "CONFLICT")
	conflicts, err := git.ListConflicts(ctx(t), repo.Path)
	require.NoError(t, err)
	require.Len(t, conflicts, 1)

	landing, err := git.LandedConflicts(ctx(t), repo.Path)
	require.NoError(t, err)
	assert.Equal(t, git.Landing{}, landing)

	raw, err := json.Marshal(landing)
	require.NoError(t, err)
	assert.JSONEq(t, `{"pending":false,"branch":""}`, string(raw))

	// Asked on every read of a checkout's merge state, so a folder that is no repository answers
	// the same instead of failing that read.
	none, err := git.LandedConflicts(ctx(t), t.TempDir())
	require.NoError(t, err)
	assert.Equal(t, git.Landing{}, none)
}

func TestLandingKeepsModesAndLineEndings(t *testing.T) {
	repo, root := landFixture(t)
	wt := agentWorktree(t, repo, root, "one")

	put(t, wt.Path, "crlf.txt", "first\r\nsecond\r\n")
	put(t, wt.Path, "run.sh", "#!/bin/sh\necho hi\n")
	require.NoError(t, os.Chmod(filepath.Join(wt.Path, "run.sh"), 0o755))

	outcome, err := git.LandWorktree(ctx(t), repo.Path, root, wt.Path, "main")
	require.NoError(t, err)
	require.Equal(t, git.LandLanded, outcome.Status)

	assert.Equal(t, "first\r\nsecond\r\n", fileIn(t, repo.Path, "crlf.txt"))
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(repo.Path, "run.sh"))
		require.NoError(t, err)
		assert.NotZero(t, info.Mode().Perm()&0o100, "still executable")
	}
}

func TestLandingAWorktreeWithNoWorkOnlyRemovesIt(t *testing.T) {
	repo, root := landFixture(t)
	wt := agentWorktree(t, repo, root, "idle")

	outcome, err := git.LandWorktree(ctx(t), repo.Path, root, wt.Path, "main")
	require.NoError(t, err)

	assert.Equal(t, git.LandNothing, outcome.Status)
	assert.Empty(t, outcome.Files)
	require.NoError(t, jsonwire.AssertNoNilSlices(outcome), "never null on the wire")
	assert.True(t, outcome.Removed)
	assert.Empty(t, repo.git("status", "--porcelain"))
	assert.Empty(t, repo.git("branch", "--list", "agent/idle"))
}

func TestLandingOntoABranchInAnotherWorktreeLeavesTheChangesThere(t *testing.T) {
	repo, root := landFixture(t)
	target := agentWorktree(t, repo, root, "target")
	wt := agentWorktree(t, repo, root, "one")
	put(t, wt.Path, "a.txt", "ONE\ntwo\nthree\n")

	outcome, err := git.LandWorktree(ctx(t), repo.Path, root, wt.Path, target.Branch)
	require.NoError(t, err)

	assert.Equal(t, git.LandLanded, outcome.Status)
	assert.Equal(t, "ONE\ntwo\nthree\n", fileIn(t, target.Path, "a.txt"))
	assert.Equal(t, "one\ntwo\nthree\n", fileIn(t, repo.Path, "a.txt"), "the main checkout is not the target")
	assert.DirExists(t, target.Path)
}

func TestLandingIsRefused(t *testing.T) {
	tests := []struct {
		name    string
		arrange func(t *testing.T, repo *testRepo, root string, wt git.Worktree) (path, target string)
		wantErr string
		wantIs  error
	}{
		{
			name: "onto a branch nothing has checked out",
			arrange: func(t *testing.T, repo *testRepo, _ string, wt git.Worktree) (string, string) {
				repo.git("branch", "elsewhere")
				return wt.Path, "elsewhere"
			},
			wantErr: "branch 'elsewhere'",
			wantIs:  git.ErrTargetNotCheckedOut,
		},
		{
			name: "onto its own branch",
			arrange: func(_ *testing.T, _ *testRepo, _ string, wt git.Worktree) (string, string) {
				return wt.Path, wt.Branch
			},
			wantErr: "its own branch",
		},
		{
			name: "from the repository's own checkout",
			arrange: func(_ *testing.T, repo *testRepo, _ string, wt git.Worktree) (string, string) {
				return repo.Path, wt.Branch
			},
			wantErr: "only a worktree CodeFlow created",
		},
		{
			name: "from a path that is no worktree",
			arrange: func(t *testing.T, _ *testRepo, _ string, _ git.Worktree) (string, string) {
				return t.TempDir(), "main"
			},
			wantErr: "no worktree at",
		},
		{
			name: "while the target still has a conflict to resolve",
			arrange: func(t *testing.T, repo *testRepo, root string, wt git.Worktree) (string, string) {
				other := agentWorktree(t, repo, root, "other")
				put(t, other.Path, "a.txt", "UNO\ntwo\nthree\n")
				repo.write("a.txt", "ONE\ntwo\nthree\n")
				first, err := git.LandWorktree(ctx(t), repo.Path, root, other.Path, "main")
				require.NoError(t, err)
				require.Equal(t, git.LandConflicts, first.Status)
				return wt.Path, "main"
			},
			wantErr: "unresolved conflict",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, root := landFixture(t)
			wt := agentWorktree(t, repo, root, "one")
			put(t, wt.Path, "b.txt", "the agent's\n")
			path, target := tt.arrange(t, repo, root, wt)

			_, err := git.LandWorktree(ctx(t), repo.Path, root, path, target)

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
			if tt.wantIs != nil {
				require.ErrorIs(t, err, tt.wantIs)
			}
			assert.DirExists(t, wt.Path, "a refused landing removes nothing")
			assert.Equal(t, "the agent's\n", fileIn(t, wt.Path, "b.txt"))
		})
	}
}

func TestLandingLeavesACheckpointOfTheTargetAsTheWayBack(t *testing.T) {
	repo, root := landFixture(t)
	wt := agentWorktree(t, repo, root, "one")
	put(t, wt.Path, "a.txt", "ONE\ntwo\nthree\n")

	_, err := git.LandWorktree(ctx(t), repo.Path, root, wt.Path, "main")
	require.NoError(t, err)

	checkpoints, err := git.ListCheckpoints(ctx(t), repo.Path)
	require.NoError(t, err)
	require.Len(t, checkpoints, 1)
	assert.Equal(t, git.CheckpointKindLand, checkpoints[0].Kind)
	assert.Equal(t, []string{"a.txt"}, checkpoints[0].ChangedPaths)

	restored, err := git.RestoreCheckpoint(ctx(t), repo.Path, checkpoints[0].ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"a.txt"}, restored)
	assert.Equal(t, "one\ntwo\nthree\n", fileIn(t, repo.Path, "a.txt"))
	assert.Empty(t, strings.TrimSpace(repo.git("status", "--porcelain")))
}
