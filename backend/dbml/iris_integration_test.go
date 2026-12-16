package dbml_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/dbml"
	"github.com/gastonlarap-a11y/coraflow/backend/irisodbc"
	"github.com/gastonlarap-a11y/coraflow/backend/platform"
)

// DBML-030 against a real IRIS: what its catalogue says, read through the real ODBC kit.
//
// Skipped unless CORAFLOW_DB_IT=1 and CORAFLOW_DB_IT_IRIS_PORT are set; the user is `_SYSTEM`, the
// namespace `USER` and the password CORAFLOW_DB_IT_IRIS_PASSWORD, as in
// `backend/dbbrowse/integration_test.go`. 26-db-browser.md says how the server was started.
func TestIRISIntrospectionAgainstARealServer(t *testing.T) {
	if os.Getenv("CORAFLOW_DB_IT") != "1" {
		t.Skip("set CORAFLOW_DB_IT=1 to run against real servers")
	}
	port, err := strconv.ParseInt(os.Getenv("CORAFLOW_DB_IT_IRIS_PORT"), 10, 64)
	if err != nil {
		t.Skip("CORAFLOW_DB_IT_IRIS_PORT is not set")
	}
	host, namespace, user := "127.0.0.1", "USER", "_SYSTEM"
	connection := dbml.Connection{ID: "it", Driver: dbml.DriverIRIS, Host: &host, Port: &port,
		Database: &namespace, Username: &user}
	password := os.Getenv("CORAFLOW_DB_IT_IRIS_PASSWORD")

	kit := irisodbc.New(platform.NewPaths(filepath.Join(os.TempDir(), "coraflow-db-it")), http.DefaultClient)
	deps := dbml.Deps{ODBC: kit}
	ctx := t.Context()

	db, err := deps.OpenForBrowsing(ctx, connection, password)
	require.NoError(t, err)
	for _, statement := range []string{
		`DROP TABLE IF EXISTS cfit.lines`, `DROP TABLE IF EXISTS cfit.orders`, `DROP TABLE IF EXISTS cfit.customers`,
		`CREATE TABLE cfit.customers (id BIGINT IDENTITY PRIMARY KEY, email VARCHAR(120) NOT NULL UNIQUE,
		   name VARCHAR(80), created TIMESTAMP DEFAULT CURRENT_TIMESTAMP, balance NUMERIC(10,2) DEFAULT 0,
		   note VARCHAR(20) DEFAULT 'hola')`,
		`CREATE TABLE cfit.orders (region VARCHAR(10) NOT NULL, num INTEGER NOT NULL, customer_id BIGINT NOT NULL,
		   CONSTRAINT orders_pk PRIMARY KEY (region, num),
		   CONSTRAINT orders_customer FOREIGN KEY (customer_id) REFERENCES cfit.customers (id) ON DELETE CASCADE)`,
		`CREATE TABLE cfit.lines (id INTEGER NOT NULL PRIMARY KEY, o_num INTEGER NOT NULL, o_region VARCHAR(10) NOT NULL,
		   qty INTEGER, CONSTRAINT lines_order FOREIGN KEY (o_region, o_num) REFERENCES cfit.orders (region, num))`,
		`CREATE INDEX lines_qty ON cfit.lines (qty, o_num)`,
	} {
		_, err := db.ExecContext(ctx, statement)
		require.NoError(t, err, statement)
	}
	require.NoError(t, db.Close())

	snapshot, err := deps.Introspect(ctx, connection, password)
	require.NoError(t, err)

	tables := map[string]dbml.SnapshotTable{}
	for _, table := range snapshot.Tables {
		if table.Schema == "cfit" {
			tables[table.Name] = table
		}
		assert.NotEqual(t, "%Library", table.Schema, "system tables are left out")
	}
	require.Len(t, tables, 3)

	columns := map[string]dbml.SnapshotColumn{}
	for _, c := range tables["customers"].Columns {
		columns[c.Name] = c
	}
	assert.Equal(t, []string{"id", "email", "name", "created", "balance", "note"}, names(tables["customers"].Columns))
	assert.True(t, columns["id"].PK)
	assert.True(t, columns["id"].Increment)
	assert.False(t, columns["id"].Unique, "the IDKEY echo of the primary key is not a second claim")
	assert.Nil(t, columns["id"].DefaultValue, "an identity's generator is not a default")
	assert.True(t, columns["email"].Unique)
	assert.True(t, columns["email"].NotNull)
	assert.Equal(t, "varchar(120)", columns["email"].Type)
	assert.Equal(t, "numeric(10,2)", columns["balance"].Type)
	require.NotNil(t, columns["note"].DefaultValue)
	assert.Equal(t, "hola", *columns["note"].DefaultValue)
	require.NotNil(t, columns["created"].DefaultValue)
	assert.Equal(t, "CURRENT_TIMESTAMP", *columns["created"].DefaultValue)

	orderKey := map[string]bool{}
	for _, c := range tables["orders"].Columns {
		orderKey[c.Name] = c.PK
	}
	assert.Equal(t, map[string]bool{"region": true, "num": true, "customer_id": false}, orderKey)

	var composite *dbml.SnapshotRef
	for i, ref := range snapshot.Refs {
		if ref.FromSchema == "cfit" && ref.FromTable == "lines" {
			composite = &snapshot.Refs[i]
		}
		if ref.FromSchema == "cfit" && ref.FromTable == "orders" {
			require.NotNil(t, ref.OnDelete)
			assert.Equal(t, "CASCADE", *ref.OnDelete)
		}
	}
	require.NotNil(t, composite)
	assert.Equal(t, []string{"o_region", "o_num"}, composite.FromColumns, "members in key order")
	assert.Equal(t, []string{"region", "num"}, composite.ToColumns, "paired with the right ones")

	var drawn []string
	for _, index := range tables["lines"].Indexes {
		if index.Name != nil && *index.Name == "lines_qty" {
			drawn = index.Columns
		}
	}
	assert.Equal(t, []string{"qty", "o_num"}, drawn)
}

