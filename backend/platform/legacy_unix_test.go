//go:build !windows

package platform_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/platform"
)

// The app under its old name holds Wails' single-instance lock while it runs (BOOT-033).
func TestTheAppUnderItsOldNameIsSeenByItsLock(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	assert.False(t, platform.LegacyRunning(), "no lock file: nothing ran")

	lock, err := os.OpenFile(filepath.Join(temp, platform.LegacyUniqueID+".lock"), os.O_WRONLY|os.O_CREATE, 0o600) //nolint:gosec // a file in the test's own folder
	require.NoError(t, err)
	t.Cleanup(func() { _ = lock.Close() })
	assert.False(t, platform.LegacyRunning(), "a lock file nobody holds: it ran and quit")

	require.NoError(t, syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	assert.True(t, platform.LegacyRunning(), "held, as a running app holds it")
}
