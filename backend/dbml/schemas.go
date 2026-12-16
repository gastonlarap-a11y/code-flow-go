package dbml

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// The schemas a connection reads (26-db-browser.md DBB-015). A server such as InterSystems IRIS
// holds dozens of schemas a person never opens; reading only the ones they picked is what keeps the
// catalogue read short. An empty pick reads every schema, as before the pick existed.

// SchemaInfo is one schema a connection can read, with how many tables it holds.
type SchemaInfo struct {
	Name   string `json:"name"`
	Tables int64  `json:"tables"`
}

// ErrOneSchema refuses listing the schemas of an engine that reads only one: MySQL reads the
// database it names, SQLite has none.
var ErrOneSchema = errors.New("this engine reads a single schema, so there is none to choose")

// HasSchemas reports an engine whose connections can pick schemas.
func HasSchemas(driver string) bool {
	switch driver {
	case DriverPostgres, DriverSQLServer, DriverIRIS:
		return true
	default:
		return false
	}
}

// schemaFilter keeps a catalogue read to the schemas a connection names. With none named it adds
// nothing, and every schema is read.
type schemaFilter struct {
	schemas []string
	// param spells the engine's n-th parameter, counted from 1.
	param func(n int) string
}

func newSchemaFilter(connection Connection) schemaFilter {
	filter := schemaFilter{param: func(int) string { return "?" }}
	if HasSchemas(connection.Driver) {
		filter.schemas = connection.Schemas
	}
	switch connection.Driver {
	case DriverPostgres:
		filter.param = func(n int) string { return "$" + strconv.Itoa(n) }
	case DriverSQLServer:
		filter.param = func(n int) string { return "@p" + strconv.Itoa(n) }
	}
	return filter
}

// clause is `{keyword} column IN (…)` for each column, joined by AND, with the schemas as
// parameters, and the arguments in the order the parameters appear. `keyword` is "WHERE" or
// "AND". Empty when every schema is read.
func (f schemaFilter) clause(keyword string, columns ...string) (string, []any) {
	if len(f.schemas) == 0 {
		return "", nil
	}
	conditions := make([]string, 0, len(columns))
	args := make([]any, 0, len(columns)*len(f.schemas))
	for _, column := range columns {
		params := make([]string, 0, len(f.schemas))
		for _, schema := range f.schemas {
			args = append(args, schema)
			params = append(params, f.param(len(args)))
		}
		conditions = append(conditions, column+" IN ("+strings.Join(params, ", ")+")")
	}
	return " " + keyword + " " + strings.Join(conditions, " AND "), args
}

// ListSchemasOpen lists the schemas that hold at least one table, over a database the caller
// already dialled. The same `INFORMATION_SCHEMA` read on the three engines that have schemas: it
// is the view their column reads already use, so a schema listed here is one they can read.
func ListSchemasOpen(ctx context.Context, db *sql.DB, connection Connection) ([]SchemaInfo, error) {
	if !HasSchemas(connection.Driver) {
		return nil, ErrOneSchema
	}
	// IRIS groups by its default collation, which upper-cases: `cfpick_a` would come back as
	// `CFPICK_A`, a name the tree never shows. `%EXACT` groups by the name as written (measured
	// against IRIS Community 2026.1.0).
	schema := "TABLE_SCHEMA"
	if connection.Driver == DriverIRIS {
		schema = "%EXACT(TABLE_SCHEMA)"
	}
	rows, done, err := query(ctx, db, "schemas", `
		SELECT `+schema+`, COUNT(*)
		  FROM INFORMATION_SCHEMA.TABLES
		 WHERE TABLE_TYPE = 'BASE TABLE'
		   AND TABLE_SCHEMA NOT IN ('pg_catalog', 'information_schema')
		 GROUP BY `+schema+`
		 ORDER BY `+schema)
	if err != nil {
		return nil, err
	}
	defer done()

	out := make([]SchemaInfo, 0, 16)
	for rows.Next() {
		var schema SchemaInfo
		if err := rows.Scan(&schema.Name, &schema.Tables); err != nil {
			return nil, fmt.Errorf("scan a schema: %w", err)
		}
		out = append(out, schema)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the schemas: %w", err)
	}
	return out, nil
}
