package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Until 4.0.0 the app was CodeFlow and kept everything in ~/CodeFlow (C:\CodeFlow on Windows), as
// 2.x had. The first start under the new name moves that folder to the new one, so the person finds
// their data where the app now looks for it (BOOT-033).

// legacyWindowsBase and legacyBaseName are the folder before 4.0.0.
const (
	legacyWindowsBase = `C:\CodeFlow`
	legacyBaseName    = "CodeFlow"
)

// LegacyPaths are the paths the app used before 4.0.0 renamed it.
func LegacyPaths() Paths { return pathsNamed(legacyWindowsBase, legacyBaseName) }

// LegacyUniqueID is the single-instance id, bundle identifier and keychain service before 4.0.0:
// what tells whether the app under its old name is still running.
const LegacyUniqueID = "com.codeflow.app"

// ErrLegacyRunning refuses the move while the app under its old name still has the folder open: a
// database renamed under a live connection is one whose last writes are lost.
var ErrLegacyRunning = errors.New("CodeFlow — this app under its name before 4.0.0 — is still running and holds its data folder: quit it, then quit and open CoraFlow again")

// BaseMove is what MigrateLegacyBase did, for the start-up log.
type BaseMove struct {
	From, To string
	// Moved: this start moved From to To.
	Moved bool
	// Aside is where a folder already at To — one holding no database, left by a start that could
	// not move — was put out of the way; "" when there was none.
	Aside string
	// Kept: both folders hold data, so From was left alone and To is used.
	Kept bool
}

// MigrateLegacyBase moves legacy's folder to current's, then gives the database its new name
// (BOOT-033). It runs before anything writes under current — the logs included — and is safe to
// run on every start: once moved, there is nothing to move.
//
// running reports whether the app under its old name is open; it is asked only when there is a
// folder to move.
func MigrateLegacyBase(legacy, current Paths, running func() bool) (BaseMove, error) {
	move := BaseMove{From: legacy.Base(), To: current.Base()}
	if filepath.Clean(move.From) == filepath.Clean(move.To) {
		return move, nil
	}
	if _, err := os.Stat(move.From); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return move, current.adoptLegacyDatabase()
		}
		return move, fmt.Errorf("reading %s: %w", move.From, err)
	}
	if running != nil && running() {
		return move, ErrLegacyRunning
	}

	switch held, err := holdsData(move.To); {
	case err != nil:
		return move, err
	case held:
		move.Kept = true
		return move, current.adoptLegacyDatabase()
	}
	if _, err := os.Stat(move.To); err == nil {
		// Only what a refused start wrote — its logs. Kept, beside, rather than deleted.
		move.Aside = move.To + "-before-move-" + time.Now().Format("20060102-150405")
		if err := os.Rename(move.To, move.Aside); err != nil {
			return move, fmt.Errorf("putting %s aside: %w", move.To, err)
		}
	}
	if err := os.Rename(move.From, move.To); err != nil {
		return move, fmt.Errorf("moving %s to %s: %w", move.From, move.To, err)
	}
	move.Moved = true
	return move, current.adoptLegacyDatabase()
}

// holdsData reports whether base holds a database under either name.
func holdsData(base string) (bool, error) {
	for _, name := range []string{databaseName, legacyDatabaseName} {
		_, err := os.Stat(filepath.Join(base, name))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false, fmt.Errorf("reading %s: %w", filepath.Join(base, name), err)
		}
	}
	return false, nil
}

// adoptLegacyDatabase renames codeflow.db and its -wal and -shm to the new name, unless a database
// of the new name is there already. The database itself goes last, so a start interrupted halfway
// finds it still under its old name and finishes the job.
func (p Paths) adoptLegacyDatabase() error {
	if _, err := os.Stat(p.Database()); err == nil {
		return nil
	}
	legacy := filepath.Join(p.base, legacyDatabaseName)
	if _, err := os.Stat(legacy); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	for _, suffix := range []string{"-wal", "-shm", ""} {
		from := legacy + suffix
		if _, err := os.Stat(from); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := os.Rename(from, p.Database()+suffix); err != nil {
			return fmt.Errorf("renaming %s: %w", filepath.Base(from), err)
		}
	}
	return nil
}
