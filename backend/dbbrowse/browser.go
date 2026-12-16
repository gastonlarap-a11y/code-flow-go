package dbbrowse

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/gastonlarap-a11y/coraflow/backend/dbml"
)

// The table browser (26-db-browser.md): rows of a saved connection's tables, read a page at a time,
// edited and written back, and a console for SQL of the person's own.

// queryTimeout bounds every statement, as the importer's does (DBML-026).
const queryTimeout = 30 * time.Second

// schemaTTL is how long a schema read for one page is reused for the next. The explorer's ↻ and the
// grid's refresh ask for a fresh one (`refreshSchema`), and a console that wrote forgets it, so
// this only spares the catalogue a re-read on every page turn (DBB-009).
const schemaTTL = 2 * time.Minute

// ErrReadOnly refuses a write to a connection marked read-only (DBB-002).
var ErrReadOnly = errors.New("this connection is marked read-only: turn the mark off in its settings to write to it")

// ErrUnknownName refuses a table or column that is not in the schema read (DBB-004).
var ErrUnknownName = errors.New("not in the database's schema")

// Resolver finds a saved connection and its password, and dials it. `dbml.Deps` is one: it dials
// IRIS through the ODBC kit (15-dbml.md DBML-030) and the other engines directly.
type Resolver interface {
	Resolve(ctx context.Context, connectionID string) (dbml.Connection, string, error)
	OpenForBrowsing(ctx context.Context, connection dbml.Connection, password string) (*sql.DB, error)
}

// Browser holds what outlives one call: the schemas read recently.
type Browser struct {
	resolver Resolver
	now      func() time.Time

	mu      sync.Mutex
	schemas map[string]cachedSchema
}

type cachedSchema struct {
	snapshot dbml.SchemaSnapshot
	readAt   time.Time
}

// NewBrowser builds the browser over a resolver.
func NewBrowser(resolver Resolver) *Browser {
	return &Browser{resolver: resolver, now: time.Now, schemas: map[string]cachedSchema{}}
}

// session is one call's hold on a database: the connection, its pinned link and its schema.
type session struct {
	connection dbml.Connection
	db         *sql.DB
	conn       *sql.Conn
	dialect    dialect
	schema     dbml.SchemaSnapshot
}

func (s *session) close() {
	_ = s.conn.Close()
	_ = s.db.Close()
}

// open dials the connection and pins one link for the whole call. Pinned, because what keeps a read
// from writing — a read-only transaction, SQLite's `query_only` — belongs to one link, and the
// pool the importer configures closes every idle one (DBML-026).
func (b *Browser) open(ctx context.Context, connectionID string, refreshSchema bool) (*session, error) {
	connection, password, err := b.resolver.Resolve(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	db, err := b.resolver.OpenForBrowsing(ctx, connection, password)
	if err != nil {
		return nil, err
	}
	s := &session{connection: connection, db: db, dialect: dialect{driver: connection.Driver}}

	// Read before the link is pinned: the pool holds one link (DBML-026), and the catalogue read
	// would otherwise wait for the one this call is holding.
	schema, err := b.schemaFor(ctx, s, refreshSchema)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	s.schema = schema

	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("hold a connection: %w", err)
	}
	s.conn = conn
	return s, nil
}

func (b *Browser) schemaFor(ctx context.Context, s *session, refresh bool) (dbml.SchemaSnapshot, error) {
	b.mu.Lock()
	cached, ok := b.schemas[s.connection.ID]
	b.mu.Unlock()
	if ok && !refresh && b.now().Sub(cached.readAt) < schemaTTL {
		return cached.snapshot, nil
	}

	snapshot, err := dbml.IntrospectOpen(ctx, s.db, s.connection)
	if err != nil {
		return dbml.SchemaSnapshot{}, err
	}
	b.mu.Lock()
	b.schemas[s.connection.ID] = cachedSchema{snapshot: snapshot, readAt: b.now()}
	b.mu.Unlock()
	return snapshot, nil
}

