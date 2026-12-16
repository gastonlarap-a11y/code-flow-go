package irisodbc

import (
	"context"
	"database/sql"
	"fmt"
	"os"

	// Registers the "odbc" driver. It loads the driver manager with purego on first use, so this
	// import costs nothing until an IRIS connection is opened.
	_ "github.com/slingdata-io/godbc"
)

// libraryPathVariable is the one way godbc lets a caller choose the driver manager it loads.
const libraryPathVariable = "GODBC_LIBRARY_PATH"

// Open makes sure the kit is on disk, then opens a handle on the connection string that
// `connectionString` builds around the driver's path. The string is built by the caller, which owns
// the password in it; it is neither kept nor logged here.
//
// godbc reads `GODBC_LIBRARY_PATH` once, the first time a connection is opened in this process, and
// keeps what it loaded — a failure included. So the variable is set for that first open only, the
// previous value is put back straight after, and the kit is on disk before godbc ever looks. While
// it is set, a child process started at that moment would inherit a path; it is not a credential
// (SEC-007 is about those), and the window is one `sql.Open`.
func (k *Kit) Open(ctx context.Context, connectionString func(driver string) string) (*sql.DB, error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.broken != nil {
		return nil, k.broken
	}
	libraries, err := k.ensureLocked(ctx)
	if err != nil {
		return nil, err
	}

	dsn := connectionString(libraries.Driver)
	if k.loaded != "" {
		return openODBC(dsn)
	}

	previous, had := os.LookupEnv(libraryPathVariable)
	if err := os.Setenv(libraryPathVariable, libraries.Manager); err != nil {
		return nil, fmt.Errorf("point the ODBC driver at its manager: %w", err)
	}
	db, err := k.firstOpen(dsn)
	if had {
		_ = os.Setenv(libraryPathVariable, previous)
	} else {
		_ = os.Unsetenv(libraryPathVariable)
	}
	if err != nil {
		return nil, err
	}
	k.loaded = libraries.Manager
	return db, nil
}

// firstOpen is the open that loads the manager. godbc registers its functions with purego, which
// panics on a symbol the library lacks; that panic is caught here and kept, because godbc's own
// once-only loader would then hand every later caller a half-registered library.
func (k *Kit) firstOpen(dsn string) (db *sql.DB, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			k.broken = fmt.Errorf("the InterSystems ODBC driver manager could not be loaded (%v); restart CoraFlow", recovered) //nolint:err113 // carries the panic's text
			db, err = nil, k.broken
		}
	}()
	return openODBC(dsn)
}

func openODBC(dsn string) (*sql.DB, error) {
	db, err := sql.Open("odbc", dsn)
	if err != nil {
		// godbc's error names the library path, never the connection string.
		return nil, fmt.Errorf("load the InterSystems ODBC driver manager: %w", err)
	}
	return db, nil
}
