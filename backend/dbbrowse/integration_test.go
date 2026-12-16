package dbbrowse

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/dbml"
	"github.com/gastonlarap-a11y/coraflow/backend/irisodbc"
	"github.com/gastonlarap-a11y/coraflow/backend/platform"
)

// Against real servers, for what SQLite cannot show (DBB-005, DBB-003): PostgreSQL's casts from
// text, the read-only transactions of PostgreSQL and MySQL, and the always-rolled-back read of SQL
// Server and IRIS.
//
// Skipped unless CORAFLOW_DB_IT=1. Each engine is reached on localhost with the user `postgres` /
// `root` / `sa` / `_SYSTEM` and the database `shop` (IRIS: the namespace `USER`), on the port in
// CORAFLOW_DB_IT_PG_PORT / CORAFLOW_DB_IT_MYSQL_PORT / CORAFLOW_DB_IT_MSSQL_PORT /
// CORAFLOW_DB_IT_IRIS_PORT; an engine whose port is unset is skipped. The password is
// CORAFLOW_DB_IT_PASSWORD, except SQL Server's (CORAFLOW_DB_IT_MSSQL_PASSWORD), which must meet its
// complexity rule, and IRIS's (CORAFLOW_DB_IT_IRIS_PASSWORD). IRIS fetches the real ODBC kit into a
// folder under the temporary directory, kept between runs. 26-db-browser.md says how the servers
// were started.

func integrationConnection(t *testing.T, driver, portVariable, user, database, passwordVariable string) (dbml.Connection, string) {
	t.Helper()
	if os.Getenv("CORAFLOW_DB_IT") != "1" {
		t.Skip("set CORAFLOW_DB_IT=1 to run against real servers")
	}
	port, err := strconv.ParseInt(os.Getenv(portVariable), 10, 64)
	if err != nil {
		t.Skipf("%s is not set", portVariable)
	}
	host := "127.0.0.1"
	return dbml.Connection{
		ID: "it", Name: driver, Driver: driver, Host: &host, Port: &port,
		Database: &database, Username: &user,
	}, os.Getenv(passwordVariable)
}

type passwordResolver struct {
	connection dbml.Connection
	password   string
	deps       dbml.Deps
}

func (p passwordResolver) LookupConnection(context.Context, string) (dbml.Connection, error) {
	return p.connection, nil
}

func (p passwordResolver) LookupPassword(string) (string, error) { return p.password, nil }

func (p passwordResolver) OpenForBrowsing(ctx context.Context, connection dbml.Connection, password string) (*sql.DB, error) {
	return p.deps.OpenForBrowsing(ctx, connection, password)
}