// forget drops a connection's schema, after something that may have changed it.
func (b *Browser) forget(connectionID string) {
	b.mu.Lock()
	delete(b.schemas, connectionID)
	b.mu.Unlock()
}

// readTx opens the transaction every read runs in: the engine's own wall (DBB-003).
//
//   - PostgreSQL and MySQL have read-only transactions, which refuse a write whatever the SQL says.
//   - SQLite has none; `query_only` on the pinned link refuses every write instead.
//   - SQL Server has neither, and separates statements without a `;` — so its reads run in a
//     transaction that is always rolled back, which undoes whatever a WHERE fragment smuggled in.
//   - IRIS takes the same path as SQL Server: its ODBC driver is not asked for a read-only
//     transaction, and the rollback is the wall (measured against IRIS 2026.1).
//
// The caller always ends it with Rollback: a read has nothing to commit.
func (s *session) readTx(ctx context.Context) (*sql.Tx, error) {
	switch s.connection.Driver {
	case dbml.DriverPostgres, dbml.DriverMySQL:
		return s.conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	case dbml.DriverSQLite:
		if _, err := s.conn.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
			return nil, fmt.Errorf("make the link read-only: %w", err)
		}
		return s.conn.BeginTx(ctx, nil)
	default:
		return s.conn.BeginTx(ctx, nil)
	}
}

// writeTx opens the transaction a confirmed write runs in.
func (s *session) writeTx(ctx context.Context) (*sql.Tx, error) {
	if s.connection.ReadOnly {
		return nil, ErrReadOnly
	}
	if s.connection.Driver == dbml.DriverSQLite {
		if _, err := s.conn.ExecContext(ctx, "PRAGMA query_only = OFF"); err != nil {
			return nil, fmt.Errorf("make the link writable: %w", err)
		}
	}
	return s.conn.BeginTx(ctx, nil)
}

// TableRef names one table, as the schema reports it.
type TableRef struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
}

// table finds a table in the schema read, or refuses the name.
func (s *session) table(ref TableRef) (dbml.SnapshotTable, error) {
	for _, table := range s.schema.Tables {
		if table.Name == ref.Name && table.Schema == ref.Schema {
			return table, nil
		}
	}
	return dbml.SnapshotTable{}, fmt.Errorf("table %q: %w", ref.Name, ErrUnknownName)
}

// column finds a column of a table, or refuses the name.
func column(table dbml.SnapshotTable, name string) (dbml.SnapshotColumn, error) {
	for _, c := range table.Columns {
		if c.Name == name {
			return c, nil
		}
	}
	return dbml.SnapshotColumn{}, fmt.Errorf("column %q of %q: %w", name, table.Name, ErrUnknownName)
}

// keyColumns are the columns that pick out one row: the primary key, or else a single column that
// is unique and never null. Empty means the table cannot be edited (DBB-007).
func keyColumns(table dbml.SnapshotTable) []string {
	keys := make([]string, 0, 2)
	for _, c := range table.Columns {
		if c.PK {
			keys = append(keys, c.Name)
		}
	}
	if len(keys) > 0 {
		return keys
	}
	for _, c := range table.Columns {
		if c.Unique && c.NotNull {
			return []string{c.Name}
		}
	}
	return keys
}

// failure keeps a driver's sentence and drops anything that could carry a credential (DBML-024).
func failure(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %s", what, dbml.Scrub(err.Error())) //nolint:err113 // the driver's own sentence, scrubbed
}

func bounded(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, queryTimeout)
}

// orderedNames are a map's keys in the table's own column order, so the SQL a save shows is stable.
func orderedNames(table dbml.SnapshotTable, values map[string]*string) ([]string, error) {
	names := make([]string, 0, len(values))
	for _, c := range table.Columns {
		if _, ok := values[c.Name]; ok {
			names = append(names, c.Name)
		}
	}
	if len(names) != len(values) {
		for name := range values {
			if _, err := column(table, name); err != nil {
				return nil, err
			}
		}
	}
	return names, nil
}
