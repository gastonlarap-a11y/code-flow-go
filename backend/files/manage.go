package files

import (
	"errors"
	"fmt"
	"os"
	slashpath "path"
	"path/filepath"
	"strings"
)

// The editor explorer's own operations on what it lists (FILE-020..022): renaming in place,
// moving to the trash and showing in the file manager. New since the port — 2.x's tree moved and
// created, and nothing else.

// entryInRepo is a repo-relative path as the explorer names it, made absolute **without following
// its last component**: the folder that holds it is resolved through the repository's guard
// (FILE-001), and the name is joined to it as written. So a symlink is renamed or trashed as the
// link it is, never as what it points to — which may be outside the repository altogether.
//
// It refuses the repository itself and anything in its `.git`, which no explorer action is for.
func entryInRepo(repo, relPath string) (base, full string, err error) {
	clean := slashpath.Clean(strings.ReplaceAll(strings.TrimSpace(relPath), `\`, "/"))
	if clean == "." || clean == "/" || clean == "" {
		return "", "", errors.New("the repository itself is not changed from the explorer")
	}
	if clean == ".." || strings.HasPrefix(clean, "../") || slashpath.IsAbs(clean) {
		return "", "", fmt.Errorf("cannot change %s", relPath)
	}
	if first, _, _ := strings.Cut(clean, "/"); strings.EqualFold(first, ".git") {
		return "", "", errors.New("the repository's .git folder is not changed from the explorer")
	}
	if base, err = canonical(repo); err != nil {
		return "", "", fmt.Errorf("invalid repo path: %w", err)
	}
	parent, err := resolveWithinRepo(repo, slashpath.Dir(clean))
	if err != nil {
		return "", "", err
	}
	full = filepath.Join(parent, slashpath.Base(clean))
	if !within(base, full) || full == base {
		return "", "", errEscapes
	}
	if _, err := os.Lstat(full); err != nil {
		return "", "", fmt.Errorf("%s no longer exists", relPath)
	}
	return base, full, nil
}

// RenamePath gives a file or folder a new name in the folder it is in (FILE-020), and answers its
// new repo-relative path.
//
// newName is one name — no separator, no `.` or `..` — so a rename never moves anything (that is
// move_path's, FILE-003). An existing name is refused rather than overwritten, except the same
// entry under another case: on a case-insensitive disk `readme.md` → `README.md` finds "itself"
// there, and that rename is what the person asked for.
func RenamePath(repo, relPath, newName string) (string, error) {
	name := strings.TrimSpace(newName)
	if name == "" {
		return "", errors.New("name cannot be empty")
	}
	if strings.ContainsAny(name, `/\`) || !isPlainRelativePath(name) {
		return "", fmt.Errorf("invalid name: %s", newName)
	}
	base, source, err := entryInRepo(repo, relPath)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(name, ".git") {
		return "", errors.New("the repository's .git folder is not changed from the explorer")
	}
	target := filepath.Join(filepath.Dir(source), name)
	if target == source {
		return repoRelative(base, source)
	}
	if existing, err := os.Lstat(target); err == nil {
		sourceInfo, statErr := os.Lstat(source)
		if statErr != nil || !os.SameFile(sourceInfo, existing) {
			return "", fmt.Errorf("%s already exists here", name)
		}
	}
	sourceRel, err := filepath.Rel(base, source)
	if err != nil {
		return "", errEscapes
	}
	if err := inRepository(base, target, func(root *os.Root, targetRel string) error {
		return root.Rename(sourceRel, targetRel)
	}); err != nil {
		return "", err
	}
	return repoRelative(base, target)
}

// TrashPath moves a file or folder to the system's trash (FILE-021), where the person can put it
// back from. It never deletes for good: where there is no trash to move it to, it says so and
// leaves the file where it is.
func TrashPath(repo, relPath string) error {
	_, full, err := entryInRepo(repo, relPath)
	if err != nil {
		return err
	}
	return moveToTrash(full)
}

// RevealPath shows a repo-relative file or folder in the file manager, selected in the folder that
// holds it (FILE-022). An empty relPath is the repository itself.
func RevealPath(opener Opener, repo, relPath string) error {
	full, err := resolveWithinRepo(repo, relPath)
	if err != nil {
		return err
	}
	if opener == nil {
		return errors.New("no desktop available")
	}
	return opener.RevealPath(full)
}
