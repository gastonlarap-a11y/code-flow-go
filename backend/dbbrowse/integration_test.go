package dbbrowse

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/dbml"
)

// Against real servers, for what SQLite cannot show (DBB-005, DBB-003): PostgreSQL's casts from
// text, the read-only transactions of PostgreSQL and MySQL, and SQL Server's always-rolled-back read.
//
// Skipped unless CORAFLOW_DB_IT=1. Each engine is reached on localhost with the user `postgres` /
// `root` / `sa` and the database `shop`, on the port in CORAFLOW_DB_IT_PG_PORT /
// CORAFLOW_DB_IT_MYSQL_PORT / CORAFLOW_DB_IT_MSSQL_PORT; an engine whose port is unset is skipped.
// The password is CORAFLOW_DB_IT_PASSWORD, except SQL Server's (CORAFLOW_DB_IT_MSSQL_PASSWORD), which
// must meet its complexity rule. 26-db-browser.md says how they were started.

func integrationConnection(t *testing.T, driver, portVariable, user, passwordVariable string) (dbml.Connection, string) {
	t.Helper()
	if os.Getenv("CORAFLOW_DB_IT") != "1" {
		t.Skip("set CORAFLOW_DB_IT=1 to run against real servers")
	}
	port, err := strconv.ParseInt(os.Getenv(portVariable), 10, 64)
	if err != nil {
		t.Skipf("%s is not set", portVariable)
	}
	host, database := "127.0.0.1", "shop"
	return dbml.Connection{
		ID: "it", Name: driver, Driver: driver, Host: &host, Port: &port,
		Database: &database, Username: &user,
	}, os.Getenv(passwordVariable)
}

type passwordResolver struct {
	connection dbml.Connection
	password   string
}

func (p passwordResolver) Resolve(_ context.Context, _ string) (dbml.Connection, string, error) {
	return p.connection, p.password, nil
}

