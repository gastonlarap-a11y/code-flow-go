package dbbrowse

import (
	"context"
	"database/sql"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/coraflow/backend/dbml"
)

// countingResolver counts the dials and the password reads, and lets a test save the connection
// again (a new `updated_at`).
type countingResolver struct {
	mu         sync.Mutex
	connection dbml.Connection
	dials      []*sql.DB
	passwords  int
}

func (c *countingResolver) LookupConnection(_ context.Context, id string) (dbml.Connection, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if id != c.connection.ID {
		return dbml.Connection{}, dbml.ErrNotFound
	}
	return c.connection, nil
}

func (c *countingResolver) LookupPassword(string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.passwords++
	return "", nil
}

func (c *countingResolver) OpenForBrowsing(ctx context.Context, connection dbml.Connection, password string) (*sql.DB, error) {
	db, err := dbml.OpenForBrowsing(ctx, connection, password)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dials = append(c.dials, db)
	return db, nil
}

func (c *countingResolver) dialCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.dials)
}

func (c *countingResolver) save(updatedAt string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.connection.UpdatedAt = updatedAt
}

// keptFixture is the shop of `fixture`, behind a browser that keeps SQLite's handle open as it does
// a server's, and a clock the test moves.
func keptFixture(t *testing.T) (*Browser, *countingResolver, *time.Time, string) {
	t.Helper()
	_, path := fixture(t, false)
	resolver := &countingResolver{connection: dbml.Connection{
		ID: "c1", Name: "shop", Driver: dbml.DriverSQLite, FilePath: &path, UpdatedAt: "v1",
	}}
	clock := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	b := NewBrowser(resolver)
	b.keepOpen = func(string) bool { return true }
	b.now = func() time.Time { return clock }
	t.Cleanup(b.Close)
	return b, resolver, &clock, path
}

func addTable(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `CREATE TABLE later (id INTEGER PRIMARY KEY)`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
}

// DBB-016: a server's handle is dialled once and reused, and the password is read only to dial.
func TestAKeptHandleIsDialledOnce(t *testing.T) {
	b, resolver, _, _ := keptFixture(t)
	ctx := t.Context()

	for range 3 {
		_, err := b.Browse(ctx, "c1", BrowseRequest{Table: customers()}, false)
		require.NoError(t, err)
	}
	_, err := b.Count(ctx, "c1", BrowseRequest{Table: customers()})
	require.NoError(t, err)
	_, err = b.Run(ctx, "c1", "SELECT 1", false)
	require.NoError(t, err)

	assert.Equal(t, 1, resolver.dialCount())
	assert.Equal(t, 1, resolver.passwords)
}

// DBML-026: SQLite keeps no handle, so its file is never left open between calls.
func TestSQLiteIsDialledOnEveryCall(t *testing.T) {
	_, path := fixture(t, false)
	resolver := &countingResolver{connection: dbml.Connection{ID: "c1", Driver: dbml.DriverSQLite, FilePath: &path}}
	b := NewBrowser(resolver)
	t.Cleanup(b.Close)

	for range 2 {
		_, err := b.Browse(t.Context(), "c1", BrowseRequest{Table: customers()}, false)
		require.NoError(t, err)
	}
	assert.Equal(t, 2, resolver.dialCount())
	for _, db := range resolver.dials {
		require.Error(t, db.PingContext(t.Context()), "every handle was closed after its call")
	}
}

// DBB-009: the schema is kept past the old two minutes, until a refresh drops it.
func TestTheSchemaIsKeptUntilARefresh(t *testing.T) {
	b, _, clock, path := keptFixture(t)
	ctx := t.Context()
	later := BrowseRequest{Table: TableRef{Name: "later"}}

	_, err := b.Browse(ctx, "c1", BrowseRequest{Table: customers()}, false)
	require.NoError(t, err)
	addTable(t, path)

	*clock = clock.Add(10 * time.Minute)
	_, err = b.Browse(ctx, "c1", later, false)
	require.ErrorIs(t, err, ErrUnknownName, "ten minutes on, the schema read first is still the one checked")

	_, err = b.Browse(ctx, "c1", later, true)
	require.NoError(t, err, "a refresh reads the new table")
}

