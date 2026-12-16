package dbbrowse

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/dbml"

	"github.com/gastonlarap-a11y/coraflow/backend/bridge/jsonwire"
)

// fakeResolver hands out one SQLite connection, read-only or not.
type fakeResolver struct {
	connection dbml.Connection
}

func (f fakeResolver) LookupConnection(_ context.Context, id string) (dbml.Connection, error) {
	if id != f.connection.ID {
		return dbml.Connection{}, dbml.ErrNotFound
	}
	return f.connection, nil
}

func (fakeResolver) LookupPassword(string) (string, error) { return "", nil }

func (fakeResolver) OpenForBrowsing(ctx context.Context, connection dbml.Connection, password string) (*sql.DB, error) {
	return dbml.OpenForBrowsing(ctx, connection, password)
}

// fixture builds a shop: customers, their orders, and a table with no key.
func fixture(t *testing.T, readOnly bool) (*Browser, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shop.db")
	db, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	for _, statement := range []string{
		`CREATE TABLE customers (id INTEGER PRIMARY KEY, name TEXT NOT NULL, email TEXT UNIQUE, photo BLOB)`,
		`CREATE TABLE orders (id INTEGER PRIMARY KEY, customer_id INTEGER REFERENCES customers(id), total REAL)`,
		`CREATE TABLE log (line TEXT)`,
		`INSERT INTO log VALUES ('a'), ('b')`,
	} {
		_, err := db.ExecContext(t.Context(), statement)
		require.NoError(t, err, statement)
	}
	for i := 1; i <= 25; i++ {
		_, err := db.ExecContext(t.Context(), `INSERT INTO customers (id, name, email) VALUES (?, ?, ?)`, i, fmt.Sprintf("c%02d", i), fmt.Sprintf("c%d@x.test", i))
		require.NoError(t, err)
	}
	_, err = db.ExecContext(t.Context(), `INSERT INTO orders (id, customer_id, total) VALUES (1, 3, 9.5), (2, 3, 1), (3, NULL, 2)`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	connection := dbml.Connection{ID: "c1", Name: "shop", Driver: dbml.DriverSQLite, FilePath: &path, ReadOnly: readOnly}
	return NewBrowser(fakeResolver{connection: connection}), path
}

func customers() TableRef { return TableRef{Name: "customers"} }

func texts(rows [][]*string, column int) []string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if row[column] == nil {
			out = append(out, "NULL")
			continue
		}
		out = append(out, *row[column])
	}
	return out
}

// DBB-001: a page, whether there is another, and its place in the table.
func TestBrowseReadsAPageAndSaysWhetherThereIsAnother(t *testing.T) {
	b, _ := fixture(t, false)
	ctx := t.Context()

	first, err := b.Browse(ctx, "c1", BrowseRequest{Table: customers(), Limit: 10, OrderBy: []Order{{Column: "id"}}}, false)
	require.NoError(t, err)
	assert.Len(t, first.Rows, 10)
	assert.True(t, first.HasMore)
	assert.Equal(t, []string{"id"}, first.KeyColumns)
	assert.Equal(t, "1", *first.Rows[0][0])

	last, err := b.Browse(ctx, "c1", BrowseRequest{Table: customers(), Limit: 10, Offset: 20, OrderBy: []Order{{Column: "id"}}}, false)
	require.NoError(t, err)
	assert.Len(t, last.Rows, 5)
	assert.False(t, last.HasMore)

	descending, err := b.Browse(ctx, "c1", BrowseRequest{Table: customers(), Limit: 1, OrderBy: []Order{{Column: "id", Desc: true}}}, false)
	require.NoError(t, err)
	assert.Equal(t, "25", *descending.Rows[0][0])
}