func TestAgainstRealServers(t *testing.T) {
	engines := map[string]struct {
		driver, portVariable, user, database, passwordVariable string
		schema                                                 func(dbml.Connection) string
		ddl                                                    []string
		vip                                                    string
	}{
		"postgres": {
			driver: dbml.DriverPostgres, portVariable: "CORAFLOW_DB_IT_PG_PORT", user: "postgres",
			database: "shop", passwordVariable: "CORAFLOW_DB_IT_PASSWORD", vip: "true",
			schema: func(dbml.Connection) string { return "public" },
			ddl: []string{
				`DROP TABLE IF EXISTS orders`, `DROP TABLE IF EXISTS customers`,
				`CREATE TABLE customers (id integer PRIMARY KEY, name varchar(40) NOT NULL,
				  born date, seen timestamptz, vip boolean, balance numeric(10,2))`,
				`CREATE TABLE orders (id bigint PRIMARY KEY, customer_id integer REFERENCES customers(id))`,
			},
		},
		"mysql": {
			driver: dbml.DriverMySQL, portVariable: "CORAFLOW_DB_IT_MYSQL_PORT", user: "root",
			database: "shop", passwordVariable: "CORAFLOW_DB_IT_PASSWORD", vip: "1",
			schema: func(dbml.Connection) string { return "shop" },
			ddl: []string{
				`DROP TABLE IF EXISTS orders`, `DROP TABLE IF EXISTS customers`,
				"CREATE TABLE customers (id int PRIMARY KEY, name varchar(40) NOT NULL, " +
					"born date, seen datetime, vip tinyint(1), balance decimal(10,2))",
				`CREATE TABLE orders (id bigint PRIMARY KEY, customer_id int, FOREIGN KEY (customer_id) REFERENCES customers(id))`,
			},
		},
		"sqlserver": {
			driver: dbml.DriverSQLServer, portVariable: "CORAFLOW_DB_IT_MSSQL_PORT", user: "sa",
			database: "shop", passwordVariable: "CORAFLOW_DB_IT_MSSQL_PASSWORD", vip: "1",
			schema: func(dbml.Connection) string { return "dbo" },
			ddl: []string{
				`DROP TABLE IF EXISTS orders`, `DROP TABLE IF EXISTS customers`,
				"CREATE TABLE customers (id int PRIMARY KEY, name varchar(40) NOT NULL, " +
					"born date, seen datetime2, vip bit, balance decimal(10,2))",
				`CREATE TABLE orders (id bigint PRIMARY KEY, customer_id int REFERENCES customers(id))`,
			},
		},
		// IRIS: a `BIT` takes only 1 and 0, and unqualified tables land in the schema `SQLUser`.
		"iris": {
			driver: dbml.DriverIRIS, portVariable: "CORAFLOW_DB_IT_IRIS_PORT", user: "_SYSTEM",
			database: "USER", passwordVariable: "CORAFLOW_DB_IT_IRIS_PASSWORD", vip: "1",
			schema: func(dbml.Connection) string { return "SQLUser" },
			ddl: []string{
				`DROP TABLE IF EXISTS orders`, `DROP TABLE IF EXISTS customers`,
				"CREATE TABLE customers (id int PRIMARY KEY, name varchar(40) NOT NULL, " +
					"born date, seen timestamp, vip bit, balance numeric(10,2))",
				`CREATE TABLE orders (id bigint PRIMARY KEY, customer_id int REFERENCES customers(id))`,
			},
		},
	}

	// The real kit, fetched once into a folder kept between runs.
	kit := irisodbc.New(platform.NewPaths(filepath.Join(os.TempDir(), "coraflow-db-it")), http.DefaultClient)
	deps := dbml.Deps{ODBC: kit}

	for name, engine := range engines {
		t.Run(name, func(t *testing.T) {
			connection, password := integrationConnection(t, engine.driver, engine.portVariable, engine.user, engine.database, engine.passwordVariable)
			ctx := t.Context()

			raw, err := deps.OpenForBrowsing(ctx, connection, password)
			require.NoError(t, err)
			for _, statement := range engine.ddl {
				_, err := raw.ExecContext(ctx, statement)
				require.NoError(t, err, statement)
			}
			for i := 1; i <= 3; i++ {
				_, err := raw.ExecContext(ctx, fmt.Sprintf(`INSERT INTO customers (id, name) VALUES (%d, 'c%d')`, i, i))
				require.NoError(t, err)
			}
			for _, order := range [][2]int{{10, 2}, {11, 2}, {12, 3}} {
				_, err = raw.ExecContext(ctx, fmt.Sprintf(`INSERT INTO orders (id, customer_id) VALUES (%d, %d)`, order[0], order[1]))
				require.NoError(t, err)
			}
			require.NoError(t, raw.Close())

			b := NewBrowser(passwordResolver{connection: connection, password: password, deps: deps})
			t.Cleanup(b.Close)
			customers := TableRef{Schema: engine.schema(connection), Name: "customers"}
			orders := TableRef{Schema: engine.schema(connection), Name: "orders"}

			// Text compared with an integer and a bigint: the cast (PostgreSQL) or the engine's own
			// conversion (MySQL) has to make "2" mean 2.
			page, err := b.Browse(ctx, "it", BrowseRequest{Table: orders,
				Filters: []Filter{{Column: "customer_id", Value: new("2")}}, OrderBy: []Order{{Column: "id"}}}, true)
			require.NoError(t, err)
			assert.Equal(t, []string{"10", "11"}, texts(page.Rows, 0))

			// Pages after the first, each engine cutting them its own way (IRIS: TOP, then skipping).
			var walked []string
			for offset := 0; ; offset += 2 {
				step, err := b.Browse(ctx, "it", BrowseRequest{Table: customers, Limit: 2, Offset: offset,
					OrderBy: []Order{{Column: "id", Desc: true}}}, false)
				require.NoError(t, err)
				walked = append(walked, texts(step.Rows, 0)...)
				if !step.HasMore {
					break
				}
			}
			assert.Equal(t, []string{"3", "2", "1"}, walked)

			// Every kind of value written from text, and a null.
			_, err = b.Apply(ctx, "it", customers, Changes{
				Updates: []RowUpdate{{Key: map[string]*string{"id": new("1")}, Set: map[string]*string{
					"name": new("Ana"), "born": new("1990-05-17"), "seen": new("2026-12-15 10:30:00"),
					"vip":     new(engine.vip),
					"balance": new("12.50"),
				}}},
				Inserts: []map[string]*string{{"id": new("4"), "name": new("new"), "born": nil}},
				Deletes: []RowKey{{Key: map[string]*string{"id": new("3")}}},
			}, false)
			require.Error(t, err, "customer 3 still has an order, so the delete is refused and the save undone")

			done, err := b.Apply(ctx, "it", customers, Changes{
				Updates: []RowUpdate{{Key: map[string]*string{"id": new("1")}, Set: map[string]*string{
					"name": new("Ana"), "born": new("1990-05-17"), "seen": new("2026-12-15 10:30:00"),
					"vip":     new(engine.vip),
					"balance": new("12.50"),
				}}},
				Inserts: []map[string]*string{{"id": new("4"), "name": new("new"), "born": nil}},
			}, false)
			require.NoError(t, err)
			assert.Equal(t, int64(1), done.Updated)
			assert.Equal(t, int64(1), done.Inserted)

			back, err := b.Browse(ctx, "it", BrowseRequest{Table: customers,
				Filters: []Filter{{Column: "id", Value: new("1")}}}, false)
			require.NoError(t, err)
			require.Len(t, back.Rows, 1)
			row := map[string]*string{}
			for i, c := range back.Columns {
				row[c.Name] = back.Rows[0][i]
			}
			assert.Equal(t, "Ana", *row["name"])
			assert.Equal(t, "1990-05-17", *row["born"])
			assert.Equal(t, "12.50", *row["balance"])
			// What the grid shows is what the column takes back (DBB-005); on IRIS a `BIT` accepts
			// only 1 and 0, so that is what it shows.
			if engine.driver == dbml.DriverIRIS {
				assert.Equal(t, "1", *row["vip"])
			}

			count, err := b.Count(ctx, "it", BrowseRequest{Table: customers})
			require.NoError(t, err)
			assert.EqualValues(t, 4, count)

			// A console read of one table, named without its schema, is that table's rows (DBB-006).
			result, err := b.Run(ctx, "it", "SELECT * FROM customers WHERE id = 1", false)
			require.NoError(t, err)
			require.NotNil(t, result.Source)
			assert.Equal(t, customers, *result.Source)
			assert.Equal(t, []string{"id"}, result.KeyColumns)
			assert.Nil(t, result.ReadOnlyReason)

			// The engine's wall: a write handed to the read path never lands. PostgreSQL and MySQL
			// refuse it in a read-only transaction; SQL Server and IRIS have none, and roll it back.
			s, err := b.open(ctx, "it", false, needSchema)
			require.NoError(t, err)
			_, _, err = s.read(ctx, "DELETE FROM orders", nil, 0, 10)
			b.release(ctx, s, nil)
			if engine.driver != dbml.DriverSQLServer && engine.driver != dbml.DriverIRIS {
				require.Error(t, err, "a read-only transaction refuses a write")
			}
			left, err := b.Count(ctx, "it", BrowseRequest{Table: orders})
			require.NoError(t, err)
			assert.EqualValues(t, 3, left, "nothing was deleted")

			// The console: a write asks first, and runs once confirmed.
			asked, err := b.Run(ctx, "it", "UPDATE orders SET customer_id = 1 WHERE id = 12", false)
			require.NoError(t, err)
			assert.True(t, asked.NeedsConfirmation)
			ran, err := b.Run(ctx, "it", "UPDATE orders SET customer_id = 1 WHERE id = 12; SELECT COUNT(*) AS n FROM orders WHERE customer_id = 1", true)
			require.NoError(t, err)
			assert.EqualValues(t, 1, ran.Affected)
			assert.Equal(t, []string{"1"}, texts(ran.Rows, 0))
		})
	}
}

