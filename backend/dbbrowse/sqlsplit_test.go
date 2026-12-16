package dbbrowse

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// DBB-006: what splits a script and what decides whether a statement writes.
func TestClassifySplitsOnlyAtTopLevelSemicolons(t *testing.T) {
	cases := map[string]struct {
		driver, script string
		want           []Statement
	}{
		"two statements":               {"postgres", "SELECT 1; SELECT 2", []Statement{{"SELECT 1", false}, {"SELECT 2", false}}},
		"semicolon in a string":        {"postgres", "SELECT 'a;b'", []Statement{{"SELECT 'a;b'", false}}},
		"semicolon in a comment":       {"postgres", "SELECT 1 -- ; DROP TABLE x\n", []Statement{{"SELECT 1 -- ; DROP TABLE x", false}}},
		"semicolon in a block comment": {"postgres", "SELECT /* ; */ 1", []Statement{{"SELECT /* ; */ 1", false}}},
		"dollar-quoted body": {"postgres", "CREATE FUNCTION f() RETURNS int AS $$ SELECT 1; $$ LANGUAGE sql",
			[]Statement{{"CREATE FUNCTION f() RETURNS int AS $$ SELECT 1; $$ LANGUAGE sql", true}}},
		"tagged dollar quote":      {"postgres", "SELECT $x$;$x$", []Statement{{"SELECT $x$;$x$", false}}},
		"mysql backslash escape":   {"mysql", `SELECT 'it\'s; fine'`, []Statement{{`SELECT 'it\'s; fine'`, false}}},
		"mysql hash comment":       {"mysql", "SELECT 1 # ; DELETE FROM t\n", []Statement{{"SELECT 1 # ; DELETE FROM t", false}}},
		"sql server bracket":       {"sqlserver", "SELECT [a;b] FROM t", []Statement{{"SELECT [a;b] FROM t", false}}},
		"empty statements dropped": {"sqlite", " ; SELECT 1;; ", []Statement{{"SELECT 1", false}}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, c.want, Classify(c.script, c.driver))
		})
	}
}

func TestAStatementIsAWriteUnlessItIsRecognisedAsARead(t *testing.T) {
	cases := map[string]struct {
		script string
		writes bool
	}{
		"select":                    {"select * from t", false},
		"with select":               {"WITH x AS (SELECT 1) SELECT * FROM x", false},
		"with delete":               {"WITH x AS (DELETE FROM t RETURNING *) SELECT * FROM x", true},
		"select into a new table":   {"SELECT * INTO copy FROM t", true},
		"explain":                   {"EXPLAIN SELECT 1", false},
		"explain analyze a select":  {"EXPLAIN ANALYZE SELECT 1", false},
		"explain analyze a delete":  {"EXPLAIN ANALYZE DELETE FROM t", true},
		"explain options delete":    {"EXPLAIN (ANALYZE, BUFFERS) DELETE FROM t", true},
		"pragma read":               {"PRAGMA table_info(t)", false},
		"pragma set":                {"PRAGMA user_version = 3", true},
		"show":                      {"SHOW TABLES", false},
		"update":                    {"UPDATE t SET a = 1", true},
		"stored procedure":          {"EXEC dbo.cleanup", true},
		"unknown leader":            {"VACUUM", true},
		"leading comment":           {"/* hi */ SELECT 1", false},
		"leading parenthesis":       {"(SELECT 1) UNION (SELECT 2)", false},
		"select calling for update": {"SELECT * FROM t FOR UPDATE", true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			statements := Classify(c.script, "postgres")
			require.Len(t, statements, 1)
			assert.Equal(t, c.writes, statements[0].Writes)
		})
	}
}

// DBB-003: a WHERE fragment cannot end the query.
func TestAFilterMustBeOneExpression(t *testing.T) {
	assert.True(t, singleExpression("", "postgres"))
	assert.True(t, singleExpression("name = 'a;b'", "postgres"))
	assert.True(t, singleExpression("id > 3 -- ;", "postgres"))
	assert.False(t, singleExpression("1=1; DROP TABLE t", "postgres"))
	assert.False(t, singleExpression("1=1;", "sqlite"))
}