// DBB-007: which columns the grid may edit.
func TestEditableColumns(t *testing.T) {
	b, _ := fixture(t, false)
	page, err := b.Browse(t.Context(), "c1", BrowseRequest{Table: customers()}, false)
	require.NoError(t, err)
	editable := map[string]bool{}
	for _, c := range page.Columns {
		editable[c.Name] = c.Editable
	}
	assert.Equal(t, map[string]bool{"id": true, "name": true, "email": true, "photo": false}, editable)

	keyless, err := b.Browse(t.Context(), "c1", BrowseRequest{Table: TableRef{Name: "log"}}, false)
	require.NoError(t, err)
	assert.Empty(t, keyless.KeyColumns)
	assert.False(t, keyless.Columns[0].Editable)

	readOnly, _ := fixture(t, true)
	protected, err := readOnly.Browse(t.Context(), "c1", BrowseRequest{Table: customers()}, false)
	require.NoError(t, err)
	assert.True(t, protected.ReadOnly)
	for _, c := range protected.Columns {
		assert.False(t, c.Editable, c.Name)
	}
}

// DBB-010: following a key is a structured filter; a null one is IS NULL.
func TestFiltersFollowAForeignKey(t *testing.T) {
	b, _ := fixture(t, false)
	ctx := t.Context()

	orders, err := b.Browse(ctx, "c1", BrowseRequest{Table: TableRef{Name: "orders"},
		Filters: []Filter{{Column: "customer_id", Value: new("3")}}, OrderBy: []Order{{Column: "id"}}}, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"1", "2"}, texts(orders.Rows, 0))

	orphans, err := b.Browse(ctx, "c1", BrowseRequest{Table: TableRef{Name: "orders"},
		Filters: []Filter{{Column: "customer_id", Value: nil}}}, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"3"}, texts(orphans.Rows, 0))

	count, err := b.Count(ctx, "c1", BrowseRequest{Table: customers(), Where: "id > 20"})
	require.NoError(t, err)
	assert.EqualValues(t, 5, count)
}

// DBB-004 and DBB-003: names are the schema's, and a read cannot write.
func TestReadsRefuseUnknownNamesAndCannotWrite(t *testing.T) {
	b, path := fixture(t, false)
	ctx := t.Context()

	_, err := b.Browse(ctx, "c1", BrowseRequest{Table: TableRef{Name: "nope"}}, false)
	require.ErrorIs(t, err, ErrUnknownName)
	_, err = b.Browse(ctx, "c1", BrowseRequest{Table: customers(), OrderBy: []Order{{Column: "id; DROP TABLE x"}}}, false)
	require.ErrorIs(t, err, ErrUnknownName)
	_, err = b.Browse(ctx, "c1", BrowseRequest{Table: customers(), Filters: []Filter{{Column: "nope", Value: new("1")}}}, false)
	require.ErrorIs(t, err, ErrUnknownName)
	_, err = b.Browse(ctx, "c1", BrowseRequest{Table: customers(), Where: "1=1; DELETE FROM customers"}, false)
	require.ErrorIs(t, err, ErrNotOneExpression)

	// The engine's wall, below the classifier: a write handed to the read path is refused.
	s, err := b.open(ctx, "c1", false, needSchema)
	require.NoError(t, err)
	_, _, err = s.read(ctx, "DELETE FROM customers", nil, 0, 10)
	b.release(ctx, s, nil)
	require.Error(t, err)
	assert.Equal(t, 25, countRows(t, path, "customers"), "nothing was deleted")
}

