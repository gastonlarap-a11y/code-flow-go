package ai

import (
	"context"
	"testing"
	"time"
)

// FixInWorktreeWith is FixInWorktree with the project's command stood in for, so a test needs no
// shell.
func (o Operations) FixInWorktreeWith(
	ctx context.Context, worktrees FixWorktrees, request WorktreeFixRequest,
	verify func(ctx context.Context, dir, command string) (bool, string),
) (WorktreeFix, error) {
	return o.fixInWorktree(ctx, worktrees, request, verify)
}

// RunVerification, FixWorktreeName and CommitLabel are the pure parts, tested on their own.
var (
	RunVerification = runVerification
	CommitLabel     = commitLabel
)

func FixWorktreeName(branch string, now time.Time) string { return fixWorktreeName(branch, now) }

// IsolateSearch makes binary discovery see only the test's PATH: no install directory under the
// real home, %APPDATA% or %LOCALAPPDATA%, and none of the system ones — where the machine running
// the tests may well have the very CLI a test is asking about.
func IsolateSearch(t *testing.T) {
	t.Helper()
	empty := t.TempDir()
	t.Setenv("HOME", empty)
	t.Setenv("USERPROFILE", empty)
	t.Setenv("APPDATA", empty)
	t.Setenv("LOCALAPPDATA", empty)
	saved := systemInstallDirs
	systemInstallDirs = nil
	t.Cleanup(func() { systemInstallDirs = saved })
}
