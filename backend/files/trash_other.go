//go:build !windows && !(darwin && cgo)

package files

import "errors"

// errNoTrash is what a build with no way to reach the system's trash answers.
var errNoTrash = errors.New("moving to the trash is not available on this system")

// moveToTrash has no trash to reach in this build (FILE-021): it refuses rather than delete for
// good, which is not what the person asked for.
func moveToTrash(string) error { return errNoTrash }
