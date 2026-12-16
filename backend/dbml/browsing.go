package dbml

import (
	"context"
	"database/sql"
	"strings"
)

// What the table browser (`backend/dbbrowse`, 26-db-browser.md) borrows from this package: the way
// a saved connection is dialled, its schema read and its password found. Exported here rather than
// copied there, so the password rule (DBML-024) and the pooling rule (DBML-026) stay in one place.

// OpenForBrowsing dials a connection the way the importer does, except that a SQLite file is opened
// read-write (`mode=rw`): the browser can edit rows, and whether it may is the connection's
// `read_only` mark, enforced by the browser on every path. Like `mode=ro`, `rw` never creates a
// file, so a mistyped path is still refused rather than left behind empty.
//
// It cannot open IRIS, which needs the ODBC kit; `Deps.OpenForBrowsing` can.
func OpenForBrowsing(ctx context.Context, connection Connection, password string) (*sql.DB, error) {
	return openForBrowsing(ctx, connection, password, nil)
}

// OpenForBrowsing dials a connection for the table browser, opening IRIS through the ODBC kit.
func (d Deps) OpenForBrowsing(ctx context.Context, connection Connection, password string) (*sql.DB, error) {
	return openForBrowsing(ctx, connection, password, d.ODBC)
}

func openForBrowsing(ctx context.Context, connection Connection, password string, odbc ODBC) (*sql.DB, error) {
	if connection.Driver != DriverSQLite {
		return open(ctx, connection, password, odbc)
	}
	driverName, dsn, err := sqliteDSN(connection, "rw")
	if err != nil {
		return nil, err
	}
	return openDSN(ctx, driverName, dsn)
}

// IntrospectOpen reads the schema over a database the caller already dialled, so the browser can
// read the catalogue and the rows through one connection.
func IntrospectOpen(ctx context.Context, db *sql.DB, connection Connection) (SchemaSnapshot, error) {
	// Reading needs no kit: the handle is already open.
	engine, err := introspectorFor(connection.Driver, nil)
	if err != nil {
		return SchemaSnapshot{}, err
	}
	snapshot, err := introspectWith(ctx, db, engine, connection)
	if err != nil {
		return SchemaSnapshot{}, err
	}
	if snapshot.Tables == nil {
		snapshot.Tables = []SnapshotTable{}
	}
	if snapshot.Refs == nil {
		snapshot.Refs = []SnapshotRef{}
	}
	if snapshot.Enums == nil {
		snapshot.Enums = []SnapshotEnum{}
	}
	return snapshot, nil
}

// Resolve reads a saved connection and its password, which never leaves this process.
func (d Deps) Resolve(ctx context.Context, connectionID string) (Connection, string, error) {
	connection, err := d.Store.GetConnection(ctx, connectionID)
	if err != nil {
		return Connection{}, "", err
	}
	if d.Credentials == nil {
		return connection, "", nil
	}
	password, err := d.Credentials.DBPassword(connectionID)
	if err != nil {
		return Connection{}, "", err
	}
	return connection, password, nil
}

// CommandError puts the refused-database sentinel on a failure to reach the database, as this
// package's own commands do (XLANG-018).
func CommandError(err error) error {
	return asCommandError(err)
}

// Scrub removes anything that looks like a credential from a driver's sentence (DBML-024).
func Scrub(message string) string {
	return scrub(message)
}

// IsBinaryType reports a column type whose values are bytes rather than text, which the browser
// shows but never edits.
func IsBinaryType(dataType string) bool {
	t := strings.ToLower(dataType)
	for _, binary := range []string{"bytea", "blob", "binary", "varbinary", "image", "bit varying"} {
		if strings.Contains(t, binary) {
			return true
		}
	}
	return false
}
