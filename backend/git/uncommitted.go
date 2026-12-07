package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// UncommittedFile is one file a folder holds that its last commit does not, and by how much.
type UncommittedFile struct {
	// Path is relative to the folder asked about and `/`-separated.
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	// Untracked marks a file git does not know yet.
	Untracked bool `json:"untracked"`
}

// maxCountedBytes is the largest untracked file whose lines are counted; a larger one is listed
// with no count, which is what git itself does for a binary.
const maxCountedBytes = 1 << 20

// Uncommitted lists what folder holds that is not committed (TASK-020): the tracked files that
// differ from HEAD, and the files git does not know and does not ignore. Scoped to folder, so one
// inside a larger repository answers for itself alone. Sorted by path, never nil.
//
// A repository with no commit yet has no HEAD to differ from: everything in it is untracked or
// staged, and is listed as added.
func Uncommitted(ctx context.Context, folder string) ([]UncommittedFile, error) {
	runner := NewRunner(folder)
	files := make([]UncommittedFile, 0, 8)

	head, err := runner.Run(ctx, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		return nil, err
	}
	against := "HEAD"
	if head.Failed() {
		// The empty tree: what `git diff` compares with before there is a first commit.
		against = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	}
	tracked, err := runner.Run(ctx, "diff", "--numstat", "-z", "--no-renames", "--relative", against, "--", ".")
	if err != nil {
		return nil, err
	}
	if tracked.Failed() {
		return nil, fmt.Errorf("git diff failed: %s", tracked.Detail())
	}
	for record := range strings.SplitSeq(strings.TrimRight(tracked.Stdout, "\n"), "\x00") {
		// `<added>\t<removed>\t<path>`; a binary file has `-` for both counts.
		fields := strings.SplitN(record, "\t", 3)
		if len(fields) != 3 || fields[2] == "" {
			continue
		}
		added, _ := strconv.Atoi(fields[0])   // "-" for a binary file: no count
		removed, _ := strconv.Atoi(fields[1]) // the same
		files = append(files, UncommittedFile{Path: filepath.ToSlash(fields[2]), Added: added, Removed: removed})
	}

	untracked, err := runner.Run(ctx, "ls-files", "--others", "--exclude-standard", "-z", "--", ".")
	if err != nil {
		return nil, err
	}
	if untracked.Failed() {
		return nil, fmt.Errorf("git ls-files failed: %s", untracked.Detail())
	}
	// The runner ends what it captured with a line break; `-z` output has none of its own.
	for path := range strings.SplitSeq(strings.TrimRight(untracked.Stdout, "\n"), "\x00") {
		if path == "" {
			continue
		}
		files = append(files, UncommittedFile{
			Path: filepath.ToSlash(path), Added: countLines(filepath.Join(folder, filepath.FromSlash(path))), Untracked: true,
		})
	}

	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// RestoreClean puts the worktree at folder back to its last commit and removes the files git does
// not know and does not ignore (TASK-039): what undoes a turn that was only to read. Ignored files
// stay — a build cache or installed dependencies are not the turn's writing.
//
// It destroys uncommitted work by design, so its one caller checks first that there was none
// before the turn it is undoing.
func RestoreClean(ctx context.Context, folder string) error {
	runner := NewRunner(folder)
	for _, args := range [][]string{{"reset", "--hard", "HEAD"}, {"clean", "-fd"}} {
		result, err := runner.RunWrite(ctx, args...)
		if err != nil {
			return err
		}
		if result.Failed() {
			return fmt.Errorf("git %s failed: %s", args[0], result.Detail())
		}
	}
	return nil
}

// countLines is how many lines a text file has; 0 for one that is large, binary or unreadable.
func countLines(path string) int {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() > maxCountedBytes {
		return 0
	}
	content, err := os.ReadFile(path) //nolint:gosec // G304: a file git itself listed under the folder
	if err != nil || len(content) == 0 || bytes.IndexByte(content, 0) >= 0 {
		return 0
	}
	lines := bytes.Count(content, []byte{'\n'})
	if content[len(content)-1] != '\n' {
		lines++
	}
	return lines
}