// DBB-008: a save shows what it will run, runs it in one transaction, and undoes it all when an
// edit does not touch exactly one row.
func TestApplyWritesEditsInOneTransaction(t *testing.T) {
	b, path := fixture(t, false)
	ctx := t.Context()
	changes := Changes{
		Updates: []RowUpdate{{Key: map[string]*string{"id": new("2")}, Set: map[string]*string{"name": new("O'Hara"), "email": nil}}},
		Inserts: []map[string]*string{{"id": new("100"), "name": new("new")}},
		Deletes: []RowKey{{Key: map[string]*string{"id": new("25")}}},
	}

	preview, err := b.Apply(ctx, "c1", customers(), changes, true)
	require.NoError(t, err)
	assert.Equal(t, []string{
		`DELETE FROM "customers" WHERE "id" = '25'`,
		`UPDATE "customers" SET "name" = 'O''Hara', "email" = NULL WHERE "id" = '2'`,
		`INSERT INTO "customers" ("id", "name") VALUES ('100', 'new')`,
	}, preview.Statements)
	assert.Equal(t, 25, countRows(t, path, "customers"), "a dry run writes nothing")

	done, err := b.Apply(ctx, "c1", customers(), changes, false)
	require.NoError(t, err)
	assert.Equal(t, ApplyResult{Statements: preview.Statements, Updated: 1, Inserted: 1, Deleted: 1}, done)
	assert.Equal(t, 25, countRows(t, path, "customers"))

	// A row that is no longer there: the insert before it is undone too.
	_, err = b.Apply(ctx, "c1", customers(), Changes{
		Inserts: []map[string]*string{{"id": new("200"), "name": new("x")}},
		Updates: []RowUpdate{{Key: map[string]*string{"id": new("999")}, Set: map[string]*string{"name": new("ghost")}}},
	}, false)
	require.ErrorIs(t, err, ErrNotOneRow)
	assert.Equal(t, 25, countRows(t, path, "customers"), "the whole save was undone")
}

func TestApplyRefusals(t *testing.T) {
	b, _ := fixture(t, false)
	ctx := t.Context()

	_, err := b.Apply(ctx, "c1", TableRef{Name: "log"}, Changes{Deletes: []RowKey{{Key: map[string]*string{"line": new("a")}}}}, false)
	require.ErrorIs(t, err, ErrNoKey)
	_, err = b.Apply(ctx, "c1", customers(), Changes{Updates: []RowUpdate{{Key: map[string]*string{"id": new("1")}, Set: map[string]*string{"photo": new("x")}}}}, false)
	require.Error(t, err)
	_, err = b.Apply(ctx, "c1", customers(), Changes{Updates: []RowUpdate{{Key: map[string]*string{"id": nil}, Set: map[string]*string{"name": new("x")}}}}, false)
	require.Error(t, err)
	_, err = b.Apply(ctx, "c1", customers(), Changes{Inserts: []map[string]*string{{"nope": new("x")}}}, false)
	require.ErrorIs(t, err, ErrUnknownName)

	readOnly, _ := fixture(t, true)
	_, err = readOnly.Apply(ctx, "c1", customers(), Changes{Deletes: []RowKey{{Key: map[string]*string{"id": new("1")}}}}, true)
	require.ErrorIs(t, err, ErrReadOnly)
}

// DBB-006: the console runs reads, asks before writes, and refuses them on a read-only connection.
func TestConsole(t *testing.T) {
	b, path := fixture(t, false)
	ctx := t.Context()

	read, err := b.Run(ctx, "c1", "SELECT name FROM customers WHERE id <= 2 ORDER BY id; SELECT count(*) AS n FROM orders", false)
	require.NoError(t, err)
	assert.False(t, read.NeedsConfirmation)
	assert.Equal(t, 2, read.Executed)
	assert.Equal(t, "n", read.Columns[0].Name, "the last result set is shown")
	assert.Equal(t, []string{"3"}, texts(read.Rows, 0))

	asked, err := b.Run(ctx, "c1", "DELETE FROM orders WHERE id = 3", false)
	require.NoError(t, err)
	assert.True(t, asked.NeedsConfirmation)
	assert.Equal(t, 3, countRows(t, path, "orders"), "nothing ran before the confirmation")

	done, err := b.Run(ctx, "c1", "DELETE FROM orders WHERE id = 3", true)
	require.NoError(t, err)
	assert.EqualValues(t, 1, done.Affected)
	assert.Equal(t, 2, countRows(t, path, "orders"))

	_, err = b.Run(ctx, "c1", "UPDATE orders SET total = 0; SELECT * FROM nope", true)
	require.Error(t, err)
	assert.Equal(t, []string{"9.5", "1"}, columnValues(t, path, "SELECT total FROM orders ORDER BY id"), "rolled back whole")

	readOnly, roPath := fixture(t, true)
	refused, err := readOnly.Run(ctx, "c1", "DELETE FROM orders", true)
	require.NoError(t, err)
	require.NotNil(t, refused.Refused)
	assert.Equal(t, RefusedReadOnly, *refused.Refused)
	assert.Equal(t, 3, countRows(t, roPath, "orders"))

	_, err = b.Run(ctx, "c1", "  ;  ", false)
	require.ErrorIs(t, err, ErrEmptyScript)
}