// DBB-004: identifiers are quoted per engine, doubling the closing character.
func TestDialectQuotesParamsAndPages(t *testing.T) {
	assert.Equal(t, `"a""b"`, dialect{"postgres"}.quote(`a"b`))
	assert.Equal(t, "`a``b`", dialect{"mysql"}.quote("a`b"))
	assert.Equal(t, "[a]]b]", dialect{"sqlserver"}.quote("a]b"))
	assert.Equal(t, `"public"."t"`, dialect{"postgres"}.table("public", "t"))
	assert.Equal(t, `"t"`, dialect{"sqlite"}.table("main", "t"))

	assert.Equal(t, "CAST($2 AS integer)", dialect{"postgres"}.param(2, "integer"))
	assert.Equal(t, "@p2", dialect{"sqlserver"}.param(2, "int"))
	assert.Equal(t, "?", dialect{"mysql"}.param(2, "int"))

	page := func(d dialect, orderBy string) string {
		statement, skip := d.page(`"t" WHERE x = 1`, orderBy, 10, 20)
		return fmt.Sprintf("%s | skip %d", statement, skip)
	}
	assert.Equal(t, `SELECT * FROM "t" WHERE x = 1 LIMIT 10 OFFSET 20 | skip 0`, page(dialect{"sqlite"}, ""))
	assert.Equal(t, `SELECT * FROM "t" WHERE x = 1 ORDER BY (SELECT NULL) OFFSET 20 ROWS FETCH NEXT 10 ROWS ONLY | skip 0`, page(dialect{"sqlserver"}, ""))
	assert.Equal(t, "INSERT INTO `t` () VALUES ()", dialect{"mysql"}.insertDefaults("`t`"))

	// IRIS takes the defaults, measured against 2026.1: double quotes and `?`. It pages with TOP and
	// skips the rows before the page itself: IRIS hands a foreign table's LIMIT to the server behind it,
	// and SQL Server refuses it (measured against 2026.2, DBB-001).
	assert.Equal(t, `"SQLUser"."a""b"`, dialect{"iris"}.table("SQLUser", `a"b`))
	assert.Equal(t, "?", dialect{"iris"}.param(2, "integer"))
	assert.Equal(t, `SELECT TOP 30 * FROM "t" WHERE x = 1 ORDER BY x | skip 20`, page(dialect{"iris"}, " ORDER BY x"))
	assert.Equal(t, `INSERT INTO "t" DEFAULT VALUES`, dialect{"iris"}.insertDefaults(`"t"`))
}

// DBB-005: IRIS refuses 'true' for a BIT, so its booleans are shown as the 1 and 0 it accepts.
func TestIRISBooleanIsShownAsItIsWritten(t *testing.T) {
	yes := dialect{"iris"}.cell(true, "BIT")
	no := dialect{"iris"}.cell(false, "BIT")
	assert.Equal(t, "1", *yes)
	assert.Equal(t, "0", *no)

	other := dialect{"sqlserver"}.cell(true, "BIT")
	assert.Equal(t, "true", *other)
}

// DBB-005: what a scanned value is shown as.
func TestCellText(t *testing.T) {
	text := func(v any, dbType string) any {
		s, _ := cell(v, dbType)
		if s == nil {
			return nil
		}
		return *s
	}
	at := time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC)

	assert.Nil(t, text(nil, "TEXT"))
	assert.Equal(t, "héllo", text([]byte("héllo"), "VARCHAR"))
	assert.Equal(t, `\x00ff`, text([]byte{0x00, 0xff}, "BYTEA"))
	assert.Equal(t, "2026-12-15", text(at, "DATE"))
	assert.Equal(t, "2026-12-15 10:30:00", text(at, "TIMESTAMP"))
	assert.Equal(t, "2026-12-15 10:30:00+00:00", text(at, "TIMESTAMPTZ"))
	assert.Equal(t, "42", text(int64(42), "INT8"))
	assert.Equal(t, "true", text(true, "BOOL"))
	assert.Equal(t, "6F9619FF-8B86-D011-B42D-00C04FC964FF",
		text([]byte{0xFF, 0x19, 0x96, 0x6F, 0x86, 0x8B, 0x11, 0xD0, 0xB4, 0x2D, 0x00, 0xC0, 0x4F, 0xC9, 0x64, 0xFF}, "UNIQUEIDENTIFIER"))

	_, binary := cell([]byte{0xff, 0xfe}, "BLOB")
	assert.True(t, binary)
}