func names(columns []dbml.SnapshotColumn) []string {
	out := make([]string, 0, len(columns))
	for _, c := range columns {
		out = append(out, c.Name)
	}
	return out
}

// TestIRISForeignTablesAgainstARealServer reads, and only reads, an IRIS that already holds foreign
// tables: their keys come from the server behind them. It needs a namespace whose foreign tables
// name a server with keys, so it runs only when pointed at one:
//
//	CORAFLOW_DB_IT=1 CORAFLOW_DB_IT_IRIS_FOREIGN=PORT/NAMESPACE/USER/SCHEMA CORAFLOW_DB_IT_IRIS_PASSWORD=…
func TestIRISForeignTablesAgainstARealServer(t *testing.T) {
	if os.Getenv("CORAFLOW_DB_IT") != "1" {
		t.Skip("set CORAFLOW_DB_IT=1 to run against real servers")
	}
	target := strings.Split(os.Getenv("CORAFLOW_DB_IT_IRIS_FOREIGN"), "/")
	if len(target) != 4 {
		t.Skip("CORAFLOW_DB_IT_IRIS_FOREIGN is not PORT/NAMESPACE/USER/SCHEMA")
	}
	port, err := strconv.ParseInt(target[0], 10, 64)
	require.NoError(t, err)
	host, namespace, user, schema := "127.0.0.1", target[1], target[2], target[3]
	connection := dbml.Connection{ID: "it-foreign", Driver: dbml.DriverIRIS, Host: &host, Port: &port,
		Database: &namespace, Username: &user, Schemas: []string{schema}}

	kit := irisodbc.New(platform.NewPaths(filepath.Join(os.TempDir(), "coraflow-db-it")), http.DefaultClient)
	snapshot, err := dbml.Deps{ODBC: kit}.Introspect(t.Context(), connection, os.Getenv("CORAFLOW_DB_IT_IRIS_PASSWORD"))
	require.NoError(t, err)

	foreign, keyed := 0, 0
	for _, table := range snapshot.Tables {
		if table.Foreign == nil {
			continue
		}
		foreign++
		for _, column := range table.Columns {
			if column.PK {
				keyed++
				break
			}
		}
	}
	require.Positive(t, foreign, "the schema holds foreign tables")
	assert.Positive(t, keyed, "their keys came from the server behind them")
	assert.NotEmpty(t, snapshot.Refs, "and so did their references")
	t.Logf("%d foreign tables, %d with a key, %d references", foreign, keyed, len(snapshot.Refs))
}
