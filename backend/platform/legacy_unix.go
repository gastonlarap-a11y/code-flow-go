//go:build !windows

package platform

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// LegacyRunning reports whether the app under its name before 4.0.0 is running.
//
// Wails holds an exclusive `flock` on `<temp>/<UniqueID>.lock` for the life of the process
// (v3.1.0, single_instance_darwin_shared.go), the temporary folder being NSTemporaryDirectory —
// `$TMPDIR` for an app launchd starts. A lock this process can take is one nobody holds; it is let
// go at once. A file that cannot be opened says nothing is running: there is no lock to hold.
func LegacyRunning() bool {
	file, err := os.OpenFile(filepath.Join(os.TempDir(), LegacyUniqueID+".lock"), os.O_RDONLY, 0)
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.Is(err, syscall.EWOULDBLOCK)
	}
	_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN) // released with the file anyway
	return false
}
