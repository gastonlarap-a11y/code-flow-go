package dbml

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// DBB-015: the condition that keeps a catalogue read to the picked schemas, per engine.
func TestTheSchemaFilterSpellsEachEnginesParameters(t *testing.T) {
	picked := []string{"app", "SQLUser"}
	cases := map[string]struct {
		connection Connection
		keyword    string
		columns    []string
		want       string
		args       []any
	}{
		"no pick reads every schema": {
			connection: Connection{Driver: DriverIRIS, Schemas: []string{}},
			keyword:    "AND", columns: []string{"c.TABLE_SCHEMA"},
		},
		"IRIS": {
			connection: Connection{Driver: DriverIRIS, Schemas: picked},
			keyword:    "AND", columns: []string{"c.TABLE_SCHEMA"},
			want: " AND c.TABLE_SCHEMA IN (?, ?)", args: []any{"app", "SQLUser"},
		},
		"PostgreSQL numbers across both ends of a key": {
			connection: Connection{Driver: DriverPostgres, Schemas: picked},
			keyword:    "AND", columns: []string{"fn.nspname", "tn.nspname"},
			want: " AND fn.nspname IN ($1, $2) AND tn.nspname IN ($3, $4)",
			args: []any{"app", "SQLUser", "app", "SQLUser"},
		},
		"SQL Server opens the WHERE": {
			connection: Connection{Driver: DriverSQLServer, Schemas: picked},
			keyword:    "WHERE", columns: []string{"SCHEMA_NAME(t.schema_id)"},
			want: " WHERE SCHEMA_NAME(t.schema_id) IN (@p1, @p2)", args: []any{"app", "SQLUser"},
		},
		"MySQL ignores a pick: it reads its one database": {
			connection: Connection{Driver: DriverMySQL, Schemas: picked},
			keyword:    "AND", columns: []string{"TABLE_SCHEMA"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			clause, args := newSchemaFilter(c.connection).clause(c.keyword, c.columns...)
			assert.Equal(t, c.want, clause)
			assert.Equal(t, c.args, args)
		})
	}
}