func countRows(t *testing.T, path, table string) int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	var n int
	require.NoError(t, db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM "+table).Scan(&n))
	return n
}

func columnValues(t *testing.T, path, query string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(t.Context(), query)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var v string
		require.NoError(t, rows.Scan(&v))
		out = append(out, v)
	}
	require.NoError(t, rows.Err())
	return out
}

// DBB-001: an engine that pages with TOP reads the rows before the page and drops them, so the page
// is the same one an OFFSET would have cut.
func TestCollectSkipsTheRowsBeforeThePage(t *testing.T) {
	_, path := fixture(t, false)
	db, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	read := func(skip, limit int) []string {
		rows, err := db.QueryContext(t.Context(), "SELECT id FROM customers ORDER BY id")
		require.NoError(t, err)
		defer func() { _ = rows.Close() }()
		_, out, err := collect(rows, skip, limit, dialect{dbml.DriverSQLite})
		require.NoError(t, err)
		return texts(out, 0)
	}
	assert.Equal(t, []string{"21", "22", "23"}, read(20, 3))
	assert.Equal(t, []string{"24", "25"}, read(23, 10), "the last page is short")
	assert.Empty(t, read(30, 10), "past the end")
}

// DBB-006: a read of one table names it, and its result is edited by the table's own rules; any
// other result stays read-only and says why.
func TestAConsoleResultOfOneTableCanBeEdited(t *testing.T) {
	b, _ := fixture(t, false)
	ctx := t.Context()
	reasonOf := func(r ConsoleResult) string {
		if r.ReadOnlyReason == nil {
			return ""
		}
		return *r.ReadOnlyReason
	}
	editable := func(r ConsoleResult) map[string]bool {
		out := map[string]bool{}
		for _, c := range r.Columns {
			out[c.Name] = c.Editable
		}
		return out
	}

	one, err := b.Run(ctx, "c1", "select c.id, c.NAME, c.photo from customers c where c.id <= 2", false)
	require.NoError(t, err)
	require.NotNil(t, one.Source)
	assert.Equal(t, TableRef{Name: "customers"}, *one.Source)
	assert.Equal(t, []string{"id"}, one.KeyColumns)
	assert.Empty(t, reasonOf(one))
	assert.Equal(t, map[string]bool{"id": true, "name": true, "photo": false}, editable(one),
		"the result's names are the table's, and a binary column is never edited")
	assert.Equal(t, "TEXT", one.Columns[1].Type, "the catalogue's type, as a page of the table has")

	// The save goes through the table's own path.
	_, err = b.Apply(ctx, "c1", *one.Source, Changes{Updates: []RowUpdate{{
		Key: map[string]*string{"id": new("1")}, Set: map[string]*string{"name": new("Ana")}}}}, false)
	require.NoError(t, err)
	again, err := b.Run(ctx, "c1", "SELECT name FROM customers WHERE id = 1", false)
	require.NoError(t, err)
	assert.Equal(t, []string{"Ana"}, texts(again.Rows, 0))
	assert.Equal(t, ReasonKeyMissing, reasonOf(again), "without its key a row cannot be picked out")
	require.NotNil(t, again.Source, "its keys can still be followed")

	cases := map[string]struct{ script, reason string }{
		"a join":           {"SELECT * FROM orders JOIN customers ON customers.id = orders.customer_id", ReasonQuery},
		"an expression":    {"SELECT id, total * 2 FROM orders", ReasonQuery},
		"two statements":   {"SELECT 1; SELECT * FROM orders", ReasonQuery},
		"an unknown table": {"SELECT * FROM sqlite_master", ReasonQuery},
		"no key":           {"SELECT * FROM log", ReasonNoKey},
		"a column twice":   {"SELECT id, id FROM customers", ReasonKeyMissing},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r, err := b.Run(ctx, "c1", c.script, false)
			require.NoError(t, err)
			assert.Equal(t, c.reason, reasonOf(r))
			assert.Empty(t, r.KeyColumns)
			for _, column := range r.Columns {
				assert.False(t, column.Editable, column.Name)
			}
		})
	}

	readOnly, _ := fixture(t, true)
	ro, err := readOnly.Run(ctx, "c1", "SELECT * FROM orders", false)
	require.NoError(t, err)
	assert.Equal(t, ReasonReadOnly, reasonOf(ro))
	require.NotNil(t, ro.Source, "a read-only connection still follows keys")

	empty, err := b.Run(ctx, "c1", "SELECT * FROM orders WHERE id < 0", false)
	require.NoError(t, err)
	assert.Empty(t, empty.Rows)
	assert.Equal(t, []string{"id"}, empty.KeyColumns, "no rows, but a row can be added")
	require.NoError(t, jsonwire.AssertNoNilSlices(empty))
}

