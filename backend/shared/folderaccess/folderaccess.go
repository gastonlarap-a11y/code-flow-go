// Package folderaccess tells a folder the operating system will not let CoraFlow read from one
// that is simply not there, or not a repository (XLANG-021).
//
// On macOS a folder under ~/Documents, ~/Desktop or ~/Downloads is guarded by the privacy system:
// when CoraFlow's permission for it is missing or has been dropped — each update ships a new
// ad-hoc signature, which macOS may treat as a new app — every open of the folder fails with
// EPERM. Without this check that failure reads as "not a git repository" and the git views vanish,
// or as a raw "operation not permitted" repeated on every timer tick.
//
// Shared because two features open the user's folder and must say the same thing: the git
// commands (`backend/git`) and the file tree (`backend/files`), and neither imports the other.
package folderaccess

import (
	"errors"
	"io/fs"
	"os"

	"github.com/gastonlarap-a11y/coraflow/backend/shared/sentinel"
)

// Check returns a sentinel-bearing error when the folder at path exists but cannot be opened for
// lack of permission, and nil otherwise. Any other failure — a path that does not exist yet, a file
// where a folder was expected — is left to the command that follows, which reports it as before.
//
// Called at a command boundary, before the command runs, so its error is returned as is: wrapping
// it would move the prefix off position 0, where the renderer looks for it.
func Check(path string) error {
	if path == "" {
		return nil
	}
	dir, err := os.Open(path) //nolint:gosec // G304: the user's own folder, opened only to see whether it can be
	if errors.Is(err, fs.ErrPermission) {
		return errors.New(sentinel.FolderAccessDenied + path)
	}
	if err != nil {
		return nil
	}
	// The open is the question asked, and it has been answered; a directory opened read-only has
	// nothing to flush, so a failed close cannot change that answer.
	_ = dir.Close()
	return nil
}