func TestAgainstRealServers(t *testing.T) {
	engines := map[string]struct {
		driver, portVariable, user, passwordVariable string
		schema                                       func(dbml.Connection) string
		ddl                                          []string
	}{
		"postgres": {
			driver: dbml.DriverPostgres, portVariable: "CORAFLOW_DB_IT_PG_PORT", user: "postgres",
			passwordVariable: "CORAFLOW_DB_IT_PASSWORD",
			schema:           func(dbml.Connection) string { return "public" },
			ddl: []string{
				`DROP TABLE IF EXISTS orders`, `DROP TABLE IF EXISTS customers`,
				`CREATE TABLE customers (id integer PRIMARY KEY, name varchar(40) NOT NULL,
				  born date, seen timestamptz, vip boolean, balance numeric(10,2))`,
				`CREATE TABLE orders (id bigint PRIMARY KEY, customer_id integer REFERENCES customers(id))`,
			},
		},
		"mysql": {
			driver: dbml.DriverMySQL, portVariable: "CORAFLOW_DB_IT_MYSQL_PORT", user: "root",
			passwordVariable: "CORAFLOW_DB_IT_PASSWORD",
			schema:           func(dbml.Connection) string { return "shop" },
			ddl: []string{
				`DROP TABLE IF EXISTS orders`, `DROP TABLE IF EXISTS customers`,
				"CREATE TABLE customers (id int PRIMARY KEY, name varchar(40) NOT NULL, " +
					"born date, seen datetime, vip tinyint(1), balance decimal(10,2))",
				`CREATE TABLE orders (id bigint PRIMARY KEY, customer_id int, FOREIGN KEY (customer_id) REFERENCES customers(id))`,
			},
		},
		"sqlserver": {
			driver: dbml.DriverSQLServer, portVariable: "CORAFLOW_DB_IT_MSSQL_PORT", user: "sa",
			passwordVariable: "CORAFLOW_DB_IT_MSSQL_PASSWORD",
			schema:           func(dbml.Connection) string { return "dbo" },
			ddl: []string{
				`DROP TABLE IF EXISTS orders`, `DROP TABLE IF EXISTS customers`,
				"CREATE TABLE customers (id int PRIMARY KEY, name varchar(40) NOT NULL, " +
					"born date, seen datetime2, vip bit, balance decimal(10,2))",
				`CREATE TABLE orders (id bigint PRIMARY KEY, customer_id int REFERENCES customers(id))`,
			},
		},
	}

	for name, engine := range engines {
		t.Run(name, func(t *testing.T) {
			connection, password := integrationConnection(t, engine.driver, engine.portVariable, engine.user, engine.passwordVariable)
			ctx := t.Context()

			raw, err := dbml.OpenForBrowsing(ctx, connection, password)
			require.NoError(t, err)
			for _, statement := range engine.ddl {
				_, err := raw.ExecContext(ctx, statement)
				require.NoError(t, err, statement)
			}
			for i := 1; i <= 3; i++ {
				_, err := raw.ExecContext(ctx, fmt.Sprintf(`INSERT INTO customers (id, name) VALUES (%d, 'c%d')`, i, i))
				require.NoError(t, err)
			}
			_, err = raw.ExecContext(ctx, `INSERT INTO orders (id, customer_id) VALUES (10, 2), (11, 2), (12, 3)`)
			require.NoError(t, err)
			require.NoError(t, raw.Close())

			b := NewBrowser(passwordResolver{connection: connection, password: password})
			customers := TableRef{Schema: engine.schema(connection), Name: "customers"}
			orders := TableRef{Schema: engine.schema(connection), Name: "orders"}

			// Text compared with an integer and a bigint: the cast (PostgreSQL) or the engine's own
			// conversion (MySQL) has to make "2" mean 2.
			page, err := b.Browse(ctx, "it", BrowseRequest{Table: orders,
				Filters: []Filter{{Column: "customer_id", Value: new("2")}}, OrderBy: []Order{{Column: "id"}}}, true)
			require.NoError(t, err)
			assert.Equal(t, []string{"10", "11"}, texts(page.Rows, 0))

			// Every kind of value written from text, and a null.
			_, err = b.Apply(ctx, "it", customers, Changes{
				Updates: []RowUpdate{{Key: map[string]*string{"id": new("1")}, Set: map[string]*string{
					"name": new("Ana"), "born": new("1990-05-17"), "seen": new("2026-12-15 10:30:00"),
					"vip":     new(map[string]string{"postgres": "true", "mysql": "1", "sqlserver": "1"}[name]),
					"balance": new("12.50"),
				}}},
				Inserts: []map[string]*string{{"id": new("4"), "name": new("new"), "born": nil}},
				Deletes: []RowKey{{Key: map[string]*string{"id": new("3")}}},
			}, false)
			require.Error(t, err, "customer 3 still has an order, so the delete is refused and the save undone")

			done, err := b.Apply(ctx, "it", customers, Changes{
				Updates: []RowUpdate{{Key: map[string]*string{"id": new("1")}, Set: map[string]*string{
					"name": new("Ana"), "born": new("1990-05-17"), "seen": new("2026-12-15 10:30:00"),
					"vip":     new(map[string]string{"postgres": "true", "mysql": "1", "sqlserver": "1"}[name]),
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

			count, err := b.Count(ctx, "it", BrowseRequest{Table: customers})
			require.NoError(t, err)
			assert.EqualValues(t, 4, count)

			// The engine's wall: a write handed to the read path never lands. PostgreSQL and MySQL
			// refuse it in a read-only transaction; SQL Server has none, and rolls it back.
			s, err := b.open(ctx, "it", false)
			require.NoError(t, err)
			_, _, err = s.read(ctx, "DELETE FROM orders", nil, 10)
			s.close()
			if engine.driver != dbml.DriverSQLServer {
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