// markForeign makes a table of the cached schema an IRIS foreign table, which SQLite cannot have.
func markForeign(t *testing.T, b *Browser, connectionID, table string) {
	t.Helper()
	_, err := b.Browse(t.Context(), connectionID, BrowseRequest{Table: TableRef{Name: table}}, false)
	require.NoError(t, err, "reads the schema into the cache")
	b.mu.Lock()
	defer b.mu.Unlock()
	entry := b.entries[connectionID]
	require.NotNil(t, entry)
	require.NotNil(t, entry.schema)
	for i := range entry.schema.Tables {
		if entry.schema.Tables[i].Name == table {
			entry.schema.Tables[i].Foreign = &dbml.ForeignSource{Server: "SQLUSER.MSSQL", Table: "dbo." + table}
			return
		}
	}
	t.Fatalf("no table %q", table)
}

// DBB-007: an IRIS foreign table is read, and its keys followed, but never written.
func TestAForeignTableIsReadButNotWritten(t *testing.T) {
	b, _ := fixture(t, false)
	ctx := t.Context()
	markForeign(t, b, "c1", "orders")

	page, err := b.Browse(ctx, "c1", BrowseRequest{Table: TableRef{Name: "orders"}}, false)
	require.NoError(t, err)
	require.NotNil(t, page.ReadOnlyReason)
	assert.Equal(t, ReasonForeignTable, *page.ReadOnlyReason)
	assert.Equal(t, []string{"id"}, page.KeyColumns, "its key still picks out a row to follow")
	for _, c := range page.Columns {
		assert.False(t, c.Editable, c.Name)
	}

	_, err = b.Apply(ctx, "c1", TableRef{Name: "orders"}, Changes{Updates: []RowUpdate{{
		Key: map[string]*string{"id": new("1")}, Set: map[string]*string{"total": new("2")}}}}, true)
	require.ErrorIs(t, err, ErrForeignTable, "refused even for the preview")

	result, err := b.Run(ctx, "c1", "SELECT * FROM orders", false)
	require.NoError(t, err)
	require.NotNil(t, result.Source, "its keys can be followed from a console result")
	require.NotNil(t, result.ReadOnlyReason)
	assert.Equal(t, ReasonForeignTable, *result.ReadOnlyReason)
	assert.Empty(t, result.KeyColumns)

	own, err := b.Browse(ctx, "c1", BrowseRequest{Table: customers()}, false)
	require.NoError(t, err)
	assert.Nil(t, own.ReadOnlyReason, "a table of the database's own stays editable")
	keyless, err := b.Browse(ctx, "c1", BrowseRequest{Table: TableRef{Name: "log"}}, false)
	require.NoError(t, err)
	require.NotNil(t, keyless.ReadOnlyReason)
	assert.Equal(t, ReasonNoKey, *keyless.ReadOnlyReason)
}