// DBB-016: saving the connection — a new address, password or pick of schemas — starts over: a new
// dial, and the schema read again.
func TestSavingTheConnectionDialsAgain(t *testing.T) {
	b, resolver, _, path := keptFixture(t)
	ctx := t.Context()

	_, err := b.Browse(ctx, "c1", BrowseRequest{Table: customers()}, false)
	require.NoError(t, err)
	first := resolver.dials[0]
	addTable(t, path)

	resolver.save("v2")
	_, err = b.Browse(ctx, "c1", BrowseRequest{Table: TableRef{Name: "later"}}, false)
	require.NoError(t, err, "the new version's schema is read")
	assert.Equal(t, 2, resolver.dialCount())
	require.Error(t, first.PingContext(ctx), "the old handle was closed")
}

// DBB-016: a kept handle that stopped working is thrown away and the call dials again — whether it
// is caught by the ping after an idle spell or by the call itself.
func TestADeadHandleIsDialledAgain(t *testing.T) {
	for name, idle := range map[string]time.Duration{"after an idle spell": time.Minute, "while in use": 0} {
		t.Run(name, func(t *testing.T) {
			b, resolver, clock, _ := keptFixture(t)
			ctx := t.Context()

			_, err := b.Browse(ctx, "c1", BrowseRequest{Table: customers()}, false)
			require.NoError(t, err)
			require.NoError(t, resolver.dials[0].Close(), "the server dropped the link")

			*clock = clock.Add(idle)
			page, err := b.Browse(ctx, "c1", BrowseRequest{Table: customers()}, false)
			require.NoError(t, err)
			assert.NotEmpty(t, page.Rows)
			assert.Equal(t, 2, resolver.dialCount())
		})
	}
}

// A failure that is the statement's own — not the link's — keeps the handle.
func TestAFailedStatementKeepsTheHandle(t *testing.T) {
	b, resolver, _, _ := keptFixture(t)
	ctx := t.Context()

	_, err := b.Run(ctx, "c1", "SELECT * FROM nowhere", false)
	require.Error(t, err)
	_, err = b.Browse(ctx, "c1", BrowseRequest{Table: customers()}, false)
	require.NoError(t, err)
	assert.Equal(t, 1, resolver.dialCount())
}

// A deleted connection forgets its handle.
func TestADeletedConnectionClosesItsHandle(t *testing.T) {
	b, resolver, _, _ := keptFixture(t)
	ctx := t.Context()

	_, err := b.Browse(ctx, "c1", BrowseRequest{Table: customers()}, false)
	require.NoError(t, err)
	resolver.mu.Lock()
	resolver.connection.ID = "gone"
	resolver.mu.Unlock()

	_, err = b.Browse(ctx, "c1", BrowseRequest{Table: customers()}, false)
	require.ErrorIs(t, err, dbml.ErrNotFound)
	require.Error(t, resolver.dials[0].PingContext(ctx), "the handle was closed")
}

// DBB-009: the explorer's schema is the one the browser checks names against, so the first table
// opened after it reads neither the catalogue nor the connection again.
func TestTheExplorersSchemaIsTheBrowsers(t *testing.T) {
	b, resolver, _, path := keptFixture(t)
	ctx := t.Context()

	schema, err := b.ReadSchema(ctx, "c1", false)
	require.NoError(t, err)
	require.NoError(t, jsonwire.AssertNoNilSlices(schema))
	assert.Len(t, schema.Tables, 3)

	addTable(t, path)
	_, err = b.Browse(ctx, "c1", BrowseRequest{Table: TableRef{Name: "later"}}, false)
	require.ErrorIs(t, err, ErrUnknownName, "the page used the schema the explorer read")
	assert.Equal(t, 1, resolver.dialCount())

	again, err := b.ReadSchema(ctx, "c1", true)
	require.NoError(t, err)
	assert.Len(t, again.Tables, 4, "↻ reads it again")
}

// DBB-015: SQLite reads one schema, so there is none to pick.
func TestListingSchemasRefusesAnEngineWithOne(t *testing.T) {
	b, _ := fixture(t, false)
	_, err := b.ListSchemas(t.Context(), "c1")
	require.ErrorIs(t, err, dbml.ErrOneSchema)
}
