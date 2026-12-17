package git_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/shared/sentinel"
)

// lockedFolder is a folder that exists and cannot be opened — what macOS leaves ~/Documents as for
// an app that lost its privacy permission — made with a mode of 000 instead.
func lockedFolder(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a mode of 000 does not lock a folder on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root opens a folder whatever its mode")
	}
	dir := filepath.Join(t.TempDir(), "locked")
	require.NoError(t, os.Mkdir(dir, 0o700))
	require.NoError(t, os.Chmod(dir, 0))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // G302: a test folder, given back to its owner
	return dir
}

// `is_git_repo` keeps three answers apart (XLANG-021): a repository, a plain folder, and a folder
// the system will not open. Only the second hides the git views; the third must not.
func TestIsGitRepoTellsADeniedFolderFromAPlainOne(t *testing.T) {
	repo := newTestRepo(t)
	repo.seed()
	plain := t.TempDir()
	locked := lockedFolder(t)
	svc := newGitService(t, nil)

	ask := func(path string) (string, error) {
		got, err := svc.Invoke(t.Context(), "is_git_repo", json.RawMessage(fmt.Sprintf(`{"path":%q}`, path)))
		return fmt.Sprint(got), err
	}

	got, err := ask(repo.Path)
	require.NoError(t, err)
	assert.Equal(t, "true", got, "the wire value")

	got, err = ask(plain)
	require.NoError(t, err)
	assert.Equal(t, "false", got, "the wire value")

	_, err = ask(locked)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), sentinel.FolderAccessDenied), "unwrapped: %q", err.Error())
}

// Every command that takes `repoPath` answers a denied folder with the same prefix, rather than
// git's own "Unable to read current working directory" — which is what the auto-fetch timer
// repeated every two minutes.
func TestRepoCommandsReportADeniedFolder(t *testing.T) {
	locked := lockedFolder(t)
	svc := newGitService(t, nil)

	for _, command := range []string{"get_status", "git_fetch", "list_branches"} {
		t.Run(command, func(t *testing.T) {
			_, err := svc.Invoke(t.Context(), command, json.RawMessage(fmt.Sprintf(`{"repoPath":%q}`, locked)))
			require.Error(t, err)
			assert.Equal(t, sentinel.FolderAccessDenied+locked, err.Error())
		})
	}
}
