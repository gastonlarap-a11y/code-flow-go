package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gastonlarap-a11y/coraflow/backend/git"
	"github.com/gastonlarap-a11y/coraflow/backend/platform"
	"github.com/gastonlarap-a11y/coraflow/backend/storage"
)

// What the move of the data folder leaves behind (BOOT-033): absolute paths into the old folder
// that the database kept, and git worktrees whose repositories still name their old place.

// legacyPathColumns are the columns that hold an absolute path an install may have under its data
// folder: a project cloned into `repos/`, a turn's worktree, a context folder kept there, and
// settings — the agents view's layout names every console's folder.
var legacyPathColumns = []struct{ table, column string }{
	{"projects", "local_path"},
	{"agent_task_runs", "work_path"},
	{"workspace_context_folders", "path"},
	{"app_settings", "value"},
}

// SettleBaseMove points what the database and git keep at the folder's new place, once it is moved
// (BOOT-033). Both are safe to repeat, and a start interrupted between the move and this finishes
// it on the next one. Nothing here stops the app: what was done is told to info, what could not be
// to fail.
//
// A folder that was left where it is — both held data — is not the one the records point into, so
// nothing is rewritten for it.
func SettleBaseMove(ctx context.Context, db *storage.DB, move platform.BaseMove, info, fail func(string)) {
	if move.Kept || filepath.Clean(move.From) == filepath.Clean(move.To) {
		return
	}
	if _, err := os.Stat(move.From); !errors.Is(err, os.ErrNotExist) {
		return // not moved: its records still point at it, rightly
	}
	if db != nil {
		changed, err := moveLegacyRecords(ctx, db, move.From, move.To)
		switch {
		case err != nil:
			fail("legacy data: rewriting the paths the database kept: " + err.Error())
		case changed > 0:
			info(fmt.Sprintf("legacy data: %d record(s) now point into %s", changed, move.To))
		}
	}
	if move.Moved {
		for _, err := range repairMovedWorktrees(ctx, platform.NewPaths(move.To).Worktrees(), move.From, move.To) {
			fail("legacy data: " + err.Error())
		}
	}
}

// moveLegacyRecords rewrites every path under from into the same path under to, in the columns
// that keep one, and answers how many rows changed.
//
// The prefix carries the separator, so a sibling folder whose name only starts the same is left
// alone. Settings are JSON, where a Windows path's backslashes are escaped: both spellings move.
func moveLegacyRecords(ctx context.Context, db *storage.DB, from, to string) (int64, error) {
	sep := string(filepath.Separator)
	pairs := [][2]string{{from + sep, to + sep}}
	if escaped, escapedTo := jsonInner(from+sep), jsonInner(to+sep); escaped != from+sep {
		pairs = append(pairs, [2]string{escaped, escapedTo})
	}
	var changed int64
	err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		for _, target := range legacyPathColumns {
			for _, pair := range pairs {
				query := fmt.Sprintf(`UPDATE %[1]s SET %[2]s = REPLACE(%[2]s, ?, ?) WHERE instr(%[2]s, ?) > 0`, target.table, target.column) //nolint:gosec // both names come from the fixed list above
				result, err := tx.ExecContext(ctx, query, pair[0], pair[1], pair[0])
				if err != nil {
					return fmt.Errorf("%s.%s: %w", target.table, target.column, err)
				}
				rows, err := result.RowsAffected()
				if err != nil {
					return fmt.Errorf("%s.%s: %w", target.table, target.column, err)
				}
				changed += rows
			}
		}
		return nil
	})
	return changed, err
}

// jsonInner is s as it reads inside a JSON string, without the quotes.
func jsonInner(s string) string {
	raw, err := json.Marshal(s)
	if err != nil {
		return s // a Go string always marshals; unreachable
	}
	return string(raw[1 : len(raw)-1])
}

// repairMovedWorktrees reconnects every git worktree under worktrees — `<repo>/<name>`, as the
// agents view makes them (GIT-050) — with its repository after the folder moved.
//
// `git worktree repair` run inside a moved worktree tells its repository where it went. When the
// repository was under the folder too (a project cloned into `repos/`), the worktree no longer
// finds it, and the repair is run from the repository with the worktree's new path instead — the
// two forms git's own documentation gives for each case.
func repairMovedWorktrees(ctx context.Context, worktrees, from, to string) []error {
	failures := make([]error, 0)
	repos, err := os.ReadDir(worktrees)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			failures = append(failures, fmt.Errorf("reading %s: %w", worktrees, err))
		}
		return failures
	}
	for _, repo := range repos {
		if !repo.IsDir() {
			continue
		}
		trees, err := os.ReadDir(filepath.Join(worktrees, repo.Name()))
		if err != nil {
			failures = append(failures, fmt.Errorf("reading %s: %w", repo.Name(), err))
			continue
		}
		for _, tree := range trees {
			dir := filepath.Join(worktrees, repo.Name(), tree.Name())
			if err := repairWorktree(ctx, dir, from, to); err != nil {
				failures = append(failures, fmt.Errorf("repairing the worktree %s: %w", dir, err))
			}
		}
	}
	return failures
}

// resolvedParent is path with the links of its parent resolved — the path itself is gone once
// moved — or path when they cannot be.
func resolvedParent(path string) string {
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return path
	}
	return filepath.Join(parent, filepath.Base(path))
}

// repairWorktree reconnects one; a folder that is no linked worktree is left alone.
func repairWorktree(ctx context.Context, dir, from, to string) error {
	raw, err := os.ReadFile(filepath.Join(dir, ".git")) //nolint:gosec // a worktree under the app's own folder
	if err != nil {
		return nil // no `.git` file: not a linked worktree
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir: ")
	if !ok {
		return nil
	}
	runner, args := git.NewRunner(dir), []string{"worktree", "repair"}
	sep := string(filepath.Separator)
	// Git writes the path with its links resolved, which the folder's own path may not be.
	for _, prefix := range []string{from, resolvedParent(from)} {
		if rest, moved := strings.CutPrefix(filepath.Clean(gitdir), prefix+sep); moved {
			// `<repo>/.git/worktrees/<name>`: the repository moved with the folder.
			admin := filepath.Join(to, rest)
			runner, args = git.NewRunner(filepath.Dir(filepath.Dir(filepath.Dir(admin)))), append(args, dir)
			break
		}
	}
	result, err := runner.RunWrite(ctx, args...)
	if err != nil {
		return err
	}
	if result.Failed() {
		return errors.New(strings.TrimSpace(result.Stderr))
	}
	return nil
}
