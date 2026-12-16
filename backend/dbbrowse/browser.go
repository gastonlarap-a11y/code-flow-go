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

// idleCheck is how long a kept handle may sit unused before it is pinged ahead of the next call: a
// server or a firewall may have dropped the link meanwhile, and the ODBC driver only notices when a
// statement fails (DBB-016).
const idleCheck = 30 * time.Second

// ErrReadOnly refuses a write to a connection marked read-only (DBB-002).
var ErrReadOnly = errors.New("this connection is marked read-only: turn the mark off in its settings to write to it")

// ErrUnknownName refuses a table or column that is not in the schema read (DBB-004).
var ErrUnknownName = errors.New("not in the database's schema")

// Resolver finds a saved connection, its password, and dials it. `dbml.Deps` is one: it dials IRIS
// through the ODBC kit (15-dbml.md DBML-030) and the other engines directly. The password is asked
// for only when a dial needs it, so a kept handle does not read the credential store on every call.
type Resolver interface {
	LookupConnection(ctx context.Context, connectionID string) (dbml.Connection, error)
	LookupPassword(connectionID string) (string, error)
	OpenForBrowsing(ctx context.Context, connection dbml.Connection, password string) (*sql.DB, error)
}

// Browser holds what outlives one call: per connection, the handle kept open and the schema read
// (DBB-009, DBB-016).
type Browser struct {
	resolver Resolver
	now      func() time.Time
	// keepOpen says which engines keep their handle between calls. Every one but SQLite, whose open
	// file would stay locked (15-dbml.md DBML-026); a field so a test can keep SQLite open too.
	keepOpen func(driver string) bool

	mu      sync.Mutex
	entries map[string]*entry
}

// entry is one connection's state, valid for the version of the connection it was made for: saving
// the connection changes `updatedAt`, and the next call starts a new entry (DBB-016).
type entry struct {
	updatedAt string
	// db is the kept handle; nil for an engine that does not keep one.
	db       *sql.DB
	lastUsed time.Time
	schema   *dbml.SchemaSnapshot
}

// NewBrowser builds the browser over a resolver.
func NewBrowser(resolver Resolver) *Browser {
	return &Browser{
		resolver: resolver,
		now:      time.Now,
		keepOpen: func(driver string) bool { return driver != dbml.DriverSQLite },
		entries:  map[string]*entry{},
	}
}

// Close closes every kept handle. The app ends without it; tests call it.
func (b *Browser) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, e := range b.entries {
		if e.db != nil {
			_ = e.db.Close()
		}
		delete(b.entries, id)
	}
}

// session is one call's hold on a database: the connection, its pinned link and its schema.
type session struct {
	connection dbml.Connection
	db         *sql.DB
	// kept is true when db belongs to the connection's entry and outlives this call.
	kept    bool
	conn    *sql.Conn
	dialect dialect
	schema  dbml.SchemaSnapshot
	// hasSchema is false when the call asked for no schema, or for one it could do without and
	// reading it failed.
	hasSchema bool
}

// schemaUse is what a call needs of the schema.
type schemaUse int

const (
	// noSchema: the call checks no name (the console's own statements).
	noSchema schemaUse = iota
	// needSchema: the call checks every name against it (DBB-004), and fails without it.
	needSchema
	// wantSchema: the call is better with it — a console result it can make editable — and runs
	// without it if the catalogue cannot be read.
	wantSchema
)

// release ends a call. A failed call on a kept handle pings the link it used: a link that does not
// answer is what a dropped connection looks like, and the handle is thrown away so the next call
// dials again instead of failing the same way (DBB-016).
func (b *Browser) release(ctx context.Context, s *session, failed error) {
	if s == nil {
		return
	}
	if failed != nil && s.kept {
		// Not cancelled with the call: a call ended by its own deadline still needs the answer.
		ping, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		if err := s.conn.PingContext(ping); err != nil {
			b.discard(s.connection.ID, s.db)
		}
		cancel()
	}
	_ = s.conn.Close()
	if !s.kept {
		_ = s.db.Close()
	}
}

// open finds the connection's handle — the kept one, or a new dial — and pins one link for the
// whole call. Pinned, because what keeps a read from writing — a read-only transaction, SQLite's
// `query_only` — belongs to one link. With `withSchema`, the schema is read first, or taken from
// the entry.
//
// A kept handle that fails here is thrown away and the connection dialled again, once: a link the
// server dropped fails the same way, and the person should not see it (DBB-016).
func (b *Browser) open(ctx context.Context, connectionID string, refreshSchema bool, use schemaUse) (*session, error) {
	connection, err := b.resolver.LookupConnection(ctx, connectionID)
	if err != nil {
		b.discardAll(connectionID)
		return nil, err
	}
	s, reused, err := b.openOnce(ctx, connection, refreshSchema, use)
	if err != nil && reused {
		s, _, err = b.openOnce(ctx, connection, refreshSchema, use)
	}
	return s, err
}

func (b *Browser) openOnce(ctx context.Context, connection dbml.Connection, refreshSchema bool, use schemaUse) (*session, bool, error) {
	s := &session{connection: connection, dialect: dialect{driver: connection.Driver}}
	reused, err := b.attach(ctx, s)
	if err != nil {
		return nil, false, err
	}
	fail := func(err error) (*session, bool, error) {
		if s.kept {
			b.discard(connection.ID, s.db)
		} else {
			_ = s.db.Close()
		}
		return nil, reused, err
	}

	if use != noSchema {
		// Read before the link is pinned: an engine that keeps no handle has a pool of one link
		// (DBML-026), and the catalogue read would otherwise wait for the one this call holds.
		schema, err := b.schemaFor(ctx, s, refreshSchema)
		switch {
		case err == nil:
			s.schema, s.hasSchema = schema, true
		case use == needSchema:
			return fail(err)
		}
	}

	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fail(fmt.Errorf("hold a connection: %w", err))
	}
	s.conn = conn
	return s, false, nil
}