// DBB-015 against real servers: the schemas listed with their tables, and a pick that reads only
// those, dropping a key towards a schema left out. SQL Server's spelling is covered by the unit
// test of the filter; the run on 2026-12-16 had no disposable SQL Server.
func TestSchemaPickAgainstRealServers(t *testing.T) {
	engines := map[string]struct {
		driver, portVariable, user, database, passwordVariable string
		ddl                                                    []string
	}{
		"postgres": {
			driver: dbml.DriverPostgres, portVariable: "CORAFLOW_DB_IT_PG_PORT", user: "postgres",
			database: "shop", passwordVariable: "CORAFLOW_DB_IT_PASSWORD",
			ddl: []string{
				`DROP SCHEMA IF EXISTS cfpick_a CASCADE`, `DROP SCHEMA IF EXISTS cfpick_b CASCADE`,
				`CREATE SCHEMA cfpick_a`, `CREATE SCHEMA cfpick_b`,
				`CREATE TABLE cfpick_b.owners (id integer PRIMARY KEY)`,
				`CREATE TABLE cfpick_a.pets (id integer PRIMARY KEY, owner_id integer REFERENCES cfpick_b.owners(id))`,
				`CREATE TABLE cfpick_a.toys (id integer PRIMARY KEY, pet_id integer REFERENCES cfpick_a.pets(id))`,
			},
		},
		"iris": {
			driver: dbml.DriverIRIS, portVariable: "CORAFLOW_DB_IT_IRIS_PORT", user: "_SYSTEM",
			database: "USER", passwordVariable: "CORAFLOW_DB_IT_IRIS_PASSWORD",
			ddl: []string{
				`DROP TABLE IF EXISTS cfpick_a.toys`, `DROP TABLE IF EXISTS cfpick_a.pets`, `DROP TABLE IF EXISTS cfpick_b.owners`,
				`CREATE TABLE cfpick_b.owners (id INTEGER PRIMARY KEY)`,
				`CREATE TABLE cfpick_a.pets (id INTEGER PRIMARY KEY, owner_id INTEGER REFERENCES cfpick_b.owners(id))`,
				`CREATE TABLE cfpick_a.toys (id INTEGER PRIMARY KEY, pet_id INTEGER REFERENCES cfpick_a.pets(id))`,
			},
		},
	}

	kit := irisodbc.New(platform.NewPaths(filepath.Join(os.TempDir(), "coraflow-db-it")), http.DefaultClient)
	deps := dbml.Deps{ODBC: kit}

	for name, engine := range engines {
		t.Run(name, func(t *testing.T) {
			connection, password := integrationConnection(t, engine.driver, engine.portVariable, engine.user, engine.database, engine.passwordVariable)
			ctx := t.Context()

			raw, err := deps.OpenForBrowsing(ctx, connection, password)
			require.NoError(t, err)
			for _, statement := range engine.ddl {
				_, err := raw.ExecContext(ctx, statement)
				require.NoError(t, err, statement)
			}
			require.NoError(t, raw.Close())

			b := NewBrowser(passwordResolver{connection: connection, password: password, deps: deps})
			t.Cleanup(b.Close)
			listed, err := b.ListSchemas(ctx, "it")
			require.NoError(t, err)
			counts := map[string]int64{}
			for _, schema := range listed {
				counts[schema.Name] = schema.Tables
			}
			assert.Equal(t, int64(2), counts["cfpick_a"])
			assert.Equal(t, int64(1), counts["cfpick_b"])

			tablesOf := func(snapshot dbml.SchemaSnapshot) []string {
				names := make([]string, 0, len(snapshot.Tables))
				for _, table := range snapshot.Tables {
					names = append(names, table.Schema+"."+table.Name)
				}
				return names
			}

			connection.Schemas = []string{"cfpick_a"}
			onlyA, err := deps.Introspect(ctx, connection, password)
			require.NoError(t, err)
			assert.ElementsMatch(t, []string{"cfpick_a.pets", "cfpick_a.toys"}, tablesOf(onlyA))
			require.Len(t, onlyA.Refs, 1, "the key towards cfpick_b, which was not read, is dropped")
			assert.Equal(t, "toys", onlyA.Refs[0].FromTable)

			connection.Schemas = []string{"cfpick_a", "cfpick_b"}
			both, err := deps.Introspect(ctx, connection, password)
			require.NoError(t, err)
			assert.ElementsMatch(t, []string{"cfpick_a.pets", "cfpick_a.toys", "cfpick_b.owners"}, tablesOf(both))
			assert.Len(t, both.Refs, 2)
		})
	}
}
