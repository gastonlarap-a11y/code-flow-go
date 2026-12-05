package git_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// GIT-056: how old the picture of a remote is.
func TestLastFetched(t *testing.T) {
	moment := func(t *testing.T, repo string) *time.Time {
		t.Helper()
		last, err := git.LastFetched(ctx(t), repo)
		require.NoError(t, err)
		if last.At == nil {
			return nil
		}
		at, err := time.Parse(time.RFC3339, *last.At)
		require.NoError(t, err, "an RFC 3339 time")
		assert.Equal(t, time.UTC, at.Location())
		return &at
	}
	recent := func(t *testing.T, at *time.Time) {
		t.Helper()
		require.NotNil(t, at)
		assert.WithinDuration(t, time.Now(), *at, time.Minute)
	}

	t.Run("a repository that never heard from a remote has none", func(t *testing.T) {
		repo := newTestRepo(t)
		repo.write("a.txt", "a\n")
		repo.commit("first")

		assert.Nil(t, moment(t, repo.Path))
	})

	t.Run("a repository with no commit has none", func(t *testing.T) {
		assert.Nil(t, moment(t, newTestRepo(t).Path))
	})

	t.Run("a clone that has not fetched since answers when it was cloned", func(t *testing.T) {
		source, bare := origin(t)
		clone := filepath.Join(t.TempDir(), "clone")
		source.git("clone", "--quiet", bare, clone)
		require.NoFileExists(t, filepath.Join(clone, ".git", "FETCH_HEAD"))

		// The reflog's date, which the test repositories pin: only that there is one is asserted.
		require.NotNil(t, moment(t, clone))
	})

	t.Run("a fetch is the moment from then on", func(t *testing.T) {
		source, _ := origin(t)
		require.Nil(t, moment(t, source.Path), "made with init: no clone to remember")

		require.NoError(t, git.NewNetwork(nil).Fetch(ctx(t), source.Path, nil))

		recent(t, moment(t, source.Path))
	})

	t.Run("a worktree answers with its own fetch", func(t *testing.T) {
		source, _ := origin(t)
		tree := filepath.Join(t.TempDir(), "tree")
		source.git("worktree", "add", "--quiet", "-b", "side", tree)
		require.NoError(t, git.NewNetwork(nil).Fetch(ctx(t), tree, nil))

		recent(t, moment(t, tree))
	})
}

// A fetch nobody asked for brings what a fetch brings, and fails rather than ask.
func TestFetchUnattended(t *testing.T) {
	t.Run("moves the remote-tracking refs", func(t *testing.T) {
		source, bare := origin(t)
		other := filepath.Join(t.TempDir(), "other")
		source.git("clone", "--quiet", bare, other)
		writer := &testRepo{t: t, Path: other, env: source.env}
		writer.git("config", "user.name", "Test")
		writer.git("config", "user.email", "test@example.com")
		writer.write("added.txt", "from elsewhere\n")
		writer.git("add", "added.txt")
		writer.git("commit", "--quiet", "-m", "elsewhere")
		writer.git("push", "--quiet", "origin", "main")

		require.NoError(t, git.NewNetwork(nil).FetchUnattended(ctx(t), source.Path))

		assert.Contains(t, source.git("log", "--format=%s", "-1", "origin/main"), "elsewhere")
	})

	t.Run("fails on a repository with no origin", func(t *testing.T) {
		repo := newTestRepo(t)
		repo.write("a.txt", "a\n")
		repo.commit("first")

		require.Error(t, git.NewNetwork(nil).FetchUnattended(ctx(t), repo.Path))
	})
}