// attach gives the session a handle, and says whether it is a kept one this call did not dial. A
// kept one that sat idle past `idleCheck` is pinged first; if it does not answer, it is thrown away
// and the connection dialled again.
func (b *Browser) attach(ctx context.Context, s *session) (bool, error) {
	if !b.keepOpen(s.connection.Driver) {
		db, err := b.dial(ctx, s.connection)
		if err != nil {
			return false, err
		}
		s.db = db
		return false, nil
	}

	db, idle := b.kept(s.connection)
	reused := db != nil
	if db != nil && idle {
		ping, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := db.PingContext(ping)
		cancel()
		if err != nil {
			b.discard(s.connection.ID, db)
			db, reused = nil, false
		}
	}
	if db == nil {
		dialled, err := b.dial(ctx, s.connection)
		if err != nil {
			return false, err
		}
		db = b.keep(s.connection, dialled)
	}
	s.db, s.kept = db, true
	return reused, nil
}

func (b *Browser) dial(ctx context.Context, connection dbml.Connection) (*sql.DB, error) {
	password, err := b.resolver.LookupPassword(connection.ID)
	if err != nil {
		return nil, err
	}
	return b.resolver.OpenForBrowsing(ctx, connection, password)
}

// kept returns the connection's kept handle, if its entry is for this version of the connection,
// and whether it sat idle long enough to be checked. It marks the handle used.
func (b *Browser) kept(connection dbml.Connection) (*sql.DB, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.entryLocked(connection)
	if e.db == nil {
		return nil, false
	}
	now := b.now()
	idle := now.Sub(e.lastUsed) > idleCheck
	e.lastUsed = now
	return e.db, idle
}

// keep stores a dialled handle in the entry. If another call stored one meanwhile, that one is used
// and this one closed.
func (b *Browser) keep(connection dbml.Connection, db *sql.DB) *sql.DB {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.entryLocked(connection)
	if e.db != nil {
		_ = db.Close()
		return e.db
	}
	e.db, e.lastUsed = db, b.now()
	return db
}

// entryLocked is the connection's entry, a new one when the connection was saved since the last.
// The caller holds mu.
func (b *Browser) entryLocked(connection dbml.Connection) *entry {
	e, ok := b.entries[connection.ID]
	if ok && e.updatedAt == connection.UpdatedAt {
		return e
	}
	if ok && e.db != nil {
		// Closing waits for the calls still using it, and refuses new ones.
		_ = e.db.Close()
	}
	e = &entry{updatedAt: connection.UpdatedAt}
	b.entries[connection.ID] = e
	return e
}

// discard throws away a kept handle that stopped answering, if it is still the entry's.
func (b *Browser) discard(connectionID string, db *sql.DB) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e, ok := b.entries[connectionID]; ok && e.db == db {
		e.db = nil
	}
	_ = db.Close()
}

// discardAll forgets a connection that could not be read, a deleted one included.
func (b *Browser) discardAll(connectionID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e, ok := b.entries[connectionID]; ok {
		if e.db != nil {
			_ = e.db.Close()
		}
		delete(b.entries, connectionID)
	}
}

// schemaFor reads the schema, or takes the one the entry holds. It is kept until ↻, Reload, a
// confirmed console write or a save of the connection drops it (DBB-009).
func (b *Browser) schemaFor(ctx context.Context, s *session, refresh bool) (dbml.SchemaSnapshot, error) {
	b.mu.Lock()
	e := b.entryLocked(s.connection)
	cached := e.schema
	b.mu.Unlock()
	if cached != nil && !refresh {
		return *cached, nil
	}

	snapshot, err := dbml.IntrospectOpen(ctx, s.db, s.connection)
	if err != nil {
		return dbml.SchemaSnapshot{}, err
	}
	b.mu.Lock()
	b.entryLocked(s.connection).schema = &snapshot
	b.mu.Unlock()
	return snapshot, nil
}

// forget drops a connection's schema, after something that may have changed it.
func (b *Browser) forget(connectionID string) {
	b.mu.Lock()
	if e, ok := b.entries[connectionID]; ok {
		e.schema = nil
	}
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

// ReadSchema is the schema the explorer draws: the one kept, or read now with `refresh` (DBB-009).
// It is the same schema the browser checks names against, so the first table opened does not read
// the catalogue again.
func (b *Browser) ReadSchema(ctx context.Context, connectionID string, refresh bool) (_ dbml.SchemaSnapshot, err error) {
	s, err := b.open(ctx, connectionID, refresh, needSchema)
	if err != nil {
		return dbml.SchemaSnapshot{}, err
	}
	defer func() { b.release(ctx, s, err) }()
	return s.schema, nil
}

// ListSchemas lists every schema holding a table, for choosing which to read (DBB-015).
func (b *Browser) ListSchemas(ctx context.Context, connectionID string) (_ []dbml.SchemaInfo, err error) {
	s, err := b.open(ctx, connectionID, false, noSchema)
	if err != nil {
		return nil, err
	}
	defer func() { b.release(ctx, s, err) }()
	return dbml.ListSchemasOpen(ctx, s.db, s.connection)
}
