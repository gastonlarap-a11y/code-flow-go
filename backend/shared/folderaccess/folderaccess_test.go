package folderaccess_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/shared/folderaccess"
	"github.com/gastonlarap-a11y/coraflow/backend/shared/sentinel"
)

// lockedDir returns a folder that exists and cannot be opened, the way macOS's privacy system
// leaves ~/Documents for an app that lost its permission. A mode of 000 gives the same EPERM-class
// failure without touching the real privacy settings.
func lockedDir(t *testing.T) string {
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
	// Restored so t.TempDir can remove it.
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // G302: a test folder, given back to its owner
	return dir
}

func TestCheck(t *testing.T) {
	open := t.TempDir()
	locked := lockedDir(t)

	tests := []struct {
		name   string
		path   string
		denied bool
	}{
		{name: "a folder that opens", path: open},
		{name: "a folder that does not exist yet", path: filepath.Join(open, "missing")},
		{name: "no path at all", path: ""},
		{name: "a folder the system will not open", path: locked, denied: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := folderaccess.Check(tc.path)
			if !tc.denied {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.True(t, strings.HasPrefix(err.Error(), sentinel.FolderAccessDenied),
				"the prefix sits at position 0, where the renderer looks: %q", err.Error())
			assert.Equal(t, sentinel.FolderAccessDenied+tc.path, err.Error(), "the remainder is the path")
		})
	}
}
